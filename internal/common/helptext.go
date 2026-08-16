package common

import (
	"fmt"

	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/verbose"
)

// PrintFTPHelp lists the commands available in the FTP REPL.
func PrintFTPHelp() {
	fmt.Println("Available commands:")
	fmt.Println(color.BrightCyan("  Remote commands:"))
	fmt.Println("  help [command]          - Show this help message or help for a specific command")
	fmt.Println("  ls [-l] [-S|-t] [path]  - List files (use -l for detailed view, -S to sort by size, -t by date)")
	fmt.Println("  pwd                     - Print working directory")
	fmt.Println("  cd <directory>          - Change directory")
	fmt.Println("  mkdir <directory>       - Create directory")
	fmt.Println("  rmdir <directory>       - Remove directory")
	fmt.Println("  get <remote> [local] [&] - Download file (add & for background)")
	fmt.Println("  put <local> [remote] [&] - Upload file (add & for background)")
	fmt.Println("  delete <file>           - Delete file")
	fmt.Println("  rename <old> <new>      - Rename file")
	fmt.Println()
	printCommonHelpSections("  Example: gotyftp ftp --host server.com --user name -v")
}

// PrintSFTPHelp lists the commands available in the SFTP REPL.
func PrintSFTPHelp() {
	fmt.Println("Available commands:")
	fmt.Println(color.BrightCyan("  Remote commands:"))
	fmt.Println("  help [command]          - Show this help message or help for a specific command")
	fmt.Println("  ls [-l] [-S|-t] [path]  - List files (use -l for detailed view, -S to sort by size, -t by date)")
	fmt.Println("  pwd                     - Print working directory")
	fmt.Println("  cd <directory>          - Change directory")
	fmt.Println("  mkdir <directory>       - Create directory")
	fmt.Println("  rmdir <directory>       - Remove directory")
	fmt.Println("  get <remote> [local] [&] - Download file (add & for background)")
	fmt.Println("  put <local> [remote] [&] - Upload file (add & for background)")
	fmt.Println("  delete <file>           - Delete file")
	fmt.Println("  rename <old> <new>      - Rename file")
	fmt.Println("  stat <file>             - Show file statistics")
	fmt.Println()
	printCommonHelpSections("  Example: gotyftp sftp --host server.com --user name -v")
}

// printCommonHelpSections prints the sections shared by both protocols.
// example is the protocol-specific command line shown with the verbose tip.
func printCommonHelpSections(example string) {
	fmt.Println(color.BrightCyan("  Transfer management:"))
	fmt.Println("  jobs [id]               - List transfers or show details")
	fmt.Println("  cancel <id>             - Cancel a transfer")
	fmt.Println("  clear-jobs              - Clear completed transfers")
	fmt.Println()
	fmt.Println(color.BrightCyan("  During transfers:"))
	fmt.Println("  ESC                     - Cancel transfer")
	fmt.Println("  Ctrl+B                  - Move transfer to background")
	fmt.Println()
	fmt.Println(color.BrightCyan("  Local commands:"))
	fmt.Println("  lcd <directory>         - Change local directory")
	fmt.Println("  lpwd                    - Print local working directory")
	fmt.Println("  lls [path]              - List local files")
	fmt.Println()
	fmt.Println(color.BrightCyan("  Connection management:"))
	fmt.Println("  save-connection <name> [desc] - Save current connection for quick access")
	fmt.Println("  delete-connection <name>      - Delete a saved connection")
	fmt.Println()
	fmt.Println(color.BrightCyan("  Other:"))
	fmt.Println("  verbose [on|off]        - Show or toggle verbose mode")
	fmt.Println("  quit                    - Disconnect and exit")
	fmt.Println()

	if verbose.IsEnabled() {
		fmt.Println(color.Bold(color.BrightGreen("  VERBOSE MODE ENABLED")))
		fmt.Println("  Protocol commands and responses are being logged")
		fmt.Println("  [VERBOSE] messages show detailed server communication")
		return
	}

	fmt.Println(color.BrightYellow("  Tip:"))
	fmt.Println("  Use 'verbose on' or -v flag to see detailed protocol messages")
	fmt.Println(example)
}
