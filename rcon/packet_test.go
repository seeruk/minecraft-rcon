package rcon

import (
	"io"
	"strings"
	"testing"

	"github.com/shoenig/test/must"
)

func TestPacket_encode(t *testing.T) {
	t.Run("encodes each field", func(t *testing.T) {
		encoded, err := packet{id: 258, kind: ServerdataExeccommand, body: "list"}.encode()
		must.NoError(t, err)
		must.Eq(t, "\x0e\x00\x00\x00"+"\x02\x01\x00\x00"+"\x02\x00\x00\x00"+"list"+"\x00\x00", string(encoded))
	})

	t.Run("allows the longest body", func(t *testing.T) {
		encoded, err := packet{body: strings.Repeat("a", 1446)}.encode()
		must.NoError(t, err)
		must.Eq(t, PayloadMaxSize, len(encoded))
	})

	t.Run("rejects a longer body", func(t *testing.T) {
		_, err := packet{body: strings.Repeat("a", 1447)}.encode()
		must.ErrorContains(t, err, "maximum allowed size")
	})
}

func TestPacket_isFull(t *testing.T) {
	tests := []struct {
		name string
		body string
		want bool
	}{
		{name: "empty", body: "", want: false},
		{name: "one under", body: strings.Repeat("a", 4095), want: false},
		{name: "exactly full", body: strings.Repeat("a", 4096), want: true},
		{name: "multi-byte one under", body: strings.Repeat("你", 4095), want: false},
		{name: "multi-byte exactly full", body: strings.Repeat("你", 4096), want: true},
		{name: "surrogate pairs one under", body: strings.Repeat("🎉", 2047) + "a", want: false},
		{name: "surrogate pairs exactly full", body: strings.Repeat("🎉", 2048), want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			must.Eq(t, tt.want, packet{body: tt.body}.isFull())
		})
	}
}

func TestDecodePacket(t *testing.T) {
	const idAndKind = "\x02\x01\x00\x00" + "\x00\x00\x00\x00"

	t.Run("valid", func(t *testing.T) {
		tests := []struct {
			name    string
			encoded string
			want    packet
		}{
			{
				name:    "with body",
				encoded: "\x0e\x00\x00\x00" + idAndKind + "list\x00\x00",
				want:    packet{id: 258, body: "list"},
			},
			{
				name:    "without body",
				encoded: "\x0a\x00\x00\x00" + idAndKind + "\x00\x00",
				want:    packet{id: 258},
			},
			{
				name:    "followed by another packet",
				encoded: "\x0e\x00\x00\x00" + idAndKind + "list\x00\x00" + "\x0a\x00\x00\x00",
				want:    packet{id: 258, body: "list"},
			},
			{
				name:    "longest body",
				encoded: "\x0a\x30\x00\x00" + idAndKind + strings.Repeat("你", 4096) + "\x00\x00",
				want:    packet{id: 258, body: strings.Repeat("你", 4096)},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := decodePacket(strings.NewReader(tt.encoded))
				must.NoError(t, err)
				must.EqOp(t, tt.want, got)
			})
		}
	})

	t.Run("truncated", func(t *testing.T) {
		tests := []struct {
			name    string
			encoded string
			want    error
		}{
			{name: "nothing to read", encoded: "", want: io.EOF},
			{name: "partial header", encoded: "\x0e\x00\x00\x00\x02", want: io.ErrUnexpectedEOF},
			{name: "missing body", encoded: "\x0e\x00\x00\x00" + idAndKind, want: io.EOF},
			{name: "partial body", encoded: "\x0e\x00\x00\x00" + idAndKind + "li", want: io.ErrUnexpectedEOF},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := decodePacket(strings.NewReader(tt.encoded))
				must.ErrorIs(t, err, tt.want)
			})
		}
	})

	t.Run("invalid size", func(t *testing.T) {
		tests := []struct {
			name string
			size string
		}{
			{name: "negative", size: "\xff\xff\xff\xff"},
			{name: "zero", size: "\x00\x00\x00\x00"},
			{name: "one too small", size: "\x09\x00\x00\x00"},
			{name: "one too large", size: "\x0b\x30\x00\x00"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := decodePacket(strings.NewReader(tt.size + idAndKind))
				must.ErrorContains(t, err, "invalid packet size")
			})
		}
	})
}
