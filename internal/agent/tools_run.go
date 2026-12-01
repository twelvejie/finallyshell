package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"finallyshell/internal/config"
)

// Request is an action an agent asks for, as the approval window shows it.
type Request struct {
	// Client is the agent's name from initialize ("claude-code").
	Client string
	// Tool is the tool called ("run_command").
	Tool string
	// Action names it in English for the log; the window has its own
	// words for each tool.
	Action string
	// Command is the command, for run_command.
	Command string
	Sudo    bool
	// Hosts are the hosts it acts on.
	Hosts []Host
	// Task is the goal the agent gave, "" when none.
	Task string
	// Detail is what changes, for the other tools: the fields a host
	// change sets, a tunnel; secrets shown as "(set)".
	Detail string
	// Risky marks a change the window warns of, as deleting a host.
	Risky bool
}

// Approver asks the user. Approve returns nil to go ahead, or why not,
// an error the agent reads; it blocks until the user answers, ctx ends,
// or it gives up.
type Approver interface {
	Approve(ctx context.Context, r Request) error
}

// ErrDenied is the user saying no.
var ErrDenied = &ToolError{Message: "declined by the user"}

// Allowances remembers the agents the user let act without asking: for
// an hour, or always (until revoked). It is safe for concurrent use.
type Allowances struct {
	mu     sync.Mutex
	until  map[string]time.Time // allowed for a while
	always map[string]time.Time // when it was allowed
	now    func() time.Time
	// changed is called, without the lock, after always changes, to save
	// it.
	changed func(always map[string]time.Time)
}

// NewAllowances starts from the agents allowed always, as saved, and
// calls changed when that list changes.
func NewAllowances(always map[string]time.Time, changed func(map[string]time.Time)) *Allowances {
	al := &Allowances{until: map[string]time.Time{}, always: map[string]time.Time{}, now: time.Now, changed: changed}
	for k, v := range always {
		al.always[k] = v
	}
	return al
}

// Allowed tells whether client may act without asking now.
func (al *Allowances) Allowed(client string) bool {
	al.mu.Lock()
	defer al.mu.Unlock()
	if _, ok := al.always[client]; ok {
		return true
	}
	return al.now().Before(al.until[client])
}

// AllowFor lets client act without asking for d.
func (al *Allowances) AllowFor(client string, d time.Duration) {
	al.mu.Lock()
	defer al.mu.Unlock()
	al.until[client] = al.now().Add(d)
}

// AllowAlways lets client act without asking until Revoke.
func (al *Allowances) AllowAlways(client string) {
	al.mu.Lock()
	al.always[client] = al.now()
	snap := al.snapshot()
	al.mu.Unlock()
	if al.changed != nil {
		al.changed(snap)
	}
}

// Revoke makes client ask again.
func (al *Allowances) Revoke(client string) {
	al.mu.Lock()
	_, was := al.always[client]
	delete(al.always, client)
	delete(al.until, client)
	snap := al.snapshot()
	al.mu.Unlock()
	if was && al.changed != nil {
		al.changed(snap)
	}
}

func (al *Allowances) snapshot() map[string]time.Time {
	m := make(map[string]time.Time, len(al.always))
	for k, v := range al.always {
		m[k] = v
	}
	return m
}

// Allowance is an agent allowed without asking: always, or until Until.
type Allowance struct {
	Client string
	Always bool
	Since  time.Time // Always: when
	Until  time.Time // !Always: until when
}

// List is the agents allowed now, always first, by name.
func (al *Allowances) List() []Allowance {
	al.mu.Lock()
	defer al.mu.Unlock()
	var out []Allowance
	for c, t := range al.always {
		out = append(out, Allowance{Client: c, Always: true, Since: t})
	}
	now := al.now()
	for c, t := range al.until {
		if _, ok := al.always[c]; !ok && now.Before(t) {
			out = append(out, Allowance{Client: c, Until: t})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Always != out[j].Always {
			return out[i].Always
		}
		return out[i].Client < out[j].Client
	})
	return out
}

