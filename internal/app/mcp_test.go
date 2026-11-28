package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// mcpTestApp is an app whose config folder has a path short enough for
// a Unix socket (macOS allows 104 bytes; t.TempDir's are longer).
func mcpTestApp(t *testing.T) (*App, *fakePlatform) {
	t.Helper()
	a, p := testApp(t)
	d, err := os.MkdirTemp("", "fsm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	t.Setenv("FINALLYSHELL_DIR", d)
	t.Cleanup(a.stopMCP)
	return a, p
}

func mcpPageTester(t *testing.T, a *App, p *fakePlatform) *ui.Tester {
	t.Helper()
	a.openOptions()
	tt := p.show(t, WindowOptions)
	tt.SetSize(optionsWindow.Width, 700)
	tt.Frame()
	if err := tt.Click(locales.OptionsMCP()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return tt
}

// Off by default: no socket, nothing to set up, until the user allows
// agents; then the socket runs and the page says how to add it; turned
// off, the socket goes.
func TestMCPSwitch(t *testing.T) {
	a, p := mcpTestApp(t)
	a.StartMCP()
	if a.mcp.listener != nil {
		t.Fatal("the MCP server runs before the user allows agents")
	}
	if _, err := os.Lstat(mcpSocketPath()); !os.IsNotExist(err) {
		t.Fatalf("socket created while off: %v", err)
	}
	tt := mcpPageTester(t, a, p)
	if a.optionsNav.Page != pageMCP || !tt.HasText(locales.McpAllow()) || tt.HasText(locales.McpSetup()) {
		t.Fatalf("page %q; texts %q", a.optionsNav.Page, tt.Texts())
	}
	saveShot(t, tt, "options-mcp-off-en.png")

	if err := tt.Click(locales.McpAllow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settings.MCP || a.mcp.listener == nil {
		t.Fatalf("switched on: setting %v, listener %v, err %v", a.settings.MCP, a.mcp.listener, a.mcp.err)
	}
	if s := config.LoadSettings(); !s.MCP {
		t.Error("the switch is not saved")
	}
	for _, s := range []string{locales.McpRunning(), mcpSocketPath(), locales.McpSetup(), "claude mcp add finallyshell -- ", "[mcp_servers.finallyshell]"} {
		if !tt.HasText(s) && !hasTextPart(tt, s) {
			t.Errorf("no %q; texts %q", s, tt.Texts())
		}
	}
	saveShot(t, tt, "options-mcp-on-en.png")

	p.SetLocale("zh-Hans")
	tt.Frame()
	for _, s := range []string{"允许编程智能体通过 Finallyshell 使用服务器", "运行中", "接入编程智能体"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in Chinese; texts %q", s, tt.Texts())
		}
	}
	saveShot(t, tt, "options-mcp-on-zh.png")
	p.SetLocale("en")
	tt.Frame()

	if err := tt.Click(locales.McpAllow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.MCP || a.mcp.listener != nil {
		t.Fatal("switched off, still running")
	}
	if _, err := os.Lstat(mcpSocketPath()); !os.IsNotExist(err) {
		t.Errorf("socket left after switching off: %v", err)
	}
}

func hasTextPart(tt *ui.Tester, part string) bool {
	for _, s := range tt.Texts() {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}

// Allowed in the settings, the server starts with the app, and the app
// closing removes the socket.
func TestMCPStartsWithApp(t *testing.T) {
	a, _ := mcpTestApp(t)
	a.settings.MCP = true
	a.StartMCP()
	if a.mcp.listener == nil {
		t.Fatalf("not started: %v", a.mcp.err)
	}
	a.CloseAll()
	if a.mcp.listener != nil {
		t.Error("still listening after CloseAll")
	}
	if _, err := os.Lstat(mcpSocketPath()); !os.IsNotExist(err) {
		t.Errorf("socket left: %v", err)
	}
}

// A server that cannot start says why on the page.
func TestMCPError(t *testing.T) {
	a, p := mcpTestApp(t)
	a.mcp.listen = func(string, *agent.Server) (*agent.Listener, error) { return nil, agent.ErrRunning }
	a.settings.MCP = true
	a.StartMCP()
	tt := mcpPageTester(t, a, p)
	if !tt.HasText(locales.McpOtherCopy()) {
		t.Errorf("no other copy's message; texts %q", tt.Texts())
	}
	a.mcp.listen = func(string, *agent.Server) (*agent.Listener, error) { return nil, errors.New("address in use") }
	a.mcp.listener, a.mcp.err = nil, nil
	a.StartMCP()
	tt.Frame()
	if !tt.HasText(locales.McpError("address in use")) {
		t.Errorf("no error; texts %q", tt.Texts())
	}
	saveShot(t, tt, "options-mcp-error-en.png")
}

// An agent, through the relay `finallyshell mcp` runs, reaches the app's
// server: initialize names it, tools/list answers.
func TestMCPEndToEnd(t *testing.T) {
	a, _ := mcpTestApp(t)
	a.mcpServer().Register(agent.Tool{Name: "ping_app", ReadOnly: true, Call: func(context.Context, agent.Call) (any, error) {
		return map[string]string{"app": "pong"}, nil
	}})
	a.settings.MCP = true
	a.StartMCP()
	if a.mcp.listener == nil {
		t.Fatal(a.mcp.err)
	}
	in, inw := io.Pipe()
	out, outw := io.Pipe()
	errc := make(chan error, 1)
	go func() { errc <- agent.Relay(context.Background(), mcpSocketPath(), in, outw); outw.Close() }()
	sc := bufio.NewScanner(out)
	send := func(s string) map[string]any {
		t.Helper()
		io.WriteString(inw, s+"\n")
		if !sc.Scan() {
			t.Fatalf("no reply to %s", s)
		}
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"claude-code"}}}`)
	if m["result"].(map[string]any)["serverInfo"].(map[string]any)["name"] != "finallyshell" {
		t.Fatalf("initialize: %v", m)
	}
	io.WriteString(inw, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	m = send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ping_app"}}`)
	if text := m["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]; !strings.Contains(text.(string), "pong") {
		t.Errorf("call: %v", m)
	}
	inw.Close()
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("relay: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("relay does not end")
	}
}

func TestMCPSetupText(t *testing.T) {
	for _, tc := range []struct{ exe, claude, codex string }{
		{"/usr/bin/finallyshell", "claude mcp add finallyshell -- /usr/bin/finallyshell mcp", `command = "/usr/bin/finallyshell"`},
		{"/Applications/My Apps/Finallyshell.app/Contents/MacOS/finallyshell",
			"claude mcp add finallyshell -- '/Applications/My Apps/Finallyshell.app/Contents/MacOS/finallyshell' mcp",
			`command = "/Applications/My Apps/Finallyshell.app/Contents/MacOS/finallyshell"`},
	} {
		if got := claudeMCPCommand(tc.exe); got != tc.claude && !strings.HasPrefix(got, `claude mcp add finallyshell -- "`) {
			t.Errorf("claude %q, want %q", got, tc.claude)
		}
		if got := codexMCPConfig(tc.exe); !strings.Contains(got, tc.codex) || !strings.Contains(got, `args = ["mcp"]`) {
			t.Errorf("codex %q", got)
		}
	}
	if got := codexMCPConfig(`C:\Program Files\Finallyshell\finallyshell.exe`); !strings.Contains(got, `"C:\\Program Files\\Finallyshell\\finallyshell.exe"`) {
		t.Errorf("windows path in toml: %q", got)
	}
}
