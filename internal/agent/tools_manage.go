package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"finallyshell/internal/config"
)

// HostChange is what add_host and update_host set: a nil field is left as
// it is (or, adding, as a new host has it). Secrets go in only: Password
// and Passphrase are saved where the app keeps them and never returned.
type HostChange struct {
	Name    *string `json:"name"`
	Address *string `json:"address"`
	Port    *int    `json:"port"`
	User    *string `json:"user"`
	Folder  *string `json:"folder"`
	Auth    *string `json:"auth"`
	KeyFile *string `json:"keyFile"`
	// Key is the name of a key of the key manager, for auth key in place
	// of a key file.
	Key        *string `json:"key"`
	Jump       *string `json:"jump"`
	Notes      *string `json:"notes"`
	Password   *string `json:"password"`
	Passphrase *string `json:"passphrase"`
}

// TunnelInfo is a host's tunnel as list_tunnels gives it.
type TunnelInfo struct {
	Host string `json:"host"`
	// Index is its place in the host's list, from 0, which start_tunnel
	// and stop_tunnel take.
	Index  int    `json:"index"`
	Kind   string `json:"kind"`
	Listen string `json:"listen"`
	Target string `json:"target,omitempty"`
	// AutoStart says it starts with each session.
	AutoStart bool `json:"autoStart"`
	// Running is "listening", "starting", "stopped" or "no session".
	Running string `json:"running"`
	Error   string `json:"error,omitempty"`
}

// KeyInfo is a key of the key manager as list_keys gives it: what is not
// secret.
type KeyInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Bits        int    `json:"bits,omitempty"`
	Fingerprint string `json:"fingerprint"`
	// Hosts is how many saved hosts log in with it.
	Hosts int `json:"hosts"`
}

// QuickCommandInfo is a quick command as list_quick_commands gives it.
type QuickCommandInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
	Text  string `json:"text"`
}

// Manager is what the managing tools need of the app. Each method runs
// on the UI thread there, and returns what the agent reads.
type Manager interface {
	// AddHost saves a new host and returns it.
	AddHost(ctx context.Context, c HostChange) (Host, error)
	// UpdateHost changes the host with id.
	UpdateHost(ctx context.Context, id string, c HostChange) (Host, error)
	// RemoveHost moves the host with id to the deleted hosts, from where
	// the user can restore it.
	RemoveHost(ctx context.Context, id string) error
	// Tunnels are the tunnels of the hosts with ids, or of every host.
	Tunnels(ctx context.Context, ids []string) ([]TunnelInfo, error)
	// SetTunnel starts or stops tunnel index of the session open to id.
	SetTunnel(ctx context.Context, id string, index int, on bool) (TunnelInfo, error)
	// QuickCommands are the saved quick commands.
	QuickCommands(ctx context.Context) ([]QuickCommandInfo, error)
}

