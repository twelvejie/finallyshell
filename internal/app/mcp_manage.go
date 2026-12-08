package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
)

// mcpManager is the app as the managing tools' Manager: each call runs
// on the UI thread, through the same paths as the editor, the manager
// and the Tunnels tab.
type mcpManager struct{ a *App }

// onUI runs fn on the UI thread and waits for it, or for ctx.
func onUI[T any](ctx context.Context, a *App, fn func() (T, error)) (T, error) {
	type res struct {
		v   T
		err error
	}
	ch := make(chan res, 1)
	a.post(func() {
		v, err := fn()
		ch <- res{v, err}
	})
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

func (m mcpManager) view() agent.HostsView {
	return agent.HostsView{Store: m.a.hosts, Connected: m.a.connectedHosts(), Keys: m.a.keys}
}

// connectedHosts are the IDs of the hosts with a session connected.
func (a *App) connectedHosts() map[string]bool {
	conn := map[string]bool{}
	for _, s := range a.everySession() {
		if s.Host != nil && s.client != nil {
			conn[s.Host.ID] = true
		}
	}
	return conn
}

func (m mcpManager) AddHost(ctx context.Context, c agent.HostChange) (agent.Host, error) {
	return onUI(ctx, m.a, func() (agent.Host, error) {
		h := &config.Host{ID: config.NewHostID(), Auth: config.AuthPassword, CreatedAt: time.Now()}
		for m.a.hosts.Host(h.ID) != nil {
			h.ID = config.NewHostID()
		}
		if err := m.apply(h, c); err != nil {
			return agent.Host{}, err
		}
		m.a.hosts.Add(h)
		return m.save(h, c)
	})
}

func (m mcpManager) UpdateHost(ctx context.Context, id string, c agent.HostChange) (agent.Host, error) {
	return onUI(ctx, m.a, func() (agent.Host, error) {
		h := m.a.hosts.Host(id)
		if h == nil || h.Deleted() {
			return agent.Host{}, agent.Errorf("the host is gone")
		}
		// On a copy first: a change that fails leaves the host as it was.
		cp := h.Clone()
		if err := m.apply(cp, c); err != nil {
			return agent.Host{}, err
		}
		*h = *cp
		return m.save(h, c)
	})
}

// apply sets c's fields on h, but its secrets.
func (m mcpManager) apply(h *config.Host, c agent.HostChange) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&h.Name, c.Name)
	set(&h.Addr, c.Address)
	set(&h.User, c.User)
	if c.Notes != nil {
		h.Notes = *c.Notes
	}
	if c.Port != nil {
		h.Port = *c.Port
		if h.Port == 22 {
			h.Port = 0
		}
	}
	if c.Auth != nil {
		h.Auth = config.AuthKind(*c.Auth)
	}
	set(&h.KeyPath, c.KeyFile)
	if c.KeyFile != nil && h.KeyPath != "" {
		h.KeyID, h.KeyFingerprint = "", "" // a key file in place of a managed key
	}
	if c.Key != nil {
		name := strings.TrimSpace(*c.Key)
		if name == "" {
			h.KeyID, h.KeyFingerprint = "", ""
		} else {
			k := m.a.keys.ByName(name)
			if k == nil {
				return agent.Errorf("no key named %q in the key manager; list_keys shows them", name)
			}
			h.KeyID, h.KeyFingerprint, h.KeyPath = k.ID, k.Fingerprint, ""
		}
	}
	if h.Auth != config.AuthKey {
		h.KeyID, h.KeyFingerprint = "", ""
	}
	if h.Auth == config.AuthKey && h.KeyPath == "" && !h.UsesManagedKey() {
		return agent.Errorf("auth key needs keyFile (a private key's path on this computer) or key (a key manager key's name)")
	}
	if h.Addr == "" || h.User == "" {
		return agent.Errorf("a host needs an address and a user")
	}
	if c.Folder != nil {
		id, err := m.folderPath(strings.Trim(strings.TrimSpace(*c.Folder), "/"))
		if err != nil {
			return err
		}
		h.Folder = id
	}
	if c.Jump != nil {
		ref := strings.TrimSpace(*c.Jump)
		if ref == "" {
			if h.Proxy != nil && h.Proxy.Kind == config.ProxyJump {
				h.Proxy = nil
			}
		} else {
			j, err := m.view().Find(ref)
			if err != nil {
				return err
			}
			if j.ID == h.ID {
				return agent.Errorf("a host cannot be its own jump host")
			}
			h.Proxy = &config.ProxyConfig{Kind: config.ProxyJump, JumpHost: j.ID}
			if _, err := m.a.hosts.JumpHosts(h); err != nil {
				return agent.Errorf("jump host: %v", err)
			}
		}
	}
	return nil
}

