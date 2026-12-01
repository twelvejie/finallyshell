package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// agentsUI is the Agents tab's state: the entry chosen in its list, by
// its ID, and the list's.
type agentsUI struct {
	chosen string
	row    int
	list   ui.ListState
}

// activityLog is the coding agents' activity log, opened the first time
// it is needed, in the config folder. It redraws the windows when an
// entry is added, from any goroutine.
func (a *App) activityLog() *agent.ActivityLog {
	if a.mcp.activity == nil {
		a.mcp.activity = agent.OpenActivityLog(filepath.Join(config.Dir(), agent.ActivityFileName), deviceName())
		a.mcp.activity.OnChange(func() { a.post(func() {}) })
	}
	return a.mcp.activity
}

// agentsPanel is the Agents tab: what coding agents did on the active
// session's host, newest first, the chosen entry's steps beside it.
func (a *App) agentsPanel(c *ui.Context) {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		return
	}
	if s.isLocal() {
		localUnavailable(c)
		return
	}
	entries := a.activityLog().For(s.Host.ID, 0)
	st := &a.agentsTab
	ui.Column(c.Key("agents-" + s.Host.ID)).Grow(1).MinHeight(0).Children(func() {
		if len(entries) == 0 {
			ui.Column(c).Padding(12).Gap(6).Children(func() {
				widgets.Muted(c, locales.AgentsNone())
				if !a.settings.MCP {
					widgets.Muted(c, locales.AgentsMCPOff()).FontSize(12)
				}
			})
			return
		}
		// The chosen entry stays chosen as new ones come in above it.
		st.row = 0
		for i, e := range entries {
			if e.ID == st.chosen {
				st.row = i
			}
		}
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			st.list.Selected = &st.row
			st.list.Key = func(i int) any { return entries[i].ID }
			st.list.Label = func(i int) string { return activityTitle(entries[i]) }
			ui.List(c, &st.list, len(entries), func(i int) {
				e := entries[i]
				ui.Column(c).Gap(2).Padding(6, 10).Children(func() {
					ui.Text(c, activityTitle(e)).Bold().MaxLines(1)
					widgets.Muted(c, activityLine(e)).FontSize(12).MaxLines(1)
				})
			}).Width(300).MinHeight(0).BorderWidth(0, 1, 0, 0).BorderColor(colors.line)
			st.row = max(0, min(st.row, len(entries)-1))
			st.chosen = entries[st.row].ID
			ui.Scroll(c).Grow(1).MinHeight(0).MinWidth(0).Children(func() { a.activityDetail(c, entries[st.row]) })
		})
	})
}

// activityTitle is an entry's task, else its first step's summary.
func activityTitle(e agent.Activity) string {
	if e.Task != "" {
		return e.Task
	}
	if len(e.Steps) > 0 {
		return strings.SplitN(e.Steps[0].Summary, "\n", 2)[0]
	}
	return e.ID
}

// activityLine is who did it, where and when.
func activityLine(e agent.Activity) string {
	return locales.AgentsLine(e.Client, e.Device, e.Date.Local().Format("2006-01-02 15:04"), len(e.Steps))
}

func (a *App) activityDetail(c *ui.Context, e agent.Activity) {
	ui.Column(c).Gap(10).Padding(10, 12).Children(func() {
		ui.Text(c, activityTitle(e)).FontSize(15).Bold()
		widgets.Muted(c, activityLine(e)).FontSize(12)
		if len(e.HostNames) > 1 {
			widgets.Muted(c, locales.AgentsHosts(strings.Join(e.HostNames, ", "))).FontSize(12)
		}
		for i, st := range e.Steps {
			ui.Column(c.Key(i)).Gap(4).Padding(8, 10).Radius(6).Background(colors.note).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, stepToolLabel(st.Tool)).Bold()
					widgets.Muted(c, st.Date.Local().Format("15:04:05")).FontSize(12)
					ui.Spacer(c)
					ui.Text(c, st.Outcome).FontSize(12).TextColor(outcomeColor(st.Outcome))
				})
				ui.Text(c, st.Summary).Wrap().Selectable()
				for _, cmd := range st.Commands {
					ui.Text(c, cmd).Font("monospace").FontSize(12).Wrap().Selectable()
				}
				for _, r := range st.Results {
					if r.Output == "" {
						continue
					}
					code := "-"
					if r.ExitCode != nil {
						code = fmt.Sprint(*r.ExitCode)
					}
					widgets.Muted(c, locales.AgentsOutput(r.Host, code)).FontSize(12)
					ui.Text(c, strings.TrimRight(r.Output, "\n")).Font("monospace").FontSize(11).Wrap().Selectable()
				}
			})
		}
	})
}

// stepToolLabel is how the tab names a step's tool.
func stepToolLabel(tool string) string {
	if tool == "report" {
		return locales.AgentsReported()
	}
	return tool
}

func outcomeColor(outcome string) ui.Color {
	if outcome == "ok" || outcome == "listening" || outcome == "stopped" ||
		strings.HasPrefix(outcome, "exit 0 on ") && !strings.Contains(outcome, ",") {
		return theme.Success
	}
	return theme.Danger
}
