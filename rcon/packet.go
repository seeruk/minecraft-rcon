package rcon

import (
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"unicode/utf16"
)

const (
	// PacketIDBadAuth is the packet ID the server responds with if authentication fails.
	PacketIDBadAuth = -1
	// PayloadMaxSize is the size in bytes of the largest packet that can be sent to the server.
	PayloadMaxSize = 1460

	ServerdataResponseValue = 0
	ServerdataExeccommand   = 2
	ServerdataAuth          = 3
)

const (
	// A packet's size comes first, and doesn't include itself
	sizeLength = 4
	// The packet's ID and type
	headerLength = 8
	// The null bytes after the packet's body
	paddingLength = 2

	// The server splits long responses into packets of this many UTF-16 code units (i.e. Java chars)
	responseMaxChars = 4096
	// A UTF-16 code unit takes up to 3 bytes in UTF-8
	responseMaxBytes = responseMaxChars * 3
)

type packet struct {
	id   int32
	kind int32 // One of the Serverdata types
	body string
}

// newPacket creates a packet with a random ID, to match the server's response to it.
func newPacket(kind int32, body string) packet {
	return packet{
		id:   rand.Int32(),
		kind: kind,
		body: body,
	}
}

func (p packet) encode() ([]byte, error) {
	size := headerLength + len(p.body) + paddingLength

	if sizeLength+size > PayloadMaxSize {
		return nil, fmt.Errorf("payload exceeded maximum allowed size of %d bytes", PayloadMaxSize)
	}

	encoded := make([]byte, 0, sizeLength+size)
	encoded = binary.LittleEndian.AppendUint32(encoded, uint32(size))
	encoded = binary.LittleEndian.AppendUint32(encoded, uint32(p.id))
	encoded = binary.LittleEndian.AppendUint32(encoded, uint32(p.kind))
	encoded = append(encoded, p.body...)

	return append(encoded, 0, 0), nil
}

// isFull returns whether the body is as long as the server allows in one response packet.
func (p packet) isFull() bool {
	var chars int

	for _, r := range p.body {
		chars += utf16.RuneLen(r)
	}

	return chars >= responseMaxChars
}

// decodePacket reads a single packet from the server.
func decodePacket(reader io.Reader) (packet, error) {
	var header struct {
		Size int32
		ID   int32
		Kind int32
	}

	if err := binary.Read(reader, binary.LittleEndian, &header); err != nil {
		return packet{}, fmt.Errorf("failed reading packet header: %w", err)
	}

	bodyLength := int(header.Size) - headerLength - paddingLength
	if bodyLength < 0 || bodyLength > responseMaxBytes {
		return packet{}, fmt.Errorf("invalid packet size %d", header.Size)
	}

	body := make([]byte, bodyLength+paddingLength)
	if _, err := io.ReadFull(reader, body); err != nil {
		return packet{}, fmt.Errorf("failed reading packet body: %w", err)
	}

	return packet{
		id:   header.ID,
		kind: header.Kind,
		body: string(body[:bodyLength]),
	}, nil
}
