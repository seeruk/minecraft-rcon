# minecraft-rcon

A Go Minecraft RCON client, for automating RCON commands in non-interactive environments. This tool
was built because of a need to automate certain actions without the use of the interactive console,
the initial specific use-case was for managing a Minecraft server running in a Docker container.

It's for Minecraft: Java Edition servers, and is up to date with how RCON works in Minecraft 26.4.

## Installing

Ensure you have Go 1.27 or later installed and set up on your machine, then run the following
command:

```
$ go install github.com/seeruk/minecraft-rcon/cmd/minecraft-rcon@latest
```

## Usage

RCON is off by default, so enable it and set a password in your server's `server.properties` first:

```
enable-rcon=true
rcon.password=correct-horse-battery-staple
rcon.port=25575
```

RCON isn't encrypted, so avoid exposing its port to the internet.

Usage is very straightforward, and options are defined with the default values. Here is an example:

```
$ minecraft-rcon -host 10.0.1.2 -port 25575 -pass correct-horse-battery-staple \
    say Hello, I am using RCON to speak to you right now
```

The host and port can also be set with the `RCON_HOST` and `RCON_PORT` environment variables, which
are used if their options aren't.

The password can also be read from a file with `-pass-file`, or from the `RCON_PASSWORD` environment
variable if neither option is used. Both keep it out of your shell history and process list:

```
$ minecraft-rcon -pass-file /run/secrets/rcon-password list
```

Any arguments are sent as the command, which can be up to 1446 bytes long. If a response is given it
will be printed out, otherwise there should be no output. Errors are printed to stderr, with a
non-zero exit code.

If the command hasn't finished after 30 seconds, including connecting, the tool gives up with an
error. The command may still run on the server though. Use `-timeout` to change how long it waits
for slow commands, e.g. `-timeout 5m`, or `-timeout 0` to wait for as long as it takes.

If the server runs the command but it fails (e.g. it doesn't exist, or no player was found), that's
printed out like any other response, with an exit code of 0. Minecraft's RCON responses don't say
whether a command succeeded, so there's no reliable way to tell.

## Todo

* Docker container, sent to Docker Hub.
* Versioning

## License

MIT
