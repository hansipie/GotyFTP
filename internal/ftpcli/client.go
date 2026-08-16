// Package ftpcli implements the interactive FTP/FTPS shell.
//
// It is the Go counterpart of RustyFTP's `ftp_client` module: a REPL over a
// single control connection, with automatic reconnection on network errors,
// path completion, and foreground transfers that can be cancelled or pushed to
// the background.
package ftpcli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/chzyer/readline"

	"github.com/hansipie/gotyftp/internal/banner"
	"github.com/hansipie/gotyftp/internal/bookmarks"
	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/common"
	"github.com/hansipie/gotyftp/internal/ftpproto"
	"github.com/hansipie/gotyftp/internal/ftptransfer"
	"github.com/hansipie/gotyftp/internal/help"
	"github.com/hansipie/gotyftp/internal/listing"
	"github.com/hansipie/gotyftp/internal/transfer"
	"github.com/hansipie/gotyftp/internal/verbose"
)

// commands is the completion vocabulary of the FTP shell.
var commands = []string{
	"help", "ls", "list", "pwd", "cd", "mkdir", "rmdir",
	"get", "download", "put", "upload", "mget", "mput",
	"delete", "rm", "rename", "mv", "lcd", "lpwd", "lls",
	"jobs", "cancel", "clear-jobs", "save-connection", "delete-connection",
	"verbose", "quit", "exit", "bye",
}

// remoteCommands take a remote path as their argument.
var remoteCommands = []string{"cd", "get", "download", "delete", "rm", "rename", "mv", "rmdir", "ls", "list"}

// session holds the state of one interactive FTP connection.
type session struct {
	creds       ftptransfer.Credentials
	conn        *ftpproto.Conn
	currentDir  string
	manager     *transfer.Manager
	remoteFiles *common.RemoteFiles
}

// Run connects to an FTP or FTPS server and starts the interactive shell.
func Run(host string, port uint16, user, password string, secure, verboseMode bool) error {
	if verboseMode {
		verbose.Enable()
		verbose.Info("Verbose mode enabled")
	}

	protocol := "FTP"
	if secure {
		protocol = "FTPS"
	}
	banner.Print(protocol, banner.Version)

	fmt.Printf("Connecting to %s:%d via %s...\n", host, port, protocol)
	verbose.Info("Initiating %s connection to %s:%d", protocol, host, port)

	s := &session{
		creds: ftptransfer.Credentials{
			Host: host, Port: port, User: user, Password: password, Secure: secure,
		},
		manager: transfer.NewManager(),
	}

	conn, err := s.dial()
	if err != nil {
		return err
	}
	s.conn = conn

	fmt.Println(color.Green("Connected successfully!"))
	fmt.Println("Type 'help' for available commands")
	fmt.Println()

	verbose.Cmd("PWD - Getting current directory")
	s.currentDir, err = s.conn.Pwd()
	if err != nil {
		s.currentDir = "/"
	}
	verbose.Resp("Current directory: %s", s.currentDir)

	completer := common.NewCommandCompleter(commands, remoteCommands)
	s.remoteFiles = completer.RemoteFiles()

	rl, err := readline.NewEx(&readline.Config{
		Prompt:            common.FormatPrompt("ftp", s.currentDir),
		HistoryFile:       common.HistoryPath(),
		AutoComplete:      completer,
		InterruptPrompt:   "^C",
		EOFPrompt:         "exit",
		HistorySearchFold: true,
	})
	if err != nil {
		return fmt.Errorf("failed to start the interactive prompt: %w", err)
	}
	defer rl.Close()

	// Seed the completion cache with the current directory.
	s.refreshRemoteCache()

	s.loop(rl)
	return nil
}

// dial opens a control connection, logs in and selects binary mode. It is also
// the reconnection path used after a lost connection or an aborted transfer.
func (s *session) dial() (*ftpproto.Conn, error) {
	verbose.Info("Reconnecting to %s:%d", s.creds.Host, s.creds.Port)

	var (
		conn *ftpproto.Conn
		err  error
	)
	if s.creds.Secure {
		conn, err = ftpproto.ConnectTLS(s.creds.Address())
	} else {
		conn, err = ftpproto.Connect(s.creds.Address())
	}
	if err != nil {
		return nil, fmt.Errorf("failed to connect to FTP server: %w", err)
	}

	verbose.Info("Connection established, logging in as '%s'", s.creds.User)
	if err := conn.Login(s.creds.User, s.creds.Password); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to login: %w", err)
	}

	// Binary mode is required for resume and for any non-text file.
	verbose.Cmd("Setting binary transfer mode")
	if err := conn.TransferTypeBinary(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to set binary transfer mode: %w", err)
	}
	verbose.Resp("Binary mode set")

	return conn, nil
}