// RunResult is a command's outcome on one host.
type RunResult struct {
	Host string `json:"host"`
	ID   string `json:"id"`
	// ExitCode is the command's exit status; nil when it did not end
	// with one (it could not run, timed out, or was killed by a signal).
	ExitCode *int   `json:"exitCode"`
	Output   string `json:"output"`
	// Truncated says the output was cut: its beginning is dropped, its
	// end kept.
	Truncated  bool   `json:"truncated,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"durationMs"`
}

// Runner runs a command on one host, as the app connects to it.
type Runner func(ctx context.Context, h *config.Host, command string) RunResult

// RunOptions are run_command's limits.
type RunOptions struct {
	DefaultTimeout, MaxTimeout time.Duration
	DefaultConcurrency         int
	MaxHosts                   int
}

// DefaultRunOptions: 5 minutes a command (an hour at most), 8 hosts at a
// time, 100 hosts a call.
var DefaultRunOptions = RunOptions{DefaultTimeout: 5 * time.Minute, MaxTimeout: time.Hour, DefaultConcurrency: 8, MaxHosts: 100}

// RegisterRunTools adds run_command, which asks approve first unless the
// agent is allowed now.
func RegisterRunTools(s *Server, hosts HostsSource, allow *Allowances, approve Approver, run Runner, opts RunOptions) {
	s.Register(Tool{
		Name: "run_command",
		Description: "Run a shell command on one or more saved hosts, through Finallyshell's own login (you never get " +
			"the password or key). The user approves it first, in a window that shows the command and the hosts; " +
			"denied, it fails with \"declined by the user\". It runs as the login user with sh -c, non-interactive, " +
			"no terminal: use flags such as -y, and --no-pager. Returns, per host, the exit code (null when it could " +
			"not run or timed out), the output (stdout and stderr, the last 64 KiB) and the duration. " +
			"Give a task: a short name of the goal (\"Install nginx\"), the same for every step towards it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"hosts":{"type":"array","items":{"type":"string"},"description":"Ids, names or addresses of the hosts"},` +
			`"folder":{"type":"string","description":"Every host in this folder (a path, or one folder's name), subfolders included"},` +
			`"command":{"type":"string","description":"The shell command, run with sh -c"},` +
			`"sudo":{"type":"boolean","description":"Run it with sudo -n (no password prompt: the user needs NOPASSWD, or to be root)"},` +
			`"timeout":{"type":"integer","description":"Seconds per host before it is stopped; 300 when absent, 3600 at most"},` +
			`"concurrency":{"type":"integer","description":"Hosts at a time; 8 when absent"},` +
			`"task":{"type":"string","description":"The goal this step serves, shown to the user"}` +
			`},"required":["command"],"additionalProperties":false}`),
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct {
				Hosts       []string
				Folder      string
				Command     string
				Sudo        bool
				Timeout     int
				Concurrency int
				Task        string
			}
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			if strings.TrimSpace(a.Command) == "" {
				return nil, Errorf("command is empty")
			}
			v, err := hosts(ctx)
			if err != nil {
				return nil, err
			}
			targets, err := runTargets(v, a.Hosts, a.Folder)
			if err != nil {
				return nil, err
			}
			if opts.MaxHosts > 0 && len(targets) > opts.MaxHosts {
				return nil, Errorf("%d hosts is more than %d in one call; split it", len(targets), opts.MaxHosts)
			}
			req := Request{Client: c.Client, Tool: "run_command", Command: a.Command, Sudo: a.Sudo, Task: strings.TrimSpace(a.Task)}
			req.Action = fmt.Sprintf("run on %d host(s): %s", len(targets), a.Command)
			results, err := approveAndRun(ctx, s, v, targets, req, allow, approve, run, opts, a.Timeout, a.Concurrency)
			if err != nil {
				return nil, err
			}
			return map[string]any{"results": results}, nil
		},
	})
}

