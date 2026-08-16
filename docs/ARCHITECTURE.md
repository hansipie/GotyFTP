# GotyFTP Architecture

## Overview

GotyFTP is a modular command-line application with a clear separation between
the interactive shell, the protocol implementations, and transfer management.
All code beyond `main.go` lives under `internal/`, so nothing is importable by
other modules and the package boundaries can move freely.

```
main.go                  CLI parsing, password prompt, subcommand dispatch
internal/
  ftpcli/                FTP + FTPS interactive shell
  sftpcli/               SFTP interactive shell
  ftpproto/              FTP protocol client (RFC 959 subset)
  sshclient/             SSH dialling, host key policy
  ftptransfer/           background FTP jobs
  sftptransfer/          background SFTP jobs
  transfer/              Task, BatchTask, Manager, formatting helpers
  common/                shared REPL plumbing: parsing, prompt, jobs views,
                         completion, local commands, shared commands
  listing/               LIST parsing, sorting, table rendering
  pattern/               glob matching for mget/mput
  bookmarks/             ~/.gotyftp/connections.toml
  help/                  per-command help pages
  banner/, color/,       presentation helpers
  progress/, verbose/
  keys/                  ESC / Ctrl+B polling during transfers
  ftptest/, sftptest/    in-process servers used by the tests
```

## Core Components

### 1. Entry Point (`main.go`)

Parses the command line with the standard `flag` package, one `FlagSet` per
subcommand (`ftp`, `sftp`, `connect`, `list-connections`,
`remove-connection`). Each accepts `-?` and `--help`; `-h` is the short form of
`--host`, matching RustyFTP's clap configuration. The password is read without
echo through `golang.org/x/term` and wiped afterwards.

### 2. Protocol Shells

**`internal/ftpcli`** owns one `*ftpproto.Conn` and the current remote
directory. Every command goes through `session.retry`, which reruns the
operation once on a network-level failure after reconnecting and restoring the
working directory — the Go form of RustyFTP's `ftp_retry!` macro.

**`internal/sftpcli`** owns an `*ssh.Client` and an `*sftp.Client`, with the
same retry wrapper. Paths are resolved against the session's current directory
before every call, because SFTP has no server-side "current directory".

Both shells run the same loop: read a line with `chzyer/readline`, split it with
`common.ParseCommandLine` (quote-aware), then dispatch on the first token.

### 3. FTP Protocol Client (`internal/ftpproto`)

A hand-written client for the subset of RFC 959 the shell needs. It exists
because the available Go libraries drop the permissions, owner and group that
`ls -l` displays, and because downloads need a callback-driven `RETR` so the
keyboard can be polled mid-transfer. See
[PORTING.md §3](PORTING.md#3-why-gotyftp-speaks-ftp-directly).

### 4. Transfer Management (`internal/transfer`)

- **`Manager`** tracks active and finished jobs, hands out IDs, and keeps the
  last 50 finished jobs for `jobs`.
- **`Task`** is one file transfer; **`BatchTask`** is one `mget`/`mput`.
- **`Progress`** computes percentage, speed and ETA.
- Concurrency: each type guards its own state with a `sync.Mutex` and an
  `atomic.Bool` cancellation flag. Callers never hold a lock, so a `*Task` can
  be shared freely between the shell and a background goroutine.

### 5. Background Transfers

`internal/ftptransfer` and `internal/sftptransfer` each open a **new**
connection per job, so the interactive control connection is never shared. They
poll the task's cancellation flag between chunks and report the outcome on the
terminal when they finish.

### 6. Interruption (`internal/keys`)

While a foreground transfer runs, the terminal is switched to cbreak mode so ESC
and Ctrl+B are delivered immediately. Output post-processing and signals stay
enabled, so printing and Ctrl+C keep working. There are three implementations:
termios for Linux, termios for the BSDs and macOS, and console mode plus
`ReadConsoleInput` for Windows; other platforms fall back to a no-op.

## Data Flow

1. **Startup** — `main` parses arguments, prompts for the password, and calls
   `ftpcli.Run` or `sftpcli.Run`.
2. **Connection** — the shell dials, logs in, selects binary mode (FTP),
   reads the working directory and seeds the completion cache.
3. **Command loop** — readline returns a line; the dispatcher runs one command.
   - Simple commands (`ls`, `cd`, `pwd`) go through `session.retry`.
   - Foreground transfers stream in 8 KiB chunks, updating a progress bar and
     polling for ESC / Ctrl+B.
   - `&` sends the transfer to a goroutine through the manager.
4. **Interruption** — ESC aborts and the FTP shell reconnects to clear the
   dirty control connection. Ctrl+B measures how much has already been
   transferred, creates a resuming task, and hands it to a background job.
5. **Reporting** — `jobs` renders the manager's view; `cancel` sets the flag
   the background goroutine is watching.

## Testing Strategy

Unit tests cover the pure logic: glob matching, listing parsing and sorting,
progress and duration formatting, the transfer manager state machine, command
parsing, prompt truncation, Jaro-Winkler suggestions, and the completer.

Integration tests start an in-process FTP server (`internal/ftptest`) or
SSH/SFTP server (`internal/sftptest`) and run the **real compiled binary**
against them with a scripted stdin. Nothing reaches the network, and
`GOTYFTP_HOME` points at a temporary directory so the developer's own
configuration is untouched.
