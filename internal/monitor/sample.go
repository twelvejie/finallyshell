package monitor

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// sampleGap is how far apart Sample reads the counters CPU and network
// rates come from.
const sampleGap = time.Second

// Sample reads the server's stats once, as Run does on each tick, for a
// caller with no monitor running: it reads the counters twice, gap
// apart, so that the CPU and network rates are known. Latency is the
// keepalive's round trip.
func Sample(ctx context.Context, client *ssh.Client) (Stats, error) {
	return sample(ctx, client, sampleGap, scriptTimeout)
}

func sample(ctx context.Context, client *ssh.Client, gap, timeout time.Duration) (Stats, error) {
	var (
		st  Stats
		net netState
	)
	start := time.Now()
	if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
		return st, err
	}
	st.Latency = time.Since(start)
	var prevIdle, prevTotal uint64
	for i := range 2 {
		if i == 1 {
			select {
			case <-ctx.Done():
				return st, ctx.Err()
			case <-time.After(gap):
			}
		}
		out, err := runOutput(client, statsScript, timeout)
		if err != nil {
			return st, err
		}
		parts := strings.Split(out, sep+"\n")
		if len(parts) < 7 {
			return st, errors.New("the server's answer is not one this reads (Linux with /proc is needed)")
		}
		st.OK = true
		st.Uptime = parseUptime(parts[0])
		st.Load = parseLoad(parts[1])
		idle, total := parseCPU(parts[2])
		if prevTotal != 0 && total > prevTotal {
			st.CPU = 100 * (1 - float64(idle-prevIdle)/float64(total-prevTotal))
		}
		prevIdle, prevTotal = idle, total
		st.MemTotal, st.MemUsed, st.SwapTotal, st.SwapUsed = parseMem(parts[3])
		net.update(&st, parts[4], time.Now())
		st.Disks = parseDisks(parts[5])
		st.Procs = parseProcs(parts[6])
		if ctx.Err() != nil {
			return st, ctx.Err()
		}
	}
	return cloneStats(st), nil
}
