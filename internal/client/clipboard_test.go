package client

import (
	"bytes"
	"testing"
)

func TestEmitClipboardOSC52(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := EmitClipboard(&buf, "hi"); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "\x1b]52;c;aGk=\x07" {
		t.Fatalf("osc = %q", buf.String())
	}
	buf.Reset()
	if err := EmitClipboard(&buf, ""); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatalf("empty clipboard wrote %q", buf.String())
	}
}
