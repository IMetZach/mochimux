package transport

import (
	"net"
)

// TCP is the remote transport. It fails closed unless Enabled is set and
// Auth is non-nil. v1 never enables this from the CLI.
type TCP struct {
	Enabled bool
	Auth    Authenticator
}

type tcpListener struct {
	ln   net.Listener
	auth Authenticator
}

// Listen binds a TCP socket only when TCP is explicitly enabled and an
// authenticator is configured.
func (t TCP) Listen(endpoint string) (Listener, error) {
	if !t.Enabled {
		return nil, ErrTCPDisabled
	}
	if t.Auth == nil {
		return nil, ErrAuthRequired
	}
	ln, err := net.Listen("tcp", endpoint)
	if err != nil {
		return nil, err
	}
	return &tcpListener{ln: ln, auth: t.Auth}, nil
}

// Dial connects over TCP only when TCP is explicitly enabled.
func (t TCP) Dial(endpoint string) (Conn, error) {
	if !t.Enabled {
		return nil, ErrTCPDisabled
	}
	c, err := net.Dial("tcp", endpoint)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (l *tcpListener) Accept() (Conn, error) {
	c, err := l.ln.Accept()
	if err != nil {
		return nil, err
	}
	if err := l.auth.Authenticate(c); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func (l *tcpListener) Close() error {
	return l.ln.Close()
}

func (l *tcpListener) Addr() string {
	return l.ln.Addr().String()
}
