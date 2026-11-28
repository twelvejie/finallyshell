package monitor

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"finallyshell/internal/sshtest"
)

// fakeLinux answers the stats script as a Linux server would, its
// counters going up by 1000 jiffies, 250 of them idle, and 100 KiB in
// and 50 KiB out on eth0 between reads; anything else exits 127.
func fakeLinux() sshtest.ExecFunc {
	var n atomic.Int64
	return func(cmd string, out io.Writer) int {
		if !strings.Contains(cmd, "/proc/loadavg") {
			return 127
		}
		i := uint64(n.Add(1) - 1)
		fmt.Fprintf(out, "%s\n", strings.Join([]string{
			"35424.17 140000.00\n",
			"0.52 0.31 0.27 2/250 4242\n",
			fmt.Sprintf("cpu  %d 0 %d %d 0 0 0 0 0 0\n", 10000+500*i, 5000+250*i, 80000+250*i),
			"MemTotal:        4000000 kB\nMemAvailable:    1000000 kB\nSwapTotal:       2000000 kB\nSwapFree:        2000000 kB\n",
			"Inter-|   Receive                                                |  Transmit\n" +
				" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
				fmt.Sprintf("    lo: %d 0 0 0 0 0 0 0 %d 0 0 0 0 0 0 0\n", 999999999, 999999999) +
				fmt.Sprintf("  eth0: %d 0 0 0 0 0 0 0 %d 0 0 0 0 0 0 0\n", 1<<30+102400*i, 1<<29+51200*i),
			"Filesystem     1024-blocks    Used Available Capacity Mounted on\n/dev/vda1         25000000 20000000   5000000      80% /\n",
			"1930000  3.3 java\n 118000  1.7 mysqld\n",
		}, sep+"\n"))
		return 0
	}
}

func TestSample(t *testing.T) {
	srv := sshtest.Start(t)
	srv.RunExec(fakeLinux())
	client := srv.Dial(t)
	st, err := sample(context.Background(), client, 100*time.Millisecond, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !st.OK || st.Uptime/time.Second != 35424 || st.Load != [3]float64{0.52, 0.31, 0.27} {
		t.Errorf("uptime %v load %v", st.Uptime, st.Load)
	}
	if st.CPU < 74.9 || st.CPU > 75.1 {
		t.Errorf("cpu %.2f, want 75 (250 idle of 1000)", st.CPU)
	}
	if st.MemTotal != 4000000*1024 || st.MemUsed != 3000000*1024 || st.SwapUsed != 0 {
		t.Errorf("memory %d/%d swap %d", st.MemUsed, st.MemTotal, st.SwapUsed)
	}
	if st.Iface != "eth0" || st.RxRate < 500_000 || st.TxRate < 250_000 || st.RxRate/st.TxRate < 1.9 || st.RxRate/st.TxRate > 2.1 {
		t.Errorf("net %s rx %.0f tx %.0f", st.Iface, st.RxRate, st.TxRate)
	}
	if len(st.Disks) != 1 || st.Disks[0].Mount != "/" || len(st.Procs) != 2 || st.Procs[0].Name != "java" {
		t.Errorf("disks %+v procs %+v", st.Disks, st.Procs)
	}
	if len(srv.Execs()) != 2 {
		t.Errorf("%d reads, want 2", len(srv.Execs()))
	}

	// A server that is not Linux: the script fails.
	other := sshtest.Start(t)
	other.RunExec(func(string, io.Writer) int { return 127 })
	if _, err := Sample(context.Background(), other.Dial(t)); err == nil {
		t.Error("a server without /proc sampled")
	}
	// Canceled between the reads.
	slow := sshtest.Start(t)
	slow.RunExec(fakeLinux())
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if _, err := sample(ctx, slow.Dial(t), 5*time.Second, 5*time.Second); err != context.Canceled {
		t.Errorf("canceled: %v", err)
	}
}
