package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// execShell runs exec requests with the local sh, as a server runs them.
func execShell(command string, out io.Writer) int {
	cmd := exec.Command("sh", "-c", command)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return e.ExitCode()
		}
		return 127
	}
	return 0
}

// runCall calls run_command on the app's MCP server as client, on a
// goroutine, and returns where its result comes.
func runCall(a *App, client, args string) <-chan map[string]any {
	ch := make(chan map[string]any, 1)
	ss := agent.NewSession()
	go func() {
		a.mcpServer().Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"`+client+`"}}}`), ss)
		b := a.mcpServer().Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"run_command","arguments":`+args+`}}`), ss)
		var m map[string]any
		json.Unmarshal(b, &m)
		ch <- m["result"].(map[string]any)
	}()
	return ch
}

func resultText(r map[string]any) (string, bool) {
	return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
}

// waitResult runs the UI until the call answers, doing what step does on
// each turn (answering a dialog).
func waitResult(t *testing.T, p *fakePlatform, ch <-chan map[string]any, step func()) map[string]any {
	t.Helper()
	var r map[string]any
	p.until(t, "the run's result", func() bool {
		if step != nil {
			step()
		}
		select {
		case r = <-ch:
			return true
		default:
			return false
		}
	})
	return r
}

// runApp is an app with a host on a test server that runs commands, its
// password known, its host key trusted already.
func runApp(t *testing.T) (*App, *fakePlatform, *ui.Tester, *config.Host, *sshtest.Server) {
	t.Helper()
	a, p := mcpTestApp(t)
	t.Cleanup(a.CloseAll)
	srv := sshtest.Start(t)
	srv.RunExec(execShell)
	h := &config.Host{ID: config.NewHostID(), Name: "web-1", Addr: srv.Host, Port: srv.Port, User: "tester", Auth: config.AuthPassword, NoMonitor: true}
	a.hosts.Add(h)
	a.passwords[h.ID] = sshtest.Password
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	return a, p, tt, h, srv
}

// An agent's command waits for the user's Allow, runs over a connection
// of its own, and returns its exit code and output; Allow for 1 Hour lets
// the next one run without asking.
func TestMCPRunCommand(t *testing.T) {
	a, p, tt, h, srv := runApp(t)
	// The host key is asked about first: a host the app never trusted.
	ch := runCall(a, "claude-code", `{"hosts":["web-1"],"command":"echo hello; echo oops >&2; exit 4","task":"Check the greeting"}`)
	var keyAsked, shot bool
	r := waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			if !shot {
				shot = true
				for _, s := range []string{"claude-code wants to run a command on 1 server", "Check the greeting",
					"echo hello; echo oops >&2; exit 4", "web-1 · tester@" + hostPort(h.Addr, h.Port), locales.McpAllowHour(), locales.McpAllowAlways()} {
					if !tt.HasText(s) {
						t.Errorf("approval has no %q; texts %q", s, tt.Texts())
					}
				}
				saveShot(t, tt, "mcp-approval-en.png")
			}
			if err := tt.Click(locales.McpAllowOnce()); err != nil {
				t.Fatal(err)
			}
		}
		if len(a.mcp.hostKeys) > 0 {
			keyAsked = true
			if !tt.HasText(locales.McpHostKeyForAgent()) {
				t.Errorf("host key question has no note; texts %q", tt.Texts())
			}
			if err := tt.Click(locales.TrustAndConnect()); err != nil {
				t.Fatal(err)
			}
		}
	})
	text, isErr := resultText(r)
	if isErr || !keyAsked {
		t.Fatalf("run: %s (host key asked %v)", text, keyAsked)
	}
	var out struct{ Results []agent.RunResult }
	json.Unmarshal([]byte(text), &out)
	res := out.Results[0]
	if res.ExitCode == nil || *res.ExitCode != 4 || res.Output != "hello\noops\n" || res.Host != "web-1" {
		t.Errorf("result %+v", res)
	}
	if got := srv.Execs(); len(got) != 1 || !strings.HasPrefix(got[0], "sh -c ") {
		t.Errorf("execs %q", got)
	}
	if len(p.focused) == 0 || p.focused[0] != WindowMain {
		t.Errorf("the main window was not brought up: %v", p.focused)
	}

	// Allow for 1 hour: asked once, then not.
	ch = runCall(a, "claude-code", `{"hosts":["web-1"],"command":"true"}`)
	waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			tt.Click(locales.McpAllowHour())
		}
	})
	ch = runCall(a, "claude-code", `{"hosts":["web-1"],"command":"echo again"}`)
	r = waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			t.Fatal("asked again within the hour")
		}
	})
	if text, _ := resultText(r); !strings.Contains(text, `again\n`) {
		t.Errorf("third run: %s", text)
	}
	// The page lists it, until revoked.
	a.settings.MCP = true
	a.openOptions()
	opt := p.show(t, WindowOptions)
	opt.SetSize(optionsWindow.Width, 900)
	opt.Frame()
	opt.Click(locales.OptionsMCP())
	opt.Frame()
	if !opt.HasText("claude-code") || !hasTextPart(opt, "Until ") {
		t.Errorf("allowed list; texts %q", opt.Texts())
	}
	saveShot(t, opt, "options-mcp-allowed-en.png")
	if err := opt.Click(locales.McpRevoke() + " claude-code"); err != nil {
		t.Fatal(err)
	}
	opt.Frame()
	if a.mcpAllowances().Allowed("claude-code") || !opt.HasText(locales.McpAllowedNone()) {
		t.Errorf("revoked, still allowed; texts %q", opt.Texts())
	}
}

