package agent

import (
	"context"
	"encoding/json"
	"strings"
)

// HostsSource gives the tools a copy of the saved connections, taken on
// the app's UI thread. It returns an error when the app is closing.
type HostsSource func(ctx context.Context) (HostsView, error)

// RegisterHostTools adds list_hosts, get_host and export_ssh_config, and
// the finallyshell://hosts resource. None needs approval: they only read,
// and return no secret.
func RegisterHostTools(s *Server, hosts HostsSource) {
	s.Register(Tool{
		Name: "list_hosts",
		Description: "List the SSH hosts saved in Finallyshell: id, name, address, port, user, folder, " +
			"how it logs in (password, key or agent), jump host or proxy, notes, when it was last connected, " +
			"and whether a session to it is open now. Passwords and keys are never returned. " +
			"Filter with query (name, address, user or notes) and folder (a folder's path such as " +
			"\"Production/Web\", or one folder's name; subfolders included).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"query":{"type":"string","description":"Text in the name, address, user or notes, case-insensitive"},` +
			`"folder":{"type":"string","description":"A folder's path from the top, or one folder's name"}` +
			`},"additionalProperties":false}`),
		ReadOnly: true,
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct{ Query, Folder string }
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			v, err := hosts(ctx)
			if err != nil {
				return nil, err
			}
			list := v.Hosts(a.Query, a.Folder)
			if list == nil {
				list = []Host{}
			}
			return map[string]any{"hosts": list, "count": len(list)}, nil
		},
	})
	s.Register(Tool{
		Name: "get_host",
		Description: "One saved host, by its id, name, address or user@address, as list_hosts gives it. " +
			"A reference that matches more than one host is an error that lists them; use the id then.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"host":{"type":"string","description":"The host's id, name, address, or user@address"}` +
			`},"required":["host"],"additionalProperties":false}`),
		ReadOnly: true,
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct{ Host string }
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
			return v.MakeHost(h), nil
		},
	})
	s.Register(Tool{
		Name: "export_ssh_config",
		Description: "Saved hosts as OpenSSH config Host blocks (HostName, Port, User, IdentityFile, ProxyJump, " +
			"ProxyCommand), for your own ssh or scp. No password or key is in it: hosts that log in with a " +
			"password will ask for it. Without hosts, every saved host.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"hosts":{"type":"array","items":{"type":"string"},"description":"Ids, names or addresses; all hosts when absent"}` +
			`},"additionalProperties":false}`),
		ReadOnly: true,
		Call: func(ctx context.Context, c Call) (any, error) {
			var a struct{ Hosts []string }
			if err := decodeArgs(c.Arguments, &a); err != nil {
				return nil, err
			}
			v, err := hosts(ctx)
			if err != nil {
				return nil, err
			}
			blocks, err := exportSSHConfig(v, a.Hosts)
			if err != nil {
				return nil, err
			}
			return blocks, nil
		},
	})
	s.RegisterResource(Resource{
		URI: "finallyshell://hosts", Name: "Saved hosts", MimeType: "application/json",
		Description: "Every SSH host saved in Finallyshell, as list_hosts gives them, without secrets",
		Read: func(ctx context.Context) (string, error) {
			v, err := hosts(ctx)
			if err != nil {
				return "", err
			}
			list := v.Hosts("", "")
			if list == nil {
				list = []Host{}
			}
			b, err := json.MarshalIndent(list, "", "  ")
			return string(b), err
		},
	})
}

func exportSSHConfig(v HostsView, refs []string) (string, error) {
	var blocks []string
	if len(refs) == 0 {
		for _, h := range v.Store.Live() {
			blocks = append(blocks, v.SSHConfig(h))
		}
	} else {
		for _, ref := range refs {
			h, err := v.Find(ref)
			if err != nil {
				return "", err
			}
			blocks = append(blocks, v.SSHConfig(h))
		}
	}
	if len(blocks) == 0 {
		return "# No hosts are saved in Finallyshell.\n", nil
	}
	return strings.Join(blocks, "\n"), nil
}

// decodeArgs reads a tool's arguments into v, refusing unknown ones, as
// a typo should not pass for no filter.
func decodeArgs(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return Errorf("invalid arguments: %v", err)
	}
	return nil
}