// retry runs op and, if it failed for a network reason, reconnects and runs it
// once more. It is the Go form of RustyFTP's ftp_retry! macro.
func (s *session) retry(op func(*ftpproto.Conn) error) error {
	err := op(s.conn)
	if err == nil || !ftpproto.IsConnectionError(err) {
		return err
	}

	fmt.Fprintln(os.Stderr, color.Yellow("Connection lost. Reconnecting..."))

	conn, dialErr := s.dial()
	if dialErr != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Failed to reconnect: %v", dialErr)))
		return err
	}

	// Restore the working directory after reconnection.
	_ = conn.Cwd(s.currentDir)
	s.conn = conn

	fmt.Fprintln(os.Stderr, color.Green("Reconnected. Retrying command..."))
	return op(s.conn)
}

// reconnectQuietly replaces the control connection after an aborted transfer,
// restoring the working directory. It reports whether the directory survived.
func (s *session) reconnectQuietly() (dirRestored bool, err error) {
	conn, err := s.dial()
	if err != nil {
		return false, err
	}
	s.conn = conn

	if err := conn.Cwd(s.currentDir); err == nil {
		return true, nil
	}
	if dir, err := conn.Pwd(); err == nil {
		s.currentDir = dir
	} else {
		s.currentDir = "/"
	}
	return false, nil
}

// refreshRemoteCache reloads the remote file names used for completion.
func (s *session) refreshRemoteCache() {
	lines, err := s.conn.List("")
	if err != nil {
		return
	}

	names := make([]string, 0, len(lines))
	for _, line := range lines {
		if entry, ok := listing.ParseFTPLine(line); ok {
			names = append(names, entry.Name)
		}
	}
	s.remoteFiles.Set(names)
}

// loop is the read-eval-print loop.
func (s *session) loop(rl *readline.Instance) {
	for {
		rl.SetPrompt(common.FormatPrompt("ftp", s.currentDir))

		line, err := rl.Readline()
		switch {
		case err == readline.ErrInterrupt:
			fmt.Println(color.Yellow("CTRL-C pressed, use 'quit' to exit"))
			continue
		case err == io.EOF:
			fmt.Println(color.Yellow("CTRL-D pressed, disconnecting..."))
			_ = s.conn.Quit()
			return
		case err != nil:
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error: %v", err)))
			return
		}

		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}

		parts := common.ParseCommandLine(input)
		if len(parts) == 0 {
			continue
		}

		if quit := s.dispatch(parts); quit {
			return
		}
	}
}

// dispatch runs one command and reports whether the shell should exit.
func (s *session) dispatch(parts []string) bool {
	switch parts[0] {
	case "help":
		if len(parts) > 1 {
			help.PrintFTPCommand(parts[1])
		} else {
			common.PrintFTPHelp()
		}

	case "ls", "list":
		s.cmdList(parts)

	case "pwd":
		s.cmdPwd()

	case "cd":
		s.cmdCd(parts)

	case "mkdir":
		s.cmdMkdir(parts)

	case "rmdir":
		s.cmdRmdir(parts)

	case "get", "download":
		s.cmdGet(parts)

	case "put", "upload":
		s.cmdPut(parts)

	case "mget":
		s.cmdMget(parts)

	case "mput":
		s.cmdMput(parts)

	case "delete", "rm":
		s.cmdDelete(parts)

	case "rename", "mv":
		s.cmdRename(parts)

	case "lcd":
		if err := common.ExecuteLcd(parts); err != nil {
			fmt.Fprintln(os.Stderr, color.Red(err.Error()))
		}

	case "lpwd":
		if err := common.ExecuteLpwd(); err != nil {
			fmt.Fprintln(os.Stderr, color.Red(err.Error()))
		}

	case "lls":
		if err := common.ExecuteLls(parts); err != nil {
			fmt.Fprintln(os.Stderr, color.Red(err.Error()))
		}

	case "jobs":
		common.CmdJobs(s.manager, parts)

	case "cancel":
		common.CmdCancel(s.manager, parts)

	case "clear-jobs":
		common.CmdClearJobs(s.manager)

	case "save-connection":
		s.cmdSaveConnection(parts)

	case "delete-connection":
		common.CmdDeleteConnection(parts)

	case "verbose":
		common.CmdVerbose(parts)

	case "quit", "exit", "bye":
		fmt.Println(color.Yellow("Disconnecting..."))
		_ = s.conn.Quit()
		return true

	default:
		common.PrintUnknownCommand(parts[0], commands)
	}
	return false
}

