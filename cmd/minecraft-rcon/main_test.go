package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shoenig/test/must"

	"github.com/seeruk/minecraft-rcon/internal/rcontest"
)

func TestRun(t *testing.T) {
	clearEnv(t)

	host, port := rcontest.StartServer(t, func(command string) string {
		return strings.TrimPrefix(command, "silent")
	})

	server := []string{"-host", host, "-port", strconv.Itoa(port)}

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{
			name:       "prints response",
			args:       []string{"-pass", rcontest.Password, "say", "hello", "there"},
			wantCode:   0,
			wantStdout: "say hello there\n",
		},
		{
			name:     "prints nothing for empty response",
			args:     []string{"-pass", rcontest.Password, "silent"},
			wantCode: 0,
		},
		{
			name:       "wrong password",
			args:       []string{"-pass", "wrong", "list"},
			wantCode:   1,
			wantStderr: "authentication unsuccessful",
		},
		{
			name:       "no password",
			args:       []string{"list"},
			wantCode:   1,
			wantStderr: "no password given",
		},
		{
			name:       "no command",
			args:       []string{"-pass", rcontest.Password},
			wantCode:   2,
			wantStderr: "no command given",
		},
		{
			name:       "unknown flag",
			args:       []string{"-unknown", "list"},
			wantCode:   2,
			wantStderr: "flag provided but not defined: -unknown",
		},
		{
			name:       "help",
			args:       []string{"-help"},
			wantCode:   0,
			wantStderr: "Usage of minecraft-rcon",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			code := run(append(server, tt.args...), &stdout, &stderr)
			must.EqOp(t, tt.wantCode, code)
			must.EqOp(t, tt.wantStdout, stdout.String())

			if tt.wantStderr == "" {
				must.EqOp(t, "", stderr.String())
			} else {
				must.StrContains(t, stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestRun_timeout(t *testing.T) {
	clearEnv(t)

	unresponsiveHost, unresponsivePort := rcontest.StartUnresponsiveServer(t)
	hangingHost, hangingPort := rcontest.StartServer(t, rcontest.Hang(t))

	tests := []struct {
		name       string
		host       string
		port       int
		wantStderr string
	}{
		{
			name:       "while connecting",
			host:       unresponsiveHost,
			port:       unresponsivePort,
			wantStderr: "timed out connecting after 50ms\n",
		},
		{
			name:       "while running command",
			host:       hangingHost,
			port:       hangingPort,
			wantStderr: "timed out after 50ms, but the command may still run\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			code := run([]string{
				"-host", tt.host,
				"-port", strconv.Itoa(tt.port),
				"-pass", rcontest.Password,
				"-timeout", "50ms",
				"list",
			}, &stdout, &stderr)
			must.EqOp(t, 1, code)
			must.EqOp(t, "", stdout.String())
			must.EqOp(t, tt.wantStderr, stderr.String())
		})
	}
}

func TestParseOptions(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
			env  map[string]string
			want options
		}{
			{
				name: "defaults",
				args: []string{"list"},
				want: options{host: "127.0.0.1", port: 25575, timeout: 30 * time.Second, command: "list"},
			},
			{
				name: "flags",
				args: []string{"-host", "flag", "-port", "1", "-timeout", "0", "say", "hello"},
				want: options{host: "flag", port: 1, command: "say hello"},
			},
			{
				name: "env",
				args: []string{"list"},
				env:  map[string]string{hostEnv: "env", portEnv: "2"},
				want: options{host: "env", port: 2, timeout: 30 * time.Second, command: "list"},
			},
			{
				name: "flags over env",
				args: []string{"-host", "flag", "-port", "1", "list"},
				env:  map[string]string{hostEnv: "env", portEnv: "invalid"},
				want: options{host: "flag", port: 1, timeout: 30 * time.Second, command: "list"},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				clearEnv(t)

				for name, value := range tt.env {
					t.Setenv(name, value)
				}

				got, err := parseOptions(tt.args, io.Discard)
				must.NoError(t, err)
				must.EqOp(t, tt.want, got)
			})
		}
	})

	t.Run("invalid port in env", func(t *testing.T) {
		clearEnv(t)
		t.Setenv(portEnv, "tcp://10.0.0.1:25575")

		_, err := parseOptions([]string{"list"}, io.Discard)
		must.ErrorContains(t, err, "for $RCON_PORT")
	})
}

func TestFindPassword(t *testing.T) {
	file := writeFile(t, "from file")

	t.Run("found", func(t *testing.T) {
		tests := []struct {
			name     string
			pass     string
			passFile string
			env      string
			want     string
		}{
			{name: "flag", pass: "from flag", want: "from flag"},
			{name: "file", passFile: file, want: "from file"},
			{name: "env", env: "from env", want: "from env"},
			{name: "flag over env", pass: "from flag", env: "from env", want: "from flag"},
			{name: "file over env", passFile: file, env: "from env", want: "from file"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Setenv(passwordEnv, tt.env)

				got, err := findPassword(tt.pass, tt.passFile)
				must.NoError(t, err)
				must.EqOp(t, tt.want, got)
			})
		}
	})

	t.Run("none given", func(t *testing.T) {
		t.Setenv(passwordEnv, "")

		_, err := findPassword("", "")
		must.ErrorContains(t, err, "no password given")
	})

	t.Run("flag and file given", func(t *testing.T) {
		_, err := findPassword("from flag", file)
		must.ErrorContains(t, err, "only one of -pass and -pass-file")
	})

	t.Run("missing file", func(t *testing.T) {
		t.Setenv(passwordEnv, "from env")

		_, err := findPassword("", filepath.Join(t.TempDir(), "missing"))
		must.ErrorIs(t, err, os.ErrNotExist)
	})
}

func TestReadPassword(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		tests := []struct {
			name     string
			contents string
			want     string
		}{
			{name: "no line ending", contents: "password", want: "password"},
			{name: "LF", contents: "password\n", want: "password"},
			{name: "CRLF", contents: "password\r\n", want: "password"},
			{name: "surrounding spaces", contents: " password \n", want: " password "},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := readPassword(writeFile(t, tt.contents))
				must.NoError(t, err)
				must.EqOp(t, tt.want, got)
			})
		}
	})

	t.Run("empty", func(t *testing.T) {
		tests := []struct {
			name     string
			contents string
		}{
			{name: "no contents", contents: ""},
			{name: "only line ending", contents: "\n"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := readPassword(writeFile(t, tt.contents))
				must.ErrorContains(t, err, "is empty")
			})
		}
	})
}

// clearEnv unsets the tool's environment variables, in case they're set where the tests are run.
func clearEnv(t *testing.T) {
	t.Helper()

	for _, name := range []string{hostEnv, portEnv, passwordEnv} {
		t.Setenv(name, "")
	}
}

func writeFile(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "password")
	must.NoError(t, os.WriteFile(path, []byte(contents), 0o600))

	return path
}
