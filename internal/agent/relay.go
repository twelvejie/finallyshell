package agent

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
)

// ErrNotRunning is the relay finding no app to talk to: Finallyshell is
// not open, or its MCP server is off.
var ErrNotRunning = errors.New("Finallyshell is not running, or \"Allow coding agents\" is off in Options › MCP")

// Relay is `finallyshell mcp`: it passes the lines of in to the app at
// path and the app's replies to out, until in ends or the app goes away.
// When there is no app, it answers every request with an error naming
// ErrNotRunning, so that the agent shows the user why, and returns
// ErrNotRunning when in ends.
func Relay(ctx context.Context, path string, in io.Reader, out io.Writer) error {
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		answerAll(in, out)
		return ErrNotRunning
	}
	defer c.Close()
	var wg sync.WaitGroup
	wg.Add(1)
	done := make(chan error, 1)
	go func() { // app → agent
		defer wg.Done()
		_, err := io.Copy(out, c)
		done <- err
	}()
	go func() { // agent → app, then half-close so the app sees the end
		io.Copy(c, in)
		if uc, ok := c.(*net.UnixConn); ok {
			uc.CloseWrite()
		}
	}()
	select {
	case err = <-done: // the app closed, or quit
	case <-ctx.Done():
		c.Close()
		wg.Wait()
		return ctx.Err()
	}
	return err
}

// answerAll replies to each request of in with an error: the app is not
// there. Notifications get no reply.
func answerAll(in io.Reader, out io.Writer) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	for sc.Scan() {
		var req request
		if decodeRequest(sc.Bytes(), &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		fmt.Fprintf(out, "%s\n", encode(response{ID: req.ID, Error: &rpcError{codeInternalError, ErrNotRunning.Error()}}))
	}
}

// RelayStdio is Relay on the process's stdin and stdout, for main.
func RelayStdio(path string) error {
	err := Relay(context.Background(), path, os.Stdin, os.Stdout)
	if errors.Is(err, ErrNotRunning) {
		fmt.Fprintln(os.Stderr, "finallyshell mcp:", err)
	}
	return err
}