// folderPath is the ID of the folder at path, "A/B", made when missing;
// "" for the top level.
func (m mcpManager) folderPath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	parent := ""
	for _, name := range strings.Split(path, "/") {
		name = strings.TrimSpace(name)
		if name == "" {
			return "", agent.Errorf("folder %q has an empty name in it", path)
		}
		var found *config.Folder
		for _, f := range m.a.hosts.Subfolders(parent) {
			if strings.EqualFold(f.Name, name) {
				found = f
				break
			}
		}
		if found == nil {
			found = m.a.hosts.AddFolder(name, parent)
		}
		parent = found.ID
	}
	return parent, nil
}

// save keeps c's secrets as the editor does, with "Remember password" on,
// saves hosts.json and shows the change in every window.
func (m mcpManager) save(h *config.Host, c agent.HostChange) (agent.Host, error) {
	switch {
	case h.Auth == config.AuthAgent:
		m.a.keepLogin(h, "", true, false)
	case h.Auth == config.AuthKey && c.Passphrase != nil:
		m.a.keepLogin(h, *c.Passphrase, true, false)
	case h.Auth != config.AuthKey && c.Password != nil:
		m.a.keepLogin(h, *c.Password, true, false)
	case c.Auth != nil:
		// The way it logs in changed with no secret given: the old one
		// goes, and it is asked for when the user connects.
		m.a.keepLogin(h, "", true, false)
	}
	m.a.redraw()
	if err := m.a.saveHosts(m.a.hosts); err != nil {
		return agent.Host{}, agent.Errorf("could not save hosts.json: %v", err)
	}
	return m.view().MakeHost(h), nil
}

func (m mcpManager) RemoveHost(ctx context.Context, id string) error {
	_, err := onUI(ctx, m.a, func() (struct{}, error) {
		if !m.a.hosts.SoftDelete(id, time.Now()) {
			return struct{}{}, agent.Errorf("the host is gone")
		}
		m.a.saveFromManager()
		return struct{}{}, nil
	})
	return err
}

func (m mcpManager) Tunnels(ctx context.Context, ids []string) ([]agent.TunnelInfo, error) {
	return onUI(ctx, m.a, func() ([]agent.TunnelInfo, error) {
		var out []agent.TunnelInfo
		hosts := m.a.hosts.Live()
		if len(ids) > 0 {
			hosts = nil
			for _, id := range ids {
				if h := m.a.hosts.Host(id); h != nil {
					hosts = append(hosts, h)
				}
			}
		}
		for _, h := range hosts {
			s := m.a.tunnelSession(h.ID)
			for i, t := range h.Tunnels {
				out = append(out, m.tunnelInfo(h, s, i, t))
			}
		}
		return out, nil
	})
}

