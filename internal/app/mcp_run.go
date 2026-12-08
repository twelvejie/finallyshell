package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"finallyshell/internal/agent"
	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// approvalTimeout is how long an agent's request waits for the user: no
// answer by then is a no, as for a host key.
const approvalTimeout = 5 * time.Minute

// runOutputLimit is the output a command keeps per host: its end, as
// that is where errors are.
const runOutputLimit = 64 << 10

// approval is an agent's request waiting for the user, shown as a modal
// on the main window, one at a time, in the order they came.
type approval struct {
	req    agent.Request
	answer chan approvalAnswer
}

type approvalAnswer int

const (
	answerDeny approvalAnswer = iota
	answerAllow
	answerHour
	answerAlways
)

// mcpApprover is the app as the agent package's Approver: it queues the
// request for the UI and waits.
type mcpApprover struct{ a *App }

func (m mcpApprover) Approve(ctx context.Context, r agent.Request) error {
	a := m.a
	ap := &approval{req: r, answer: make(chan approvalAnswer, 1)}
	a.post(func() {
		a.mcp.approvals = append(a.mcp.approvals, ap)
		a.plat.FocusWindow(WindowMain)
	})
	remove := func() {
		a.post(func() {
			for i, x := range a.mcp.approvals {
				if x == ap {
					a.mcp.approvals = append(a.mcp.approvals[:i], a.mcp.approvals[i+1:]...)
					break
				}
			}
		})
	}
	timer := time.NewTimer(approvalTimeout)
	defer timer.Stop()
	select {
	case ans := <-ap.answer:
		switch ans {
		case answerHour:
			a.mcp.allow.AllowFor(r.Client, time.Hour)
		case answerAlways:
			a.mcp.allow.AllowAlways(r.Client)
		case answerDeny:
			return agent.ErrDenied
		}
		return nil
	case <-ctx.Done():
		remove()
		return ctx.Err()
	case <-timer.C:
		remove()
		return &agent.ToolError{Message: "the user did not answer in 5 minutes; ask again when they are there"}
	}
}

// answerApproval answers the first request waiting.
func (a *App) answerApproval(ans approvalAnswer) {
	if len(a.mcp.approvals) == 0 {
		return
	}
	ap := a.mcp.approvals[0]
	a.mcp.approvals = a.mcp.approvals[1:]
	ap.answer <- ans
}

// approvalDialog shows the first request waiting, over the main window.
func (a *App) approvalDialog(c *ui.Context) {
	if len(a.mcp.approvals) == 0 {
		return
	}
	ap := a.mcp.approvals[0]
	open := true
	ui.Modal(c.Key(ap), &open, func() { a.approvalView(c, ap) })
	if !open { // Escape or a click outside
		a.answerApproval(answerDeny)
	}
}

func (a *App) approvalView(c *ui.Context, ap *approval) {
	r := ap.req
	theme := c.Theme()
	ui.Column(c).Width(560).Gap(10).Children(func() {
		ui.Text(c, approvalTitle(r)).FontSize(16).Bold()
		if r.Task != "" {
			ui.Column(c).Gap(2).Children(func() {
				widgets.Muted(c, locales.McpApproveTask()).FontSize(12)
				ui.Text(c, r.Task)
			})
		}
		if r.Command != "" {
			ui.Column(c).Gap(2).Children(func() {
				widgets.Muted(c, locales.McpApproveCommand()).FontSize(12)
				cmd := r.Command
				if len(cmd) > 1200 {
					cmd = cmd[:1200] + "…"
				}
				ui.Text(c, cmd).Font("monospace").FontSize(12).Selectable().Wrap().
					Padding(8, 10).Radius(6).Background(colors.note)
			})
		}
		if r.Detail != "" {
			ui.Column(c).Gap(2).Children(func() {
				widgets.Muted(c, locales.McpApproveChanges()).FontSize(12)
				ui.Text(c, r.Detail).Font("monospace").FontSize(12).Selectable().Wrap().
					Padding(8, 10).Radius(6).Background(colors.note)
			})
		}
		ui.Column(c).Gap(2).Children(func() {
			widgets.Muted(c, locales.McpApproveHosts()).FontSize(12)
			var hs []string
			for i, h := range r.Hosts {
				if i == 12 {
					hs = append(hs, locales.McpApproveMoreHosts(len(r.Hosts)-12))
					break
				}
				hs = append(hs, h.Name+" · "+h.User+"@"+hostPort(h.Address, h.Port))
			}
			ui.Text(c, strings.Join(hs, "\n")).Selectable()
		})
		if r.Sudo {
			ui.Text(c, locales.McpApproveSudo()).TextColor(theme.Warning)
		}
		if r.Risky {
			ui.Text(c, locales.McpApproveRemove()).TextColor(theme.Warning)
		}
		widgets.Muted(c, locales.McpApproveNote()).FontSize(12)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, locales.McpDeny()).Clicked() {
				a.answerApproval(answerDeny)
			}
			ui.Spacer(c)
			if ui.Button(c, locales.McpAllowAlways()).Clicked() {
				a.answerApproval(answerAlways)
			}
			if ui.Button(c, locales.McpAllowHour()).Clicked() {
				a.answerApproval(answerHour)
			}
			if ui.PrimaryButton(c, locales.McpAllowOnce()).AutoFocus().Clicked() {
				a.answerApproval(answerAllow)
			}
		})
	})
}

