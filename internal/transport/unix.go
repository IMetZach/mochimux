package transport

import (
	"fmt"
	"net"
	"os"
)

// Unix is the default transport. Endpoint is a filesystem path.
type Unix struct{}

type unixListener struct {
	ln   net.Listener
	addr string
}

// Listen binds a Unix domain socket at endpoint and sets mode 0600.
func (Unix) Listen(endpoint string) (Listener, error) {
	ln, err := net.Listen("unix", endpoint)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(endpoint, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(endpoint)
		return nil, fmt.Errorf("chmod socket: %w", err)
	}
	return &unixListener{ln: ln, addr: endpoint}, nil
}

// Dial connects to a Unix domain socket at endpoint.
func (Unix) Dial(endpoint string) (Conn, error) {
	c, err := net.Dial("unix", endpoint)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (l *unixListener) Accept() (Conn, error) {
	c, err := l.ln.Accept()
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (l *unixListener) Close() error {
	err := l.ln.Close()
	_ = os.Remove(l.addr)
	return err
}

func (l *unixListener) Addr() string {
	return l.addr
}
