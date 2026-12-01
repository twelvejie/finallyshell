package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/cloudsync"
)

func testLog(t *testing.T) (*ActivityLog, *time.Time) {
	t.Helper()
	l := OpenActivityLog(filepath.Join(t.TempDir(), ActivityFileName), "mac")
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return clock }
	return l, &clock
}

func TestActivityLogGrouping(t *testing.T) {
	l, clock := testLog(t)
	zero, one := 0, 1
	l.Record("claude-code", "Install nginx", []string{"h1"}, []string{"web-1"}, Step{Tool: "run_command", Summary: "apt update", Outcome: "exit 0 on 1",
		Results: []StepResult{{Host: "web-1", ExitCode: &zero, Output: strings.Repeat("x", 5000)}}})
	*clock = clock.Add(time.Minute)
	e := l.Record("claude-code", "install NGINX", []string{"h1", "h2"}, []string{"web-1", "web-2"}, Step{Tool: "run_command", Summary: "apt install", Outcome: "exit 1 on 1"})
	if len(e.Steps) != 2 || len(e.Hosts) != 2 || e.HostNames[1] != "web-2" || !e.Date.Equal(*clock) {
		t.Errorf("same task: %+v", e)
	}
	// Another agent, no task, or a task long after: new entries.
	l.Record("codex", "Install nginx", []string{"h1"}, nil, Step{Summary: "x"})
	l.Record("claude-code", "", []string{"h1"}, nil, Step{Summary: "y"})
	*clock = clock.Add(7 * time.Hour)
	l.Record("claude-code", "Install nginx", []string{"h1"}, nil, Step{Summary: "z", Results: []StepResult{{Host: "web-1", ExitCode: &one}}})
	list := l.For("h1", 0)
	if len(list) != 4 || list[0].Steps[0].Summary != "z" || list[3].Task != "Install nginx" || len(list[3].Steps) != 2 {
		t.Fatalf("entries %d: %+v", len(list), list)
	}
	if out := list[3].Steps[0].Results[0].Output; len(out) > outputTail+4 || !strings.HasPrefix(out, "…") {
		t.Errorf("output not cut: %d", len(out))
	}
	if len(l.For("h2", 0)) != 1 || len(l.For("h1", 2)) != 2 || len(l.For("none", 0)) != 0 {
		t.Error("For")
	}
	// It is kept, and read back.
	l2 := OpenActivityLog(l.path, "mac")
	if len(l2.For("h1", 0)) != 4 {
		t.Error("not kept in its file")
	}
}

func TestActivityLimits(t *testing.T) {
	l, clock := testLog(t)
	l.limits = cloudsync.ActivityLimits{PerHost: 3, MaxAge: 24 * time.Hour}
	for i := range 5 {
		*clock = clock.Add(time.Minute)
		l.Record("a", "", []string{"h1"}, nil, Step{Summary: string(rune('a' + i))})
	}
	if list := l.For("h1", 0); len(list) != 3 || list[0].Steps[0].Summary != "e" {
		t.Errorf("per host: %+v", list)
	}
	*clock = clock.Add(25 * time.Hour)
	l.Record("a", "", []string{"h2"}, nil, Step{Summary: "new"})
	if len(l.For("h1", 0)) != 0 {
		t.Error("old entries kept")
	}
}

// The sync's copy has no output, and a sync brought back keeps the
// output this computer had.
func TestActivitySyncCopy(t *testing.T) {
	l, _ := testLog(t)
	zero := 0
	e := l.Record("a", "T", []string{"h1"}, []string{"web"}, Step{Tool: "run_command", Summary: "s", Commands: []string{"cat /etc/shadow"},
		Results: []StepResult{{Host: "web", ExitCode: &zero, Output: "root:$6$secrethash"}}})
	out := l.ForSync()
	if len(out) != 1 || strings.Contains(string(out[0]), "secrethash") || !strings.Contains(string(out[0]), "cat /etc/shadow") {
		t.Fatalf("sync copy %s", out)
	}
	other, _ := json.Marshal(Activity{ID: "remote1", Date: e.Date.Add(time.Second), Device: "pc", Client: "codex", Hosts: []string{"h1"}, HostNames: []string{"web"}})
	l.ApplySync(append(out, other))
	list := l.For("h1", 0)
	if len(list) != 2 || list[0].ID != "remote1" || list[1].Steps[0].Results[0].Output != "root:$6$secrethash" {
		t.Errorf("after the sync %+v", list)
	}
}

func TestActivityTools(t *testing.T) {
	s := NewServer("")
	l, _ := testLog(t)
	RegisterActivityTools(s, func(context.Context) (HostsView, error) { return testHosts(), nil }, l)
	if text, isErr := callTool(t, s, "log_activity", `{"host":"web-1","hosts":["db"],"summary":"Deployed with rsync","commands":["rsync -a . web-1:/srv"],"task":"Deploy"}`); isErr || !strings.Contains(text, "web-1") {
		t.Fatalf("log: %s", text)
	}
	text, isErr := callTool(t, s, "get_activity", `{"host":"db"}`)
	if isErr || !strings.Contains(text, "Deployed with rsync") || !strings.Contains(text, `"tool": "report"`) || !strings.Contains(text, `"outcome": "ok"`) {
		t.Errorf("get: %s", text)
	}
	if text, _ := callTool(t, s, "get_activity", `{"host":"web-2"}`); !strings.Contains(text, `"entries": []`) {
		t.Errorf("none: %s", text)
	}
	for args, want := range map[string]string{
		`{"host":"web-1","summary":" "}`:                                 "summary is empty",
		`{"summary":"x"}`:                                                "name the hosts",
		`{"host":"staging","summary":"x"}`:                               "2 hosts match",
		`{"host":"web-1","summary":"` + strings.Repeat("x", 2001) + `"}`: "keep it short",
	} {
		if text, isErr := callTool(t, s, "log_activity", args); !isErr || !strings.Contains(text, want) {
			t.Errorf("%.60s: %q", args, text)
		}
	}
}

// Every approved action goes in the log: commands with their outcome,
// host changes; denied ones do not.
func TestApprovedActionsRecorded(t *testing.T) {
	e := newRunEnv(nil)
	l, _ := testLog(t)
	e.s.Activity = l
	e.allow.AllowAlways("t")
	e.call(t, "t", `{"hosts":["web-1","db"],"command":"uptime","task":"Check"}`)
	list := l.For("h-db", 0)
	if len(list) != 1 || list[0].Task != "Check" || list[0].Steps[0].Outcome != "exit 0 on 2" || list[0].Steps[0].Commands[0] != "uptime" ||
		len(list[0].Steps[0].Results) != 2 || list[0].Client != "t" {
		t.Fatalf("run: %+v", list)
	}
	e2 := newRunEnv(nil)
	e2.s.Activity = l
	e2.appr.err = ErrDenied
	e2.call(t, "x", `{"hosts":["db"],"command":"rm"}`)
	if len(l.For("h-db", 0)) != 1 {
		t.Error("a denied command was recorded")
	}

	m := newManageEnv()
	m.s.Activity = l
	callTool(t, m.s, "remove_host", `{"host":"web-2","task":"Clean up"}`)
	callTool(t, m.s, "update_host", `{"host":"web-2","password":"hunter2"}`)
	got := l.For("h-web2", 0)
	if len(got) != 2 || got[1].Steps[0].Tool != "remove_host" || got[1].Steps[0].Outcome != "ok" {
		t.Fatalf("manage: %+v", got)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "hunter2") {
		t.Error("a password in the log")
	}
}
