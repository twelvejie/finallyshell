package app

import (
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func (a *App) dialogs(c *ui.Context) {
	ui.Modal(c, &a.pwOpen, func() { a.passwordView(c) })
	a.passwordCancelled()
	if s := a.pendingHostKey(); s != nil {
		open := true
		ui.Modal(c, &open, func() { a.hostKeyView(c, s) })
		if !open && s.hostKeyQ != nil { // Escape or a click outside
			s.hostKeyQ.Answer <- false
			s.hostKeyQ = nil
		}
	}
	a.panelDialogs(c)
	// The Connections page's names and questions (conntree.go).
	a.managerPromptView(c, &a.connTree)
	a.managerQuestionView(c, &a.connTree)
}

// panelDialogs are the dialogs the bottom panel raises, in the window
// that shows the panel of their session: the main window, or the
// session's panel window (paneltab.go).
func (a *App) panelDialogs(c *ui.Context) {
	if d := a.fileDlg; d != nil && a.dialogHere(d.sess) {
		open := true
		ui.Modal(c, &open, func() { a.fileDialogView(c, d) })
		// Closed, or its session is gone.
		if !open || d.sess.sftp == nil {
			a.closeFileDialog(d)
		}
	}
	if q := a.replace; q != nil {
		if q.sess.sftp == nil {
			a.declineReplace(q)
		} else if a.dialogHere(q.sess) {
			open := true
			ui.Modal(c, &open, func() { a.replaceView(c, q) })
			if !open {
				a.declineReplace(q)
			}
		}
	}
	// Agents' requests and their connections' host keys (mcp_run.go), in
	// the first main window only, the one FocusWindow(WindowMain) brings
	// up: every main window builds these dialogs.
	if a.mainWin == a.wins[0] {
		a.approvalDialog(c)
		a.agentHostKeyDialog(c)
	}
	a.moveReportDialog(c)
	a.signalDialogs(c)
	a.sendAskDialog(c)
	a.traceDialogs(c)
}

func (a *App) passwordView(c *ui.Context) {
	need := a.pwNeed
	if need == nil {
		return
	}
	ui.Column(c).Width(380).Gap(12).Children(func() {
		ui.Text(c, need.title()).FontSize(16).Bold()
		ui.Column(c).Gap(2).Children(func() {
			widgets.Muted(c, need.who)
			if need.detail != "" {
				widgets.Muted(c, need.detail).FontSize(12)
			}
			if need.via != "" {
				widgets.Muted(c, locales.PasswordOnTheWay(need.via)).FontSize(12)
			}
		})
		if a.pwErr != nil {
			ui.Text(c, describeError(a.pwErr)).TextColor(theme.Danger)
		}
		submit := ui.TextInput(c, &a.pwText).Password().AutoFocus().Submitted()
		ui.Column(c).Gap(4).Children(func() {
			a.rememberBox(c, &a.pwRemember, need.passphrase)
			widgets.Muted(c, a.rememberNote(a.pwRemember)).FontSize(12)
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, locales.Cancel()).Clicked() {
				a.pwOpen = false
			}
			if ui.PrimaryButton(c, locales.Connect()).Clicked() {
				submit = true
			}
		})
		if submit {
			a.passwordEntered()
		}
	})
}

func (a *App) pendingHostKey() *Session {
	for _, s := range a.sessions {
		if s.hostKeyQ != nil {
			return s
		}
	}
	return nil
}

func (a *App) hostKeyView(c *ui.Context, s *Session) {
	q := s.hostKeyQ
	ui.Column(c).Width(460).Gap(10).Children(func() {
		ui.Text(c, locales.HostKeyTitle()).FontSize(16).Bold()
		ui.Text(c, locales.HostKeyBody(q.Host))
		ui.Column(c).Gap(4).Padding(8).Radius(6).Background(colors.note).Children(func() {
			widgets.Muted(c, q.KeyType)
			ui.Text(c, q.Fingerprint).Font("monospace").Selectable()
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, locales.Reject()).Clicked() {
				q.Answer <- false
				s.hostKeyQ = nil
			}
			if ui.PrimaryButton(c, locales.TrustAndConnect()).Clicked() {
				q.Answer <- true
				s.hostKeyQ = nil
			}
		})
	})
}

func (a *App) replaceView(c *ui.Context, q *replaceQuestion) {
	ui.Column(c).Width(420).Gap(12).Children(func() {
		ui.Text(c, locales.ReplaceTitle()).FontSize(16).Bold()
		ui.Text(c, locales.ReplaceBody(q.count, q.dir))
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, locales.Cancel()).Clicked() {
				a.declineReplace(q)
			}
			if ui.PrimaryButton(c, locales.Replace()).Clicked() {
				a.replace = nil
				q.yes()
			}
		})
	})
}

func (a *App) askReplace(q *replaceQuestion) {
	if a.replace != nil {
		a.declineReplace(a.replace)
	}
	a.replace = q
}

// declineReplace closes the question q without replacing anything.
func (a *App) declineReplace(q *replaceQuestion) {
	if a.replace != q {
		return
	}
	a.replace = nil
	if q.no != nil {
		q.no()
	}
}
