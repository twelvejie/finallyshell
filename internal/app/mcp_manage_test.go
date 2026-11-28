package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"
)

// callApproved calls tool on the app's MCP server as client, answering
// its approval with button, and returns its result.
func callApproved(t *testing.T, a *App, p *fakePlatform, client, tool, args, button string) (string, bool) {
	t.Helper()
	ch := make(chan map[string]any, 1)
	ss := agent.NewSession()
	go func() {
		a.mcpServer().Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"`+client+`"}}}`), ss)
		b := a.mcpServer().Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`), ss)
		var m map[string]any
		json.Unmarshal(b, &m)
		ch <- m["result"].(map[string]any)
	}()
	r := waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			if err := p.tt.Click(button); err != nil {
				t.Fatalf("%s: %v; texts %q", tool, err, p.tt.Texts())
			}
		}
		for len(a.mcp.hostKeys) > 0 {
			a.mcp.hostKeys[0].Answer <- true
			a.mcp.hostKeys = a.mcp.hostKeys[1:]
		}
	})
	return resultText(r)
}

// add_host saves the host with its password in the credential store and
// none in hosts.json, after the window asks; update_host changes only
// what it names; remove_host moves it to the deleted hosts; denied,
// nothing changes.
func TestMCPManageHosts(t *testing.T) {
	a, p, tt, _, srv := runApp(t)
	var saved []string
	a.saveHosts = func(s *config.Store) error {
		b, _ := json.Marshal(s)
		saved = append(saved, string(b))
		return nil
	}
	args := fmt.Sprintf(`{"name":"lab-1","address":%q,"port":%d,"user":"tester","folder":"Lab/Edge","password":%q,"notes":"from agent","task":"Add the lab"}`,
		srv.Host, srv.Port, sshtest.Password)
	text, isErr := callApproved(t, a, p, "claude-code", "add_host", args, locales.McpAllowOnce())
	if isErr {
		t.Fatalf("add_host: %s", text)
	}
	h := a.hosts.Live()[len(a.hosts.Live())-1]
	path := a.hosts.FolderPath(h.Folder)
	if h.Name != "lab-1" || h.Port != srv.Port || h.Notes != "from agent" || len(path) != 2 || path[0].Name != "Lab" || path[1].Name != "Edge" {
		t.Errorf("host %+v folders %v", h, path)
	}
	if strings.Contains(text, sshtest.Password) || len(saved) == 0 || strings.Contains(saved[len(saved)-1], sshtest.Password) {
		t.Fatal("the password went to the agent or to hosts.json")
	}
	p.until(t, "the password stored", func() bool { return p.secrets()[loginSecretKey(h)] == sshtest.Password })
	if a.passwords[h.ID] != sshtest.Password {
		t.Error("the password is not known for this run")
	}
	// The new host works for run_command at once, with no prompt.
	text, isErr = callApproved(t, a, p, "claude-code", "run_command", `{"hosts":["lab-1"],"command":"echo up"}`, locales.McpAllowOnce())
	if isErr || !strings.Contains(text, `up\n`) || a.pwOpen {
		t.Errorf("run on the new host: %s", text)
	}

	// update_host: only what it names.
	text, isErr = callApproved(t, a, p, "claude-code", "update_host", `{"host":"lab-1","notes":"edited","folder":"Lab"}`, locales.McpAllowOnce())
	if isErr || h.Notes != "edited" || h.Name != "lab-1" || a.hosts.FolderPath(h.Folder)[0].Name != "Lab" || len(a.hosts.FolderPath(h.Folder)) != 1 {
		t.Errorf("update: %s %+v", text, h)
	}
	if n := len(a.hosts.Subfolders("")); n != 1 {
		t.Errorf("%d top folders, want Lab reused", n)
	}
	// A change that fails leaves the host as it was.
	if text, isErr := callApproved(t, a, p, "claude-code", "update_host", `{"host":"lab-1","notes":"x","auth":"key"}`, locales.McpAllowOnce()); !isErr || !strings.Contains(text, "keyFile") || h.Notes != "edited" || h.Auth != config.AuthPassword {
		t.Errorf("failed update: %s %+v", text, h)
	}

	// Denied: no change.
	before := len(saved)
	text, isErr = callApproved(t, a, p, "claude-code", "update_host", `{"host":"lab-1","notes":"denied"}`, locales.McpDeny())
	if !isErr || h.Notes != "edited" || len(saved) != before {
		t.Errorf("denied update: %s %+v", text, h)
	}

	// remove_host: to the deleted hosts, with a warning.
	ch2 := make(chan map[string]any, 1)
	ss := agent.NewSession()
	go func() {
		b := a.mcpServer().Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"remove_host","arguments":{"host":"lab-1"}}}`), ss)
		var m map[string]any
		json.Unmarshal(b, &m)
		ch2 <- m["result"].(map[string]any)
	}()
	waitResult(t, p, ch2, func() {
		if len(a.mcp.approvals) > 0 {
			if !tt.HasText(locales.McpApproveRemove()) || !tt.HasText(locales.McpApproveRemoveHost("agent", "lab-1")) {
				t.Errorf("remove window; texts %q", tt.Texts())
			}
			saveShot(t, tt, "mcp-approval-remove-en.png")
			tt.Click(locales.McpAllowOnce())
		}
	})
	if !h.Deleted() || a.hosts.Host(h.ID) == nil {
		t.Errorf("not moved to the deleted hosts: %+v", h)
	}
}

// start_tunnel and stop_tunnel act on the session's tunnels; list_tunnels
// says which listen; with no session, an error says to connect.
func TestMCPTunnels(t *testing.T) {
	a, p, _, h, _ := runApp(t)
	echo := echoServer(t)
	port := freeLocalPort(t)
	h.Tunnels = []config.Tunnel{{Kind: config.TunnelLocal, ListenPort: port, TargetHost: "127.0.0.1", TargetPort: echo, Disabled: true}}
	if text, isErr := callApproved(t, a, p, "codex", "start_tunnel", `{"host":"web-1","index":0}`, locales.McpAllowOnce()); !isErr || !strings.Contains(text, "no session") {
		t.Errorf("no session: %s", text)
	}
	a.openSession(h)
	s := a.current()
	answerHostKeys(t, p, s)
	if s.status != statusConnected {
		t.Fatal(s.err)
	}
	text, isErr := callApproved(t, a, p, "codex", "list_tunnels", `{}`, locales.McpAllowOnce())
	if isErr || !strings.Contains(text, `"running": "stopped"`) || !strings.Contains(text, fmt.Sprintf("127.0.0.1:%d", port)) {
		t.Errorf("list: %s", text)
	}
	text, isErr = callApproved(t, a, p, "codex", "start_tunnel", `{"host":"web-1","index":0}`, locales.McpAllowOnce())
	if isErr || !strings.Contains(text, `"running": "listening"`) {
		t.Fatalf("start: %s", text)
	}
	echoes(t, port, 0, "agent's -L")
	text, isErr = callApproved(t, a, p, "codex", "stop_tunnel", `{"host":"web-1","index":0}`, locales.McpAllowOnce())
	if isErr || !strings.Contains(text, `"running": "stopped"`) || s.listening() != 0 {
		t.Errorf("stop: %s", text)
	}
}

// run_quick_command runs a saved quick command's lines after the window
// asks, as run_command does.
func TestMCPQuickCommand(t *testing.T) {
	a, p, tt, _, srv := runApp(t)
	q := a.quick()
	q.AddCommand(&config.QuickCommand{ID: "qc1", Name: "Hello", Text: "echo one\necho two", Enter: true}, "")
	text, isErr := callApproved(t, a, p, "codex", "list_quick_commands", `{}`, locales.McpAllowOnce())
	if isErr || !strings.Contains(text, "Hello") {
		t.Fatalf("list: %s", text)
	}
	ch := make(chan map[string]any, 1)
	go func() {
		b := a.mcpServer().Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_quick_command","arguments":{"command":"hello","hosts":["web-1"]}}}`), agent.NewSession())
		var m map[string]any
		json.Unmarshal(b, &m)
		ch <- m["result"].(map[string]any)
	}()
	r := waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			if !tt.HasText(locales.McpApproveQuick("agent", 1)) || !tt.HasText("echo one\necho two") {
				t.Errorf("quick window; texts %q", tt.Texts())
			}
			tt.Click(locales.McpAllowOnce())
		}
		for len(a.mcp.hostKeys) > 0 {
			a.mcp.hostKeys[0].Answer <- true
			a.mcp.hostKeys = a.mcp.hostKeys[1:]
		}
	})
	text, isErr = resultText(r)
	if isErr || !strings.Contains(text, `one\ntwo\n`) || len(srv.Execs()) != 1 {
		t.Errorf("run: %s %q", text, srv.Execs())
	}
}
