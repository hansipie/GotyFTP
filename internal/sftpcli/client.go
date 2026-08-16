// Package sftpcli implements the interactive SFTP shell.
//
// It is the Go counterpart of RustyFTP's `sftp_client` module: a REPL over one
// SSH session, with automatic reconnection on network errors, path completion,
// and foreground transfers that can be cancelled or pushed to the background.
package sftpcli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"strings"

	"github.com/chzyer/readline"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/hansipie/gotyftp/internal/banner"
	"github.com/hansipie/gotyftp/internal/bookmarks"
	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/common"
	"github.com/hansipie/gotyftp/internal/help"
	"github.com/hansipie/gotyftp/internal/listing"
	"github.com/hansipie/gotyftp/internal/sftptransfer"
	"github.com/hansipie/gotyftp/internal/sshclient"
	"github.com/hansipie/gotyftp/internal/transfer"
	"github.com/hansipie/gotyftp/internal/verbose"
)

// commands is the completion vocabulary of the SFTP shell.
var commands = []string{
	"help", "ls", "list", "pwd", "cd", "mkdir", "rmdir",
	"get", "download", "put", "upload", "mget", "mput",
	"delete", "rm", "rename", "mv", "stat", "lcd", "lpwd", "lls",
	"jobs", "cancel", "clear-jobs", "save-connection", "delete-connection",
	"verbose", "quit", "exit", "bye",
}

// remoteCommands take a remote path as their argument.
var remoteCommands = []string{
	"cd", "get", "download", "delete", "rm", "rename", "mv", "rmdir", "ls", "list", "stat",
}

// session holds the state of one interactive SFTP connection.
type session struct {
	creds       sshclient.Credentials
	ssh         *ssh.Client
	client      *sftp.Client
	currentDir  string
	manager     *transfer.Manager
	remoteFiles *common.RemoteFiles
}

// resolvePath resolves a possibly relative path against the current directory.
func (s *session) resolvePath(path string) string {
	return sftptransfer.ResolvePath(s.currentDir, path)
}

// Run connects to an SFTP server and starts the interactive shell.
func Run(host string, port uint16, user, password string, verboseMode bool) error {
	if verboseMode {
		verbose.Enable()
		verbose.Info("Verbose mode enabled")
	}

	banner.Print("SFTP", banner.Version)

	fmt.Printf("Connecting to %s:%d via SFTP...\n", host, port)
	verbose.Info("Initiating SSH connection to %s:%d", host, port)

	s := &session{
		creds:   sshclient.Credentials{Host: host, Port: port, User: user, Password: password},
		manager: transfer.NewManager(),
	}

	sshConn, client, err := sshclient.Dial(s.creds, true)
	if err != nil {
		return err
	}
	s.ssh, s.client = sshConn, client
	defer s.close()

	fmt.Println(color.Green("Connected successfully!"))
	fmt.Println("Type 'help' for available commands")
	fmt.Println()

	verbose.Cmd("REALPATH - Getting current directory")
	s.currentDir, err = s.client.Getwd()
	if err != nil || s.currentDir == "" {
		s.currentDir = "/"
	}
	verbose.Resp("Current directory: %s", s.currentDir)

	completer := common.NewCommandCompleter(commands, remoteCommands)
	s.remoteFiles = completer.RemoteFiles()

	rl, err := readline.NewEx(&readline.Config{
		Prompt:            common.FormatPrompt("sftp", s.currentDir),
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

// close releases the SFTP subsystem and the SSH connection.
func (s *session) close() {
	if s.client != nil {
		s.client.Close()
	}
	if s.ssh != nil {
		s.ssh.Close()
	}
}

// isConnectionError reports whether err means the session is gone and a
// reconnect is worth attempting.
func isConnectionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if errors.Is(err, sftp.ErrSSHFxConnectionLost) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}

	// Anything that made it past the checks above but still mentions a broken
	// link, as RustyFTP's message sniffing did.
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "broken pipe") || strings.Contains(msg, "connection")
}

// retry runs op and, if it failed for a network reason, reconnects and runs it
// once more. It is the Go form of RustyFTP's sftp_retry! macro.
func (s *session) retry(op func(*sftp.Client) error) error {
	err := op(s.client)
	if err == nil || !isConnectionError(err) {
		return err
	}

	fmt.Fprintln(os.Stderr, color.Yellow("Connection lost. Reconnecting..."))

	sshConn, client, dialErr := sshclient.Dial(s.creds, true)
	if dialErr != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Failed to reconnect: %v", dialErr)))
		return err
	}

	s.close()
	s.ssh, s.client = sshConn, client

	fmt.Fprintln(os.Stderr, color.Green("Reconnected. Retrying command..."))
	return op(s.client)
}

