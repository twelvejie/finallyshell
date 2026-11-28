package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"finallyshell/internal/config"
)

// fakeApprover answers with err, counting the requests.
type fakeApprover struct {
	mu   sync.Mutex
	reqs []Request
	err  error
	wait chan struct{} // when set, Approve waits for it or ctx
}

func (f *fakeApprover) Approve(ctx context.Context, r Request) error {
	f.mu.Lock()
	f.reqs = append(f.reqs, r)
	wait := f.wait
	f.mu.Unlock()
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return f.err
}

func (f *fakeApprover) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

type runEnv struct {
	s     *Server
	appr  *fakeApprover
	allow *Allowances
	ran   chan string // "id: command" of each run
	peak  atomic.Int32
}

func newRunEnv(run Runner) *runEnv {
	e := &runEnv{s: NewServer(""), appr: &fakeApprover{}, allow: NewAllowances(nil, nil), ran: make(chan string, 100)}
	if run == nil {
		var cur atomic.Int32
		run = func(ctx context.Context, h *config.Host, cmd string) RunResult {
			n := cur.Add(1)
			defer cur.Add(-1)
			for {
				p := e.peak.Load()
				if n <= p || e.peak.CompareAndSwap(p, n) {
					break
				}
			}
			e.ran <- h.ID + ": " + cmd
			time.Sleep(10 * time.Millisecond)
			code := 0
			if strings.Contains(cmd, "fail") {
				code = 3
			}
			return RunResult{ExitCode: &code, Output: "ok " + h.Title()}
		}
	}
	RegisterRunTools(e.s, func(context.Context) (HostsView, error) { return testHosts(), nil }, e.allow, e.appr, run, DefaultRunOptions)
	return e
}

func (e *runEnv) call(t *testing.T, client, args string) (string, bool) {
	t.Helper()
	ss := NewSession()
	ss.setClient(client)
	line := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_command","arguments":` + args + `}}`
	m := reply(t, e.s.Handle(context.Background(), []byte(line), ss))
	r := m["result"].(map[string]any)
	return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
}

func results(t *testing.T, text string) []RunResult {
	t.Helper()
	var out struct{ Results []RunResult }
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return out.Results
}

func TestRunApproved(t *testing.T) {
	e := newRunEnv(nil)
	text, isErr := e.call(t, "claude-code", `{"hosts":["web-1","10.0.0.12"],"command":"uptime","task":"Check load"}`)
	if isErr {
		t.Fatal(text)
	}
	rs := results(t, text)
	if len(rs) != 2 || rs[0].Host != "web-1" || rs[1].ID != "h-web2" || *rs[0].ExitCode != 0 || rs[1].Output != "ok web-2" {
		t.Errorf("results %+v", rs)
	}
	if e.appr.count() != 1 {
		t.Fatalf("%d approvals", e.appr.count())
	}
	r := e.appr.reqs[0]
	if r.Client != "claude-code" || r.Command != "uptime" || r.Task != "Check load" || len(r.Hosts) != 2 || r.Hosts[1].Port != 2222 || r.Sudo {
		t.Errorf("request %+v", r)
	}
}

func TestRunDenied(t *testing.T) {
	e := newRunEnv(nil)
	e.appr.err = ErrDenied
	text, isErr := e.call(t, "codex", `{"hosts":["db"],"command":"rm -rf /tmp/x"}`)
	if !isErr || text != "declined by the user" {
		t.Errorf("denied: %q %v", text, isErr)
	}
	select {
	case r := <-e.ran:
		t.Errorf("ran %q after a denial", r)
	default:
	}
}