func (m mcpManager) tunnelInfo(h *config.Host, s *Session, i int, t config.Tunnel) agent.TunnelInfo {
	ti := agent.TunnelInfo{Host: h.Title(), Index: i, Kind: string(t.Kind), AutoStart: t.Enabled(), Running: "no session"}
	d := agent.DescribeTunnel(t)
	if parts := strings.SplitN(d, " → ", 2); len(parts) == 2 {
		ti.Listen, ti.Target = strings.TrimSpace(parts[0][3:]), parts[1]
	} else {
		ti.Listen = strings.TrimSuffix(strings.TrimSpace(d[3:]), " (SOCKS5)")
	}
	if s != nil {
		ti.Running = "stopped"
		if run := s.tunnelRun(t); run != nil {
			switch {
			case run.fwd != nil:
				ti.Running = "listening"
			case run.starting:
				ti.Running = "starting"
			}
			if run.err != nil {
				ti.Error = describeTunnelError(run.err)
			}
		}
	}
	return ti
}

// tunnelSession is the connected session of the host with id, whose
// tunnels the Tunnels tab shows.
func (a *App) tunnelSession(id string) *Session {
	for _, s := range a.everySession() {
		if s.Host != nil && s.Host.ID == id && s.client != nil && !s.isPanelTab() {
			return s
		}
	}
	return nil
}

// tunnelRun is s's run of t, as its session started it.
func (s *Session) tunnelRun(t config.Tunnel) *tunnelRun {
	for _, run := range s.tunnels.runs {
		if run.spec.Kind == t.Kind && run.spec.ListenHost == t.ListenHost && run.spec.ListenPort == t.ListenPort &&
			run.spec.TargetHost == t.TargetHost && run.spec.TargetPort == t.TargetPort {
			return run
		}
	}
	return nil
}

// errNoSession is a tunnel asked for on a host with no session open.
var errNoSession = errors.New("no session is open to this host in Finallyshell: ask the user to connect to it")

func (m mcpManager) SetTunnel(ctx context.Context, id string, index int, on bool) (agent.TunnelInfo, error) {
	_, err := onUI(ctx, m.a, func() (*tunnelRun, error) {
		h := m.a.hosts.Host(id)
		if h == nil || index < 0 || index >= len(h.Tunnels) {
			return nil, agent.Errorf("no such tunnel")
		}
		s := m.a.tunnelSession(id)
		if s == nil {
			return nil, &agent.ToolError{Message: errNoSession.Error()}
		}
		t := h.Tunnels[index]
		run := s.tunnelRun(t)
		if run == nil { // added to the host after the session connected
			run = &tunnelRun{spec: t}
			s.tunnels.runs = append(s.tunnels.runs, run)
		}
		if on {
			m.a.startTunnel(s, run)
		} else {
			run.stop()
		}
		m.a.redraw()
		return run, nil
	})
	if err != nil {
		return agent.TunnelInfo{}, err
	}
	// A start takes a round trip: wait for it, up to 10 seconds, reading
	// the run on the UI thread only, which owns it.
	deadline := time.After(10 * time.Second)
	for {
		info, err := onUI(ctx, m.a, func() (agent.TunnelInfo, error) {
			h := m.a.hosts.Host(id)
			if h == nil || index >= len(h.Tunnels) {
				return agent.TunnelInfo{}, agent.Errorf("the tunnel is gone")
			}
			return m.tunnelInfo(h, m.a.tunnelSession(id), index, h.Tunnels[index]), nil
		})
		if err != nil || !on || info.Running != "starting" {
			return info, err
		}
		select {
		case <-ctx.Done():
			return info, ctx.Err()
		case <-deadline:
			return info, nil
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (m mcpManager) QuickCommands(ctx context.Context) ([]agent.QuickCommandInfo, error) {
	return onUI(ctx, m.a, func() ([]agent.QuickCommandInfo, error) {
		q := m.a.quick()
		var out []agent.QuickCommandInfo
		for _, cmd := range q.Commands {
			info := agent.QuickCommandInfo{ID: cmd.ID, Name: cmd.Name, Text: cmd.Text}
			if info.Name == "" {
				info.Name = strings.TrimSpace(strings.SplitN(cmd.Text, "\n", 2)[0])
			}
			if g := q.Group(cmd.Group); g != nil {
				info.Group = g.Name
			}
			out = append(out, info)
		}
		return out, nil
	})
}
