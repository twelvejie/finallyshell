//go:build darwin

package agent

import (
	"net"
	"os"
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