func TestRunAllowances(t *testing.T) {
	e := newRunEnv(nil)
	clock := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	e.allow.now = func() time.Time { return clock }

	e.allow.AllowFor("codex", time.Hour)
	if _, isErr := e.call(t, "codex", `{"hosts":["db"],"command":"true"}`); isErr || e.appr.count() != 0 {
		t.Fatalf("allowed for an hour, still asked (%d)", e.appr.count())
	}
	// Another agent is asked.
	e.call(t, "claude-code", `{"hosts":["db"],"command":"true"}`)
	if e.appr.count() != 1 {
		t.Fatalf("another agent: %d approvals", e.appr.count())
	}
	clock = clock.Add(61 * time.Minute)
	e.call(t, "codex", `{"hosts":["db"],"command":"true"}`)
	if e.appr.count() != 2 {
		t.Fatalf("after the hour: %d approvals", e.appr.count())
	}

	var saved []map[string]time.Time
	al := NewAllowances(map[string]time.Time{"old": clock}, func(m map[string]time.Time) { saved = append(saved, m) })
	al.now = func() time.Time { return clock }
	if !al.Allowed("old") {
		t.Error("saved always-allowed agent not allowed")
	}
	al.AllowAlways("codex")
	al.AllowFor("goose", time.Hour)
	list := al.List()
	if len(list) != 3 || list[0].Client != "codex" || !list[0].Always || list[2].Client != "goose" || list[2].Always {
		t.Errorf("list %+v", list)
	}
	al.Revoke("codex")
	al.Revoke("goose") // not always: nothing to save
	if al.Allowed("codex") || al.Allowed("goose") {
		t.Error("revoked, still allowed")
	}
	if len(saved) != 2 || len(saved[0]) != 2 || len(saved[1]) != 1 {
		t.Errorf("saved %v", saved)
	}
}

func TestRunTargets(t *testing.T) {
	e := newRunEnv(nil)
	e.allow.AllowAlways("t")
	for _, tc := range []struct{ args, want string }{
		{`{"folder":"Production","command":"x"}`, "db,web-1,web-2"},
		{`{"hosts":["web-1"],"folder":"Web","command":"x"}`, "web-1,web-2"},
		{`{"hosts":["web-1","WEB-1","h-web1"],"command":"x"}`, "web-1"},
	} {
		text, isErr := e.call(t, "t", tc.args)
		if isErr {
			t.Errorf("%s: %s", tc.args, text)
			continue
		}
		var got []string
		for _, r := range results(t, text) {
			got = append(got, r.Host)
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%s: %v, want %s", tc.args, got, tc.want)
		}
	}
	for args, want := range map[string]string{
		`{"command":"x"}`:                          "name the hosts",
		`{"hosts":["staging"],"command":"x"}`:      "2 hosts match",
		`{"folder":"Nope","command":"x"}`:          "no hosts in folder",
		`{"hosts":["db"],"command":"  "}`:          "command is empty",
		`{"hosts":["db"],"cmd":"x","command":"y"}`: "unknown field",
	} {
		if text, isErr := e.call(t, "t", args); !isErr || !strings.Contains(text, want) {
			t.Errorf("%s: %q, want %q", args, text, want)
		}
	}
}

func TestRunSudoConcurrencyTimeout(t *testing.T) {
	e := newRunEnv(nil)
	e.allow.AllowAlways("t")
	e.call(t, "t", `{"hosts":["db"],"command":"echo 'hi'","sudo":true}`)
	if r := <-e.ran; r != `h-db: sudo -n sh -c 'echo '\''hi'\'''` {
		t.Errorf("sudo ran %q", r)
	}
	e.call(t, "t", `{"folder":"Production","command":"x","concurrency":1}`)
	if e.peak.Load() != 1 {
		t.Errorf("concurrency 1 ran %d at once", e.peak.Load())
	}
	text, _ := e.call(t, "t", `{"hosts":["db","web-1"],"command":"fail"}`)
	if rs := results(t, text); *rs[0].ExitCode != 3 {
		t.Errorf("exit code %+v", rs[0])
	}

	slow := newRunEnv(func(ctx context.Context, h *config.Host, cmd string) RunResult {
		<-ctx.Done()
		return RunResult{Error: ctx.Err().Error()}
	})
	slow.allow.AllowAlways("t")
	text, isErr := slow.call(t, "t", `{"hosts":["db"],"command":"sleep 9","timeout":1}`)
	rs := results(t, text)
	if isErr || rs[0].ExitCode != nil || rs[0].Error != "timed out after 1s" {
		t.Errorf("timeout: %s", text)
	}
}

// A call waiting for the user ends when the agent cancels it.
func TestRunCanceledWhileAsking(t *testing.T) {
	e := newRunEnv(nil)
	e.appr.wait = make(chan struct{})
	ss := NewSession()
	done := make(chan []byte)
	go func() {
		done <- e.s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"run_command","arguments":{"hosts":["db"],"command":"x"}}}`), ss)
	}()
	for e.appr.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	e.s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7}}`), ss)
	select {
	case b := <-done:
		if !strings.Contains(string(b), "canceled") {
			t.Errorf("reply %s", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not canceled")
	}
	select {
	case r := <-e.ran:
		t.Errorf("ran %q", r)
	default:
	}
}