// refreshRemoteCache reloads the remote file names used for completion.
func (s *session) refreshRemoteCache() {
	entries, err := s.client.ReadDir(s.currentDir)
	if err != nil {
		return
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if name := entry.Name(); name != "." && name != ".." {
			names = append(names, name)
		}
	}
	s.remoteFiles.Set(names)
}

// loop is the read-eval-print loop.
func (s *session) loop(rl *readline.Instance) {
	for {
		rl.SetPrompt(common.FormatPrompt("sftp", s.currentDir))

		line, err := rl.Readline()
		switch {
		case err == readline.ErrInterrupt:
			fmt.Println(color.Yellow("CTRL-C pressed, use 'quit' to exit"))
			continue
		case err == io.EOF:
			fmt.Println(color.Yellow("CTRL-D pressed, disconnecting..."))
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
			help.PrintSFTPCommand(parts[1])
		} else {
			common.PrintSFTPHelp()
		}

	case "ls", "list":
		s.cmdList(parts)

	case "pwd":
		verbose.Info("Current working directory: %s", s.currentDir)
		fmt.Println(s.currentDir)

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

	case "stat":
		s.cmdStat(parts)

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
		common.CmdSaveConnection(parts, bookmarks.Connection{
			Protocol: bookmarks.ProtocolSFTP,
			Host:     s.creds.Host,
			Port:     s.creds.Port,
			User:     s.creds.User,
		})

	case "delete-connection":
		common.CmdDeleteConnection(parts)

	case "verbose":
		common.CmdVerbose(parts)

	case "quit", "exit", "bye":
		fmt.Println(color.Yellow("Disconnecting..."))
		return true

	default:
		common.PrintUnknownCommand(parts[0], commands)
	}
	return false
}

func (s *session) cmdList(parts []string) {
	detailed, sortBy, pathArg := parseListOptions(parts)

	targetPath := s.currentDir
	if pathArg != "" {
		targetPath = s.resolvePath(pathArg)
	}

	verbose.Cmd("READDIR %s", targetPath)

	var infos []fs.FileInfo
	err := s.retry(func(client *sftp.Client) error {
		var err error
		infos, err = client.ReadDir(targetPath)
		if err != nil {
			return fmt.Errorf("failed to list directory: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error listing files: %v", err)))
		return
	}
	verbose.Resp("Received %d entries", len(infos))

	entries := make([]listing.FileEntry, 0, len(infos))
	names := make([]string, 0, len(infos))
	for _, info := range infos {
		entry := toFileEntry(info)
		entries = append(entries, entry)
		names = append(names, entry.Name)
	}
	s.remoteFiles.Set(names)

	listing.SortEntries(entries, sortBy)
	if detailed {
		listing.PrintDetailed(entries)
	} else {
		listing.PrintSimple(entries)
	}
}

// toFileEntry converts an SFTP stat result into a listing entry.
func toFileEntry(info fs.FileInfo) listing.FileEntry {
	entry := listing.FileEntry{
		Name:        info.Name(),
		IsDir:       info.IsDir(),
		Size:        uint64(info.Size()),
		Permissions: permString(info),
		Modified:    info.ModTime(),
		HasModified: !info.ModTime().IsZero(),
	}

	if stat, ok := info.Sys().(*sftp.FileStat); ok {
		entry.Owner = fmt.Sprint(stat.UID)
		entry.Group = fmt.Sprint(stat.GID)
	}
	return entry
}