// approveAndRun asks for req, unless its client is allowed now, then runs
// req.Command on targets, as run_command does: with sudo -n when
// req.Sudo, conc at a time, each with its timeout (seconds; 0 for the
// default).
func approveAndRun(ctx context.Context, s *Server, v HostsView, targets []*config.Host, req Request, allow *Allowances, approve Approver,
	run Runner, opts RunOptions, timeoutSec, conc int) ([]RunResult, error) {
	timeout := opts.DefaultTimeout
	if timeoutSec > 0 {
		timeout = min(time.Duration(timeoutSec)*time.Second, opts.MaxTimeout)
	}
	if conc <= 0 {
		conc = opts.DefaultConcurrency
	}
	conc = max(1, min(conc, 32, len(targets)))
	for _, h := range targets {
		req.Hosts = append(req.Hosts, v.MakeHost(h))
	}
	if !allow.Allowed(req.Client) {
		if err := approve.Approve(ctx, req); err != nil {
			return nil, err
		}
	}
	command := req.Command
	if req.Sudo {
		command = "sudo -n sh -c " + shellQuote(req.Command)
	}
	results := make([]RunResult, len(targets))
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for i, h := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = RunResult{Host: h.Title(), ID: h.ID, Error: "canceled"}
				return
			}
			defer func() { <-sem }()
			hctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			start := time.Now()
			r := run(hctx, h, command)
			r.Host, r.ID = h.Title(), h.ID
			if r.DurationMS == 0 {
				r.DurationMS = time.Since(start).Milliseconds()
			}
			if hctx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
				r.ExitCode, r.Error = nil, fmt.Sprintf("timed out after %s", timeout)
			}
			results[i] = r
		}()
	}
	wg.Wait()
	s.record(req, runOutcome(results), stepResults(results))
	return results, nil
}

// runOutcome sums up results: "exit 0 on 2, exit 1 on 1", "timed out on 1".
func runOutcome(results []RunResult) string {
	count := map[string]int{}
	var keys []string
	for _, r := range results {
		k := "failed"
		switch {
		case r.ExitCode != nil:
			k = fmt.Sprintf("exit %d", *r.ExitCode)
		case strings.HasPrefix(r.Error, "timed out"):
			k = "timed out"
		}
		if count[k] == 0 {
			keys = append(keys, k)
		}
		count[k]++
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s on %d", k, count[k]))
	}
	return strings.Join(parts, ", ")
}

func stepResults(results []RunResult) []StepResult {
	out := make([]StepResult, len(results))
	for i, r := range results {
		out[i] = StepResult{Host: r.Host, ExitCode: r.ExitCode, Output: r.Output}
		if r.Output == "" && r.Error != "" {
			out[i].Output = r.Error
		}
	}
	return out
}

// hostIDsNames are the IDs and names of hs.
func hostIDsNames(hs []*config.Host) (ids, names []string) {
	for _, h := range hs {
		ids, names = append(ids, h.ID), append(names, h.Title())
	}
	return ids, names
}

// runTargets are the hosts a run names, each once, in the order named.
func runTargets(v HostsView, refs []string, folder string) ([]*config.Host, error) {
	var out []*config.Host
	seen := map[string]bool{}
	add := func(h *config.Host) {
		if !seen[h.ID] {
			seen[h.ID] = true
			out = append(out, h)
		}
	}
	for _, ref := range refs {
		h, err := v.Find(ref)
		if err != nil {
			return nil, err
		}
		add(h)
	}
	if strings.TrimSpace(folder) != "" {
		list := v.Hosts("", folder)
		if len(list) == 0 {
			return nil, Errorf("no hosts in folder %q", folder)
		}
		for _, x := range list {
			add(v.Store.Host(x.ID))
		}
	}
	if len(out) == 0 {
		return nil, Errorf("name the hosts: hosts [ids, names or addresses] or folder")
	}
	return out, nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
