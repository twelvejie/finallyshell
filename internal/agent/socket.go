package agent

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// SocketName is the socket's file name in the config folder.
const SocketName = "agent.sock"

// SocketPath is where the app listens: the socket in dir, the config
// folder (config.Dir).
func SocketPath(dir string) string { return filepath.Join(dir, SocketName) }

// maxLine is the longest message a client may send: 4 MiB.
const maxLine = 4 << 20

// ErrRunning is a socket another copy of the app already listens on.
var ErrRunning = errors.New("another copy of Finallyshell already serves MCP agents")

// Listener serves a Server on a Unix socket that only the user's own
// processes may use: the file is mode 0600 in the user's config folder,
// and on Linux and macOS each connection's peer must be the same user
// (peer_*.go). Windows has AF_UNIX sockets too (Windows 10 1803 and
// later); there the folder's ACL, the user's own, keeps others out.
type Listener struct {
	path string
	srv  *Server
	ln   net.Listener
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu    sync.Mutex
	conns map[net.Conn]bool
}

// Listen starts serving srv at path. A file left there by a copy that
// quit without removing it is removed; one that still answers is
// ErrRunning.
func Listen(path string, srv *Server) (*Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); err == nil {
		if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
			c.Close()
			return nil, ErrRunning
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := listenPrivate(path)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	l := &Listener{path: path, srv: srv, ln: ln, ctx: ctx, stop: stop, conns: map[net.Conn]bool{}}
	l.wg.Add(1)
	go l.accept()
	return l, nil
}

// listenPrivate listens at path with the file mode 0600 from the start,
// so that no other user can connect between bind and chmod.
func listenPrivate(path string) (net.Listener, error) {
	ln, err := listenUmask(path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	if ul, ok := ln.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(true)
	}
	return ln, nil
}

// Path is the socket's path.
func (l *Listener) Path() string { return l.path }

// Close stops listening, ends every connection and the calls under way,
// removes the socket and waits for its goroutines.
func (l *Listener) Close() error {
	l.stop()
	err := l.ln.Close()
	l.mu.Lock()
	for c := range l.conns {
		c.Close()
	}
	l.mu.Unlock()
	l.wg.Wait()
	os.Remove(l.path) // gone already, unless closing failed
	return err
}

func (l *Listener) accept() {
	defer l.wg.Done()
	for {
		c, err := l.ln.Accept()
		if err != nil {
			if l.ctx.Err() != nil {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return
		}
		if err := checkPeer(c); err != nil {
			c.Close()
			continue
		}
		l.mu.Lock()
		l.conns[c] = true
		l.mu.Unlock()
		l.wg.Add(1)
		go l.serve(c)
	}
}

// serve reads c's messages and answers each on its own goroutine, so that
// a call waiting for the user does not hold up a ping or a list.
func (l *Listener) serve(c net.Conn) {
	defer l.wg.Done()
	ctx, cancel := context.WithCancel(l.ctx)
	var calls sync.WaitGroup
	defer func() {
		cancel()
		calls.Wait()
		c.Close()
		l.mu.Lock()
		delete(l.conns, c)
		l.mu.Unlock()
	}()
	ss := NewSession()
	var wmu sync.Mutex
	write := func(b []byte) {
		wmu.Lock()
		defer wmu.Unlock()
		c.Write(append(b, '\n'))
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		if len(trimSpace(line)) == 0 {
			continue
		}
		calls.Add(1)
		go func() {
			defer calls.Done()
			if reply := l.srv.Handle(ctx, line, ss); reply != nil {
				write(reply)
			}
		}()
	}
	if err := sc.Err(); errors.Is(err, bufio.ErrTooLong) {
		write(encode(response{ID: nullID, Error: &rpcError{codeInvalidRequest, fmt.Sprintf("message longer than %d bytes", maxLine)}}))
	}
}

func trimSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\r') {
		b = b[1:]
	}
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}
