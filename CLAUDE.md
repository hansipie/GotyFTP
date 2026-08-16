# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with
code in this repository.

## Project Information

**Project Name:** GotyFTP (binary: `gotyftp`, module `github.com/hansipie/gotyftp`)

GotyFTP is a functional port of the Rust project **RustyFTP** to Go. Before
changing behaviour, read [docs/PORTING.md](docs/PORTING.md): it records what was
translated, which differences are deliberate, and which quirks are reproduced on
purpose so the two programs stay comparable.

## Feature Tracking

**IMPORTANT:** The roadmap lives in `TODO.md`. Always check it for priorities,
status and specifications before starting a feature, and tick items off as you
complete them.

## Documentation Convention

Generate `*.md` files in the `docs/` directory, except `TODO.md`, `CLAUDE.md`
and `README.md`, which stay at the repository root.

## Build and Run Commands

```bash
# Build
go build ./...
go build -o gotyftp .

# Run
go run . ftp  --host <server> --user <username>
go run . sftp --host <server> --user <username>

# Test, vet, format
go test ./...
go test -race ./...
go vet ./...
gofmt -l .

# Cross-compile check
GOOS=windows GOARCH=amd64 go build ./...
GOOS=darwin  GOARCH=arm64 go build ./...
```

Note that `-h` is the short form of `--host`, not `--help`; help is `-?` or
`--help`, matching RustyFTP.

## Architecture Overview

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the full picture. The short
version:

- `main.go` — CLI parsing (stdlib `flag`, one `FlagSet` per subcommand),
  password prompt, dispatch.
- `internal/ftpcli`, `internal/sftpcli` — the two interactive shells. Each owns
  a connection, the current remote directory, a `*transfer.Manager` and a
  completion cache.
- `internal/ftpproto` — hand-written FTP client. The Go FTP libraries drop the
  permissions/owner/group that `ls -l` needs, and offer no callback-driven
  `RETR`.
- `internal/ftptransfer`, `internal/sftptransfer` — background jobs, one fresh
  connection each.
- `internal/transfer` — `Task`, `BatchTask`, `Manager`.
- `internal/common` — everything both shells share.

## Key Implementation Details

### Cancellation flows through errors

`transfer.ErrCancelled` (ESC) and `transfer.ErrBackground` (Ctrl+B) are sentinel
errors returned from inside the copy loop or the upload `io.Reader`. They travel
up through `ftpproto.Retr`/`PutFile` unchanged, and callers use `errors.Is` to
tell a user interruption apart from a real failure. If you add a wrapper in that
path, wrap with `%w`.

### The FTP control connection goes dirty after an abort

Aborting a `RETR`/`STOR` mid-stream leaves the FTP control connection in an
undefined state. Both the ESC and Ctrl+B paths therefore reconnect and restore
the working directory (`session.reconnectQuietly`). SFTP does not need this.

### Locks stay inside the types

`*transfer.Task` and `*transfer.BatchTask` guard their own state and never hand
a lock to callers, so they are safe to share with a background goroutine. Do not
add exported fields that are written after construction.

### Terminal mode during transfers

`internal/keys` switches the terminal to cbreak mode for the duration of a
foreground transfer and restores it with the function `Begin()` returns. Always
call that restore function — `defer` it or call it right after the transfer —
otherwise the shell is left without echo.

### Colours are unconditional

`internal/color` always emits ANSI codes, matching `owo-colors`. Tests that
assert on output strip them with `stripANSI`.

## Testing

Unit tests cover the pure logic. Integration tests (`integration_test.go`,
`integration_sftp_test.go`) build the real binary and drive it against the
in-process servers in `internal/ftptest` and `internal/sftptest`, with
`GOTYFTP_HOME` pointed at a temporary directory. No network access is required;
keep it that way.

## Dependencies

- `github.com/chzyer/readline` — interactive prompt, history, completion
- `github.com/pkg/sftp` + `golang.org/x/crypto/ssh` — SFTP
- `github.com/BurntSushi/toml` — connections file
- `golang.org/x/term` — password prompt, terminal detection
- `golang.org/x/sys` — terminal modes for ESC / Ctrl+B

FTP, colours, progress bars and fuzzy matching are implemented in-tree rather
than pulled in; see docs/PORTING.md for why.
