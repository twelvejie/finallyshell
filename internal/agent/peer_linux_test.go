//go:build linux

package agent

import (
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The peer check sees this process's own user.
func TestPeerUID(t *testing.T) {
	path := SocketPath(shortDir(t))
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := net.Dial("unix", path)
		if err == nil {
			defer c.Close()
			c.Read(make([]byte, 1))
		}
	}()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	uid, err := peerUID(c)
	if err != nil || uid != os.Getuid() {
		t.Errorf("peer uid %d, %v; want %d", uid, err, os.Getuid())
	}
	if err := checkPeer(c); err != nil {
		t.Errorf("own user refused: %v", err)
	}
}

// As root, a connection from another user (nobody) is closed unanswered.
func TestOtherUserRefused(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root to connect as another user")
	}
	su, err := exec.LookPath("setpriv")
	if err != nil {
		t.Skip("needs setpriv")
	}
	dir := shortDir(t)
	os.Chmod(dir, 0o777)
	path := SocketPath(dir)
	l, err := Listen(path, NewServer(""))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	os.Chmod(path, 0o666) // let nobody reach it, to prove the peer check
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	script := `import socket,sys
s=socket.socket(socket.AF_UNIX);s.connect(sys.argv[1])
s.sendall(b'{"jsonrpc":"2.0","id":1,"method":"ping"}\n');print(repr(s.recv(100)))`
	out, err := exec.Command(su, "--reuid=65534", "--regid=65534", "--clear-groups", py, "-c", script, path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !strings.Contains(string(out), "b''") {
		t.Errorf("another user got %s", out)
	}
}
