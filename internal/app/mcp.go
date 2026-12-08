package app

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// mcpState is the app's MCP server (internal/agent): the tools agents
// may call and, while Options › MCP allows agents, the socket they
// reach it on.
type mcpState struct {
	server   *agent.Server
	listener *agent.Listener
	err      error // why the socket is not listening, when it should be
	// listen starts the socket; tests put a fake in its place.
	listen func(path string, s *agent.Server) (*agent.Listener, error)

	// allow are the agents allowed to act without asking.
	allow *agent.Allowances
	// approvals are agents' requests waiting for the user, first first;
	// hostKeys the host keys their commands' connections ask about.
	approvals []*approval
	hostKeys  []*sshx.HostKeyQuestion

	// activity is the agents' activity log (agents_tab.go).
	activity *agent.ActivityLog
}

// mcpServer is the app's MCP server, made the first time it is needed.
// The tools are registered on it by the files that implement them.
func (a *App) mcpServer() *agent.Server {
	if a.mcp.server == nil {
		a.mcp.server = agent.NewServer(a.plat.Updates().Version)
		a.mcp.server.Activity = a.activityLog()
		agent.RegisterHostTools(a.mcp.server, a.mcpHosts)
		agent.RegisterActivityTools(a.mcp.server, a.mcpHosts, a.activityLog())
		agent.RegisterRunTools(a.mcp.server, a.mcpHosts, a.mcpAllowances(), mcpApprover{a}, a.mcpRun, agent.DefaultRunOptions)
		agent.RegisterMetricsTools(a.mcp.server, a.mcpHosts, a.mcpStats)
		agent.RegisterManageTools(a.mcp.server, a.mcpHosts, mcpManager{a}, a.mcpAllowances(), mcpApprover{a}, a.mcpRun, agent.DefaultRunOptions)
	}
	return a.mcp.server
}

// mcpAllowances are the agents allowed without asking, those allowed
// always read from mcp-allowed.json, written again when they change.
func (a *App) mcpAllowances() *agent.Allowances {
	if a.mcp.allow == nil {
		a.mcp.allow = agent.NewAllowances(config.LoadMCPAllowed(), func(m map[string]time.Time) {
			if err := config.SaveMCPAllowed(m); err != nil {
				log.Printf("mcp: saving the agents allowed: %v", err)
			}
		})
	}
	return a.mcp.allow
}

// mcpHosts is a copy of the saved connections for a tool's goroutine,
// taken on the UI thread, which owns them, and which open sessions are
// connected.
func (a *App) mcpHosts(ctx context.Context) (agent.HostsView, error) {
	ch := make(chan agent.HostsView, 1)
	a.post(func() {
		st := &config.Store{Version: a.hosts.Version}
		for _, f := range a.hosts.Folders {
			c := *f
			st.Folders = append(st.Folders, &c)
		}
		for _, h := range a.hosts.Hosts {
			st.Hosts = append(st.Hosts, h.Clone())
		}
		conn := map[string]bool{}
		for _, s := range a.everySession() {
			if s.Host != nil && s.client != nil {
				conn[s.Host.ID] = true
			}
		}
		ch <- agent.HostsView{Store: st, Connected: conn, Keys: a.keys.Clone()}
	})
	select {
	case v := <-ch:
		return v, nil
	case <-ctx.Done():
		return agent.HostsView{}, ctx.Err()
	}
}

// mcpSocketPath is where agents reach the app.
func mcpSocketPath() string { return agent.SocketPath(config.Dir()) }

// applyMCP starts or stops the socket as the settings say. It is called
// at start, when the switch changes and when the app closes.
func (a *App) applyMCP() {
	want := a.settings.MCP
	switch {
	case want && a.mcp.listener == nil:
		listen := a.mcp.listen
		if listen == nil {
			listen = agent.Listen
		}
		a.mcp.listener, a.mcp.err = listen(mcpSocketPath(), a.mcpServer())
	case !want && a.mcp.listener != nil:
		a.mcp.listener.Close()
		a.mcp.listener = nil
		a.mcp.err = nil
	case !want:
		a.mcp.err = nil
	}
}

// StartMCP starts the MCP server when Options › MCP allows agents; main
// calls it once the app is ready.
func (a *App) StartMCP() { a.applyMCP() }

// stopMCP closes the socket, with the app, and says no to what agents
// are waiting for.
func (a *App) stopMCP() {
	for len(a.mcp.approvals) > 0 {
		a.answerApproval(answerDeny)
	}
	for _, q := range a.mcp.hostKeys {
		q.Answer <- false
	}
	a.mcp.hostKeys = nil
	if a.mcp.listener != nil {
		a.mcp.listener.Close()
		a.mcp.listener = nil
	}
}

