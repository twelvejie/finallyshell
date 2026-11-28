//go:build windows

package agent

import "net"

// listenUmask binds path. Windows has no umask: the socket file takes the
// ACL of the folder it is in, the user's config folder, which other users
// cannot open.
func listenUmask(path string) (net.Listener, error) { return net.Listen("unix", path) }

// checkPeer accepts every connection: on Windows the socket's ACL is what
// keeps other users out, and AF_UNIX has no peer credentials there.
func checkPeer(net.Conn) error { return nil }
