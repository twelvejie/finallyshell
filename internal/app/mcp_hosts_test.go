package app

import (
	"bufio"
	"context"
	"io"
	"strings"
	"testing"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
)

// An agent lists the saved hosts through the relay; no password, proxy
// password or passphrase the app knows, in memory or in the credential
// store, is in anything it gets back.
func TestMCPHostTools(t *testing.T) {
	a, p := mcpTestApp(t)
	f := a.hosts.AddFolder("Production", "")
	web := &config.Host{ID: config.NewHostID(), Name: "web-1", Addr: "10.0.0.11", User: "root", Auth: config.AuthPassword, Folder: f.ID,
		Proxy: &config.ProxyConfig{Kind: config.ProxyHTTP, Addr: "proxy.lan", Port: 3128, User: "pu"}}
	key := &config.Host{ID: config.NewHostID(), Name: "build", Addr: "10.0.0.20", User: "ci", Auth: config.AuthKey, KeyPath: "/home/me/.ssh/ci"}
	a.hosts.Add(web)
	a.hosts.Add(key)
	secrets := []string{"hunter2-web-password", "proxy-pass-3128", "key-passphrase-ci"}
	a.passwords[web.ID] = secrets[0]
	a.proxySecrets()[proxySecretKey(web.ID)] = secrets[1]
	p.stored[loginSecretKey(key)] = secrets[2]
	p.stored[loginSecretKey(web)] = secrets[0]

	a.settings.MCP = true
	a.StartMCP()
	if a.mcp.listener == nil {
		t.Fatal(a.mcp.err)
	}
	// Tools take their copy of the hosts through post: run the posts as
	// the UI thread does, while the test waits on the agent.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case fn := <-p.posts:
				fn()
			case <-stop:
				return
			}
		}
	}()

	in, inw := io.Pipe()
	out, outw := io.Pipe()
	go func() { agent.Relay(context.Background(), mcpSocketPath(), in, outw); outw.Close() }()
	defer inw.Close()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var all strings.Builder
	send := func(s string) string {
		t.Helper()
		io.WriteString(inw, s+"\n")
		if !sc.Scan() {
			t.Fatalf("no reply to %s", s)
		}
		all.WriteString(sc.Text())
		return sc.Text()
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"claude-code"}}}`)
	if r := send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); !strings.Contains(r, "list_hosts") || !strings.Contains(r, "export_ssh_config") {
		t.Fatalf("tools/list: %s", r)
	}
	r := send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_hosts","arguments":{}}}`)
	for _, want := range []string{`\"name\": \"web-1\"`, `\"folder\": \"Production\"`, `\"proxy\": \"http://proxy.lan:3128\"`, `\"keyFile\": \"/home/me/.ssh/ci\"`, `\"count\": 2`} {
		if !strings.Contains(r, want) {
			t.Errorf("list_hosts has no %s: %s", want, r)
		}
	}
	send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_host","arguments":{"host":"build"}}}`)
	send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"export_ssh_config","arguments":{}}}`)
	send(`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"finallyshell://hosts"}}`)
	for _, s := range secrets {
		if strings.Contains(all.String(), s) {
			t.Errorf("a secret went to the agent: %q", s)
		}
	}
	// The tools see the app's hosts as they are now, not as they were.
	a.post(func() { a.hosts.Add(&config.Host{ID: config.NewHostID(), Name: "new", Addr: "10.0.0.99", User: "u"}) })
	if r := send(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_host","arguments":{"host":"10.0.0.99"}}}`); !strings.Contains(r, `\"name\": \"new\"`) {
		t.Errorf("a host added after start: %s", r)
	}
}
