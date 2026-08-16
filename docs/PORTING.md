# Porting Notes: RustyFTP → GotyFTP

GotyFTP is a functional port of the Rust project **RustyFTP** to Go. The goal
was iso-functionality: same subcommands, same REPL commands, same aliases, same
messages, same colours, same job semantics.

This document records how each piece was translated and where GotyFTP
deliberately differs.

---

## 1. Module Mapping

| RustyFTP (`src/`) | GotyFTP | Notes |
|---|---|---|
| `main.rs` | `main.go` | CLI parsing, password prompt, subcommand dispatch |
| `ftp_client.rs` | `internal/ftpcli/{client,transfers}.go` | FTP/FTPS REPL |
| `sftp_client.rs` | `internal/sftpcli/{client,transfers}.go` | SFTP REPL |
| `ftp_transfer.rs` | `internal/ftptransfer` | Background FTP jobs |
| `sftp_transfer.rs` | `internal/sftptransfer` | Background SFTP jobs |
| `transfer_manager.rs` | `internal/transfer` | Task, batch task and manager |
| `common.rs` | `internal/common` (4 files) | Split into `common`, `completer`, `commands`, `jobs`, `helptext` |
| `listing.rs` | `internal/listing` | LIST parsing and table rendering |
| `pattern.rs` | `internal/pattern` | Glob matching |
| `bookmarks.rs` | `internal/bookmarks` | TOML connection store |
| `help.rs` | `internal/help` | Per-command help pages |
| `banner.rs` | `internal/banner` | Startup banner |
| `verbose.rs` | `internal/verbose` | Verbose logging |
| `mutex_utils.rs` | *(dropped)* | Go mutexes do not poison, so `safe_lock` has no equivalent |
| `command_helpers.rs` | `internal/common/commands.go` | `validate_args!` → `RequireArgs`, `check_background!` → `CheckBackground` |
| *(new)* | `internal/ftpproto` | Hand-written FTP protocol client |
| *(new)* | `internal/keys` | ESC / Ctrl+B polling |
| *(new)* | `internal/progress` | Progress bars |
| *(new)* | `internal/color` | ANSI styling |
| *(new)* | `internal/sshclient` | SSH dialling and host key policy |
| *(new)* | `internal/ftptest`, `internal/sftptest` | In-process servers for the tests |

---

## 2. Dependency Mapping

| Rust crate | Go replacement | Why |
|---|---|---|
| `clap` | stdlib `flag` | Enough for five subcommands; keeps `-?`/`--help` and `-h` as `--host` |
| `suppaftp` | `internal/ftpproto` (own code) | See §3 |
| `ssh2` | `golang.org/x/crypto/ssh` + `github.com/pkg/sftp` | Pure Go, no libssh2 C dependency |
| `anyhow` | stdlib `errors` / `fmt.Errorf("%w")` | Wrapping and `errors.Is` cover the same ground |
| `rpassword` | `golang.org/x/term` | `ReadPassword` |
| `owo-colors` | `internal/color` | 30 lines of ANSI constants, no dependency |
| `rustyline` | `github.com/chzyer/readline` | History file, completion, Ctrl+C/Ctrl+D handling |
| `dirs` | `os.UserHomeDir` | stdlib |
| `indicatif` | `internal/progress` | Reproduces the exact bar template |
| `crossterm` | `internal/keys` | cbreak-mode polling per OS |
| `chrono` | stdlib `time` | |
| `strsim` | `internal/common` (`jaroWinkler`) | Ported to match `strsim`'s uncapped prefix bonus |
| `serde` + `toml` | `github.com/BurntSushi/toml` | Same file format |
| `glob` | stdlib `path/filepath.Glob` | |
| `zeroize` | best-effort byte wiping | See §4 |

---

## 3. Why GotyFTP Speaks FTP Directly

The obvious Go choice, `github.com/jlaffaye/ftp`, returns **parsed** entries
(`Name`, `Size`, `Time`) from `LIST`. RustyFTP's `ls -l` shows **permissions,
owner and group**, which that API discards. It also has no callback-driven
`RETR`, which is how RustyFTP streams a download while polling the keyboard.

`internal/ftpproto` therefore implements the subset of RFC 959 the client
needs, mirroring the `suppaftp` surface RustyFTP used:

- `Connect` / `ConnectTLS`, `Login`, `TransferTypeBinary`, `Quit`
- `Pwd`, `Cwd`, `Mkdir`, `Rmdir`, `Rm`, `Rename`, `Size`
- `List` → raw lines, parsed by `internal/listing`
- `Retr(path, func(io.Reader) error)` → the callback shape RustyFTP relies on
- `PutFile(path, io.Reader)`
- `ResumeTransfer(offset)` → `REST` before the next transfer

Passive mode tries `EPSV` first and falls back to `PASV`, remembering the
failure so it only asks once. The data connection is opened to the **control
connection's host**, not the address the server advertises, which keeps
transfers working behind NAT.

It is covered by `internal/ftpproto/ftpproto_test.go`, which drives it against
the in-process server in `internal/ftptest`.

---

