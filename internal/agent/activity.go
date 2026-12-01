package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"finallyshell/internal/cloudsync"
)

// ActivityFileName is the local log's file in the config folder.
const ActivityFileName = "agent-activity.json"

// taskWindow is how long after its last step a step of the same task, by
// the same agent on the same hosts, joins its entry.
const taskWindow = 6 * time.Hour

// outputTail is how much of each host's output a step keeps, locally only.
const outputTail = 2000

// Activity is an entry of the log: what an agent did, on which hosts. An
// entry is one task's steps when the agent named a task, else one step.
type Activity struct {
	ID     string    `json:"id"`
	Date   time.Time `json:"date"`   // when its last step ended
	Device string    `json:"device"` // the computer it happened on
	Client string    `json:"client"` // the MCP client: "claude-code"
	Task   string    `json:"task,omitempty"`
	// Hosts are their IDs, for the log of each; HostNames as they were.
	Hosts     []string `json:"hosts"`
	HostNames []string `json:"hostNames"`
	Steps     []Step   `json:"steps"`
}

// Step is one action of an entry.
type Step struct {
	Date time.Time `json:"date"`
	// Tool is the tool called, or "report" for what an agent says it did
	// by other means (log_activity).
	Tool    string `json:"tool"`
	Summary string `json:"summary"`
	// Commands are the commands run, or reported.
	Commands []string `json:"commands,omitempty"`
	// Outcome is "ok", an error, or "exit 0 on 2, exit 1 on 1".
	Outcome string       `json:"outcome"`
	Results []StepResult `json:"results,omitempty"`
}

// StepResult is a command's outcome on one host. Output is the end of
// what it printed: kept in this computer's log, never synced.
type StepResult struct {
	Host     string `json:"host"`
	ExitCode *int   `json:"exitCode"`
	Output   string `json:"output,omitempty"`
}

// ActivityLog is the log, in memory and in its file. It is safe for
// concurrent use.
type ActivityLog struct {
	mu      sync.Mutex
	path    string
	entries []Activity // oldest first
	device  string
	now     func() time.Time
	limits  cloudsync.ActivityLimits
	// changed, when set, is called after an entry is added, without the
	// lock: for the UI and the sync.
	changed func()
}

// OpenActivityLog reads the log at path; a missing or unreadable file is
// an empty log.
func OpenActivityLog(path, device string) *ActivityLog {
	l := &ActivityLog{path: path, device: device, now: time.Now, limits: cloudsync.DefaultActivityLimits}
	if data, err := os.ReadFile(path); err == nil {
		var f struct{ Entries []Activity }
		if json.Unmarshal(data, &f) == nil {
			l.entries = f.Entries
		}
	}
	return l
}

// OnChange sets what is called after an entry is added or the log is
// replaced.
func (l *ActivityLog) OnChange(fn func()) {
	l.mu.Lock()
	l.changed = fn
	l.mu.Unlock()
}

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return "a" + hex.EncodeToString(b[:])
}

// Record adds step, by client on hosts (IDs and names), to the log: to
// the entry of the same task by the same agent on the same hosts when it
// is recent, else to a new entry. It returns the entry.
func (l *ActivityLog) Record(client, task string, hosts, names []string, st Step) Activity {
	l.mu.Lock()
	now := l.now().UTC()
	st.Date = now
	for i := range st.Results {
		st.Results[i].Output = tail(st.Results[i].Output, outputTail)
	}
	task = strings.TrimSpace(task)
	var e *Activity
	if task != "" {
		for i := len(l.entries) - 1; i >= 0; i-- {
			x := &l.entries[i]
			if x.Client == client && x.Device == l.device && strings.EqualFold(x.Task, task) && now.Sub(x.Date) < taskWindow {
				e = x
				break
			}
		}
	}
	if e == nil {
		l.entries = append(l.entries, Activity{ID: newID(), Device: l.device, Client: client, Task: task})
		e = &l.entries[len(l.entries)-1]
	}
	for i, h := range hosts {
		if !slices.Contains(e.Hosts, h) {
			e.Hosts = append(e.Hosts, h)
			name := h
			if i < len(names) {
				name = names[i]
			}
			e.HostNames = append(e.HostNames, name)
		}
	}
	e.Date = now
	e.Steps = append(e.Steps, st)
	out := cloneActivity(*e)
	l.prune()
	l.save()
	fn := l.changed
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
	return out
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8("…"+s[len(s)-n:], "")
}

func cloneActivity(a Activity) Activity {
	a.Hosts = slices.Clone(a.Hosts)
	a.HostNames = slices.Clone(a.HostNames)
	a.Steps = slices.Clone(a.Steps)
	for i := range a.Steps {
		a.Steps[i].Commands = slices.Clone(a.Steps[i].Commands)
		a.Steps[i].Results = slices.Clone(a.Steps[i].Results)
	}
	return a
}

