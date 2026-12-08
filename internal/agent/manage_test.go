package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"finallyshell/internal/config"
)

// fakeManager records the calls the tools make.
type fakeManager struct {
	added   []HostChange
	updated map[string]HostChange
	removed []string
	tunnels []TunnelInfo
	set     []string
	quick   []QuickCommandInfo
}

func (f *fakeManager) AddHost(_ context.Context, c HostChange) (Host, error) {
	f.added = append(f.added, c)
	return Host{ID: "h-new", Name: *c.Address}, nil
}
func (f *fakeManager) UpdateHost(_ context.Context, id string, c HostChange) (Host, error) {
	if f.updated == nil {
		f.updated = map[string]HostChange{}
	}
	f.updated[id] = c
	return Host{ID: id}, nil
}
func (f *fakeManager) RemoveHost(_ context.Context, id string) error {
	f.removed = append(f.removed, id)
	return nil
}
func (f *fakeManager) Tunnels(_ context.Context, ids []string) ([]TunnelInfo, error) {
	return f.tunnels, nil
}
func (f *fakeManager) SetTunnel(_ context.Context, id string, i int, on bool) (TunnelInfo, error) {
	f.set = append(f.set, id)
	return TunnelInfo{Index: i, Running: map[bool]string{true: "listening", false: "stopped"}[on]}, nil
}
func (f *fakeManager) QuickCommands(context.Context) ([]QuickCommandInfo, error) { return f.quick, nil }

type manageEnv struct {
	s    *Server
	m    *fakeManager
	appr *fakeApprover
	ran  []string
}

func newManageEnv() *manageEnv {
	e := &manageEnv{s: NewServer(""), m: &fakeManager{}, appr: &fakeApprover{}}
	v := testHosts()
	v.Store.Host("h-web1").Tunnels = []config.Tunnel{{Kind: config.TunnelLocal, ListenPort: 8080, TargetHost: "127.0.0.1", TargetPort: 80}}
	e.m.quick = []QuickCommandInfo{{ID: "q1", Name: "Disk", Text: "df -h\nfree -m"}, {ID: "q2", Name: "dup", Text: "a"}, {ID: "q3", Name: "DUP", Text: "b"}}
	run := func(_ context.Context, h *config.Host, cmd string) RunResult {
		e.ran = append(e.ran, h.ID+": "+cmd)
		z := 0
		return RunResult{ExitCode: &z}
	}
	RegisterManageTools(e.s, func(context.Context) (HostsView, error) { return v, nil }, e.m, NewAllowances(nil, nil), e.appr, run,
		RunOptions{DefaultTimeout: 5e9, MaxTimeout: 5e9, DefaultConcurrency: 1, MaxHosts: 100})
	return e
}

func TestAddHostTool(t *testing.T) {
	e := newManageEnv()
	text, isErr := callTool(t, e.s, "add_host", `{"address":"10.1.1.1","user":"root","name":"new-1","folder":"Lab/A","password":"s3cret-pw","task":"Set up lab"}`)
	if isErr || len(e.m.added) != 1 {
		t.Fatalf("add: %s", text)
	}
	r := e.appr.reqs[0]
	if r.Tool != "add_host" || r.Hosts[0].Name != "new-1" || r.Task != "Set up lab" || !strings.Contains(r.Detail, "folder: Lab/A") {
		t.Errorf("request %+v", r)
	}
	if strings.Contains(r.Detail, "s3cret-pw") || !strings.Contains(r.Detail, "password: (set)") {
		t.Errorf("the approval shows the password: %q", r.Detail)
	}
	if strings.Contains(text, "s3cret-pw") {
		t.Errorf("the reply holds the password: %s", text)
	}

	e.appr.err = ErrDenied
	if text, isErr := callTool(t, e.s, "add_host", `{"address":"10.1.1.2","user":"u"}`); !isErr || text != "declined by the user" || len(e.m.added) != 1 {
		t.Errorf("denied: %s, %d added", text, len(e.m.added))
	}
	e.appr.err = nil
	for args, want := range map[string]string{
		`{"address":"x"}`:                          "address and user are needed",
		`{"address":"x","user":"u","auth":"otp"}`:  "auth is password, key or agent",
		`{"address":"x","user":"u","port":70000}`:  "not between 1 and 65535",
		`{"address":"x","user":"u\nroot"}`:         "line break",
		`{"address":"x","user":"u","secret":"pw"}`: "unknown field",
	} {
		if text, isErr := callTool(t, e.s, "add_host", args); !isErr || !strings.Contains(text, want) {
			t.Errorf("%s: %q, want %q", args, text, want)
		}
	}
	if e.appr.count() != 2 {
		t.Errorf("invalid calls asked the user: %d", e.appr.count())
	}
}

func TestUpdateRemoveHostTools(t *testing.T) {
	e := newManageEnv()
	if text, isErr := callTool(t, e.s, "update_host", `{"host":"web-2","port":2200,"notes":"moved"}`); isErr || e.m.updated["h-web2"].Port == nil || *e.m.updated["h-web2"].Port != 2200 {
		t.Errorf("update: %s %+v", text, e.m.updated)
	}
	if r := e.appr.reqs[0]; r.Tool != "update_host" || !strings.Contains(r.Detail, "port: 2200") || r.Hosts[0].ID != "h-web2" {
		t.Errorf("request %+v", r)
	}
	if text, isErr := callTool(t, e.s, "update_host", `{"host":"web-2"}`); !isErr || !strings.Contains(text, "nothing to change") {
		t.Errorf("empty update: %s", text)
	}
	if text, isErr := callTool(t, e.s, "update_host", `{"host":"staging","notes":"x"}`); !isErr || !strings.Contains(text, "2 hosts match") {
		t.Errorf("ambiguous update: %s", text)
	}
	if _, isErr := callTool(t, e.s, "remove_host", `{"host":"db"}`); isErr || len(e.m.removed) != 1 || e.m.removed[0] != "h-db" {
		t.Errorf("remove %v", e.m.removed)
	}
	if r := e.appr.reqs[len(e.appr.reqs)-1]; !r.Risky || r.Tool != "remove_host" {
		t.Errorf("remove request %+v", r)
	}
}

