package app

import (
	"encoding/json"
	"strings"
	"testing"

	"finallyshell/internal/agent"
	"finallyshell/internal/cloudsync"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// The Agents tab lists what agents did on the session's host, newest
// first, and shows the chosen entry's steps with this computer's output.
func TestAgentsTab(t *testing.T) {
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	s := demoSession(a, "web-1", "203.0.113.10")
	a.sessions, a.active = append(a.sessions, s), len(a.sessions)
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.bottomTab = tabAgents
	tt.Frame()
	if !tt.HasText(locales.AgentsNone()) || !tt.HasText(locales.AgentsMCPOff()) {
		t.Errorf("empty tab; texts %q", tt.Texts())
	}
	zero, one := 0, 1
	l := a.activityLog()
	l.Record("claude-code", "Install nginx", []string{s.Host.ID}, []string{"web-1"}, agent.Step{Tool: "run_command",
		Summary: "run on 1 host(s): apt-get install -y nginx", Commands: []string{"apt-get install -y nginx"}, Outcome: "exit 0 on 1",
		Results: []agent.StepResult{{Host: "web-1", ExitCode: &zero, Output: "Setting up nginx (1.24.0-2) ...\n"}}})
	l.Record("claude-code", "Install nginx", []string{s.Host.ID}, []string{"web-1"}, agent.Step{Tool: "run_command",
		Summary: "run on 1 host(s): systemctl status nginx", Commands: []string{"systemctl status nginx --no-pager"}, Outcome: "exit 3 on 1",
		Results: []agent.StepResult{{Host: "web-1", ExitCode: &one, Output: "inactive (dead)\n"}}})
	l.Record("codex", "", []string{s.Host.ID}, []string{"web-1"}, agent.Step{Tool: "report", Summary: "Copied the site with rsync", Commands: []string{"rsync -a site/ web-1:/var/www"}, Outcome: "ok"})
	a.settings.MCP = true
	p.until(t, "the redraw", func() bool { return tt.HasText("Install nginx") })
	for _, want := range []string{"Install nginx", "Copied the site with rsync", locales.AgentsReported(), "rsync -a site/ web-1:/var/www"} {
		if !tt.HasText(want) {
			t.Errorf("no %q; texts %q", want, tt.Texts())
		}
	}
	saveShot(t, tt, "agents-tab-en.png")
	// The newest, Codex's report, is chosen first; then Install nginx.
	if !hasTextPart(tt, "Copied the site") {
		t.Errorf("newest not shown; texts %q", tt.Texts())
	}
	a.agentsTab.chosen = l.For(s.Host.ID, 0)[1].ID
	tt.Frame()
	for _, want := range []string{"apt-get install -y nginx", "systemctl status nginx --no-pager", "inactive (dead)", "exit 3 on 1"} {
		if !tt.HasText(want) {
			t.Errorf("chosen entry has no %q; texts %q", want, tt.Texts())
		}
	}
	saveShot(t, tt, "agents-tab-detail-en.png")
	p.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("智能体") || !hasTextPart(tt, "2 步") {
		t.Errorf("Chinese; texts %q", tt.Texts())
	}
	saveShot(t, tt, "agents-tab-detail-zh.png")
}

// The activity log syncs between two devices in a file of its own: each
// sees the other's entries, the file has no output, and with the switch
// off nothing is read or written.
func TestSyncActivityTwoDevices(t *testing.T) {
	r, act := &memRemote{}, &memRemote{}
	one := newDevice(t, r)
	one.a.activityRemote = func(cloudsync.Remote) cloudsync.Remote { return act }
	h := one.addHost("h1", "web")
	zero := 0
	one.a.activityLog().Record("claude-code", "Deploy", []string{h.ID}, []string{"web"}, agent.Step{Tool: "run_command", Summary: "deploy",
		Commands: []string{"./deploy.sh"}, Outcome: "exit 0 on 1", Results: []agent.StepResult{{Host: "web", ExitCode: &zero, Output: "TOKEN=abc123 deployed"}}})
	one.sync(t)
	if act.writes() != 1 {
		t.Fatalf("activity writes %d", act.writes())
	}
	plain, err := cloudsync.Open("correct horse", act.data)
	if err != nil || strings.Contains(string(plain), "TOKEN=abc123") || !strings.Contains(string(plain), "./deploy.sh") {
		t.Fatalf("activity file: %v %s", err, plain)
	}
	if strings.Contains(string(r.data), "deploy.sh") {
		t.Error("the activity went into the sync file")
	}

	two := newDevice(t, r)
	two.a.activityRemote = func(cloudsync.Remote) cloudsync.Remote { return act }
	two.a.activityLog().Record("codex", "", []string{h.ID}, []string{"web"}, agent.Step{Tool: "report", Summary: "rotated logs", Outcome: "ok"})
	two.sync(t)
	got := two.a.activityLog().For(h.ID, 0)
	if len(got) != 2 {
		t.Fatalf("device two has %d entries", len(got))
	}
	one.sync(t)
	got = one.a.activityLog().For(h.ID, 0)
	if len(got) != 2 || got[1].Steps[0].Results[0].Output != "TOKEN=abc123 deployed" {
		t.Errorf("device one after: %+v", got)
	}

	// Off: no read, no write.
	two.use(t)
	two.a.settings.Sync.NoActivity = true
	before := act.writes()
	two.a.activityLog().Record("codex", "", []string{h.ID}, []string{"web"}, agent.Step{Summary: "local only"})
	two.sync(t)
	if act.writes() != before {
		t.Error("the activity synced with the switch off")
	}
	var p struct{ Entries []json.RawMessage }
	plain, _ = cloudsync.Open("correct horse", act.data)
	json.Unmarshal(plain, &p)
	if strings.Contains(string(plain), "local only") {
		t.Error("an entry from while it was off")
	}
}

// An activity file that cannot be read does not stop the sync of the
// hosts and settings; the page says what failed.
func TestSyncActivityFailureIsItsOwn(t *testing.T) {
	r := &memRemote{}
	bad := &memRemote{data: []byte("not an envelope")}
	one := newDevice(t, r)
	one.a.activityRemote = func(cloudsync.Remote) cloudsync.Remote { return bad }
	one.addHost("h1", "web")
	one.sync(t)
	if r.writes() != 1 || one.a.sync.err != nil || one.a.sync.activityErr == nil {
		t.Fatalf("sync file %d writes, err %v, activity err %v", r.writes(), one.a.sync.err, one.a.sync.activityErr)
	}
	a := one.a
	a.openOptions()
	tt := one.p.show(t, WindowOptions)
	tt.SetSize(optionsWindow.Width, 1000)
	tt.Frame()
	tt.Click(locales.OptionsSync())
	tt.Frame()
	if !tt.HasText(locales.SyncIncludeActivity()) || !hasTextPart(tt, "did not sync") {
		t.Errorf("page; texts %q", tt.Texts())
	}
	saveShot(t, tt, "options-sync-activity-en.png")
}