// mcpCommand is how agents start Finallyshell's MCP server: this
// executable with the mcp argument.
func mcpCommand() string {
	exe, err := os.Executable()
	if err != nil {
		return "finallyshell"
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return exe
}

// quoteArg is path quoted for the shell the user pastes into, when it
// needs it.
func quoteArg(path string) string {
	if !strings.ContainsAny(path, " \t'\"&()") {
		return path
	}
	if runtime.GOOS == "windows" {
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// claudeMCPCommand adds the server to Claude Code.
func claudeMCPCommand(exe string) string {
	return "claude mcp add finallyshell -- " + quoteArg(exe) + " mcp"
}

// codexMCPConfig is the server's entry in Codex's config.toml.
func codexMCPConfig(exe string) string {
	q := strings.ReplaceAll(strings.ReplaceAll(exe, `\`, `\\`), `"`, `\"`)
	return "[mcp_servers.finallyshell]\ncommand = \"" + q + "\"\nargs = [\"mcp\"]"
}

// mcpPage is Options › MCP: the switch that lets coding agents use the
// saved connections, whether the server runs, and how to add it to an
// agent.
func (a *App) mcpPage(c *ui.Context) {
	theme := c.Theme()
	ui.Column(c).Gap(8).Children(func() {
		on := a.settings.MCP
		if ui.Checkbox(c, &on, locales.McpAllow()).Changed() {
			a.changeSettings(func() { a.settings.MCP = on })
			a.applyMCP()
		}
		widgets.Muted(c, locales.McpAllowNote()).FontSize(12).PaddingStart(18)
		if !a.settings.MCP {
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingStart(18).Children(func() {
			switch {
			case a.mcp.listener != nil:
				widgets.StatusDot(c, theme.Success)
				ui.Text(c, locales.McpRunning())
				widgets.Muted(c, a.mcp.listener.Path()).FontSize(12).Selectable()
			default:
				widgets.StatusDot(c, theme.Danger)
				ui.Text(c, mcpErrorText(a.mcp.err)).TextColor(theme.Danger)
			}
		})
	})
	if !a.settings.MCP {
		return
	}
	exe := mcpCommand()
	ui.Column(c).Gap(8).Padding(12, 0, 0, 0).Children(func() {
		ui.Text(c, locales.McpSetup()).Bold()
		mcpSnippet(c, "Claude Code", claudeMCPCommand(exe))
		mcpSnippet(c, locales.McpCodex(), codexMCPConfig(exe))
		widgets.Muted(c, locales.McpOtherAgents(quoteArg(exe)+" mcp")).FontSize(12).Selectable()
	})
	a.mcpAllowedList(c)
}

// mcpSnippet is a labeled command or config to paste, with Copy.
func mcpSnippet(c *ui.Context, label, text string) {
	ui.Column(c).Gap(4).Children(func() {
		widgets.Muted(c, label).FontSize(12)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, text).Font("monospace").FontSize(12).Selectable().Grow(1).MinWidth(0).
				Padding(6, 8).Background(c.Theme().Surface).Radius(6)
			if ui.Button(c, locales.Copy()).Clicked() {
				c.WriteClipboard(text)
			}
		})
	})
}

// mcpErrorText is why the server does not run, for the page.
func mcpErrorText(err error) string {
	switch {
	case err == nil:
		return locales.McpNotRunning()
	case errors.Is(err, agent.ErrRunning):
		return locales.McpOtherCopy()
	}
	return locales.McpError(err.Error())
}

// mcpAllowedList is the page's agents allowed without asking, each with
// Revoke.
func (a *App) mcpAllowedList(c *ui.Context) {
	list := a.mcpAllowances().List()
	ui.Column(c).Gap(6).Padding(12, 0, 0, 0).Children(func() {
		ui.Text(c, locales.McpAllowedAgents()).Bold()
		if len(list) == 0 {
			widgets.Muted(c, locales.McpAllowedNone()).FontSize(12)
			return
		}
		for _, al := range list {
			ui.Row(c.Key(al.Client)).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, al.Client).Width(180)
				when := locales.McpAllowedAlways(al.Since.Local().Format("2006-01-02 15:04"))
				if !al.Always {
					when = locales.McpAllowedUntil(al.Until.Local().Format("15:04"))
				}
				widgets.Muted(c, when).Grow(1)
				if ui.Button(c, locales.McpRevoke()).Label(locales.McpRevoke() + " " + al.Client).Clicked() {
					a.mcpAllowances().Revoke(al.Client)
					a.redraw()
				}
			})
		}
	})
}
