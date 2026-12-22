package transport

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestUnixListenDialEchoClose(t *testing.T) {
	t.Parallel()

	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	endpoint := filepath.Join(dir, "sock")

	ln, err := Unix{}.Listen(endpoint)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	info, err := os.Stat(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %o, want 0600", info.Mode().Perm())
	}

	errc := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			errc <- err
			return
		}
		defer c.Close()
		buf := make([]byte, 4)
		if _, err := io.ReadFull(c, buf); err != nil {
			errc <- err
			return
		}
		_, err = c.Write(buf)
		errc <- err
	}()

	c, err := Unix{}.Dial(endpoint)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != "ping" {
		t.Fatalf("echo = %q, want ping", got)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

func TestTCPDisabledByDefault(t *testing.T) {
	t.Parallel()

	var tcp TCP
	if _, err := tcp.Listen("127.0.0.1:0"); !errors.Is(err, ErrTCPDisabled) {
		t.Fatalf("Listen error = %v, want ErrTCPDisabled", err)
	}
	if _, err := tcp.Dial("127.0.0.1:1"); !errors.Is(err, ErrTCPDisabled) {
		t.Fatalf("Dial error = %v, want ErrTCPDisabled", err)
	}
}

func TestTCPEnabledWithoutAuthFailsClosed(t *testing.T) {
	t.Parallel()

	tcp := TCP{Enabled: true}
	if _, err := tcp.Listen("127.0.0.1:0"); !errors.Is(err, ErrAuthRequired) {
		t.Fatalf("Listen error = %v, want ErrAuthRequired", err)
	}
}

type recordingAuth struct {
	calls atomic.Int32
	err   error
}

func (a *recordingAuth) Authenticate(Conn) error {
	a.calls.Add(1)
	return a.err
}

func TestTCPAuthenticatorInvokedOnAccept(t *testing.T) {
	t.Parallel()

	auth := &recordingAuth{}
	tcp := TCP{Enabled: true, Auth: auth}
	ln, err := tcp.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	errc := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			errc <- err
			return
		}
		_ = c.Close()
		errc <- nil
	}()

	c, err := tcp.Dial(ln.Addr())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	_ = c.Close()
	if err := <-errc; err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if auth.calls.Load() != 1 {
		t.Fatalf("Authenticate calls = %d, want 1", auth.calls.Load())
	}
}

func TestTCPRejectAllClosesConnection(t *testing.T) {
	t.Parallel()

	tcp := TCP{Enabled: true, Auth: RejectAll{}}
	ln, err := tcp.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	errc := make(chan error, 1)
	go func() {
		_, err := ln.Accept()
		errc <- err
	}()

	c, err := tcp.Dial(ln.Addr())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()

	if err := <-errc; err == nil {
		t.Fatal("Accept succeeded, want authentication failure")
	}
}
