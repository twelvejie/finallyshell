//go:build unix

package agent

import (
	"net"
	"sync"
	"syscall"
)

// umaskMu keeps two listens from interleaving their umask changes. The
// umask is the process's: a file another goroutine creates in the same
// instant gets 0600 too, which is only stricter.
var umaskMu sync.Mutex

// listenUmask binds path with umask 0177, so the socket is 0600 from
// the start.
func listenUmask(path string) (net.Listener, error) {
	umaskMu.Lock()
	defer umaskMu.Unlock()
	old := syscall.Umask(0o177)
	defer syscall.Umask(old)
	return net.Listen("unix", path)
}