// Deny, Escape and an app closing all say no, and nothing runs.
func TestMCPRunDenied(t *testing.T) {
	a, p, tt, _, srv := runApp(t)
	ch := runCall(a, "codex", `{"hosts":["web-1"],"command":"touch /tmp/should-not"}`)
	r := waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			tt.Click(locales.McpDeny())
		}
	})
	if text, isErr := resultText(r); !isErr || text != "declined by the user" {
		t.Errorf("deny: %s", text)
	}
	ch = runCall(a, "codex", `{"hosts":["web-1"],"command":"true","sudo":true}`)
	r = waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			if !tt.HasText(locales.McpApproveSudo()) {
				t.Errorf("no sudo warning; texts %q", tt.Texts())
			}
			tt.Key(0, ui.KeyEscape)
		}
	})
	if text, isErr := resultText(r); !isErr || text != "declined by the user" {
		t.Errorf("escape: %s", text)
	}
	ch = runCall(a, "codex", `{"hosts":["web-1"],"command":"true"}`)
	p.until(t, "the request", func() bool { return len(a.mcp.approvals) > 0 })
	a.stopMCP()
	r = waitResult(t, p, ch, nil)
	if _, isErr := resultText(r); !isErr {
		t.Error("closing the app did not deny")
	}
	if len(srv.Execs()) != 0 {
		t.Errorf("ran %q", srv.Execs())
	}
}

// Always Allow is kept across runs of the app; a host whose password the
// app does not have fails without asking for it; a command on an open
// session's host uses its connection.
func TestMCPRunAlwaysAndNoPassword(t *testing.T) {
	a, p, tt, h, srv := runApp(t)
	a.mcp.hostKeys = nil
	ch := runCall(a, "goose", `{"hosts":["web-1"],"command":"true"}`)
	waitResult(t, p, ch, func() {
		if len(a.mcp.approvals) > 0 {
			tt.Click(locales.McpAllowAlways())
		}
		if len(a.mcp.hostKeys) > 0 {
			tt.Click(locales.TrustAndConnect())
		}
	})
	if m := config.LoadMCPAllowed(); len(m) != 1 || m["goose"].IsZero() {
		t.Errorf("saved %v", m)
	}
	data, _ := os.ReadFile(filepath.Join(config.Dir(), config.MCPAllowedName))
	if strings.Contains(string(data), sshtest.Password) {
		t.Error("a password in mcp-allowed.json")
	}

	// No password: an error that says what to do, no prompt.
	h2 := &config.Host{ID: config.NewHostID(), Name: "db", Addr: srv.Host, Port: srv.Port, User: "u", Auth: config.AuthPassword}
	a.hosts.Add(h2)
	ch = runCall(a, "goose", `{"hosts":["db"],"command":"true"}`)
	r := waitResult(t, p, ch, nil)
	text, _ := resultText(r)
	if !strings.Contains(text, "no saved password") || a.pwOpen {
		t.Errorf("no password: %s (prompt open %v)", text, a.pwOpen)
	}

	// Over an open session: no new login.
	a.openSession(h)
	s := a.current()
	answerHostKeys(t, p, s)
	if s.status != statusConnected {
		t.Fatalf("session: %v", s.err)
	}
	before := srv.Logins()
	ch = runCall(a, "goose", fmt.Sprintf(`{"hosts":[%q],"command":"echo via-session"}`, h.ID))
	r = waitResult(t, p, ch, nil)
	if text, _ := resultText(r); !strings.Contains(text, "via-session") || srv.Logins() != before {
		t.Errorf("over the session: %s, %d new logins", text, srv.Logins()-before)
	}

	// The next run of the app, in the same config folder, reads the
	// agents allowed always.
	a2 := New(newFakePlatform(t))
	if !a2.mcpAllowances().Allowed("goose") || a2.mcpAllowances().Allowed("codex") {
		t.Errorf("allowed after a restart: %+v", a2.mcpAllowances().List())
	}
}

func TestTailBuffer(t *testing.T) {
	b := &tailBuffer{max: 5}
	b.Write([]byte("abc"))
	if b.String() != "abc" || b.cut {
		t.Errorf("%q", b.String())
	}
	b.Write([]byte("defgh"))
	if b.String() != "defgh" || !b.cut {
		t.Errorf("%q %v", b.String(), b.cut)
	}
}