func (s *session) cmdList(parts []string) {
	detailed, sortBy, path := parseListOptions(parts)

	verbose.Cmd("LIST %s", orDefault(path, "."))

	var lines []string
	err := s.retry(func(conn *ftpproto.Conn) error {
		var err error
		lines, err = conn.List(path)
		return err
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error listing files: %v", err)))
		return
	}
	verbose.Resp("Received %d entries", len(lines))

	entries := make([]listing.FileEntry, 0, len(lines))
	names := make([]string, 0, len(lines))
	for _, line := range lines {
		if entry, ok := listing.ParseFTPLine(line); ok {
			entries = append(entries, entry)
			names = append(names, entry.Name)
		}
	}
	s.remoteFiles.Set(names)

	listing.SortEntries(entries, sortBy)
	if detailed {
		listing.PrintDetailed(entries)
	} else {
		listing.PrintSimple(entries)
	}
}

// parseListOptions reads the -l, -S and -t flags plus an optional path.
func parseListOptions(parts []string) (detailed bool, sortBy listing.SortBy, path string) {
	sortBy = listing.ByName

	for _, arg := range parts[1:] {
		if !strings.HasPrefix(arg, "-") {
			path = arg
			continue
		}
		for _, ch := range arg[1:] {
			switch ch {
			case 'l':
				detailed = true
			case 'S':
				sortBy = listing.BySize
			case 't':
				sortBy = listing.ByDate
			default:
				fmt.Fprintln(os.Stderr, color.Yellow(fmt.Sprintf("Unknown option: -%c", ch)))
			}
		}
	}
	return detailed, sortBy, path
}

func (s *session) cmdPwd() {
	verbose.Cmd("PWD")

	var path string
	err := s.retry(func(conn *ftpproto.Conn) error {
		var err error
		path, err = conn.Pwd()
		return err
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error getting current directory: %v", err)))
		return
	}
	verbose.Resp("Current directory: %s", path)
	fmt.Println(path)
}

func (s *session) cmdCd(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: cd <directory>") {
		return
	}

	target := parts[1]
	verbose.Cmd("CWD %s", target)

	if err := s.retry(func(conn *ftpproto.Conn) error { return conn.Cwd(target) }); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error changing directory: %v", err)))
		return
	}

	if dir, err := s.conn.Pwd(); err == nil {
		s.currentDir = dir
	}
	verbose.Resp("Changed to directory: %s", s.currentDir)
	fmt.Println(color.Green(fmt.Sprintf("Changed directory to %s", s.currentDir)))

	s.refreshRemoteCache()
}

func (s *session) cmdMkdir(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: mkdir <directory>") {
		return
	}

	name := parts[1]
	if err := s.retry(func(conn *ftpproto.Conn) error { return conn.Mkdir(name) }); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error creating directory: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Created directory %s", name)))
}

func (s *session) cmdRmdir(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: rmdir <directory> [-f]") {
		return
	}

	// -f skips the confirmation prompt.
	force := len(parts) > 2 && parts[2] == "-f"
	if !force && !common.Confirm(fmt.Sprintf("Remove directory '%s'?", parts[1])) {
		fmt.Println(color.Yellow("Remove cancelled."))
		return
	}

	name := parts[1]
	if err := s.retry(func(conn *ftpproto.Conn) error { return conn.Rmdir(name) }); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error removing directory: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Removed directory %s", name)))
}

func (s *session) cmdDelete(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: delete <file> [-f]") {
		return
	}

	// -f skips the confirmation prompt.
	force := len(parts) > 2 && parts[2] == "-f"
	if !force && !common.Confirm(fmt.Sprintf("Delete '%s'?", parts[1])) {
		fmt.Println(color.Yellow("Delete cancelled."))
		return
	}

	name := parts[1]
	if err := s.retry(func(conn *ftpproto.Conn) error { return conn.Rm(name) }); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error deleting file: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Deleted %s", name)))
}

func (s *session) cmdRename(parts []string) {
	if !common.RequireArgs(parts, 3, "Usage: rename <old_name> <new_name>") {
		return
	}

	oldName, newName := parts[1], parts[2]
	if err := s.retry(func(conn *ftpproto.Conn) error { return conn.Rename(oldName, newName) }); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error renaming file: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Renamed %s to %s", oldName, newName)))
}

func (s *session) cmdSaveConnection(parts []string) {
	protocol := bookmarks.ProtocolFTP
	if s.creds.Secure {
		protocol = bookmarks.ProtocolFTPS
	}

	common.CmdSaveConnection(parts, bookmarks.Connection{
		Protocol: protocol,
		Host:     s.creds.Host,
		Port:     s.creds.Port,
		User:     s.creds.User,
	})
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