func TestTunnelAndQuickTools(t *testing.T) {
	e := newManageEnv()
	e.m.tunnels = []TunnelInfo{{Host: "web-1", Index: 0, Kind: "local", Listen: "127.0.0.1:8080", Target: "127.0.0.1:80", Running: "stopped"}}
	if text, isErr := callTool(t, e.s, "list_tunnels", `{}`); isErr || !strings.Contains(text, "127.0.0.1:8080") || e.appr.count() != 0 {
		t.Errorf("list: %s", text)
	}
	if text, isErr := callTool(t, e.s, "start_tunnel", `{"host":"web-1","index":0}`); isErr || !strings.Contains(text, "listening") {
		t.Errorf("start: %s", text)
	}
	if r := e.appr.reqs[0]; r.Tool != "start_tunnel" || r.Detail != "-L 127.0.0.1:8080 → 127.0.0.1:80" {
		t.Errorf("request %+v", r)
	}
	if text, isErr := callTool(t, e.s, "stop_tunnel", `{"host":"web-1","index":3}`); !isErr || !strings.Contains(text, "has 1 tunnel") {
		t.Errorf("bad index: %s", text)
	}
	if text, isErr := callTool(t, e.s, "start_tunnel", `{"host":"web-1"}`); !isErr || !strings.Contains(text, "index is needed") {
		t.Errorf("no index: %s", text)
	}

	if text, _ := callTool(t, e.s, "list_quick_commands", `{}`); !strings.Contains(text, "df -h") {
		t.Errorf("quick list: %s", text)
	}
	text, isErr := callTool(t, e.s, "run_quick_command", `{"command":"disk","hosts":["db"]}`)
	if isErr || len(e.ran) != 1 || e.ran[0] != "h-db: df -h\nfree -m" || !strings.Contains(text, `"command": "Disk"`) {
		t.Errorf("run quick: %s %v", text, e.ran)
	}
	if r := e.appr.reqs[len(e.appr.reqs)-1]; r.Tool != "run_quick_command" || r.Command != "df -h\nfree -m" {
		t.Errorf("quick request %+v", r)
	}
	if text, isErr := callTool(t, e.s, "run_quick_command", `{"command":"dup","hosts":["db"]}`); !isErr || !strings.Contains(text, "q2") || !strings.Contains(text, "q3") {
		t.Errorf("ambiguous quick: %s", text)
	}
	if text, isErr := callTool(t, e.s, "run_quick_command", `{"command":"none","hosts":["db"]}`); !isErr || !strings.Contains(text, "no quick command") {
		t.Errorf("unknown quick: %s", text)
	}

	// Every changing tool is marked so, the listing ones read-only.
	m := reply(t, e.s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), NewSession()))
	ro := map[string]bool{}
	for _, x := range m["result"].(map[string]any)["tools"].([]any) {
		d := x.(map[string]any)
		_, ok := d["annotations"]
		ro[d["name"].(string)] = ok
	}
	for name, want := range map[string]bool{"add_host": false, "update_host": false, "remove_host": false, "start_tunnel": false,
		"stop_tunnel": false, "run_quick_command": false, "list_tunnels": true, "list_quick_commands": true} {
		if ro[name] != want {
			t.Errorf("%s read-only %v", name, ro[name])
		}
	}
	b, _ := json.Marshal(HostChange{})
	if !strings.Contains(string(b), "password") {
		t.Error("HostChange takes a password in")
	}
}

func TestDescribeTunnel(t *testing.T) {
	for want, tu := range map[string]config.Tunnel{
		"-L 127.0.0.1:5432 → db.internal:5432": {Kind: config.TunnelLocal, ListenPort: 5432, TargetHost: "db.internal", TargetPort: 5432},
		"-R 0.0.0.0:9000 → 127.0.0.1:3000":     {Kind: config.TunnelRemote, ListenHost: "0.0.0.0", ListenPort: 9000, TargetHost: "127.0.0.1", TargetPort: 3000},
		"-D 127.0.0.1:1080 (SOCKS5)":           {Kind: config.TunnelDynamic, ListenPort: 1080},
	} {
		if got := DescribeTunnel(tu); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestKeyArgsAndListKeys(t *testing.T) {
	e := newManageEnv()
	if text, isErr := callTool(t, e.s, "add_host", `{"address":"x","user":"u","auth":"key","key":"deploy","keyFile":"/k"}`); !isErr || !strings.Contains(text, "not both") {
		t.Errorf("both: %s", text)
	}
	if _, isErr := callTool(t, e.s, "add_host", `{"address":"x","user":"u","auth":"key","key":"deploy"}`); isErr || e.m.added[0].Key == nil || *e.m.added[0].Key != "deploy" {
		t.Errorf("key by name: %+v", e.m.added)
	}
	if r := e.appr.reqs[0]; !strings.Contains(r.Detail, "key: deploy") {
		t.Errorf("approval detail %q", r.Detail)
	}
	text, isErr := callTool(t, e.s, "list_keys", `{}`)
	if isErr || !strings.Contains(text, `"keys": []`) {
		t.Errorf("no key ring: %s", text)
	}
}
