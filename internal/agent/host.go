package agent

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"finallyshell/internal/config"
)

// Host is what an agent may know about a saved connection. It is built
// from config.Host and has no field that could hold a password, a private
// key or a passphrase: everything the tools return about a host is one of
// these.
type Host struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	// Folder is the folder's path, "Production/Web", "" at the top level.
	Folder string `json:"folder,omitempty"`
	// Auth is how it logs in: "password", "key" (a key file), "agent" (an
	// SSH agent's keys).
	Auth string `json:"auth"`
	// KeyFile is the private key's path, for "key" with a key file; its
	// contents are never read for an agent.
	KeyFile string `json:"keyFile,omitempty"`
	// Key is the name of the key manager's key it logs in with, for
	// "key"; "(missing)" when this computer does not have it. Never the
	// key itself.
	Key string `json:"key,omitempty"`
	// Jump is the jump host's name, when it connects through one.
	Jump string `json:"jump,omitempty"`
	// Proxy is "socks5" or "http" with its address, when it connects
	// through one; never its password.
	Proxy         string `json:"proxy,omitempty"`
	Notes         string `json:"notes,omitempty"`
	LastConnected string `json:"lastConnected,omitempty"`
	// Connected is whether a session to it is open in the app now.
	Connected bool `json:"connected"`
}

// HostsView is the saved connections as the tools see them: a copy, taken
// on the UI thread, which the tool's goroutine reads.
type HostsView struct {
	Store *config.Store
	// Connected are the IDs of the hosts with an open session.
	Connected map[string]bool
	// Keys are the key manager's keys (names, never the keys), nil for
	// none.
	Keys *config.KeyRing
}

// MakeHost is h as an agent may see it.
func (v HostsView) MakeHost(h *config.Host) Host {
	out := Host{
		ID: h.ID, Name: h.Title(), Address: h.Addr, Port: h.PortOr22(), User: h.User,
		Auth: string(h.Auth), Notes: h.Notes, Connected: v.Connected[h.ID],
	}
	if out.Auth == "" {
		out.Auth = string(config.AuthPassword)
	}
	switch {
	case h.UsesManagedKey():
		out.Key = "(missing)"
		if k := v.Keys.Resolve(h); k != nil {
			out.Key = k.Name
		}
	case h.Auth == config.AuthKey:
		out.KeyFile = h.KeyPath
	}
	var names []string
	for _, f := range v.Store.FolderPath(h.Folder) {
		names = append(names, f.Name)
	}
	out.Folder = strings.Join(names, "/")
	if p := config.ProxyOf(h); p != nil {
		if p.Kind == config.ProxyJump {
			if j := v.Store.Host(p.JumpHost); j != nil {
				out.Jump = j.Title()
			} else {
				out.Jump = "(missing)"
			}
		} else {
			out.Proxy = string(p.Kind) + "://" + joinHostPort(p.Addr, p.PortOrDefault())
		}
	}
	if !h.LastConnectedAt.IsZero() {
		out.LastConnected = h.LastConnectedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func joinHostPort(host string, port int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(port)
}

// Hosts are the live hosts, filtered: query matches the name, address,
// user or notes, case-insensitively; folder is a folder's path or name,
// whose subfolders count too. Sorted by folder, then name.
func (v HostsView) Hosts(query, folder string) []Host {
	query = strings.ToLower(strings.TrimSpace(query))
	folder = strings.Trim(strings.TrimSpace(folder), "/")
	var out []Host
	for _, h := range v.Store.Live() {
		x := v.MakeHost(h)
		if query != "" && !strings.Contains(strings.ToLower(x.Name+"\n"+x.Address+"\n"+x.User+"\n"+x.Notes), query) {
			continue
		}
		if folder != "" && !inFolder(x.Folder, folder) {
			continue
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Folder != out[j].Folder {
			return out[i].Folder < out[j].Folder
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// inFolder tells whether path, "A/B/C", is the folder want or in it:
// want is a path from the top ("A/B") or one folder's name ("B").
func inFolder(path, want string) bool {
	p, w := strings.ToLower(path), strings.ToLower(want)
	if p == w || strings.HasPrefix(p, w+"/") {
		return true
	}
	if strings.Contains(w, "/") {
		return false
	}
	for _, name := range strings.Split(p, "/") {
		if name == w {
			return true
		}
	}
	return false
}

// Find is the live host ref names: its ID, else its name or address
// (case-insensitive), or user@address. More than one match is an error
// naming them, so that an agent never acts on a guess.
func (v HostsView) Find(ref string) (*config.Host, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, Errorf("name the host: its id, name or address (list_hosts shows them)")
	}
	live := v.Store.Live()
	for _, h := range live {
		if h.ID == ref {
			return h, nil
		}
	}
	var matches []*config.Host
	for _, h := range live {
		target := h.User + "@" + h.Addr
		if strings.EqualFold(h.Name, ref) || strings.EqualFold(h.Addr, ref) || strings.EqualFold(target, ref) ||
			strings.EqualFold(joinHostPort(h.Addr, h.PortOr22()), ref) || strings.EqualFold(target+":"+strconv.Itoa(h.PortOr22()), ref) {
			matches = append(matches, h)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, Errorf("no host %q; list_hosts shows them", ref)
	}
	var names []string
	for _, h := range matches {
		names = append(names, h.ID+" ("+h.Title()+", "+h.User+"@"+h.Addr+")")
	}
	return nil, Errorf("%d hosts match %q, use the id of one: %s", len(matches), ref, strings.Join(names, "; "))
}

// SSHConfig is h as a Host block of an OpenSSH config, with no secret:
// the alias is its name in lower case, with what ssh does not take as -.
func (v HostsView) SSHConfig(h *config.Host) string {
	alias := sshAlias(h.Title())
	var b strings.Builder
	b.WriteString("Host " + alias + "\n")
	b.WriteString("    HostName " + h.Addr + "\n")
	if h.PortOr22() != 22 {
		b.WriteString("    Port " + strconv.Itoa(h.PortOr22()) + "\n")
	}
	if h.User != "" {
		b.WriteString("    User " + h.User + "\n")
	}
	if h.Auth == config.AuthKey && !h.UsesManagedKey() && h.KeyPath != "" {
		b.WriteString("    IdentityFile " + quoteSSH(h.KeyPath) + "\n")
	}
	if p := config.ProxyOf(h); p != nil {
		switch p.Kind {
		case config.ProxyJump:
			if j := v.Store.Host(p.JumpHost); j != nil {
				b.WriteString("    ProxyJump " + sshAlias(j.Title()) + "\n")
			}
		case config.ProxySOCKS5:
			b.WriteString("    ProxyCommand nc -X 5 -x " + joinHostPort(p.Addr, p.PortOrDefault()) + " %h %p\n")
		case config.ProxyHTTP:
			b.WriteString("    ProxyCommand nc -X connect -x " + joinHostPort(p.Addr, p.PortOrDefault()) + " %h %p\n")
		}
	}
	return b.String()
}

func sshAlias(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "host"
	}
	return s
}

func quoteSSH(s string) string {
	if strings.ContainsAny(s, " \t\"") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}