## 4. Deliberate Differences

### 4.1 FTPS is actually encrypted (security fix)

In RustyFTP, `reconnect_ftp` ignores its `_secure` parameter and always opens a
plain connection. `--secure` therefore only changed the banner and the protocol
recorded in `connections.toml`: **traffic was never encrypted**.

GotyFTP implements explicit FTPS properly: `AUTH TLS`, then `PBSZ 0` and
`PROT P` so the data channel is protected too, with certificate verification
on. Consequence: `--secure` against a server that does not support TLS now
fails instead of silently connecting in the clear.

### 4.2 SSH host keys are verified (security fix)

RustyFTP never checks the SSH host key, so any server can impersonate any
other. GotyFTP verifies against `~/.gotyftp/known_hosts` and `~/.ssh/known_hosts`:

- **Known and matching** → connect.
- **Unknown** → show the SHA256 fingerprint and ask, like `ssh` does. Accepting
  appends the key to `~/.gotyftp/known_hosts`.
- **Mismatched** → refuse, and say which entry to remove.

Background jobs never prompt: by the time they run, the interactive session has
already recorded the key.

### 4.3 Password wiping is best-effort

`zeroize` guarantees the password buffer is cleared. In Go, the bytes read from
the terminal are wiped, but the `string` copy handed to the protocol clients is
immutable and cannot be. This is a language limitation, documented on
`promptPassword`.

### 4.4 Configuration directory

`~/.rustyftp` became `~/.gotyftp`, and can be overridden with the `GOTYFTP_HOME`
environment variable (which the tests rely on). The `connections.toml` format is
unchanged, so an existing RustyFTP file can simply be copied over.

### 4.5 Completion cannot insert an opening quote

RustyFTP's completer replaces the typed text, so it can wrap a name containing
spaces in quotes. `chzyer/readline` only ever *appends* at the cursor. GotyFTP
closes a quote you already opened, but cannot add the opening one for you.

### 4.6 ESC and Ctrl+B work without pressing Enter

RustyFTP polls the keyboard through `crossterm` while the terminal is still in
canonical mode — `rustyline` restores it as soon as the prompt returns — so a
keypress is typically only delivered once Enter is pressed. GotyFTP switches to
cbreak mode for the duration of a transfer (`internal/keys`), which is what the
help text has always promised. Output post-processing and signal generation stay
enabled, so printing and Ctrl+C are unaffected.

### 4.7 SFTP upload resume actually resumes

RustyFTP's `perform_sftp_upload` reopens the remote file with `Sftp::open`,
which is read-only, so a resumed SFTP upload could not write. GotyFTP uses
`OpenFile(path, O_WRONLY)` and seeks to the resume offset.

---

## 5. Faithfully Reproduced Quirks

These are cosmetic defects inherited from RustyFTP. They were kept so the two
programs behave identically; each is a one-line fix if you want it gone.

| Quirk | Where |
|---|---|
| `jobs` pads the STATUS column *after* colouring it, so ANSI bytes count toward the width and the column looks short | `internal/common/jobs.go` |
| The `ls -l` header pads PERMS to 11 characters while the rows do not pad at all, shifting the header by one | `internal/listing/listing.go` |
| `mput` (FTP) and `put`/`mput` (SFTP) show "Downloading &lt;file&gt;" on the progress bar while uploading | `internal/ftpcli/transfers.go`, `internal/sftpcli/transfers.go` |
| `get &` with no filename treats `&` as the filename rather than printing usage | `internal/ftpcli/transfers.go` |
| A file cancelled during `mget`/`mput` is counted in the "failed" total of the summary | `internal/ftpcli/transfers.go` |

---

## 6. Concurrency Translation

RustyFTP wraps every task in `Arc<Mutex<TransferTask>>` and hands the guard to
callers. GotyFTP keeps the mutex **inside** the type: `*Task` and `*BatchTask`
are safe to share across goroutines and never expose a lock. Cancellation flags
are `atomic.Bool`, matching `AtomicBool`.

Because Go mutexes do not poison, `mutex_utils.rs` and its `safe_lock` recovery
had no counterpart and were dropped.

Every background transfer opens its own connection, exactly as in RustyFTP, so
the interactive control connection is never shared between goroutines.

---

## 7. Test Coverage

The Rust unit tests were ported one-for-one (`pattern`, `listing`,
`transfer`, `common`, `bookmarks`), and the port adds:

- `internal/ftpproto`: reply parsers plus an end-to-end exercise of login,
  `LIST`, `SIZE`, `RETR`, `REST`-based resume, `STOR`, the PASV fallback, and
  the propagation of callback errors.
- `internal/progress`, `internal/keys`, `internal/sftptransfer`: helper tests.
- `integration_test.go` and `integration_sftp_test.go`: the real binary driven
  against in-process FTP and SSH/SFTP servers, covering `pwd`, `ls -l`, `get`,
  `put`, `mget`, `stat`, `mkdir`/`cd`/`rename`/`delete`, the local commands,
  command suggestions, the connection bookmarks, and the host key refusal.

Run everything with `go test ./...`.
