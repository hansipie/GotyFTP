// Command gotyftp is a command-line FTP/FTPS/SFTP client.
//
// It is a Go port of RustyFTP and keeps the same command set, subcommands and
// interactive shell.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/hansipie/gotyftp/internal/bookmarks"
	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/ftpcli"
	"github.com/hansipie/gotyftp/internal/sftpcli"
)

const programName = "gotyftp"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error: %v", err)))
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage(os.Stderr)
		os.Exit(2)
	}

	switch args[0] {
	case "-?", "--help", "help":
		printUsage(os.Stdout)
		return nil
	case "ftp":
		return runFTP(args[1:])
	case "sftp":
		return runSFTP(args[1:])
	case "connect":
		return runConnect(args[1:])
	case "list-connections":
		return runListConnections(args[1:])
	case "remove-connection":
		return runRemoveConnection(args[1:])
	default:
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Unknown command: %s", args[0])))
		printUsage(os.Stderr)
		os.Exit(2)
		return nil
	}
}

func printUsage(w *os.File) {
	fmt.Fprintf(w, `A command-line FTP/SFTP client

Usage: %s <COMMAND>

Commands:
  ftp                Connect using FTP protocol
  sftp               Connect using SFTP protocol
  connect            Connect using a saved connection
  list-connections   List all saved connections
  remove-connection  Remove a saved connection

Options:
  -?, --help  Print help information
`, programName)
}

// newFlagSet builds a flag set that prints the given usage text and supports
// both -? and --help, matching RustyFTP's clap configuration.
func newFlagSet(name, usage string) (*flag.FlagSet, *bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stdout, usage) }

	help := new(bool)
	fs.BoolVar(help, "?", false, "Print help information")
	fs.BoolVar(help, "help", false, "Print help information")
	return fs, help
}

// stringFlag registers a value under both its long and short names.
func stringFlag(fs *flag.FlagSet, target *string, long, short, usage string) {
	fs.StringVar(target, long, *target, usage)
	fs.StringVar(target, short, *target, usage)
}

// boolFlag registers a switch under both its long and short names.
func boolFlag(fs *flag.FlagSet, target *bool, long, short, usage string) {
	fs.BoolVar(target, long, *target, usage)
	fs.BoolVar(target, short, *target, usage)
}

// uintFlag registers a numeric value under both its long and short names.
func uintFlag(fs *flag.FlagSet, target *uint, long, short, usage string) {
	fs.UintVar(target, long, *target, usage)
	fs.UintVar(target, short, *target, usage)
}

const ftpUsage = `Connect using FTP protocol

Usage: gotyftp ftp --host <HOST> --user <USER> [OPTIONS]

Options:
  -h, --host <HOST>  Server hostname or IP
  -p, --port <PORT>  Port number [default: 21]
  -u, --user <USER>  Username
  -s, --secure       Use secure FTP (FTPS)
  -v, --verbose      Enable verbose mode (show detailed protocol messages)
  -?, --help         Print help information
`

func runFTP(args []string) error {
	fs, help := newFlagSet("ftp", ftpUsage)

	var (
		host, user      string
		secure, verbose bool
		port            = uint(21)
	)
	stringFlag(fs, &host, "host", "h", "Server hostname or IP")
	stringFlag(fs, &user, "user", "u", "Username")
	uintFlag(fs, &port, "port", "p", "Port number")
	boolFlag(fs, &secure, "secure", "s", "Use secure FTP (FTPS)")
	boolFlag(fs, &verbose, "verbose", "v", "Enable verbose mode")

	if err := fs.Parse(args); err != nil {
		return errFlagParsed(err)
	}
	if *help {
		fs.Usage()
		return nil
	}
	if err := requireHostUser(host, user, fs); err != nil {
		return err
	}
	if err := validPort(port); err != nil {
		return err
	}

	password, err := promptPassword("Password: ")
	if err != nil {
		return err
	}
	defer zero(password)

	return ftpcli.Run(host, uint16(port), user, string(password), secure, verbose)
}

const sftpUsage = `Connect using SFTP protocol

Usage: gotyftp sftp --host <HOST> --user <USER> [OPTIONS]

Options:
  -h, --host <HOST>  Server hostname or IP
  -p, --port <PORT>  Port number [default: 22]
  -u, --user <USER>  Username
  -v, --verbose      Enable verbose mode (show detailed protocol messages)
  -?, --help         Print help information
`

func runSFTP(args []string) error {
	fs, help := newFlagSet("sftp", sftpUsage)

	var (
		host, user string
		verbose    bool
		port       = uint(22)
	)
	stringFlag(fs, &host, "host", "h", "Server hostname or IP")
	stringFlag(fs, &user, "user", "u", "Username")
	uintFlag(fs, &port, "port", "p", "Port number")
	boolFlag(fs, &verbose, "verbose", "v", "Enable verbose mode")

	if err := fs.Parse(args); err != nil {
		return errFlagParsed(err)
	}
	if *help {
		fs.Usage()
		return nil
	}
	if err := requireHostUser(host, user, fs); err != nil {
		return err
	}
	if err := validPort(port); err != nil {
		return err
	}

	password, err := promptPassword("Password: ")
	if err != nil {
		return err
	}
	defer zero(password)

	return sftpcli.Run(host, uint16(port), user, string(password), verbose)
}

const connectUsage = `Connect using a saved connection

Usage: gotyftp connect <NAME> [OPTIONS]

Arguments:
  <NAME>  Name of the saved connection

Options:
  -v, --verbose  Enable verbose mode (show detailed protocol messages)
  -?, --help     Print help information
`

