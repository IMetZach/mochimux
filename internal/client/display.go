package client

import "io"

// Display is the client-side output sink. Phase 01/02 forwards the active
// pane's pty bytes to the tty. Phase 03 can replace this with a Daifuku
// display without a protocol change. Layout messages are accepted and ignored
// until then.
type Display interface {
	WriteOutput(p []byte) error
}

// WriterDisplay writes raw output bytes to w.
type WriterDisplay struct {
	W io.Writer
}

// WriteOutput implements Display.
func (d WriterDisplay) WriteOutput(p []byte) error {
	_, err := d.W.Write(p)
	return err
}
