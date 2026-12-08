package app

import (
	"context"
	"errors"

	"finallyshell/internal/config"
	"finallyshell/internal/monitor"
	"finallyshell/internal/sshx"

	"golang.org/x/crypto/ssh"
)

// mcpStats reads h's stats for get_metrics: those of a session open to
// it whose monitor has readings, else a sample over the session's
// connection, or over one of its own, made as run_command makes them and
// closed after.
func (a *App) mcpStats(ctx context.Context, h *config.Host) (monitor.Stats, string, error) {
	type prep struct {
		stats  monitor.Stats
		live   bool
		client *ssh.Client
		opts   sshx.Options
		host   config.Host
		err    error
	}
	ch := make(chan prep, 1)
	a.post(func() {
		for _, s := range a.everySession() {
			if s.Host == nil || s.Host.ID != h.ID || s.client == nil {
				continue
			}
			if s.stats.OK {
				ch <- prep{stats: s.stats, live: true}
			} else {
				ch <- prep{client: s.client}
			}
			return
		}
		a.mcpDialPrep(h, func(opts sshx.Options, err error) {
			ch <- prep{opts: opts, host: *h.Clone(), err: err}
		})
	})
	var p prep
	select {
	case p = <-ch:
	case <-ctx.Done():
		return monitor.Stats{}, "", ctx.Err()
	}
	switch {
	case p.err != nil:
		return monitor.Stats{}, "", p.err
	case p.live:
		return p.stats, "session", nil
	}
	client := p.client
	if client == nil {
		var err error
		client, err = dialCtx(ctx, &p.host, p.opts)
		if err != nil {
			return monitor.Stats{}, "", errors.New("could not connect: " + describeRunDialError(err))
		}
		defer client.Close()
	}
	st, err := monitor.Sample(ctx, client)
	return st, "sample", err
}
