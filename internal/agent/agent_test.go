package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func reply(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("reply %q: %v", b, err)
	}
	if m["jsonrpc"] != "2.0" {
		t.Errorf("reply without jsonrpc 2.0: %s", b)
	}
	return m
}

func errCode(m map[string]any) int {
	e, _ := m["error"].(map[string]any)
	f, _ := e["code"].(float64)
	return int(f)
}

func TestInitialize(t *testing.T) {
	s := NewServer("0.4.0")
	ss := NewSession()
	m := reply(t, s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"claude-code","version":"2"}}}`), ss))
	r := m["result"].(map[string]any)
	if r["protocolVersion"] != "2025-03-26" {
		t.Errorf("version %v, want the client's", r["protocolVersion"])
	}
	if info := r["serverInfo"].(map[string]any); info["name"] != "finallyshell" || info["version"] != "0.4.0" {
		t.Errorf("serverInfo %v", info)
	}
	if _, ok := r["capabilities"].(map[string]any)["tools"]; !ok {
		t.Error("no tools capability")
	}
	if !strings.Contains(r["instructions"].(string), "never returned") {
		t.Error("instructions do not say secrets are never returned")
	}
	if ss.Client() != "claude-code" {
		t.Errorf("client %q", ss.Client())
	}
	// A version this server does not know gets its own.
	m = reply(t, s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`), NewSession()))
	if v := m["result"].(map[string]any)["protocolVersion"]; v != ProtocolVersion {
		t.Errorf("unknown version answered with %v", v)
	}
}

func TestProtocolErrors(t *testing.T) {
	s := NewServer("")
	ctx := context.Background()
	for _, tc := range []struct {
		name, line string
		code       int
	}{
		{"parse error", `{"jsonrpc":`, codeParseError},
		{"batch", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, codeInvalidRequest},
		{"no jsonrpc", `{"id":1,"method":"ping"}`, codeInvalidRequest},
		{"unknown method", `{"jsonrpc":"2.0","id":"a","method":"prompts/list"}`, codeMethodNotFound},
		{"unknown tool", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"rm_rf"}}`, codeInvalidParams},
		{"call without name", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{}}`, codeInvalidParams},
		{"unknown resource", `{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"x://y"}}`, codeNoResource},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := reply(t, s.Handle(ctx, []byte(tc.line), NewSession()))
			if errCode(m) != tc.code {
				t.Errorf("code %d, want %d: %v", errCode(m), tc.code, m)
			}
		})
	}
	// The id comes back as it was sent.
	m := reply(t, s.Handle(ctx, []byte(`{"jsonrpc":"2.0","id":"x-7","method":"ping"}`), NewSession()))
	if m["id"] != "x-7" {
		t.Errorf("id %v", m["id"])
	}
	// Notifications, known or not, get no reply.
	for _, n := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/whatever"}`,
		`{"jsonrpc":"2.0","method":"tools/list"}`,
	} {
		if r := s.Handle(ctx, []byte(n), NewSession()); r != nil {
			t.Errorf("%s: reply %s", n, r)
		}
	}
}

func TestTools(t *testing.T) {
	s := NewServer("")
	ctx := context.Background()
	m := reply(t, s.Handle(ctx, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), NewSession()))
	if tools := m["result"].(map[string]any)["tools"].([]any); len(tools) != 0 {
		t.Errorf("tools before any is registered: %v", tools)
	}

	var gotClient string
	s.Register(Tool{
		Name: "echo", Description: "Echoes its text.", ReadOnly: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
		Call: func(_ context.Context, c Call) (any, error) {
			gotClient = c.Client
			var a struct{ Text string }
			json.Unmarshal(c.Arguments, &a)
			if a.Text == "" {
				return nil, Errorf("text is needed")
			}
			return map[string]string{"text": a.Text}, nil
		},
	})
	s.Register(Tool{Name: "boom", Call: func(context.Context, Call) (any, error) { panic("oops") }})

	m = reply(t, s.Handle(ctx, []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`), NewSession()))
	tools := m["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 || tools[0].(map[string]any)["name"] != "boom" {
		t.Fatalf("tools %v, want boom and echo by name", tools)
	}
	echo := tools[1].(map[string]any)
	if echo["inputSchema"].(map[string]any)["required"] == nil || echo["annotations"].(map[string]any)["readOnlyHint"] != true {
		t.Errorf("echo listed as %v", echo)
	}
	if tools[0].(map[string]any)["inputSchema"].(map[string]any)["type"] != "object" {
		t.Error("a tool without a schema needs an empty object one")
	}

	ss := NewSession()
	ss.setClient("codex")
	call := func(line string) (string, bool) {
		m := reply(t, s.Handle(ctx, []byte(line), ss))
		r := m["result"].(map[string]any)
		text := r["content"].([]any)[0].(map[string]any)["text"].(string)
		return text, r["isError"].(bool)
	}
	if text, isErr := call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hi"}}}`); isErr || !strings.Contains(text, `"text": "hi"`) {
		t.Errorf("echo: %q %v", text, isErr)
	}
	if gotClient != "codex" {
		t.Errorf("tool saw client %q", gotClient)
	}
	if text, isErr := call(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"echo"}}`); !isErr || text != "text is needed" {
		t.Errorf("tool error: %q %v", text, isErr)
	}
	if text, isErr := call(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"boom","arguments":{}}}`); !isErr || !strings.Contains(text, "oops") {
		t.Errorf("panic: %q %v", text, isErr)
	}
}