// For is the entries of the host with id, newest first, at most limit (0
// for all).
func (l *ActivityLog) For(id string, limit int) []Activity {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Activity
	for i := len(l.entries) - 1; i >= 0; i-- {
		if slices.Contains(l.entries[i].Hosts, id) {
			out = append(out, cloneActivity(l.entries[i]))
			if limit > 0 && len(out) == limit {
				break
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Activity) int { return b.Date.Compare(a.Date) })
	return out
}

// prune keeps what the limits allow, under the lock.
func (l *ActivityLog) prune() {
	raw := make([]json.RawMessage, len(l.entries))
	for i, e := range l.entries {
		raw[i], _ = json.Marshal(e)
	}
	kept := cloudsync.PruneActivity(raw, l.limits, l.now())
	if len(kept) == len(l.entries) {
		return
	}
	ids := map[string]bool{}
	for _, k := range kept {
		var m struct{ ID string }
		json.Unmarshal(k, &m)
		ids[m.ID] = true
	}
	l.entries = slices.DeleteFunc(l.entries, func(e Activity) bool { return !ids[e.ID] })
}

// save writes the log, replacing the file at once; best effort.
func (l *ActivityLog) save() {
	if l.path == "" {
		return
	}
	data, err := json.MarshalIndent(struct {
		Entries []Activity `json:"entries"`
	}{l.entries}, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(l.path), 0o700)
	tmp := l.path + ".tmp"
	if os.WriteFile(tmp, append(data, '\n'), 0o600) == nil {
		os.Rename(tmp, l.path)
	}
}

// ForSync is the log as the activity file holds it: each entry without
// the commands' output, which stays on this computer.
func (l *ActivityLog) ForSync() []json.RawMessage {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]json.RawMessage, 0, len(l.entries))
	for _, e := range l.entries {
		e = cloneActivity(e)
		for i := range e.Steps {
			for j := range e.Steps[i].Results {
				e.Steps[i].Results[j].Output = ""
			}
		}
		b, _ := json.Marshal(e)
		out = append(out, b)
	}
	return out
}

// ApplySync makes the log the entries a sync merged, keeping this
// computer's output of the steps it has.
func (l *ActivityLog) ApplySync(entries []json.RawMessage) {
	l.mu.Lock()
	output := map[string]string{} // entry/step/host → output
	for _, e := range l.entries {
		for _, s := range e.Steps {
			for _, r := range s.Results {
				if r.Output != "" {
					output[e.ID+"/"+s.Date.Format(time.RFC3339Nano)+"/"+r.Host] = r.Output
				}
			}
		}
	}
	var next []Activity
	for _, raw := range entries {
		var e Activity
		if json.Unmarshal(raw, &e) != nil || e.ID == "" {
			continue
		}
		for i := range e.Steps {
			for j := range e.Steps[i].Results {
				r := &e.Steps[i].Results[j]
				r.Output = output[e.ID+"/"+e.Steps[i].Date.Format(time.RFC3339Nano)+"/"+r.Host]
			}
		}
		next = append(next, e)
	}
	slices.SortStableFunc(next, func(a, b Activity) int { return a.Date.Compare(b.Date) })
	l.entries = next
	l.save()
	fn := l.changed
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// ErrNoActivity is a host with no entries.
var ErrNoActivity = errors.New("no activity")

// RegisterActivityTools adds get_activity and log_activity. Neither asks
// the user: one reads the log, the other only adds to it.
func RegisterActivityTools(s *Server, hosts HostsSource, log *ActivityLog) {
	s.Register(Tool{
		Name: "get_activity",
		Description: "What coding agents did on a host, newest first, on any of the user's computers that sync: " +
			"each entry is one task (or one step), with the agent, the device, and its steps (the tool, a summary, " +
			"the commands, the outcome, exit codes). Call it before working on a host. The commands' output is only " +
			"in this computer's log.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"host":{"type":"string","description":"The host's id, name or address"},` +
			`"limit":{"type":"integer","description":"Entries, newest first; 20 when absent, 100 at most"}` +
			`},"required":["host"],"additionalProperties":false}`),
		ReadOnly: true,
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct {
				Host  string
				Limit int
			}
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			v, err := hosts(ctx)
			if err != nil {
				return nil, err
			}
			h, err := v.Find(a.Host)
			if err != nil {
				return nil, err
			}
			limit := a.Limit
			if limit <= 0 {
				limit = 20
			}
			limit = min(limit, 100)
			list := log.For(h.ID, limit)
			if list == nil {
				list = []Activity{}
			}
			return map[string]any{"host": h.Title(), "entries": list}, nil
		},
	})
	s.Register(Tool{
		Name: "log_activity",
		Description: "Record in a host's activity what you changed on it by other means than Finallyshell's tools " +
			"(your own ssh or scp, a deploy tool), so that the next agent knows. Give the same task as the other " +
			"steps toward the same goal. No secret: never put a password or key in it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"host":{"type":"string"},` +
			`"hosts":{"type":"array","items":{"type":"string"}},` +
			`"summary":{"type":"string","description":"What you did, in a sentence"},` +
			`"commands":{"type":"array","items":{"type":"string"},"description":"The commands you ran"},` +
			`"outcome":{"type":"string","description":"ok, or what went wrong"},` +
			`"task":{"type":"string"}` +
			`},"required":["summary"],"additionalProperties":false}`),
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct {
				Host     string
				Hosts    []string
				Summary  string
				Commands []string
				Outcome  string
				Task     string
			}
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			if strings.TrimSpace(a.Summary) == "" {
				return nil, Errorf("summary is empty")
			}
			if len(a.Summary) > 2000 || len(a.Commands) > 100 {
				return nil, Errorf("keep it short: a summary up to 2000 characters, 100 commands at most")
			}
			refs := a.Hosts
			if a.Host != "" {
				refs = append([]string{a.Host}, refs...)
			}
			v, err := hosts(ctx)
			if err != nil {
				return nil, err
			}
			targets, err := runTargets(v, refs, "")
			if err != nil {
				return nil, err
			}
			ids, names := hostIDsNames(targets)
			outcome := strings.TrimSpace(a.Outcome)
			if outcome == "" {
				outcome = "ok"
			}
			e := log.Record(c.Client, a.Task, ids, names, Step{Tool: "report", Summary: strings.TrimSpace(a.Summary), Commands: a.Commands, Outcome: outcome})
			return map[string]any{"logged": e.ID, "hosts": e.HostNames}, nil
		},
	})
}