// approvalTitle says what the agent asks for, in the language shown.
func approvalTitle(r agent.Request) string {
	name := ""
	if len(r.Hosts) > 0 {
		name = r.Hosts[0].Name
	}
	switch r.Tool {
	case "run_quick_command":
		return locales.McpApproveQuick(r.Client, len(r.Hosts))
	case "add_host":
		return locales.McpApproveAddHost(r.Client, name)
	case "update_host":
		return locales.McpApproveUpdateHost(r.Client, name)
	case "remove_host":
		return locales.McpApproveRemoveHost(r.Client, name)
	case "start_tunnel":
		return locales.McpApproveStartTunnel(r.Client, name)
	case "stop_tunnel":
		return locales.McpApproveStopTunnel(r.Client, name)
	}
	return locales.McpApproveRun(r.Client, len(r.Hosts))
}

func hostPort(addr string, port int) string {
	if port == 22 || port == 0 {
		return addr
	}
	if strings.Contains(addr, ":") {
		return fmt.Sprintf("[%s]:%d", addr, port)
	}
	return fmt.Sprintf("%s:%d", addr, port)
}

// mcpRun runs command on h for run_command: over an open session's
// connection when there is one, else over one of its own, logged in with
// what the app knows, closed after. It never asks for a password: a host
// whose password the app does not have fails with a message saying to
// connect it once. A host key the app does not know yet is asked about
// in the app, as for a session.
func (a *App) mcpRun(ctx context.Context, h *config.Host, command string) agent.RunResult {
	start := time.Now()
	type prep struct {
		client *ssh.Client
		opts   sshx.Options
		host   config.Host
		err    error
	}
	ch := make(chan prep, 1)
	a.post(func() {
		for _, s := range a.everySession() {
			if s.Host != nil && s.Host.ID == h.ID && s.client != nil {
				ch <- prep{client: s.client}
				return
			}
		}
		a.mcpDialPrep(h, func(opts sshx.Options, err error) {
			ch <- prep{opts: opts, host: *h.Clone(), err: err}
		})
	})
	var p prep
	select {
	case p = <-ch:
	case <-ctx.Done():
		return agent.RunResult{Error: ctx.Err().Error()}
	}
	if p.err != nil {
		return agent.RunResult{Error: p.err.Error(), DurationMS: time.Since(start).Milliseconds()}
	}
	client := p.client
	if client == nil {
		var err error
		client, err = dialCtx(ctx, &p.host, p.opts)
		if err != nil {
			return agent.RunResult{Error: "could not connect: " + describeRunDialError(err), DurationMS: time.Since(start).Milliseconds()}
		}
		defer client.Close()
	}
	r := runOn(ctx, client, command)
	r.DurationMS = time.Since(start).Milliseconds()
	return r
}

// mcpDialPrep gets what dialing h takes, from memory or the credential
// store, without asking, and calls then on the UI thread.
func (a *App) mcpDialPrep(h *config.Host, then func(sshx.Options, error)) {
	// Read what the store has first, then try again.
	if a.readChainSecrets(h, func() { a.mcpDialPrep(h, then) }) {
		return
	}
	if need := a.missingSecret(h); need != nil {
		then(sshx.Options{}, fmt.Errorf("Finallyshell has no saved password for %s: ask the user to connect to it once in Finallyshell with \"Remember password\" on", need.who))
		return
	}
	ask := func(q *sshx.HostKeyQuestion) {
		a.post(func() {
			a.mcp.hostKeys = append(a.mcp.hostKeys, q)
			a.plat.FocusWindow(WindowMain)
		})
	}
	opts, err := a.dialOptions(h, a.passwords[h.ID], ask)
	if err != nil {
		then(opts, err)
		return
	}
	// The keys of the key manager the hosts on the way log in with, from
	// the credential store, as a session reads them (sshkeys.go); and the
	// passphrase of a key file.
	loadKeys, err := a.keyLoader(h)
	if err != nil {
		then(opts, err)
		return
	}
	pass := a.storedPassphrase(h)
	if pass == nil && loadKeys == nil {
		then(opts, nil)
		return
	}
	hc := *h.Clone()
	// Read on a goroutine: the store answers later.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if pass != nil {
			opts.Passphrase = pass(ctx)
		}
		if loadKeys != nil {
			keys, err := loadKeys(ctx)
			if err != nil {
				a.post(func() { then(opts, err) })
				return
			}
			keys.fill(&hc, &opts)
		}
		a.post(func() { then(opts, nil) })
	}()
}

