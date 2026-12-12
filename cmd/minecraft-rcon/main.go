package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/seeruk/minecraft-rcon/rcon"
)

const (
	hostEnv     = "RCON_HOST"
	portEnv     = "RCON_PORT"
	passwordEnv = "RCON_PASSWORD"
)

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

type options struct {
	host     string
	port     int
	pass     string
	passFile string
	timeout  time.Duration
	command  string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run runs the tool with the given arguments, and returns its exit code.
func run(args []string, stdout io.Writer, stderr io.Writer) int {
	opts, err := parseOptions(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}

	if err != nil {
		return exitUsage
	}

	response, err := sendCommand(opts)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitError
	}

	if response != "" {
		_, _ = fmt.Fprintln(stdout, response)
	}

	return exitOK
}

// parseOptions reads the options from the arguments, then the environment. If they're invalid, the
// error and the tool's usage are printed to stderr.
func parseOptions(args []string, stderr io.Writer) (options, error) {
	var opts options

	flags := flag.NewFlagSet("minecraft-rcon", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.host, "host", "127.0.0.1",
		"A minecraft server hostname / ip address, or $"+hostEnv)
	flags.IntVar(&opts.port, "port", 25575,
		"A minecraft server RCON port <rcon.port>, or $"+portEnv)
	flags.StringVar(&opts.pass, "pass", "",
		"A minecraft RCON password <rcon.password>, or $"+passwordEnv)
	flags.StringVar(&opts.passFile, "pass-file", "",
		"A file containing a minecraft RCON password, instead of -pass")
	flags.DurationVar(&opts.timeout, "timeout", 30*time.Second,
		"How long to wait for the command to finish, including connecting, or 0 for no limit")

	// This prints any error itself
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}

	opts.command = strings.Join(flags.Args(), " ")

	err := errors.Join(
		setFromEnv(flags, "host", hostEnv),
		setFromEnv(flags, "port", portEnv),
	)
	if flags.NArg() == 0 {
		err = errors.Join(err, errors.New("no command given"))
	}

	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		flags.Usage()
		return options{}, err
	}

	return opts, nil
}

// setFromEnv sets a flag from an environment variable, unless the flag was given as an argument.
func setFromEnv(flags *flag.FlagSet, name string, env string) error {
	value := os.Getenv(env)
	if value == "" || isSet(flags, name) {
		return nil
	}

	if err := flags.Set(name, value); err != nil {
		return fmt.Errorf("invalid value %q for $%s: %w", value, env, err)
	}

	return nil
}

func isSet(flags *flag.FlagSet, name string) bool {
	var set bool

	flags.Visit(func(f *flag.Flag) {
		set = set || f.Name == name
	})

	return set
}

func sendCommand(opts options) (string, error) {
	pass, err := findPassword(opts.pass, opts.passFile)
	if err != nil {
		return "", err
	}

	ctx := context.Background()

	if opts.timeout > 0 {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, opts.timeout)
		defer cancel()
	}

	client, err := rcon.NewClientContext(ctx, opts.host, opts.port, pass)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", fmt.Errorf("timed out connecting after %s", opts.timeout)
	}

	if err != nil {
		return "", err
	}

	defer func() { _ = client.Close() }()

	response, err := client.SendCommandContext(ctx, opts.command)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", fmt.Errorf("timed out after %s, but the command may still run", opts.timeout)
	}

	return response, err
}

// findPassword returns the given password, or the one in the given file, or the one in the
// environment, in that order.
func findPassword(pass string, passFile string) (string, error) {
	if pass != "" && passFile != "" {
		return "", errors.New("only one of -pass and -pass-file can be used")
	}

	if pass != "" {
		return pass, nil
	}

	if passFile != "" {
		return readPassword(passFile)
	}

	if envPass := os.Getenv(passwordEnv); envPass != "" {
		return envPass, nil
	}

	return "", fmt.Errorf("no password given, use -pass, -pass-file, or $%s", passwordEnv)
}

func readPassword(path string) (string, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed reading password file: %w", err)
	}

	// Only line endings are trimmed, as spaces could be part of the password
	pass := strings.TrimRight(string(contents), "\r\n")
	if pass == "" {
		return "", fmt.Errorf("password file %s is empty", path)
	}

	return pass, nil
}
