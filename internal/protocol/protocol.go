// Package protocol implements the transport-agnostic, length-prefixed
// client↔server framing used by MochiMux. Frames are a 4-byte big-endian
// length followed by a JSON payload. The same frames run on Unix sockets,
// net.Pipe in tests, and (later) TCP.
package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Version is the protocol handshake version. A mismatch is rejected.
const Version = 1

// MaxPayload is the largest allowed frame body. Larger frames close the connection.
// A full 500×200 cell grid with styles stays well under this cap when encoded
// as JSON (on the order of a few megabytes).
const MaxPayload = 16 << 20

// Type is a closed set of message type names. Later phases add values here
// without changing the length-prefix framing.
type Type string

const (
	TypeHello         Type = "hello"
	TypeHelloOK       Type = "hello_ok"
	TypeHelloReject   Type = "hello_reject"
	TypeInput         Type = "input"
	TypeResize        Type = "resize"
	TypeOutput        Type = "output"
	TypeCommand       Type = "command"
	TypeCommandResult Type = "command_result"
	TypeDetach        Type = "detach"
	TypeExit          Type = "exit"
	TypeError         Type = "error"
	TypeLayout        Type = "layout"
	TypeSessionList   Type = "session_list"
	TypeFrameFull     Type = "frame_full"
	TypeFrameDiff     Type = "frame_diff"
	TypeCursor        Type = "cursor"
	TypeKey           Type = "key"

	// TypeNotify and TypeCopyMode stay reserved. v1 copy mode is painted by
	// the server into frames, so CopyMode is not emitted or accepted.
	TypeNotify    Type = "notify"
	TypeCopyMode  Type = "copy_mode"
	TypeClipboard Type = "clipboard"
)

// Hello modes.
const (
	ModeAttach  = "attach"
	ModeControl = "control"
)

var (
	// ErrPayloadTooLarge is returned when a frame length exceeds MaxPayload.
	ErrPayloadTooLarge = errors.New("protocol: payload exceeds maximum size")
	// ErrUnknownType is returned for a message type that is not in the v1 set.
	ErrUnknownType = errors.New("protocol: unknown message type")
)

// Message is a protocol payload with a stable type name.
type Message interface {
	MsgType() Type
}

// Hello is sent by the client to start a handshake.
type Hello struct {
	Version int    `json:"version"`
	Rows    uint16 `json:"rows"`
	Cols    uint16 `json:"cols"`
	Term    string `json:"term"`
	PID     int    `json:"pid"`
	Mode    string `json:"mode,omitempty"`
	Session string `json:"session,omitempty"`
}

func (Hello) MsgType() Type { return TypeHello }

// HelloOK is the server's successful handshake reply.
type HelloOK struct {
	Version   int    `json:"version"`
	SessionID string `json:"session_id"`
	Session   string `json:"session"`
}

func (HelloOK) MsgType() Type { return TypeHelloOK }

// HelloReject is the server's failed handshake reply.
type HelloReject struct {
	Reason string `json:"reason"`
}

func (HelloReject) MsgType() Type { return TypeHelloReject }

// Input carries raw bytes from the client tty.
type Input struct {
	Data []byte `json:"data"`
}

func (Input) MsgType() Type { return TypeInput }

// Key is a structured keypress from the client. The server owns prefix
// state; sending Key keeps C-a unambiguous.
type Key struct {
	Name string `json:"name"`
}

func (Key) MsgType() Type { return TypeKey }

// Resize reports the client terminal size.
type Resize struct {
	Rows uint16 `json:"rows"`
	Cols uint16 `json:"cols"`
}

func (Resize) MsgType() Type { return TypeResize }

// Output carries bytes for the client display. Phase 01 forwarded pty output;
// Phase 02 tagged the originating pane. Phase 03 attach uses FrameFull,
// FrameDiff, and Cursor instead. Output remains as a debug channel.
type Output struct {
	Data []byte `json:"data"`
	Pane string `json:"pane,omitempty"`
}

