// Package agent is Finallyshell's MCP server: coding agents (Claude Code,
// Codex…) reach the user's servers through the app, which holds the
// connections and the credentials and asks the user before anything
// changes or runs.
//
// Agents start `finallyshell mcp` as a stdio MCP server. That process is
// only a relay (relay.go): it passes each line to the running app over a
// Unix socket in the config folder (socket.go), where Server answers it.
// Messages are JSON-RPC 2.0, one per line, as on MCP's stdio transport.
//
// The tools are registered by the packages that implement them; this file
// is the protocol only.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// ProtocolVersion is the MCP version this server speaks by default.
const ProtocolVersion = "2025-06-18"

// supportedVersions are the versions a client may ask for; any other gets
// ProtocolVersion, and the client decides whether it can go on.
var supportedVersions = map[string]bool{
	"2025-06-18": true,
	"2025-03-26": true,
	"2024-11-05": true,
}

// Instructions are what initialize tells an agent about the server.
const Instructions = `Finallyshell holds the user's saved SSH connections. ` +
	`Use list_hosts to see them. Anything that changes something or runs a command ` +
	`is approved by the user first, and Finallyshell signs in with its own saved credentials: ` +
	`passwords and private keys are never returned. Before working on a server, call ` +
	`get_activity for it to see what earlier agents did. Give every call that changes ` +
	`something a task: a short name for the goal it serves ("Install nginx"), the same for ` +
	`every step toward that goal. When you change a server by other means (your own ssh, ` +
	`scp, a deploy tool), call log_activity with what you did. Tools that are not listed ` +
	`by tools/list are not available in this version.`

// JSON-RPC error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
	codeNoResource     = -32002
)

// Tool is a tool agents may call. Call runs on its own goroutine; it must
// change app state only through the app's post.
type Tool struct {
	Name        string
	Description string
	// InputSchema is the JSON Schema of the arguments; an object with no
	// properties when nil.
	InputSchema json.RawMessage
	// ReadOnly marks a tool that changes nothing, for clients that show it.
	ReadOnly bool
	// Call runs the tool. Its result is sent as JSON text; an error is
	// sent to the agent as a tool error, in English.
	Call func(ctx context.Context, call Call) (any, error)
}

// Call is one call of a tool.
type Call struct {
	// Client is the name the client gave in initialize ("claude-code").
	Client    string
	Arguments json.RawMessage
}

// ToolError is an error the agent reads and may act on.
type ToolError struct{ Message string }

func (e *ToolError) Error() string { return e.Message }

// Errorf is a ToolError.
func Errorf(format string, args ...any) error {
	return &ToolError{Message: fmt.Sprintf(format, args...)}
}

// Server answers MCP requests.
type Server struct {
	// Version is the app's version, for serverInfo; "dev" when empty.
	Version string

	mu        sync.RWMutex
	tools     map[string]Tool
	resources map[string]Resource

	// Activity, when set, records each approved action in the hosts'
	// activity (activity.go). Set it before serving.
	Activity *ActivityLog
}

// record adds an approved action to the activity log, if there is one.
func (s *Server) record(r Request, outcome string, results []StepResult) {
	if s == nil || s.Activity == nil {
		return
	}
	var ids, names []string
	for _, h := range r.Hosts {
		ids, names = append(ids, h.ID), append(names, h.Name)
	}
	st := Step{Tool: r.Tool, Summary: r.Action, Outcome: outcome, Results: results}
	if r.Command != "" {
		st.Commands = []string{r.Command}
	}
	if r.Detail != "" && r.Command == "" {
		st.Summary += "\n" + r.Detail
	}
	s.Activity.Record(r.Client, r.Task, ids, names, st)
}

// Resource is a resource agents may read.
type Resource struct {
	URI, Name, Description, MimeType string
	// Read returns its text; it runs on its own goroutine, as a tool does.
	Read func(ctx context.Context) (string, error)
}

// RegisterResource adds r, replacing one with the same URI.
func (s *Server) RegisterResource(r Resource) {
	if r.URI == "" || r.Read == nil {
		panic("agent: a resource needs a URI and a Read")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resources == nil {
		s.resources = map[string]Resource{}
	}
	s.resources[r.URI] = r
}

func (s *Server) resourceList() []Resource {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Resource, 0, len(s.resources))
	for _, r := range s.resources {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].URI < out[j].URI })
	return out
}

// NewServer is a server without tools.
func NewServer(version string) *Server {
	return &Server{Version: version, tools: map[string]Tool{}}
}

// Register adds t, replacing a tool of the same name.
func (s *Server) Register(t Tool) {
	if t.Name == "" || t.Call == nil {
		panic("agent: a tool needs a name and a Call")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools[t.Name] = t
}

// Tools are the registered tools, by name.
func (s *Server) Tools() []Tool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Tool, 0, len(s.tools))
	for _, t := range s.tools {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) tool(name string) (Tool, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tools[name]
	return t, ok
}

// Session is one client connection.
type Session struct {
	mu     sync.Mutex
	client string
	// running are the requests under way, by id, to cancel them.
	running map[string]context.CancelFunc
}

// NewSession is a session of a client that has not said its name yet.
func NewSession() *Session {
	return &Session{client: "agent", running: map[string]context.CancelFunc{}}
}

// Client is the client's name, from initialize.
func (ss *Session) Client() string {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.client
}

func (ss *Session) setClient(name string) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.client = name
}

