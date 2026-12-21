package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
)

func TestRoundTripEveryPhase01Message(t *testing.T) {
	t.Parallel()

	msgs := []Message{
		Hello{Version: Version, Rows: 24, Cols: 80, Term: "xterm-256color", PID: 42, Mode: ModeAttach, Session: "0"},
		HelloOK{Version: Version, SessionID: "0", Session: "0"},
		HelloReject{Reason: "version mismatch"},
		Input{Data: []byte("echo hello\n")},
		Key{Name: "C-a"},
		Key{Name: "Left"},
		Resize{Rows: 40, Cols: 120},
		Output{Data: []byte("hello\r\n")},
		Output{Data: []byte("pane\r\n"), Pane: "%0"},
		Layout{
			Session:     "0",
			WindowIndex: 0,
			WindowName:  "sh",
			Cols:        80,
			Rows:        23,
			ClientCols:  80,
			ClientRows:  24,
			ActivePane:  "%0",
			Panes:       []LayoutPane{{ID: "%0", W: 80, H: 23, Active: true}},
		},
		SessionList{Sessions: []SessionInfo{{Name: "0", Windows: 1, Panes: 1}}},
		FrameFull{Cols: 2, Rows: 1, Cells: []Cell{{Rune: 'A', Width: 1}, {Rune: 'B', Width: 1}}},
		FrameDiff{Cols: 2, Rows: 1, Cells: []DiffCell{{X: 1, Y: 0, Cell: Cell{Rune: 'Z', Width: 1}}}},
		Cursor{X: 3, Y: 4, Visible: true},
		Clipboard{Text: "hi"},
		Command{Name: "detach-client", Args: []string{"-t", "0"}},
		CommandResult{OK: true, Text: "0: 1 panes"},
		CommandResult{OK: false, Error: "no such session"},
		Detach{Reason: "client request"},
		Exit{Reason: "shell exited"},
		Error{Message: "bad frame"},
	}

	for _, msg := range msgs {
		msg := msg
		t.Run(string(msg.MsgType()), func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			if err := Write(&buf, msg); err != nil {
				t.Fatalf("Write: %v", err)
			}
			got, err := Read(&buf)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if got.MsgType() != msg.MsgType() {
				t.Fatalf("type = %s, want %s", got.MsgType(), msg.MsgType())
			}
			want, err := Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			gotBytes, err := Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotBytes, want) {
				t.Fatalf("round-trip mismatch:\n got %s\nwant %s", gotBytes, want)
			}
		})
	}
}

func TestOversizeFrameRejected(t *testing.T) {
	t.Parallel()

	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(MaxPayload+1))
	_, err := ReadFrame(bytes.NewReader(hdr[:]))
	if !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("ReadFrame error = %v, want ErrPayloadTooLarge", err)
	}

	err = WriteFrame(io.Discard, make([]byte, MaxPayload+1))
	if !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("WriteFrame error = %v, want ErrPayloadTooLarge", err)
	}
}

func TestUnknownTypeRejected(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"type":"not-a-real-type","body":{}}`)
	_, err := Unmarshal(payload)
	if !errors.Is(err, ErrUnknownType) {
		t.Fatalf("error = %v, want ErrUnknownType", err)
	}

	for _, reserved := range []Type{TypeNotify, TypeCopyMode} {
		payload := []byte(`{"type":"` + string(reserved) + `","body":{}}`)
		_, err := Unmarshal(payload)
		if !errors.Is(err, ErrUnknownType) {
			t.Fatalf("reserved type %s: error = %v, want ErrUnknownType", reserved, err)
		}
	}
}

func TestHandshakeOverNetPipe(t *testing.T) {
	t.Parallel()

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	errc := make(chan error, 1)
	go func() {
		msg, err := Read(server)
		if err != nil {
			errc <- err
			return
		}
		hello, ok := msg.(Hello)
		if !ok {
			errc <- errors.New("expected Hello")
			return
		}
		if hello.Version != Version {
			errc <- Write(server, HelloReject{Reason: "version mismatch"})
			return
		}
		if err := Write(server, HelloOK{Version: Version, SessionID: "0", Session: "0"}); err != nil {
			errc <- err
			return
		}
		msg, err = Read(server)
		if err != nil {
			errc <- err
			return
		}
		cmd, ok := msg.(Command)
		if !ok || cmd.Name != "detach-client" {
			errc <- errors.New("expected detach-client")
			return
		}
		if err := Write(server, CommandResult{OK: true}); err != nil {
			errc <- err
			return
		}
		errc <- Write(server, Detach{Reason: "client request"})
	}()

	if err := Write(client, Hello{Version: Version, Rows: 24, Cols: 80, Term: "screen", PID: 1, Mode: ModeAttach}); err != nil {
		t.Fatal(err)
	}
	msg, err := Read(client)
	if err != nil {
		t.Fatal(err)
	}
	ok, isOK := msg.(HelloOK)
	if !isOK {
		t.Fatalf("got %T, want HelloOK", msg)
	}
	if ok.Session != "0" {
		t.Fatalf("session = %q, want 0", ok.Session)
	}
	if err := Write(client, Command{Name: "detach-client"}); err != nil {
		t.Fatal(err)
	}
	msg, err = Read(client)
	if err != nil {
		t.Fatal(err)
	}
	if _, isResult := msg.(CommandResult); !isResult {
		t.Fatalf("got %T, want CommandResult", msg)
	}
	msg, err = Read(client)
	if err != nil {
		t.Fatal(err)
	}
	if _, isDetach := msg.(Detach); !isDetach {
		t.Fatalf("got %T, want Detach", msg)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeRejectsMismatchedVersion(t *testing.T) {
	t.Parallel()

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	go func() {
		msg, err := Read(server)
		if err != nil {
			return
		}
		hello := msg.(Hello)
		if hello.Version != Version {
			_ = Write(server, HelloReject{Reason: "unsupported protocol version"})
			return
		}
		_ = Write(server, HelloOK{Version: Version, Session: "0"})
	}()

	if err := Write(client, Hello{Version: Version + 1, Mode: ModeAttach}); err != nil {
		t.Fatal(err)
	}
	msg, err := Read(client)
	if err != nil {
		t.Fatal(err)
	}
	rej, ok := msg.(HelloReject)
	if !ok {
		t.Fatalf("got %T, want HelloReject", msg)
	}
	if rej.Reason == "" {
		t.Fatal("expected a reject reason")
	}
}
