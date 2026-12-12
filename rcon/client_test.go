package rcon

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/shoenig/test/must"

	"github.com/seeruk/minecraft-rcon/internal/rcontest"
)

func TestNewClient(t *testing.T) {
	host, port := rcontest.StartServer(t, rcontest.Echo)

	t.Run("correct password", func(t *testing.T) {
		client, err := NewClient(host, port, rcontest.Password)
		must.NoError(t, err)
		must.Close(t, client)
	})

	t.Run("wrong password", func(t *testing.T) {
		_, err := NewClient(host, port, "wrong")
		must.ErrorIs(t, err, ErrAuthentication)
	})

	t.Run("server not running", func(t *testing.T) {
		_, err := NewClient(host, unusedPort(t), rcontest.Password)
		must.Error(t, err)
	})
}

func TestNewClientContext(t *testing.T) {
	t.Run("unresponsive server", func(t *testing.T) {
		host, port := rcontest.StartUnresponsiveServer(t)

		_, err := NewClientContext(shortContext(t), host, port, rcontest.Password)
		must.ErrorIs(t, err, context.DeadlineExceeded)
	})

	t.Run("client outlives context", func(t *testing.T) {
		host, port := rcontest.StartServer(t, rcontest.Echo)
		ctx, cancel := context.WithCancel(t.Context())

		client, err := NewClientContext(ctx, host, port, rcontest.Password)
		must.NoError(t, err)
		cancel()

		got, err := client.SendCommand("list")
		must.NoError(t, err)
		must.EqOp(t, "list", got)
		must.Close(t, client)
	})
}

func TestClient_SendCommand(t *testing.T) {
	t.Run("returns whole response", func(t *testing.T) {
		tests := []struct {
			name     string
			response string
		}{
			{name: "empty", response: ""},
			{name: "short", response: "There are 0 of a max of 20 players online:"},
			{name: "one under a full packet", response: strings.Repeat("a", 4095)},
			{name: "one full packet", response: strings.Repeat("a", 4096)},
			{name: "one over a full packet", response: strings.Repeat("a", 4097)},
			{name: "two full packets", response: strings.Repeat("a", 8192)},
			{name: "many packets", response: strings.Repeat("abcdefg", 5000)},
			{name: "many multi-byte packets", response: strings.Repeat("你好", 5000)},
			{name: "many surrogate pair packets", response: strings.Repeat("🎉", 5000)},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				client := connect(t, func(string) string { return tt.response })

				// Sent twice, so anything left unread from the first response fails the second
				for range 2 {
					got, err := client.SendCommand("list")
					must.NoError(t, err)
					must.EqOp(t, tt.response, got)
				}
			})
		}
	})

	t.Run("trims surrounding whitespace", func(t *testing.T) {
		client := connect(t, func(string) string { return " \nplayers online: \n" })

		got, err := client.SendCommand("list")
		must.NoError(t, err)
		must.EqOp(t, "players online:", got)
	})

	t.Run("usable after command too long", func(t *testing.T) {
		client := connect(t, rcontest.Echo)

		_, err := client.SendCommand(strings.Repeat("a", PayloadMaxSize))
		must.Error(t, err)

		got, err := client.SendCommand("list")
		must.NoError(t, err)
		must.EqOp(t, "list", got)
	})

	t.Run("fails once closed", func(t *testing.T) {
		client := connect(t, rcontest.Echo)
		must.Close(t, client)

		_, err := client.SendCommand("list")
		must.ErrorIs(t, err, net.ErrClosed)
	})
}

func TestClient_SendCommandContext(t *testing.T) {
	t.Run("closes connection if done while waiting", func(t *testing.T) {
		client := connect(t, rcontest.Hang(t))

		_, err := client.SendCommandContext(shortContext(t), "list")
		must.ErrorIs(t, err, context.DeadlineExceeded)

		_, err = client.SendCommand("list")
		must.ErrorIs(t, err, net.ErrClosed)
	})

	t.Run("sends nothing if already done", func(t *testing.T) {
		var commands []string

		client := connect(t, func(command string) string {
			commands = append(commands, command)
			return command
		})

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := client.SendCommandContext(ctx, "first")
		must.ErrorIs(t, err, context.Canceled)

		_, err = client.SendCommand("second")
		must.NoError(t, err)
		must.Eq(t, []string{"second"}, commands)
	})
}

func TestClient_Reconnect(t *testing.T) {
	tests := []struct {
		name   string
		closed bool
	}{
		{name: "connection open", closed: false},
		{name: "connection closed", closed: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := connect(t, rcontest.Echo)
			if tt.closed {
				must.Close(t, client)
			}

			must.NoError(t, client.Reconnect())

			got, err := client.SendCommand("list")
			must.NoError(t, err)
			must.EqOp(t, "list", got)
		})
	}
}

func TestClient_receive(t *testing.T) {
	t.Run("expected ID", func(t *testing.T) {
		response := packet{id: 2, body: "list"}

		got, err := clientReceiving(t, response).receive(1, 2)
		must.NoError(t, err)
		must.EqOp(t, response, got)
	})

	t.Run("unexpected ID", func(t *testing.T) {
		_, err := clientReceiving(t, packet{id: 3}).receive(1, 2)
		must.ErrorContains(t, err, "unexpected response packet ID 3")
	})

	t.Run("bad auth ID", func(t *testing.T) {
		_, err := clientReceiving(t, packet{id: PacketIDBadAuth}).receive(1, 2)
		must.ErrorIs(t, err, ErrAuthentication)
	})
}

// connect returns a client connected to a fake server, which responds to commands using run.
func connect(t *testing.T, run func(command string) string) *Client {
	t.Helper()

	host, port := rcontest.StartServer(t, run)

	client, err := NewClient(host, port, rcontest.Password)
	must.NoError(t, err)

	t.Cleanup(func() { _ = client.Close() })

	return client
}

// shortContext returns a context that's done soon after it's made.
func shortContext(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	t.Cleanup(cancel)

	return ctx
}

// clientReceiving returns a client with the given response ready to be received.
func clientReceiving(t *testing.T, response packet) *Client {
	t.Helper()

	encoded, err := response.encode()
	must.NoError(t, err)

	clientConn, serverConn := net.Pipe()
	t.Cleanup(func() { _ = clientConn.Close() })

	go func() { _, _ = serverConn.Write(encoded) }()

	return &Client{connection: clientConn}
}

// unusedPort returns a port that nothing is listening on.
func unusedPort(t *testing.T) int {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must.NoError(t, err)
	must.Close(t, listener)

	return listener.Addr().(*net.TCPAddr).Port
}
