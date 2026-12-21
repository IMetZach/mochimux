// Package transport defines a small, carrier-agnostic connection API.
// Unix domain sockets are the default. TCP is compiled in but disabled
// unless an explicit opt-in and authenticator are provided.
package transport

import (
	"errors"
	"io"
)

// Conn is a bidirectional byte-stream connection. Framing lives in protocol.
type Conn interface {
	io.ReadWriteCloser
}

// Listener accepts inbound connections.
type Listener interface {
	Accept() (Conn, error)
	Close() error
	Addr() string
}

// Transport listens and dials endpoints. Endpoint format is carrier-specific
// (a filesystem path for Unix, host:port for TCP).
type Transport interface {
	Listen(endpoint string) (Listener, error)
	Dial(endpoint string) (Conn, error)
}

// Authenticator is invoked on every accepted TCP connection before any
// protocol message other than the auth handshake is processed.
type Authenticator interface {
	Authenticate(conn Conn) error
}

// RejectAll is the v1 TCP default: no anonymous attach.
type RejectAll struct{}

// Authenticate always fails.
func (RejectAll) Authenticate(Conn) error {
	return errors.New("transport: TCP authentication rejected")
}

var (
	// ErrTCPDisabled is returned when TCP Listen/Dial is attempted without opt-in.
	ErrTCPDisabled = errors.New("transport: TCP transport is disabled")
	// ErrAuthRequired is returned when TCP is enabled without an authenticator.
	ErrAuthRequired = errors.New("transport: TCP requires authentication")
)
