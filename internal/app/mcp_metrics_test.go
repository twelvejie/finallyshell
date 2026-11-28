package app

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
	"finallyshell/internal/monitor"
	"finallyshell/internal/sshtest"
)

// fakeLinuxStats answers the monitor's stats script as a Linux server
// whose CPU is 75% busy between reads.
func fakeLinuxStats() sshtest.ExecFunc {
	var n atomic.Int64
	sep := "---FINALLYSHELL---\n"
	return func(cmd string, out io.Writer) int {
		if !strings.Contains(cmd, "/proc/loadavg") {
			return 127
		}
		i := n.Add(1) - 1
		fmt.Fprint(out, strings.Join([]string{
			"100.5 0\n", "1.50 1.00 0.50 1/100 7\n",
			fmt.Sprintf("cpu  %d 0 0 %d 0 0 0 0 0 0\n", 1000+750*i, 9000+250*i),
			"MemTotal: 2000 kB\nMemAvailable: 500 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n",
			"h1\nh2\n  eth0: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\n",
			"Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 1000 900 100 90% /\n",
			"1500 2.0 sshd\n",
		}, sep)+"\n")
		return 0
	}
}

// getMetrics calls get_metrics on the app's MCP server and waits for it,
// running the UI.
func getMetrics(t *testing.T, a *App, p *fakePlatform, args string) []agent.Metrics {
	t.Helper()
	ch := make(chan map[string]any, 1)
	go func() {
		b := a.mcpServer().Handle(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_metrics","arguments":`+args+`}}`), agent.NewSession())
		var m map[string]any
		json.Unmarshal(b, &m)
		ch <- m["result"].(map[string]any)
	}()
	r := waitResult(t, p, ch, func() {
		for len(a.mcp.hostKeys) > 0 { // trusted, as the user would
			a.mcp.hostKeys[0].Answer <- true
			a.mcp.hostKeys = a.mcp.hostKeys[1:]
		}
	})
	text, isErr := resultText(r)
	if isErr {
		t.Fatalf("get_metrics: %s", text)
	}
	var out struct{ Metrics []agent.Metrics }
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out.Metrics
}

// get_metrics samples a host without a session over a connection of its
// own, closed after, with no approval; a host with an open session gives
// its monitor's readings, with no new login.
func TestMCPGetMetrics(t *testing.T) {
	a, p, _, h, srv := runApp(t)
	srv.RunExec(fakeLinuxStats())
	m := getMetrics(t, a, p, `{"hosts":["web-1"]}`)
	if len(m) != 1 || m[0].Source != "sample" || m[0].Error != "" || m[0].CPUPercent != 75 || m[0].Memory.UsedPercent != 75 ||
		m[0].Disks[0].UsedPercent != 90 || m[0].Load[0] != 1.5 || m[0].TopProcesses[0].Name != "sshd" {
		t.Errorf("sampled %+v", m)
	}
	if len(a.mcp.approvals) != 0 {
		t.Error("get_metrics asked for approval")
	}

	// A session with readings: its monitor's, no new login.
	a.openSession(h)
	s := a.current()
	answerHostKeys(t, p, s)
	s.stats = monitor.Stats{OK: true, CPU: 33, Load: [3]float64{2, 2, 2}}
	before := srv.Logins()
	m = getMetrics(t, a, p, fmt.Sprintf(`{"hosts":[%q]}`, h.ID))
	if m[0].Source != "session" || m[0].CPUPercent != 33 || srv.Logins() != before {
		t.Errorf("from the session %+v, %d new logins", m[0], srv.Logins()-before)
	}

	// A host without a saved password: its error, the others still read.
	h2 := &config.Host{ID: config.NewHostID(), Name: "db", Addr: srv.Host, Port: srv.Port, User: "u", Auth: config.AuthPassword}
	a.hosts.Add(h2)
	s.stats = monitor.Stats{OK: true}
	m = getMetrics(t, a, p, `{"hosts":["db","web-1"]}`)
	if !strings.Contains(m[0].Error, "no saved password") || m[1].Error != "" {
		t.Errorf("mixed %+v", m)
	}
	if a.pwOpen {
		t.Error("asked for a password for an agent")
	}
}
