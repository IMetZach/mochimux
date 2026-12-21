package osc52

import (
	"bytes"
	"strings"
	"testing"
)

func TestEncodeKnownString(t *testing.T) {
	t.Parallel()
	frame, ok := Encode("hi")
	if !ok {
		t.Fatal("expected encode")
	}
	want := []byte("\x1b]52;c;aGk=\x07")
	if !bytes.Equal(frame, want) {
		t.Fatalf("frame = %q, want %q", frame, want)
	}
}

func TestEncodeOversizeSkipped(t *testing.T) {
	t.Parallel()
	if _, ok := Encode(strings.Repeat("a", MaxRaw+1)); ok {
		t.Fatal("oversize payload should be skipped")
	}
	if _, ok := Encode(""); ok {
		t.Fatal("empty payload should be skipped")
	}
	if _, ok := Encode(strings.Repeat("a", MaxRaw)); !ok {
		t.Fatal("payload at the cap should encode")
	}
}

func TestDecodeParams(t *testing.T) {
	t.Parallel()
	text, ok := DecodeParams("c;aGk=")
	if !ok || text != "hi" {
		t.Fatalf("decode = %q %v", text, ok)
	}
	text, ok = DecodeParams(";aGk=")
	if !ok || text != "hi" {
		t.Fatalf("empty selection decode = %q %v", text, ok)
	}
	if _, ok := DecodeParams("c;?"); ok {
		t.Fatal("query should be ignored")
	}
	if _, ok := DecodeParams("c;!!!!"); ok {
		t.Fatal("invalid base64 should be ignored")
	}
}
