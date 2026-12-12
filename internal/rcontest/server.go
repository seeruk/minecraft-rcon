// Package rcontest provides a fake Minecraft RCON server for tests.
package rcontest

import (
	"encoding/binary"
	"net"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/shoenig/test/must"
)

// Password is the password the fake server accepts.
const Password = "correct-horse-battery-staple"

// StartServer starts a fake server, which handles packets in the same way as Minecraft 26.4's
// RconClient class. Its responses to commands are whatever run returns.
func StartServer(t *testing.T, run func(command string) string) (string, int) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			go serve(conn, run)
		}
	}()

	address := listener.Addr().(*net.TCPAddr)

	return address.IP.String(), address.Port
}

// StartUnresponsiveServer starts a fake server that can be connected to, but never responds.
func StartUnresponsiveServer(t *testing.T) (string, int) {
	t.Helper()

	// The OS accepts connections itself, until the server does
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })

	address := listener.Addr().(*net.TCPAddr)

	return address.IP.String(), address.Port
}

// Hang returns a function that doesn't respond to commands until the test is over.
func Hang(t *testing.T) func(command string) string {
	return func(string) string {
		<-t.Context().Done()
		return ""
	}
}

// Echo responds to a command with the command itself.
func Echo(command string) string {
	return command
}

func serve(conn net.Conn, run func(command string) string) {
	defer func() { _ = conn.Close() }()

	buf := make([]byte, 1460)
	authed := false

	for {
		n, err := conn.Read(buf)
		if err != nil || n <= 10 {
			return
		}

		// Each read has to be exactly one packet
		if int(binary.LittleEndian.Uint32(buf)) != n-4 {
			return
		}

		id := int32(binary.LittleEndian.Uint32(buf[4:]))
		kind := binary.LittleEndian.Uint32(buf[8:])
		body, _, _ := strings.Cut(string(buf[12:n]), "\x00")

		switch {
		case kind == 3 && body == Password:
			authed = true
			send(conn, id, 2, "")
		case kind == 3:
			authed = false
			send(conn, -1, 2, "")
		case kind == 2 && authed:
			sendResponse(conn, id, run(body))
		case kind == 2:
			send(conn, -1, 2, "")
		default:
			sendResponse(conn, id, "Unknown request")
		}
	}
}

func sendResponse(conn net.Conn, id int32, response string) {
	chars := utf16.Encode([]rune(response))

	for {
		n := min(len(chars), 4096)
		send(conn, id, 0, string(utf16.Decode(chars[:n])))

		chars = chars[n:]
		if len(chars) == 0 {
			return
		}
	}
}

func send(conn net.Conn, id int32, kind uint32, body string) {
	packet := binary.LittleEndian.AppendUint32(nil, uint32(len(body)+10))
	packet = binary.LittleEndian.AppendUint32(packet, uint32(id))
	packet = binary.LittleEndian.AppendUint32(packet, kind)
	packet = append(packet, body...)

	_, _ = conn.Write(append(packet, 0, 0))
}
