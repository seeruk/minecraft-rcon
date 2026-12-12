package rcon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

const connectTimeout = 10 * time.Second

// ErrAuthentication is returned if the server rejects the password.
var ErrAuthentication = errors.New("authentication unsuccessful")

// Client is an RCON client for Minecraft: Java Edition servers. It's based around the Valve RCON
// Protocol, see more about the protocol in the Valve Wiki:
// https://developer.valvesoftware.com/wiki/Source_RCON_Protocol
//
// A Client must not be used by more than one goroutine at a time.
type Client struct {
	address    string
	connection net.Conn
	password   string
}

// NewClient connects to a server, and authenticates with it. It gives up after 10 seconds.
func NewClient(host string, port int, pass string) (*Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()

	return NewClientContext(ctx, host, port, pass)
}

// NewClientContext connects to a server, and authenticates with it. It gives up once ctx is done,
// which has no effect on the client after that.
func NewClientContext(ctx context.Context, host string, port int, pass string) (*Client, error) {
	client := &Client{
		address:  net.JoinHostPort(host, strconv.Itoa(port)),
		password: pass,
	}

	if err := client.connect(ctx); err != nil {
		return nil, err
	}

	return client, nil
}

// SendAuthentication authenticates with the server, which NewClient and Reconnect already do.
func (c *Client) SendAuthentication(pass string) error {
	_, err := c.request(newPacket(ServerdataAuth, pass))

	return err
}

// SendCommand runs a command on the server, and returns its whole response. It waits for as long as
// the command takes, so use SendCommandContext to limit that.
func (c *Client) SendCommand(command string) (string, error) {
	return c.SendCommandContext(context.Background(), command)
}

// SendCommandContext runs a command on the server, and returns its whole response. If ctx is done
// before the response is received, the connection is closed, and the command may still be run.
func (c *Client) SendCommandContext(ctx context.Context, command string) (string, error) {
	var response string

	err := c.closeWhenDone(ctx, func() error {
		var err error
		response, err = c.sendCommand(command)

		return err
	})

	return response, err
}

func (c *Client) sendCommand(command string) (string, error) {
	request := newPacket(ServerdataExeccommand, command)

	response, err := c.request(request)
	if err != nil {
		return "", err
	}

	// Only a full packet can have more after it
	if !response.isFull() {
		return strings.TrimSpace(response.body), nil
	}

	rest, err := c.receiveRest(request.id)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(response.body + rest), nil
}

// Reconnect replaces the connection to the server with a new one, e.g. if it was dropped. It gives
// up after 10 seconds.
func (c *Client) Reconnect() error {
	// It's normal for this to fail, as the connection may already be broken
	_ = c.connection.Close()

	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()

	return c.connect(ctx)
}

// Close closes the connection to the server.
func (c *Client) Close() error {
	return c.connection.Close()
}

func (c *Client) connect(ctx context.Context) error {
	var dialer net.Dialer

	conn, err := dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		return err
	}

	c.connection = conn

	err = c.closeWhenDone(ctx, func() error {
		return c.SendAuthentication(c.password)
	})
	if err != nil {
		_ = conn.Close()
		return err
	}

	return nil
}

// closeWhenDone runs an operation that uses the connection, and closes the connection if ctx is
// done before the operation is.
func (c *Client) closeWhenDone(ctx context.Context, operation func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	// Closing the connection stops any reads and writes that are waiting. It couldn't be used again
	// anyway, because the response could still arrive, and be read as the next command's.
	stop := context.AfterFunc(ctx, func() { _ = c.connection.Close() })
	defer stop()

	err := operation()
	if errors.Is(err, net.ErrClosed) && ctx.Err() != nil {
		return ctx.Err()
	}

	return err
}

// request sends a packet, and returns the first packet of the server's response.
func (c *Client) request(request packet) (packet, error) {
	if err := c.send(request); err != nil {
		return packet{}, err
	}

	return c.receive(request.id)
}

func (c *Client) send(request packet) error {
	encoded, err := request.encode()
	if err != nil {
		return err
	}

	// The server expects each read to be exactly one packet, so it has to be sent in one write
	_, err = c.connection.Write(encoded)

	return err
}

// receive reads the next packet, which must be a response to one of the given packet IDs.
func (c *Client) receive(ids ...int32) (packet, error) {
	response, err := decodePacket(c.connection)
	if err != nil {
		return packet{}, err
	}

	if response.id == PacketIDBadAuth {
		return packet{}, ErrAuthentication
	}

	if !slices.Contains(ids, response.id) {
		return packet{}, fmt.Errorf("unexpected response packet ID %d", response.id)
	}

	return response, nil
}

// receiveRest reads what's left of a response, after its first packet.
func (c *Client) receiveRest(id int32) (string, error) {
	// Nothing marks the last packet of a response. The server handles requests in order though, so
	// the response is finished once the server responds to another request. That request's type
	// isn't one the server knows, so it does nothing but respond. It can't be sent along with the
	// command, because the server closes the connection if it reads two packets at once.
	end := newPacket(ServerdataResponseValue, "")

	if err := c.send(end); err != nil {
		return "", err
	}

	var rest strings.Builder

	for {
		response, err := c.receive(id, end.id)
		if err != nil {
			return "", err
		}

		if response.id == end.id {
			return rest.String(), nil
		}

		rest.WriteString(response.body)
	}
}