// RegisterManageTools adds the tools that change hosts and tunnels and
// run quick commands. Each that changes something asks approve first,
// unless the agent is allowed now; listing does not.
func RegisterManageTools(s *Server, hosts HostsSource, m Manager, allow *Allowances, approve Approver, run Runner, opts RunOptions) {
	ask := func(ctx context.Context, r Request) error {
		if allow.Allowed(r.Client) {
			return nil
		}
		return approve.Approve(ctx, r)
	}
	hostProps := `"name":{"type":"string"},"address":{"type":"string","description":"Host name or IP"},` +
		`"port":{"type":"integer"},"user":{"type":"string"},` +
		`"folder":{"type":"string","description":"A folder's path, created when missing; \"\" for the top level"},` +
		`"auth":{"type":"string","enum":["password","key","agent"]},` +
		`"keyFile":{"type":"string","description":"The private key's path on this computer, for auth key"},` +
		`"key":{"type":"string","description":"For auth key, in place of keyFile: the name of a key the user imported into Finallyshell's key manager (list_keys); the key never leaves the app"},` +
		`"jump":{"type":"string","description":"A saved host to connect through (id, name or address); \"\" for none"},` +
		`"notes":{"type":"string"},` +
		`"password":{"type":"string","description":"Saved in the system's credential store; never returned"},` +
		`"passphrase":{"type":"string","description":"The key's passphrase; saved, never returned"}`

	s.Register(Tool{
		Name: "add_host",
		Description: "Save a new SSH host in Finallyshell, after the user approves. address and user are needed; " +
			"auth is password (default), key (with keyFile, or key: a key manager key's name) or agent. A password or passphrase is saved in the " +
			"system's credential store and never returned. Returns the host as list_hosts does.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` + hostProps + `,"task":{"type":"string"}},` +
			`"required":["address","user"],"additionalProperties":false}`),
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct {
				HostChange
				Task string
			}
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			if a.Address == nil || strings.TrimSpace(*a.Address) == "" || a.User == nil || strings.TrimSpace(*a.User) == "" {
				return nil, Errorf("address and user are needed")
			}
			if err := checkChange(a.HostChange); err != nil {
				return nil, err
			}
			name := strings.TrimSpace(*a.Address)
			if a.Name != nil && strings.TrimSpace(*a.Name) != "" {
				name = strings.TrimSpace(*a.Name)
			}
			port := 22
			if a.Port != nil {
				port = *a.Port
			}
			req := Request{Client: c.Client, Tool: "add_host", Task: a.Task, Action: "add host " + name,
				Detail: describeChange(a.HostChange),
				Hosts:  []Host{{Name: name, Address: strings.TrimSpace(*a.Address), Port: port, User: strings.TrimSpace(*a.User)}}}
			if err := ask(ctx, req); err != nil {
				return nil, err
			}
			h, err := m.AddHost(ctx, a.HostChange)
			req.Hosts = []Host{h}
			s.record(req, outcomeOf(err), nil)
			return h, err
		},
	})
	s.Register(Tool{
		Name: "update_host",
		Description: "Change a saved host, after the user approves: only the fields given change. A password or " +
			"passphrase is saved, never returned. Returns the host as it is then.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"host":{"type":"string","description":"The host's id, name or address"},` +
			hostProps + `,"task":{"type":"string"}},"required":["host"],"additionalProperties":false}`),
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct {
				Host string
				HostChange
				Task string
			}
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			if err := checkChange(a.HostChange); err != nil {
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
			detail := describeChange(a.HostChange)
			if detail == "" {
				return nil, Errorf("nothing to change: give the fields to set")
			}
			req := Request{Client: c.Client, Tool: "update_host", Task: a.Task, Action: "change host " + h.Title(),
				Detail: detail, Hosts: []Host{v.MakeHost(h)}}
			if err := ask(ctx, req); err != nil {
				return nil, err
			}
			out, err := m.UpdateHost(ctx, h.ID, a.HostChange)
			s.record(req, outcomeOf(err), nil)
			return out, err
		},
	})
	s.Register(Tool{
		Name: "remove_host",
		Description: "Delete a saved host, after the user approves. It goes to the deleted hosts in the connection " +
			"manager, from where the user can restore it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"host":{"type":"string"},"task":{"type":"string"}},` +
			`"required":["host"],"additionalProperties":false}`),
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct{ Host, Task string }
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
			req := Request{Client: c.Client, Tool: "remove_host", Task: a.Task, Action: "delete host " + h.Title(),
				Hosts: []Host{v.MakeHost(h)}, Risky: true}
			if err := ask(ctx, req); err != nil {
				return nil, err
			}
			err = m.RemoveHost(ctx, h.ID)
			s.record(req, outcomeOf(err), nil)
			if err != nil {
				return nil, err
			}
			return map[string]any{"deleted": h.Title(), "id": h.ID}, nil
		},
	})
	s.Register(Tool{
		Name: "list_tunnels",
		Description: "The port forwards saved with hosts (local -L, remote -R, dynamic -D SOCKS5), and whether each " +
			"is listening now in the session open to its host. Without hosts, every host's.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"hosts":{"type":"array","items":{"type":"string"}}},"additionalProperties":false}`),
		ReadOnly:    true,
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct{ Hosts []string }
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			var ids []string
			if len(a.Hosts) > 0 {
				v, err := hosts(ctx)
				if err != nil {
					return nil, err
				}
				for _, ref := range a.Hosts {
					h, err := v.Find(ref)
					if err != nil {
						return nil, err
					}
					ids = append(ids, h.ID)
				}
			}
			list, err := m.Tunnels(ctx, ids)
			if err != nil {
				return nil, err
			}
			if list == nil {
				list = []TunnelInfo{}
			}
			return map[string]any{"tunnels": list}, nil
		},
	})
	for _, on := range []bool{true, false} {
		name, verb := "start_tunnel", "start"
		if !on {
			name, verb = "stop_tunnel", "stop"
		}
		s.Register(Tool{
			Name: name,
			Description: fmt.Sprintf("%s one of a host's saved tunnels (index from list_tunnels) in the session open "+
				"to the host, after the user approves. The host needs an open session: ask the user to connect.", strings.ToUpper(verb[:1])+verb[1:]),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"host":{"type":"string"},"index":{"type":"integer"},"task":{"type":"string"}},` +
				`"required":["host","index"],"additionalProperties":false}`),
			Call: func(ctx context.Context, c Call) (any, error) {
				var a struct {
					Host  string
					Index *int
					Task  string
				}
				if err := decodeArgs(c.Arguments, &a); err != nil {
					return nil, err
				}
				if a.Index == nil {
					return nil, Errorf("index is needed (list_tunnels gives them)")
				}
				v, err := hosts(ctx)
				if err != nil {
					return nil, err
				}
				h, err := v.Find(a.Host)
				if err != nil {
					return nil, err
				}
				if *a.Index < 0 || *a.Index >= len(h.Tunnels) {
					return nil, Errorf("%s has %d tunnel(s); index %d is not one", h.Title(), len(h.Tunnels), *a.Index)
				}
				req := Request{Client: c.Client, Tool: name, Task: a.Task, Action: verb + " tunnel on " + h.Title(),
					Detail: DescribeTunnel(h.Tunnels[*a.Index]), Hosts: []Host{v.MakeHost(h)}}
				if err := ask(ctx, req); err != nil {
					return nil, err
				}
				info, err := m.SetTunnel(ctx, h.ID, *a.Index, on)
				outcome := outcomeOf(err)
				if err == nil {
					outcome = info.Running
				}
				s.record(req, outcome, nil)
				return info, err
			},
		})
	}
	s.Register(Tool{
		Name: "list_keys",
		Description: "The private keys imported into Finallyshell's key manager: name, type, bits and fingerprint, and " +
			"how many saved hosts use each. Never the keys or their passphrases. add_host and update_host take a name " +
			"from here as key.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		ReadOnly:    true,
		Call: func(ctx context.Context, c Call) (any, error) {
			if err := decodeArgs(c.Arguments, &struct{}{}); err != nil {
				return nil, err
			}
			v, err := hosts(ctx)
			if err != nil {
				return nil, err
			}
			list := []KeyInfo{}
			for _, k := range v.Keys.Sorted() {
				ki := KeyInfo{Name: k.Name, Type: k.Type, Bits: k.Bits, Fingerprint: k.Fingerprint}
				for _, h := range v.Store.Live() {
					if v.Keys.Resolve(h) == k {
						ki.Hosts++
					}
				}
				list = append(list, ki)
			}
			return map[string]any{"keys": list}, nil
		},
	})
	s.Register(Tool{
		Name:        "list_quick_commands",
		Description: "The quick commands saved in Finallyshell's Commands tab: id, name, group and text.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		ReadOnly:    true,
		Call: func(ctx context.Context, c Call) (any, error) {
			if err := decodeArgs(c.Arguments, &struct{}{}); err != nil {
				return nil, err
			}
			list, err := m.QuickCommands(ctx)
			if err != nil {
				return nil, err
			}
			if list == nil {
				list = []QuickCommandInfo{}
			}
			return map[string]any{"commands": list}, nil
		},
	})
	s.Register(Tool{
		Name: "run_quick_command",
		Description: "Run a saved quick command (by id or name, from list_quick_commands) on hosts, as run_command " +
			"does: approved by the user first, its lines run with sh -c, the same results.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"command":{"type":"string","description":"The quick command's id or name"},` +
			`"hosts":{"type":"array","items":{"type":"string"}},"folder":{"type":"string"},` +
			`"sudo":{"type":"boolean"},"timeout":{"type":"integer"},"concurrency":{"type":"integer"},"task":{"type":"string"}` +
			`},"required":["command"],"additionalProperties":false}`),
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct {
				Command     string
				Hosts       []string
				Folder      string
				Sudo        bool
				Timeout     int
				Concurrency int
				Task        string
			}
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			list, err := m.QuickCommands(ctx)
			if err != nil {
				return nil, err
			}
			qc, err := findQuick(list, a.Command)
			if err != nil {
				return nil, err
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
			text := strings.Join(config.QuickCommandLines(qc.Text), "\n")
			req := Request{Client: c.Client, Tool: "run_quick_command", Command: text, Sudo: a.Sudo, Task: strings.TrimSpace(a.Task),
				Action: fmt.Sprintf("run quick command %q on %d host(s)", qc.Name, len(targets))}
			results, err := approveAndRun(ctx, s, v, targets, req, allow, approve, run, opts, a.Timeout, a.Concurrency)
			if err != nil {
				return nil, err
			}
			return map[string]any{"command": qc.Name, "results": results}, nil
		},
	})
}

