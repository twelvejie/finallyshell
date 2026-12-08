package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/config"
)

// testHosts is a store with folders, a jump host, a proxy and two hosts
// with the same name.
func testHosts() HostsView {
	st := config.NewStore()
	prod := st.AddFolder("Production", "")
	web := st.AddFolder("Web", prod.ID)
	jump := &config.Host{ID: "h-jump", Name: "bastion", Addr: "203.0.113.1", User: "ops", Auth: config.AuthKey, KeyPath: "/Users/me/.ssh/id_ed25519"}
	web1 := &config.Host{ID: "h-web1", Name: "web-1", Addr: "10.0.0.11", User: "root", Auth: config.AuthPassword, Folder: web.ID,
		Notes: "nginx front", Proxy: &config.ProxyConfig{Kind: config.ProxyJump, JumpHost: "h-jump"},
		LastConnectedAt: time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)}
	web2 := &config.Host{ID: "h-web2", Name: "web-2", Addr: "10.0.0.12", Port: 2222, User: "deploy", Auth: config.AuthAgent, Folder: web.ID}
	db := &config.Host{ID: "h-db", Name: "db", Addr: "db.internal", User: "root", Folder: prod.ID,
		Proxy: &config.ProxyConfig{Kind: config.ProxySOCKS5, Addr: "127.0.0.1", Port: 1080, User: "u"}}
	dupA := &config.Host{ID: "h-dupa", Name: "staging", Addr: "192.0.2.1", User: "a"}
	dupB := &config.Host{ID: "h-dupb", Name: "Staging", Addr: "192.0.2.2", User: "b"}
	gone := &config.Host{ID: "h-gone", Name: "old", Addr: "192.0.2.9", User: "x", DeletedAt: time.Now()}
	for _, h := range []*config.Host{jump, web1, web2, db, dupA, dupB, gone} {
		st.Add(h)
	}
	return HostsView{Store: st, Connected: map[string]bool{"h-web1": true}}
}

func TestMakeHost(t *testing.T) {
	v := testHosts()
	h := v.MakeHost(v.Store.Host("h-web1"))
	want := Host{ID: "h-web1", Name: "web-1", Address: "10.0.0.11", Port: 22, User: "root", Folder: "Production/Web",
		Auth: "password", Jump: "bastion", Notes: "nginx front", LastConnected: "2026-11-28T08:00:00Z", Connected: true}
	if h != want {
		t.Errorf("web-1\n got %+v\nwant %+v", h, want)
	}
	if h := v.MakeHost(v.Store.Host("h-db")); h.Proxy != "socks5://127.0.0.1:1080" || h.Auth != "password" || h.Folder != "Production" {
		t.Errorf("db %+v", h)
	}
	if h := v.MakeHost(v.Store.Host("h-jump")); h.KeyFile != "/Users/me/.ssh/id_ed25519" || h.Auth != "key" {
		t.Errorf("bastion %+v", h)
	}
	if h := v.MakeHost(v.Store.Host("h-web2")); h.Port != 2222 || h.Auth != "agent" || h.KeyFile != "" {
		t.Errorf("web-2 %+v", h)
	}
}

func names(hs []Host) string {
	var n []string
	for _, h := range hs {
		n = append(n, h.Name)
	}
	return strings.Join(n, ",")
}

func TestHostsFilter(t *testing.T) {
	v := testHosts()
	for _, tc := range []struct{ query, folder, want string }{
		{"", "", "bastion,staging,Staging,db,web-1,web-2"}, // top level first, the deleted one out
		{"", "Production", "db,web-1,web-2"},
		{"", "production/web", "web-1,web-2"},
		{"", "Web", "web-1,web-2"},
		{"", "Prod", ""},
		{"", "Other/Web", ""},
		{"NGINX", "", "web-1"},
		{"10.0.0", "", "web-1,web-2"},
		{"deploy", "", "web-2"},
		{"old", "", ""},
	} {
		if got := names(v.Hosts(tc.query, tc.folder)); got != tc.want {
			t.Errorf("query %q folder %q: %s, want %s", tc.query, tc.folder, got, tc.want)
		}
	}
}

func TestFind(t *testing.T) {
	v := testHosts()
	for ref, id := range map[string]string{
		"h-web2": "h-web2", "WEB-1": "h-web1", "10.0.0.12": "h-web2", "deploy@10.0.0.12": "h-web2",
		"10.0.0.12:2222": "h-web2", "deploy@10.0.0.12:2222": "h-web2", " db ": "h-db", "h-dupa": "h-dupa",
	} {
		h, err := v.Find(ref)
		if err != nil || h.ID != id {
			t.Errorf("Find(%q) = %v, %v; want %s", ref, h, err, id)
		}
	}
	_, err := v.Find("staging")
	if err == nil || !strings.Contains(err.Error(), "2 hosts match") || !strings.Contains(err.Error(), "h-dupa") || !strings.Contains(err.Error(), "h-dupb") {
		t.Errorf("ambiguous: %v", err)
	}
	for _, ref := range []string{"", "nope", "old", "h-gone"} {
		if _, err := v.Find(ref); err == nil {
			t.Errorf("Find(%q) found something", ref)
		}
	}
}