// dialCtx is sshx.Dial, given up when ctx ends.
func dialCtx(ctx context.Context, h *config.Host, opts sshx.Options) (*ssh.Client, error) {
	type res struct {
		c   *ssh.Client
		err error
	}
	ch := make(chan res, 1)
	go func() {
		c, err := sshx.Dial(h, opts)
		ch <- res{c, err}
	}()
	select {
	case r := <-ch:
		return r.c, r.err
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.c != nil {
				r.c.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func describeRunDialError(err error) string {
	switch {
	case errors.Is(err, sshx.ErrHostKeyRejected):
		return "the user did not trust the host's key"
	case errors.Is(err, sshx.ErrHostKeyTimeout):
		return "the host's key was not confirmed by the user in time"
	case errors.Is(err, sshx.ErrNeedPassphrase):
		return "the key's passphrase is not saved in Finallyshell"
	}
	var changed *sshx.HostKeyChangedError
	if errors.As(err, &changed) {
		return "the host's key has changed since it was trusted (" + changed.Fingerprint + "); the user has to check it in Finallyshell"
	}
	return err.Error()
}

// runOn runs command with sh -c on client, its stdout and stderr in one
// stream, of which the last runOutputLimit bytes are kept.
func runOn(ctx context.Context, client *ssh.Client, command string) agent.RunResult {
	s, err := client.NewSession()
	if err != nil {
		return agent.RunResult{Error: "could not open a channel: " + err.Error()}
	}
	defer s.Close()
	out := &tailBuffer{max: runOutputLimit}
	s.Stdout, s.Stderr = out, out
	stop := context.AfterFunc(ctx, func() {
		s.Signal(ssh.SIGTERM)
		s.Close()
	})
	defer stop()
	err = s.Run("sh -c " + shellQuoteArg(command))
	r := agent.RunResult{Output: out.String(), Truncated: out.cut}
	var exit *ssh.ExitError
	switch {
	case ctx.Err() != nil:
		r.Error = ctx.Err().Error()
	case err == nil:
		zero := 0
		r.ExitCode = &zero
	case errors.As(err, &exit) && exit.Signal() == "":
		code := exit.ExitStatus()
		r.ExitCode = &code
	case errors.As(err, &exit):
		r.Error = "killed by signal " + exit.Signal()
	case errors.Is(err, io.EOF), errors.As(err, new(*ssh.ExitMissingError)):
		r.Error = "the connection ended before the command did"
	default:
		r.Error = err.Error()
	}
	return r
}

func shellQuoteArg(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	buf []byte
	max int
	cut bool
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-t.max:]...)
		t.cut = true
	}
	return n, nil
}

func (t *tailBuffer) String() string { return strings.ToValidUTF8(string(t.buf), "\uFFFD") }

// agentHostKeyDialog asks about the host key of a host an agent's command
// connects to, as the session's question does.
func (a *App) agentHostKeyDialog(c *ui.Context) {
	if len(a.mcp.hostKeys) == 0 {
		return
	}
	q := a.mcp.hostKeys[0]
	answer := func(yes bool) {
		q.Answer <- yes
		a.mcp.hostKeys = a.mcp.hostKeys[1:]
	}
	open := true
	ui.Modal(c.Key(q), &open, func() {
		ui.Column(c).Width(460).Gap(10).Children(func() {
			ui.Text(c, locales.HostKeyTitle()).FontSize(16).Bold()
			ui.Text(c, locales.HostKeyBody(q.Host))
			widgets.Muted(c, locales.McpHostKeyForAgent()).FontSize(12)
			ui.Column(c).Gap(4).Padding(8).Radius(6).Background(colors.note).Children(func() {
				widgets.Muted(c, q.KeyType)
				ui.Text(c, q.Fingerprint).Font("monospace").Selectable()
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, locales.Reject()).Clicked() {
					answer(false)
				}
				if ui.PrimaryButton(c, locales.TrustAndConnect()).Clicked() {
					answer(true)
				}
			})
		})
	})
	if !open && len(a.mcp.hostKeys) > 0 && a.mcp.hostKeys[0] == q {
		answer(false)
	}
}