func (Output) MsgType() Type { return TypeOutput }

// Command is a named multiplexer command.
type Command struct {
	Name string   `json:"name"`
	Args []string `json:"args,omitempty"`
}

func (Command) MsgType() Type { return TypeCommand }

// CommandResult is the server's reply to a Command.
type CommandResult struct {
	OK    bool   `json:"ok"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

func (CommandResult) MsgType() Type { return TypeCommandResult }

// Detach tells the client to restore the tty and exit. The session stays alive.
type Detach struct {
	Reason string `json:"reason,omitempty"`
}

func (Detach) MsgType() Type { return TypeDetach }

// Exit tells the client that the session or server is gone.
type Exit struct {
	Reason string `json:"reason,omitempty"`
}

func (Exit) MsgType() Type { return TypeExit }

// Error is a protocol or request error.
type Error struct {
	Message string `json:"message"`
}

func (Error) MsgType() Type { return TypeError }

// LayoutPane is one visible pane rectangle in a Layout message.
type LayoutPane struct {
	ID     string `json:"id"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	W      int    `json:"w"`
	H      int    `json:"h"`
	Active bool   `json:"active,omitempty"`
	Title  string `json:"title,omitempty"`
	Dead   bool   `json:"dead,omitempty"`
}

// Layout is the current window tree as computed by the server. The client
// does not calculate splits. Cols/Rows are the session content size.
type Layout struct {
	Session     string       `json:"session"`
	WindowIndex int          `json:"window_index"`
	WindowName  string       `json:"window_name,omitempty"`
	Cols        int          `json:"cols"`
	Rows        int          `json:"rows"`
	ClientCols  int          `json:"client_cols"`
	ClientRows  int          `json:"client_rows"`
	ActivePane  string       `json:"active_pane"`
	Zoomed      bool         `json:"zoomed,omitempty"`
	Panes       []LayoutPane `json:"panes"`
}

func (Layout) MsgType() Type { return TypeLayout }

// SessionInfo is one row of a SessionList.
type SessionInfo struct {
	Name     string `json:"name"`
	Windows  int    `json:"windows"`
	Panes    int    `json:"panes"`
	Attached int    `json:"attached"`
}

// SessionList is the structured reply to list-sessions. CommandResult.Text
// still carries a printable listing for the CLI.
type SessionList struct {
	Sessions []SessionInfo `json:"sessions"`
}

func (SessionList) MsgType() Type { return TypeSessionList }

// Color is a Daifuku-compatible foreground or background.
type Color struct {
	Kind  uint8 `json:"k,omitempty"`
	Index uint8 `json:"i,omitempty"`
	R     uint8 `json:"r,omitempty"`
	G     uint8 `json:"g,omitempty"`
	B     uint8 `json:"b,omitempty"`
}

// Cell is one grid position in a frame. Width 0 is a wide-glyph continuation.
type Cell struct {
	Text      string `json:"t,omitempty"`
	Rune      rune   `json:"c,omitempty"`
	Width     int    `json:"w"`
	Attr      uint16 `json:"a,omitempty"`
	Underline uint8  `json:"u,omitempty"`
	FG        Color  `json:"fg,omitempty"`
	BG        Color  `json:"bg,omitempty"`
}

// FrameFull is a complete cell grid. Sent on attach, resize, and reattach.
type FrameFull struct {
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
	Cells []Cell `json:"cells"`
}

func (FrameFull) MsgType() Type { return TypeFrameFull }

// DiffCell is one changed cell in a FrameDiff.
type DiffCell struct {
	X    int  `json:"x"`
	Y    int  `json:"y"`
	Cell Cell `json:"cell"`
}

// FrameDiff carries only the cells that changed since the last frame.
type FrameDiff struct {
	Cols  int        `json:"cols"`
	Rows  int        `json:"rows"`
	Cells []DiffCell `json:"cells"`
}

func (FrameDiff) MsgType() Type { return TypeFrameDiff }