func TestSSHConfig(t *testing.T) {
	v := testHosts()
	got := v.SSHConfig(v.Store.Host("h-web1"))
	want := "Host web-1\n    HostName 10.0.0.11\n    User root\n    ProxyJump bastion\n"
	if got != want {
		t.Errorf("web-1:\n%s\nwant:\n%s", got, want)
	}
	got = v.SSHConfig(v.Store.Host("h-web2"))
	if !strings.Contains(got, "    Port 2222\n") {
		t.Errorf("web-2:\n%s", got)
	}
	if got := v.SSHConfig(v.Store.Host("h-jump")); !strings.Contains(got, "IdentityFile /Users/me/.ssh/id_ed25519") {
		t.Errorf("bastion:\n%s", got)
	}
	if got := v.SSHConfig(v.Store.Host("h-db")); !strings.Contains(got, "ProxyCommand nc -X 5 -x 127.0.0.1:1080 %h %p") {
		t.Errorf("db:\n%s", got)
	}
	if a := sshAlias("Prod Web #1 (香港)"); a != "prod-web--1----" && strings.ContainsAny(a, " #()") {
		t.Errorf("alias %q", a)
	}
	if a := sshAlias("香港"); a != "host" {
		t.Errorf("alias of a name without ASCII: %q", a)
	}
}

// hostServer is a server with the host tools on testHosts.
func hostServer() *Server {
	s := NewServer("")
	RegisterHostTools(s, func(context.Context) (HostsView, error) { return testHosts(), nil })
	return s
}

func callTool(t *testing.T, s *Server, name, args string) (string, bool) {
	t.Helper()
	line := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
	m := reply(t, s.Handle(context.Background(), []byte(line), NewSession()))
	r, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("%s: %v", name, m)
	}
	return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
}

func TestHostTools(t *testing.T) {
	s := hostServer()
	text, isErr := callTool(t, s, "list_hosts", `{"folder":"Web"}`)
	var out struct {
		Hosts []Host
		Count int
	}
	if err := json.Unmarshal([]byte(text), &out); isErr || err != nil || out.Count != 2 || out.Hosts[0].Name != "web-1" {
		t.Errorf("list_hosts: %s %v", text, err)
	}
	if text, _ := callTool(t, s, "list_hosts", `{"query":"zzz"}`); !strings.Contains(text, `"hosts": []`) {
		t.Errorf("no match is an empty list: %s", text)
	}
	if text, isErr := callTool(t, s, "list_hosts", `{"filter":"web"}`); !isErr || !strings.Contains(text, "unknown field") {
		t.Errorf("unknown argument: %s", text)
	}
	if text, isErr := callTool(t, s, "get_host", `{"host":"web-2"}`); isErr || !strings.Contains(text, `"port": 2222`) {
		t.Errorf("get_host: %s", text)
	}
	if text, isErr := callTool(t, s, "get_host", `{"host":"staging"}`); !isErr || !strings.Contains(text, "use the id") {
		t.Errorf("get_host ambiguous: %s", text)
	}
	if text, isErr := callTool(t, s, "export_ssh_config", `{"hosts":["web-1","db"]}`); isErr || !strings.Contains(text, "Host web-1") || !strings.Contains(text, "Host db") || strings.Contains(text, "bastion\n    HostName") {
		t.Errorf("export: %s", text)
	}
	if text, _ := callTool(t, s, "export_ssh_config", `{}`); strings.Count(text, "Host ") != 6 {
		t.Errorf("export all: %s", text)
	}

	m := reply(t, s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`), NewSession()))
	var listed []string
	for _, tl := range m["result"].(map[string]any)["tools"].([]any) {
		d := tl.(map[string]any)
		listed = append(listed, d["name"].(string))
		if d["annotations"].(map[string]any)["readOnlyHint"] != true {
			t.Errorf("%s is not marked read-only", d["name"])
		}
	}
	if strings.Join(listed, ",") != "export_ssh_config,get_host,list_hosts" {
		t.Errorf("tools %v", listed)
	}

	m = reply(t, s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`), NewSession()))
	if !strings.Contains(string(mustJSON(m)), "finallyshell://hosts") {
		t.Errorf("resources: %v", m)
	}
	m = reply(t, s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"finallyshell://hosts"}}`), NewSession()))
	if !strings.Contains(string(mustJSON(m)), "web-2") {
		t.Errorf("resource read: %v", m)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// Host has no field a secret could go in; a proxy's user and the host's
// key passphrase never show either.
func TestHostHasNoSecretField(t *testing.T) {
	b, _ := json.Marshal(Host{})
	var fields map[string]any
	json.Unmarshal(b, &fields)
	for f := range fields {
		l := strings.ToLower(f)
		for _, bad := range []string{"pass", "secret", "private", "token", "credential"} {
			if strings.Contains(l, bad) {
				t.Errorf("Host has a field %q", f)
			}
		}
	}
}

// A host on a key of the key manager shows the key's name, "(missing)"
// when this computer does not have it, and no key file in its ssh config.
func TestMakeHostManagedKey(t *testing.T) {
	v := testHosts()
	v.Keys = &config.KeyRing{Keys: []*config.SSHKey{{ID: "k1", Name: "deploy", Fingerprint: "SHA256:aaa"}}}
	h := v.Store.Host("h-jump")
	h.KeyID, h.KeyFingerprint = "k1", "SHA256:aaa"
	if x := v.MakeHost(h); x.Key != "deploy" || x.KeyFile != "" || x.Auth != "key" {
		t.Errorf("managed %+v", x)
	}
	if strings.Contains(v.SSHConfig(h), "IdentityFile") {
		t.Errorf("ssh config of a managed key: %s", v.SSHConfig(h))
	}
	// Synced from a device where the key has another ID: found by its
	// fingerprint; not here at all: missing.
	h.KeyID = "kOther"
	if x := v.MakeHost(h); x.Key != "deploy" {
		t.Errorf("by fingerprint %+v", x)
	}
	h.KeyFingerprint = "SHA256:zzz"
	if x := v.MakeHost(h); x.Key != "(missing)" {
		t.Errorf("missing %+v", x)
	}
}
