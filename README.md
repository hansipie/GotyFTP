# GotyFTP

![Go](https://img.shields.io/badge/go-1.22%2B-00ADD8.svg)
![License](https://img.shields.io/badge/license-MIT-blue.svg)
![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey.svg)

**A modern, feature-rich FTP/SFTP command-line client written in Go.**

GotyFTP is a terminal file transfer client for developers and power users. It
combines a modern, colorized interface with auto-completion, background
transfers, resumable jobs and robust error handling.

> **Origin:** GotyFTP is a functional port of
> [RustyFTP](https://github.com/hansipie/RustyFTP) to Go. It keeps the same commands, the same
> interactive shell and the same output, with two deliberate security fixes
> described in [docs/PORTING.md](docs/PORTING.md).

> **⚠️ Disclaimer:** Like its Rust ancestor, this project is a study case
> developed with AI assistance. It is functional, but intended primarily for
> learning purposes.

---

## 🚀 Features

### 📡 Protocol Support

- **FTP**: Standard File Transfer Protocol.
- **FTPS**: FTP over TLS (explicit `AUTH TLS`, with a protected data channel).
- **SFTP**: SSH File Transfer Protocol, with `known_hosts` verification.

### 💻 User Interface

- **Interactive REPL**: Shell-like experience with persistent command history.
- **Smart Auto-completion**: Context-aware completion for commands and for
  local and remote paths.
- **Visual Feedback**: Colorized output, progress bars with ETA and speed.
- **Job Control**: Run transfers in the background (`&`), list them, cancel them.

### 🛠 Core Capabilities

- **Batch Operations**: `mget` and `mput` with wildcards (`*.go`, `src/*`).
- **Recursive Uploads**: `mput -r` walks subdirectories (FTP).
- **Resilience**: Automatic resume of interrupted transfers, and reconnection
  when the control connection drops mid-command.
- **Bookmarks**: Save and reuse your favorite connections.

---

## 📦 Installation

### From Source

```bash
git clone https://github.com/hansipie/GotyFTP.git
cd gotyftp
go build -o gotyftp .
```

Or install straight into `$GOPATH/bin`:

```bash
go install github.com/hansipie/gotyftp@latest
```

---

## ⚡ Quick Start

### Connecting

```bash
# Connect to FTP
gotyftp ftp --host ftp.example.com --user myuser

# Connect to SFTP
gotyftp sftp --host sftp.example.com --user myuser

# Connect to FTPS (TLS)
gotyftp ftp --host secure.example.com --user myuser --secure

# Reuse a saved connection
gotyftp connect myserver
```

Use `-?` or `--help` on any subcommand for its options. Note that `-h` is the
short form of `--host`, not of `--help`.

### Common Commands

| Command | Description | Example |
|---------|-------------|---------|
| `ls`, `lls` | List remote/local files | `ls -l` |
| `cd`, `lcd` | Change remote/local directory | `cd /var/www` |
| `get`, `put` | Transfer a single file | `get backup.zip` |
| `mget`, `mput` | Batch transfer (wildcards) | `mput -r src/` |
| `jobs` | List background transfers | `jobs 1` |
| `cancel` | Cancel a transfer | `cancel 1` |
| `stat` | Show file metadata (SFTP) | `stat app.log` |
| `save-connection` | Save the current connection | `save-connection prod` |

### During a Transfer

| Key | Action |
|-----|--------|
| `ESC` | Cancel the transfer |
| `Ctrl+B` | Move the transfer to the background, resuming where it stopped |

---

## 🗂 Files on Disk

GotyFTP keeps its state in `~/.gotyftp` (override with `GOTYFTP_HOME`):

| File | Contents |
|------|----------|
| `connections.toml` | Saved connections. Passwords are never stored. |
| `history` | Command history. |
| `known_hosts` | SSH host keys you accepted. |

---

## 🧪 Development

```bash
go build ./...        # compile everything
go test ./...         # unit and end-to-end tests
go vet ./...          # static checks
gofmt -l .            # formatting check
```

The end-to-end tests start an in-process FTP server
(`internal/ftptest`) and SSH/SFTP server (`internal/sftptest`), then drive the
real binary against them. No network access or external server is needed.

---

## 📚 Documentation

- [Architecture Overview](docs/ARCHITECTURE.md)
- [Porting Notes: RustyFTP → GotyFTP](docs/PORTING.md)
- [Background Transfers Guide](docs/background-transfers.md)

---

## 🤝 Contributing

Contributions are welcome. See [TODO.md](TODO.md) for the current roadmap.

1. Fork the repository
2. Create your feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add some amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

---

## 📄 License

Distributed under the MIT License. See `LICENSE` for more information.

---

Built with ❤️ in Go