func runConnect(args []string) error {
	fs, help := newFlagSet("connect", connectUsage)

	var verbose bool
	boolFlag(fs, &verbose, "verbose", "v", "Enable verbose mode")

	if err := fs.Parse(args); err != nil {
		return errFlagParsed(err)
	}
	if *help {
		fs.Usage()
		return nil
	}
	if fs.NArg() < 1 {
		fs.Usage()
		return errors.New("the name of a saved connection is required")
	}
	name := fs.Arg(0)

	config, err := bookmarks.Load()
	if err != nil {
		return err
	}

	conn, ok := config.Get(name)
	if !ok {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Connection '%s' not found", name)))
		fmt.Fprintf(os.Stderr, "Use '%s list-connections' to see available connections\n", programName)
		os.Exit(1)
	}

	fmt.Printf("Connecting to %s (%s://%s:%d)...\n", color.Cyan(name), conn.Protocol, conn.Host, conn.Port)

	password, err := promptPassword(fmt.Sprintf("Password for %s: ", conn.User))
	if err != nil {
		return err
	}
	defer zero(password)

	switch conn.Protocol {
	case bookmarks.ProtocolFTP:
		return ftpcli.Run(conn.Host, conn.Port, conn.User, string(password), false, verbose)
	case bookmarks.ProtocolFTPS:
		return ftpcli.Run(conn.Host, conn.Port, conn.User, string(password), true, verbose)
	case bookmarks.ProtocolSFTP:
		return sftpcli.Run(conn.Host, conn.Port, conn.User, string(password), verbose)
	default:
		return fmt.Errorf("connection '%s' uses an unknown protocol %q", name, conn.Protocol)
	}
}

const listConnectionsUsage = `List all saved connections

Usage: gotyftp list-connections

Options:
  -?, --help  Print help information
`

func runListConnections(args []string) error {
	fs, help := newFlagSet("list-connections", listConnectionsUsage)
	if err := fs.Parse(args); err != nil {
		return errFlagParsed(err)
	}
	if *help {
		fs.Usage()
		return nil
	}

	config, err := bookmarks.Load()
	if err != nil {
		return err
	}

	names := config.Names()
	if len(names) == 0 {
		fmt.Println(color.Yellow("No saved connections found."))
		fmt.Println()
		fmt.Println("Save a connection using the 'save-connection' command in the REPL:")
		fmt.Println("  ftp> save-connection myserver")
		return nil
	}

	fmt.Println(color.Bold("Saved connections:"))
	fmt.Println()

	for _, name := range names {
		conn, ok := config.Get(name)
		if !ok {
			continue
		}
		fmt.Printf("  %s ", color.Bold(color.Cyan(name)))
		fmt.Printf("- %s://%s@%s:%s",
			color.Dimmed(conn.Protocol.String()),
			color.Dimmed(conn.User),
			conn.Host,
			color.Dimmed(fmt.Sprint(conn.Port)))
		if conn.Description != "" {
			fmt.Printf(" (%s)", color.Italic(conn.Description))
		}
		fmt.Println()
	}

	fmt.Println()
	fmt.Printf("Connect using: %s\n", color.Green(programName+" connect <name>"))
	return nil
}

const removeConnectionUsage = `Remove a saved connection

Usage: gotyftp remove-connection <NAME>

Arguments:
  <NAME>  Name of the connection to remove

Options:
  -?, --help  Print help information
`

func runRemoveConnection(args []string) error {
	fs, help := newFlagSet("remove-connection", removeConnectionUsage)
	if err := fs.Parse(args); err != nil {
		return errFlagParsed(err)
	}
	if *help {
		fs.Usage()
		return nil
	}
	if fs.NArg() < 1 {
		fs.Usage()
		return errors.New("the name of a saved connection is required")
	}
	name := fs.Arg(0)

	config, err := bookmarks.Load()
	if err != nil {
		return err
	}

	if !config.Remove(name) {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Connection '%s' not found", name)))
		os.Exit(1)
	}
	if err := config.Save(); err != nil {
		return err
	}

	fmt.Println(color.Green(fmt.Sprintf("Connection '%s' removed successfully", name)))
	return nil
}

// requireHostUser enforces the two mandatory connection flags.
func requireHostUser(host, user string, fs *flag.FlagSet) error {
	var missing []string
	if host == "" {
		missing = append(missing, "--host")
	}
	if user == "" {
		missing = append(missing, "--user")
	}
	if len(missing) == 0 {
		return nil
	}

	fs.Usage()
	return fmt.Errorf("the following required arguments were not provided: %s", strings.Join(missing, ", "))
}

func validPort(port uint) error {
	if port == 0 || port > 65535 {
		return fmt.Errorf("invalid port number: %d", port)
	}
	return nil
}

// errFlagParsed turns flag's help request into a clean exit.
func errFlagParsed(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

// promptPassword reads a password without echoing it. The returned bytes
// should be wiped with zero once the session ends.
//
// Note: Go strings are immutable, so the copy handed to the protocol clients
// cannot be wiped; this is best-effort, unlike RustyFTP's `zeroize`.
func promptPassword(prompt string) ([]byte, error) {
	fmt.Print(prompt)

	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		// Non-interactive input (a pipe or a test harness): read a plain line.
		var line string
		if _, err := fmt.Scanln(&line); err != nil {
			return nil, fmt.Errorf("failed to read password: %w", err)
		}
		return []byte(line), nil
	}

	password, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return nil, fmt.Errorf("failed to read password: %w", err)
	}
	return password, nil
}

// zero overwrites a secret held in memory.
func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