func (ss *Session) start(id json.RawMessage, cancel context.CancelFunc) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.running[string(id)] = cancel
}

func (ss *Session) done(id json.RawMessage) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	delete(ss.running, string(id))
}

func (ss *Session) cancel(id json.RawMessage) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if c := ss.running[string(id)]; c != nil {
		c()
	}
}

// request is a JSON-RPC request or notification.
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

var nullID = json.RawMessage("null")

func decodeRequest(line []byte, req *request) error { return json.Unmarshal(line, req) }

// Handle answers one message: the reply to send, or nil for a
// notification. ctx ends when the connection does.
func (s *Server) Handle(ctx context.Context, line []byte, ss *Session) []byte {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		var arr []json.RawMessage
		if json.Unmarshal(line, &arr) == nil {
			// Batches were dropped from MCP in 2025-06-18.
			return encode(response{ID: nullID, Error: &rpcError{codeInvalidRequest, "Batches are not supported"}})
		}
		return encode(response{ID: nullID, Error: &rpcError{codeParseError, "Parse error"}})
	}
	notification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.JSONRPC != "2.0" || req.Method == "" {
		if notification {
			return nil
		}
		return encode(response{ID: req.ID, Error: &rpcError{codeInvalidRequest, "Invalid request"}})
	}
	if notification {
		s.notify(req, ss)
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	ss.start(req.ID, cancel)
	defer func() {
		ss.done(req.ID)
		cancel()
	}()
	result, err := s.call(ctx, req, ss)
	if err != nil {
		var re *rpcError
		if !errors.As(err, &re) {
			re = &rpcError{codeInternalError, err.Error()}
		}
		return encode(response{ID: req.ID, Error: re})
	}
	return encode(response{ID: req.ID, Result: result})
}

func (s *Server) notify(req request, ss *Session) {
	if req.Method == "notifications/cancelled" {
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(req.Params, &p) == nil && len(p.RequestID) > 0 {
			ss.cancel(p.RequestID)
		}
	}
	// notifications/initialized and the others need nothing.
}

func (s *Server) call(ctx context.Context, req request, ss *Session) (any, error) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		json.Unmarshal(req.Params, &p) // all optional
		if p.ClientInfo.Name != "" {
			ss.setClient(p.ClientInfo.Name)
		}
		version := ProtocolVersion
		if supportedVersions[p.ProtocolVersion] {
			version = p.ProtocolVersion
		}
		v := s.Version
		if v == "" {
			v = "dev"
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"listChanged": false},
			},
			"serverInfo":   map[string]any{"name": "finallyshell", "version": v},
			"instructions": Instructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := []map[string]any{}
		for _, t := range s.Tools() {
			schema := t.InputSchema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			d := map[string]any{"name": t.Name, "description": t.Description, "inputSchema": schema}
			if t.ReadOnly {
				d["annotations"] = map[string]any{"readOnlyHint": true}
			}
			tools = append(tools, d)
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			return nil, &rpcError{codeInvalidParams, "tools/call needs a name"}
		}
		t, ok := s.tool(p.Name)
		if !ok {
			return nil, &rpcError{codeInvalidParams, "Unknown tool: " + p.Name}
		}
		if len(p.Arguments) == 0 || string(p.Arguments) == "null" {
			p.Arguments = json.RawMessage("{}")
		}
		return runTool(ctx, t, Call{Client: ss.Client(), Arguments: p.Arguments}), nil
	case "resources/list":
		list := []map[string]any{}
		for _, r := range s.resourceList() {
			list = append(list, map[string]any{"uri": r.URI, "name": r.Name, "description": r.Description, "mimeType": r.MimeType})
		}
		return map[string]any{"resources": list}, nil
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		json.Unmarshal(req.Params, &p)
		s.mu.RLock()
		r, ok := s.resources[p.URI]
		s.mu.RUnlock()
		if !ok {
			return nil, &rpcError{codeNoResource, "Unknown resource: " + p.URI}
		}
		text, err := r.Read(ctx)
		if err != nil {
			return nil, &rpcError{codeInternalError, err.Error()}
		}
		return map[string]any{"contents": []any{map[string]any{"uri": r.URI, "mimeType": r.MimeType, "text": text}}}, nil
	}
	return nil, &rpcError{codeMethodNotFound, "Method not found: " + req.Method}
}

// runTool is a tool's result as MCP sends it: its output as JSON text, or
// its error with isError.
func runTool(ctx context.Context, t Tool, c Call) (result map[string]any) {
	text := func(s string, isErr bool) map[string]any {
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}, "isError": isErr}
	}
	defer func() {
		if r := recover(); r != nil {
			result = text(fmt.Sprintf("%s failed: %v", t.Name, r), true)
		}
	}()
	out, err := t.Call(ctx, c)
	if err != nil {
		if ctx.Err() != nil {
			return text("canceled", true)
		}
		return text(err.Error(), true)
	}
	if s, ok := out.(string); ok {
		return text(s, false)
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return text(fmt.Sprintf("%s: %v", t.Name, err), true)
	}
	return text(string(b), false)
}

func encode(r response) []byte {
	r.JSONRPC = "2.0"
	b, err := json.Marshal(r)
	if err != nil {
		b, _ = json.Marshal(response{JSONRPC: "2.0", ID: r.ID, Error: &rpcError{codeInternalError, err.Error()}})
	}
	return b
}
