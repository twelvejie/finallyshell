package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/monitor"
)

func TestMakeMetrics(t *testing.T) {
	st := monitor.Stats{
		OK: true, Uptime: 410*24*time.Hour + 5*time.Second, Load: [3]float64{0.284, 0.31, 0.276}, CPU: 7.06,
		MemUsed: 3_000_000_000, MemTotal: 4_000_000_000, SwapTotal: 0,
		Disks: []monitor.Disk{{Mount: "/", Avail: 5_000_000_000, Size: 25_000_000_000}, {Mount: "/odd", Avail: 9, Size: 5}},
		Iface: "eth0", RxRate: 126_000.4, TxRate: 66_000.6, Latency: 254500 * time.Microsecond,
	}
	for i := range 12 {
		st.Procs = append(st.Procs, monitor.Proc{Name: "p" + string(rune('a'+i)), RSS: uint64(100 - i), CPU: 1.25})
	}
	m := MakeMetrics(st)
	if m.UptimeSeconds != 410*24*3600+5 || m.Load[0] != 0.28 || m.CPUPercent != 7.1 || m.LatencyMS != 254.5 {
		t.Errorf("%+v", m)
	}
	if m.Memory == nil || m.Memory.UsedPercent != 75 || m.Swap != nil {
		t.Errorf("memory %+v swap %+v", m.Memory, m.Swap)
	}
	if m.Disks[0].UsedPercent != 80 || m.Disks[1].UsedPercent != 0 {
		t.Errorf("disks %+v", m.Disks)
	}
	if m.Network == nil || m.Network.RxBytesPerSec != 126000 || m.Network.TxBytesPerSec != 66001 {
		t.Errorf("net %+v", m.Network)
	}
	if len(m.TopProcesses) != 10 || m.TopProcesses[0].Name != "pa" {
		t.Errorf("procs %+v", m.TopProcesses)
	}
	// An empty reading still has lists, not nulls.
	b, _ := json.Marshal(MakeMetrics(monitor.Stats{}))
	if !strings.Contains(string(b), `"disks":[]`) || !strings.Contains(string(b), `"topProcesses":[]`) {
		t.Errorf("empty: %s", b)
	}
}

func TestGetMetrics(t *testing.T) {
	s := NewServer("")
	RegisterMetricsTools(s, func(context.Context) (HostsView, error) { return testHosts(), nil },
		func(_ context.Context, h *config.Host) (monitor.Stats, string, error) {
			switch h.ID {
			case "h-web1":
				return monitor.Stats{OK: true, CPU: 12, MemUsed: 1, MemTotal: 4}, "session", nil
			case "h-web2":
				return monitor.Stats{}, "sample", errors.New("could not connect: refused")
			}
			return monitor.Stats{OK: false}, "session", nil // a monitor with no readings yet
		})
	text, isErr := callTool(t, s, "get_metrics", `{"hosts":["web-1","web-2","db"]}`)
	if isErr {
		t.Fatal(text)
	}
	var out struct{ Metrics []Metrics }
	json.Unmarshal([]byte(text), &out)
	if len(out.Metrics) != 3 {
		t.Fatalf("%s", text)
	}
	w1, w2, db := out.Metrics[0], out.Metrics[1], out.Metrics[2]
	if w1.Host != "web-1" || w1.Source != "session" || w1.CPUPercent != 12 || w1.Memory.UsedPercent != 25 || w1.Error != "" {
		t.Errorf("web-1 %+v", w1)
	}
	if w2.Error != "could not connect: refused" || w2.Source != "" || w2.ID != "h-web2" {
		t.Errorf("web-2 %+v", w2)
	}
	if !strings.Contains(db.Error, "no readings yet") {
		t.Errorf("db %+v", db)
	}
	if text, isErr := callTool(t, s, "get_metrics", `{}`); !isErr || !strings.Contains(text, "name the hosts") {
		t.Errorf("no hosts: %s", text)
	}
	if _, isErr := callTool(t, s, "get_metrics", `{"folder":"Web"}`); isErr {
		t.Error("folder")
	}
}