func TestCancel(t *testing.T) {
	s := NewServer("")
	started := make(chan struct{})
	s.Register(Tool{Name: "wait", Call: func(ctx context.Context, _ Call) (any, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	ss := NewSession()
	got := make(chan []byte)
	go func() {
		got <- s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"wait"}}`), ss)
	}()
	<-started
	s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":9}}`), ss)
	select {
	case b := <-got:
		if !strings.Contains(string(b), "canceled") {
			t.Errorf("reply %s", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call was not canceled")
	}
}

// shortDir is a temporary folder with a path short enough for a socket
// (104 bytes on macOS, where t.TempDir's are long).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "fsa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func dialSocket(t *testing.T, path string) (net.Conn, *bufio.Scanner) {
	t.Helper()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, bufio.NewScanner(c)
}

func TestSocket(t *testing.T) {
	path := SocketPath(shortDir(t))
	s := NewServer("")
	release := make(chan struct{})
	s.Register(Tool{Name: "slow", Call: func(ctx context.Context, _ Call) (any, error) {
		select {
		case <-release:
			return "done", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}})
	l, err := Listen(path, s)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("socket mode %v, %v; want 0600", fi.Mode().Perm(), err)
		}
	}
	// A second copy finds the first.
	if _, err := Listen(path, s); !errors.Is(err, ErrRunning) {
		t.Errorf("second listen: %v, want ErrRunning", err)
	}

	c, sc := dialSocket(t, path)
	// A call waiting does not hold up a ping on the same connection.
	io.WriteString(c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"slow"}}`+"\n\n")
	io.WriteString(c, `{"jsonrpc":"2.0","id":2,"method":"ping"}`+"\n")
	if !sc.Scan() || !strings.Contains(sc.Text(), `"id":2`) {
		t.Fatalf("first reply %q, want the ping's", sc.Text())
	}
	close(release)
	if !sc.Scan() || !strings.Contains(sc.Text(), `"id":1`) || !strings.Contains(sc.Text(), "done") {
		t.Fatalf("second reply %q", sc.Text())
	}

	if err := l.Close(); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("socket left after Close: %v", err)
	}
	// Its connections end with it.
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if sc.Scan() {
		t.Errorf("read %q after Close", sc.Text())
	}
}

func TestSocketStale(t *testing.T) {
	path := SocketPath(shortDir(t))
	// A file left by a copy that crashed.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Listen(path, NewServer(""))
	if err != nil {
		t.Fatalf("listen over a stale file: %v", err)
	}
	l.Close()
}

func TestSocketCloseCancelsCalls(t *testing.T) {
	path := SocketPath(shortDir(t))
	s := NewServer("")
	ended := make(chan struct{})
	s.Register(Tool{Name: "wait", Call: func(ctx context.Context, _ Call) (any, error) {
		defer close(ended)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	l, err := Listen(path, s)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := dialSocket(t, path)
	io.WriteString(c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait"}}`+"\n")
	time.Sleep(50 * time.Millisecond)
	done := make(chan struct{})
	go func() { l.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waits for a call forever")
	}
	select {
	case <-ended:
	default:
		t.Error("the call was not canceled")
	}
}

func TestRelay(t *testing.T) {
	path := SocketPath(shortDir(t))
	l, err := Listen(path, NewServer("1.2.3"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"t"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n")
	pr, pw := io.Pipe()
	errc := make(chan error, 1)
	go func() { errc <- Relay(context.Background(), path, in, pw); pw.Close() }()
	sc := bufio.NewScanner(pr)
	ids := map[float64]bool{}
	for i := 0; i < 2 && sc.Scan(); i++ {
		ids[reply(t, sc.Bytes())["id"].(float64)] = true
	}
	if !ids[1] || !ids[2] {
		t.Errorf("replies to %v, want 1 and 2", ids)
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("relay: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the relay does not end with its input")
	}
}

func TestRelayNotRunning(t *testing.T) {
	path := filepath.Join(shortDir(t), "none.sock")
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":"b","method":"tools/list"}` + "\n")
	var out strings.Builder
	if err := Relay(context.Background(), path, in, &out); !errors.Is(err, ErrNotRunning) {
		t.Errorf("relay: %v, want ErrNotRunning", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("replies %q, want one per request", lines)
	}
	for _, l := range lines {
		if !strings.Contains(l, "not running") {
			t.Errorf("reply %s does not say the app is not running", l)
		}
	}
}
