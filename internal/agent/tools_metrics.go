package agent

import (
	"context"
	"encoding/json"
	"math"
	"sync"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/monitor"
)

// Metrics are a host's live readings, as get_metrics returns them.
type Metrics struct {
	Host string `json:"host"`
	ID   string `json:"id"`
	// Source is "session" when read from the monitor of a session open to
	// the host, "sample" when read once for this call.
	Source        string    `json:"source,omitempty"`
	UptimeSeconds int64     `json:"uptimeSeconds"`
	Load          []float64 `json:"load"`
	CPUPercent    float64   `json:"cpuPercent"`
	Memory        *Usage    `json:"memory,omitempty"`
	Swap          *Usage    `json:"swap,omitempty"`
	Disks         []DiskUse `json:"disks"`
	Network       *NetUse   `json:"network,omitempty"`
	LatencyMS     float64   `json:"latencyMs"`
	TopProcesses  []ProcUse `json:"topProcesses"`
	Error         string    `json:"error,omitempty"`
}

type Usage struct {
	UsedBytes   uint64  `json:"usedBytes"`
	TotalBytes  uint64  `json:"totalBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

type DiskUse struct {
	Mount       string  `json:"mount"`
	SizeBytes   uint64  `json:"sizeBytes"`
	FreeBytes   uint64  `json:"freeBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

type NetUse struct {
	Interface     string  `json:"interface"`
	RxBytesPerSec float64 `json:"rxBytesPerSecond"`
	TxBytesPerSec float64 `json:"txBytesPerSecond"`
}

type ProcUse struct {
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpuPercent"`
	RSSBytes   uint64  `json:"rssBytes"`
}

// StatsSource reads a host's stats, as the app reaches it; source says
// where they came from ("session" or "sample").
type StatsSource func(ctx context.Context, h *config.Host) (st monitor.Stats, source string, err error)

// MakeMetrics is st as get_metrics returns it.
func MakeMetrics(st monitor.Stats) Metrics {
	m := Metrics{
		UptimeSeconds: int64(st.Uptime / time.Second),
		Load:          []float64{round2(st.Load[0]), round2(st.Load[1]), round2(st.Load[2])},
		CPUPercent:    round1(st.CPU),
		LatencyMS:     round1(float64(st.Latency.Microseconds()) / 1000),
		Disks:         []DiskUse{},
		TopProcesses:  []ProcUse{},
	}
	if st.MemTotal > 0 {
		m.Memory = &Usage{st.MemUsed, st.MemTotal, pct(st.MemUsed, st.MemTotal)}
	}
	if st.SwapTotal > 0 {
		m.Swap = &Usage{st.SwapUsed, st.SwapTotal, pct(st.SwapUsed, st.SwapTotal)}
	}
	for _, d := range st.Disks {
		used := uint64(0)
		if d.Size > d.Avail {
			used = d.Size - d.Avail
		}
		m.Disks = append(m.Disks, DiskUse{Mount: d.Mount, SizeBytes: d.Size, FreeBytes: d.Avail, UsedPercent: pct(used, d.Size)})
	}
	if st.Iface != "" {
		m.Network = &NetUse{Interface: st.Iface, RxBytesPerSec: math.Round(st.RxRate), TxBytesPerSec: math.Round(st.TxRate)}
	}
	for i, p := range st.Procs {
		if i == 10 {
			break
		}
		m.TopProcesses = append(m.TopProcesses, ProcUse{Name: p.Name, CPUPercent: round1(p.CPU), RSSBytes: p.RSS})
	}
	return m
}

func pct(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	return round1(100 * float64(a) / float64(b))
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }
func round2(f float64) float64 { return math.Round(f*100) / 100 }

// RegisterMetricsTools adds get_metrics. It reads only, so it needs no
// approval, and returns no secret.
func RegisterMetricsTools(s *Server, hosts HostsSource, stats StatsSource) {
	s.Register(Tool{
		Name: "get_metrics",
		Description: "Live load of saved Linux hosts: uptime, load average, CPU %, memory and swap, disks " +
			"(free and used % per mount), the busiest network interface's rates, latency, and the top 10 processes " +
			"by memory. From the monitor of a session open to the host when there is one (source \"session\"), " +
			"else read once over a connection of Finallyshell's (source \"sample\", about a second). " +
			"A host that cannot be read has an error instead.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"hosts":{"type":"array","items":{"type":"string"},"description":"Ids, names or addresses of the hosts"},` +
			`"folder":{"type":"string","description":"Every host in this folder (a path, or one folder's name), subfolders included"}` +
			`},"additionalProperties":false}`),
		ReadOnly: true,
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct {
				Hosts  []string
				Folder string
			}
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			v, err := hosts(ctx)
			if err != nil {
				return nil, err
			}
			targets, err := runTargets(v, a.Hosts, a.Folder)
			if err != nil {
				return nil, err
			}
			if len(targets) > 50 {
				return nil, Errorf("%d hosts is more than 50 in one call; split it", len(targets))
			}
			out := make([]Metrics, len(targets))
			sem := make(chan struct{}, 8)
			var wg sync.WaitGroup
			for i, h := range targets {
				wg.Add(1)
				go func() {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
					defer cancel()
					st, source, err := stats(hctx, h)
					m := Metrics{Disks: []DiskUse{}, TopProcesses: []ProcUse{}}
					if err == nil && !st.OK {
						err = Errorf("the server's monitor has no readings yet (Linux with /proc is needed)")
					}
					if err != nil {
						m.Error = err.Error()
					} else {
						m = MakeMetrics(st)
						m.Source = source
					}
					m.Host, m.ID = h.Title(), h.ID
					out[i] = m
				}()
			}
			wg.Wait()
			return map[string]any{"metrics": out}, nil
		},
	})
}