// Cursor parks the hardware cursor on the client.
type Cursor struct {
	X       int  `json:"x"`
	Y       int  `json:"y"`
	Visible bool `json:"visible"`
}

func (Cursor) MsgType() Type { return TypeCursor }

// Clipboard asks the client to write OSC 52 to its outer tty. Text is the
// raw clipboard payload. The client encodes it; an oversize payload is not sent.
type Clipboard struct {
	Text string `json:"text"`
}

func (Clipboard) MsgType() Type { return TypeClipboard }

// FormatSessionList renders a printable listing for the CLI.
func FormatSessionList(list SessionList) string {
	if len(list.Sessions) == 0 {
		return ""
	}
	out := ""
	for i, sess := range list.Sessions {
		if i > 0 {
			out += "\n"
		}
		out += fmt.Sprintf("%s: %d windows, %d panes", sess.Name, sess.Windows, sess.Panes)
	}
	return out
}

type envelope struct {
	Type Type            `json:"type"`
	Body json.RawMessage `json:"body,omitempty"`
}

// WriteFrame writes a length-prefixed payload.
func WriteFrame(w io.Writer, payload []byte) error {
	if len(payload) > MaxPayload {
		return ErrPayloadTooLarge
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

// ReadFrame reads a length-prefixed payload. A length above MaxPayload
// returns ErrPayloadTooLarge; the caller should close the connection.
func ReadFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxPayload {
		return nil, ErrPayloadTooLarge
	}
	if n == 0 {
		return []byte{}, nil
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// Marshal encodes a message as a JSON envelope.
func Marshal(msg Message) ([]byte, error) {
	if msg == nil {
		return nil, errors.New("protocol: nil message")
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{Type: msg.MsgType(), Body: body})
}

// Unmarshal decodes a JSON envelope into a typed message.
func Unmarshal(payload []byte) (Message, error) {
	var env envelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, fmt.Errorf("protocol: decode envelope: %w", err)
	}
	switch env.Type {
	case TypeHello:
		return decodeBody[Hello](env.Body)
	case TypeHelloOK:
		return decodeBody[HelloOK](env.Body)
	case TypeHelloReject:
		return decodeBody[HelloReject](env.Body)
	case TypeInput:
		return decodeBody[Input](env.Body)
	case TypeKey:
		return decodeBody[Key](env.Body)
	case TypeResize:
		return decodeBody[Resize](env.Body)
	case TypeOutput:
		return decodeBody[Output](env.Body)
	case TypeCommand:
		return decodeBody[Command](env.Body)
	case TypeCommandResult:
		return decodeBody[CommandResult](env.Body)
	case TypeDetach:
		return decodeBody[Detach](env.Body)
	case TypeExit:
		return decodeBody[Exit](env.Body)
	case TypeError:
		return decodeBody[Error](env.Body)
	case TypeLayout:
		return decodeBody[Layout](env.Body)
	case TypeSessionList:
		return decodeBody[SessionList](env.Body)
	case TypeFrameFull:
		return decodeBody[FrameFull](env.Body)
	case TypeFrameDiff:
		return decodeBody[FrameDiff](env.Body)
	case TypeCursor:
		return decodeBody[Cursor](env.Body)
	case TypeClipboard:
		return decodeBody[Clipboard](env.Body)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownType, env.Type)
	}
}

func decodeBody[T Message](body json.RawMessage) (Message, error) {
	var msg T
	if len(body) == 0 {
		return msg, nil
	}
	if err := json.Unmarshal(body, &msg); err != nil {
		return nil, fmt.Errorf("protocol: decode %s: %w", msg.MsgType(), err)
	}
	return msg, nil
}

// Write marshals and writes one message frame.
func Write(w io.Writer, msg Message) error {
	payload, err := Marshal(msg)
	if err != nil {
		return err
	}
	return WriteFrame(w, payload)
}

// Read reads one message frame and unmarshals it.
func Read(r io.Reader) (Message, error) {
	payload, err := ReadFrame(r)
	if err != nil {
		return nil, err
	}
	return Unmarshal(payload)
}