// permString renders a Unix-style permission string, as the FTP listing
// parser produces for the other protocol.
func permString(info fs.FileInfo) string {
	perm := info.Mode().Perm()
	bits := []struct {
		mask fs.FileMode
		char byte
	}{
		{0o400, 'r'}, {0o200, 'w'}, {0o100, 'x'},
		{0o040, 'r'}, {0o020, 'w'}, {0o010, 'x'},
		{0o004, 'r'}, {0o002, 'w'}, {0o001, 'x'},
	}

	out := make([]byte, 0, 10)
	if info.IsDir() {
		out = append(out, 'd')
	} else {
		out = append(out, '-')
	}
	for _, bit := range bits {
		if perm&bit.mask != 0 {
			out = append(out, bit.char)
		} else {
			out = append(out, '-')
		}
	}
	return string(out)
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

func (s *session) cmdCd(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: cd <directory>") {
		return
	}

	fullPath := s.resolvePath(parts[1])
	verbose.Cmd("STAT %s", fullPath)

	var info fs.FileInfo
	err := s.retry(func(client *sftp.Client) error {
		var err error
		info, err = client.Stat(fullPath)
		if err != nil {
			return fmt.Errorf("failed to stat directory: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error changing directory: %v", err)))
		return
	}

	if !info.IsDir() {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("%s: Not a directory", fullPath)))
		return
	}

	verbose.Cmd("REALPATH %s", fullPath)

	var resolved string
	err = s.retry(func(client *sftp.Client) error {
		var err error
		resolved, err = client.RealPath(fullPath)
		if err != nil {
			return fmt.Errorf("failed to resolve path: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error resolving path: %v", err)))
		return
	}

	s.currentDir = resolved
	verbose.Resp("Changed to directory: %s", s.currentDir)
	fmt.Println(color.Green(fmt.Sprintf("Changed directory to %s", s.currentDir)))

	s.refreshRemoteCache()
}

func (s *session) cmdMkdir(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: mkdir <directory>") {
		return
	}

	target := s.resolvePath(parts[1])
	err := s.retry(func(client *sftp.Client) error {
		if err := client.Mkdir(target); err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}
		// pkg/sftp creates with the server default; apply the mode separately.
		_ = client.Chmod(target, 0o755)
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error creating directory: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Created directory %s", target)))
}

func (s *session) cmdRmdir(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: rmdir <directory> [-f]") {
		return
	}

	// -f skips the confirmation prompt.
	force := len(parts) > 2 && parts[2] == "-f"
	target := s.resolvePath(parts[1])

	if !force && !common.Confirm(fmt.Sprintf("Remove directory '%s'?", parts[1])) {
		fmt.Println(color.Yellow("Remove cancelled."))
		return
	}

	err := s.retry(func(client *sftp.Client) error {
		if err := client.RemoveDirectory(target); err != nil {
			return fmt.Errorf("failed to remove directory: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error removing directory: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Removed directory %s", target)))
}

func (s *session) cmdDelete(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: delete <file> [-f]") {
		return
	}

	// -f skips the confirmation prompt.
	force := len(parts) > 2 && parts[2] == "-f"
	target := s.resolvePath(parts[1])

	if !force && !common.Confirm(fmt.Sprintf("Delete '%s'?", parts[1])) {
		fmt.Println(color.Yellow("Delete cancelled."))
		return
	}

	err := s.retry(func(client *sftp.Client) error {
		if err := client.Remove(target); err != nil {
			return fmt.Errorf("failed to delete file: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error deleting file: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Deleted %s", target)))
}

func (s *session) cmdRename(parts []string) {
	if !common.RequireArgs(parts, 3, "Usage: rename <old_name> <new_name>") {
		return
	}

	oldPath := s.resolvePath(parts[1])
	newPath := s.resolvePath(parts[2])

	err := s.retry(func(client *sftp.Client) error {
		if err := client.Rename(oldPath, newPath); err != nil {
			return fmt.Errorf("failed to rename file: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error renaming file: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("Renamed %s to %s", oldPath, newPath)))
}

func (s *session) cmdStat(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: stat <file>") {
		return
	}

	target := s.resolvePath(parts[1])

	var info fs.FileInfo
	err := s.retry(func(client *sftp.Client) error {
		var err error
		info, err = client.Stat(target)
		if err != nil {
			return fmt.Errorf("failed to get file stats: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error getting file stats: %v", err)))
		return
	}

	fileType := "File"
	if info.IsDir() {
		fileType = "Directory"
	}

	fmt.Printf("File: %s\n", target)
	fmt.Printf("Size: %s bytes\n", color.Yellow(fmt.Sprint(info.Size())))
	fmt.Printf("Type: %s\n", fileType)

	if stat, ok := info.Sys().(*sftp.FileStat); ok {
		fmt.Printf("UID: %d\n", stat.UID)
		fmt.Printf("GID: %d\n", stat.GID)
		fmt.Printf("Permissions: %o\n", stat.Mode)
	}
}
