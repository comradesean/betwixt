package main

import (
	"strings"
	"testing"
)

// The three tests below pin the unsigned bounds fix for the wire-2 length
// walk in corpus.go. uvarint returns uint64 and a 10-byte varint encodes up
// to 2^64-1; for any ln >= 2^63 the old signed arithmetic (i + n + int(ln) >
// len(b), or no check at all in the two cases marked below) let the walk
// advance i below zero, and the next uvarint(b[i:]) or slice panicked. Each
// hostile fixture decodes cleanly through uvarint — its i > 9 guard allows
// exactly 10 bytes — so the only thing standing between a corrupt datagram
// and a crash was the bounds check.

// TestGroupEndHostileLength pins groupEnd's wire-2 case, which had NO bounds
// check at all: a hostile length made i negative and the loop's next
// uvarint(b[i:]) sliced out of range.
func TestGroupEndHostileLength(t *testing.T) {
	// Group opened at offset 0 (field 1, wire 3 = 0x0B); the body starts at
	// offset 1 with a wire-2 field (0x12) whose length varint is 2^63.
	b263 := []byte{0x0B, 0x12, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}
	if end, ok := groupEnd(b263, 1, 1); ok || end != 0 {
		t.Errorf("groupEnd(2^63 length) = (%d, %v), want (0, false)", end, ok)
	}
	// Same shape with the maximum encodable length, 2^64-1.
	bMax := []byte{0x0B, 0x12, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x01}
	if end, ok := groupEnd(bMax, 1, 1); ok || end != 0 {
		t.Errorf("groupEnd(2^64-1 length) = (%d, %v), want (0, false)", end, ok)
	}
	// A well-formed nested group still closes: opener field 1 wire 3, inner
	// wire-2 field of length 2, end-group field 1 wire 4.
	good := []byte{0x0B, 0x12, 0x02, 0xAA, 0xBB, 0x0C}
	if end, ok := groupEnd(good, 1, 1); !ok || end != 5 {
		t.Errorf("groupEnd(well-formed) = (%d, %v), want (5, true)", end, ok)
	}
}

// TestParsesCleanlyHostileLength pins parsesCleanly's wire-2 case, which also
// had NO bounds check — and parsesCleanly runs on raw ingest datagrams via
// protoStart, so this is the closest of the six sites to an active path.
func TestParsesCleanlyHostileLength(t *testing.T) {
	b263 := []byte{0x0A, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}
	if parsesCleanly(b263) {
		t.Error("parsesCleanly accepted a 2^63 length varint")
	}
	bMax := []byte{0x0A, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x01}
	if parsesCleanly(bMax) {
		t.Error("parsesCleanly accepted a 2^64-1 length varint")
	}
	// Honest truncation is still rejected, exactly as the old code rejected
	// it (the i > len(b) tail check caught it before; the new check catches
	// it earlier — same verdict).
	if parsesCleanly([]byte{0x0A, 0x05, 0x01}) {
		t.Error("parsesCleanly accepted a length running past the buffer")
	}
	// A complete, well-formed message still parses.
	if !parsesCleanly([]byte{0x0A, 0x02, 0xAA, 0xBB}) {
		t.Error("parsesCleanly rejected a well-formed message")
	}
}

// TestDescribeProtoHostileLength pins describeProto's wire-2 case: the old
// signed check passed for ln >= 2^63 and the b[i : i+int(ln)] slice panicked.
func TestDescribeProtoHostileLength(t *testing.T) {
	b263 := []byte{0x0A, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}
	if got := describeProto(b263, ""); got != "" {
		t.Errorf("describeProto(2^63 length) = %q, want empty", got)
	}
	// A valid prefix rendered before the hostile field must survive: the
	// caller uses whatever was walked.
	prefix := append([]byte{0x10, 0x01}, b263...)
	got := describeProto(prefix, "")
	if !strings.HasPrefix(got, "field 2  varint  1\n") {
		t.Errorf("describeProto(prefix) = %q, want the field-2 varint prefix", got)
	}
}