func outcomeOf(err error) string {
	if err != nil {
		return err.Error()
	}
	return "ok"
}

func findQuick(list []QuickCommandInfo, ref string) (QuickCommandInfo, error) {
	ref = strings.TrimSpace(ref)
	var matches []QuickCommandInfo
	for _, q := range list {
		if q.ID == ref {
			return q, nil
		}
		if strings.EqualFold(q.Name, ref) {
			matches = append(matches, q)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return QuickCommandInfo{}, Errorf("no quick command %q; list_quick_commands shows them", ref)
	}
	var ids []string
	for _, q := range matches {
		ids = append(ids, q.ID)
	}
	return QuickCommandInfo{}, Errorf("%d quick commands are named %q, use the id of one: %s", len(matches), ref, strings.Join(ids, ", "))
}

// checkChange refuses values the app would not save.
func checkChange(c HostChange) error {
	if c.Auth != nil {
		switch config.AuthKind(*c.Auth) {
		case config.AuthPassword, config.AuthKey, config.AuthAgent:
		default:
			return Errorf("auth is password, key or agent, not %q", *c.Auth)
		}
	}
	if c.Port != nil && (*c.Port < 1 || *c.Port > 65535) {
		return Errorf("port %d is not between 1 and 65535", *c.Port)
	}
	if c.Key != nil && c.KeyFile != nil && strings.TrimSpace(*c.Key) != "" && strings.TrimSpace(*c.KeyFile) != "" {
		return Errorf("give key or keyFile, not both")
	}
	for _, s := range []*string{c.Address, c.User, c.Name} {
		if s != nil && strings.ContainsAny(*s, "\n\r\x00") {
			return Errorf("a name, address or user cannot hold a line break")
		}
	}
	return nil
}

// describeChange is what a change sets, for the approval window, with
// "(set)" in place of a secret.
func describeChange(c HostChange) string {
	var b []string
	add := func(k string, v *string) {
		if v != nil {
			b = append(b, k+": "+*v)
		}
	}
	add("name", c.Name)
	add("address", c.Address)
	if c.Port != nil {
		b = append(b, fmt.Sprintf("port: %d", *c.Port))
	}
	add("user", c.User)
	add("folder", c.Folder)
	add("auth", c.Auth)
	add("key file", c.KeyFile)
	add("key", c.Key)
	add("jump host", c.Jump)
	add("notes", c.Notes)
	if c.Password != nil {
		b = append(b, "password: (set)")
	}
	if c.Passphrase != nil {
		b = append(b, "passphrase: (set)")
	}
	return strings.Join(b, "\n")
}

// DescribeTunnel is t as -L, -R or -D would say it.
func DescribeTunnel(t config.Tunnel) string {
	listen := joinHostPort(orLoopback(t.ListenHost), t.ListenPort)
	switch t.Kind {
	case config.TunnelRemote:
		return "-R " + listen + " → " + joinHostPort(t.TargetHost, t.TargetPort)
	case config.TunnelDynamic:
		return "-D " + listen + " (SOCKS5)"
	}
	return "-L " + listen + " → " + joinHostPort(t.TargetHost, t.TargetPort)
}

func orLoopback(h string) string {
	if h == "" {
		return config.LoopbackHost
	}
	return h
}
