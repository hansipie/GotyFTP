package common

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hansipie/gotyftp/internal/bookmarks"
	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/transfer"
	"github.com/hansipie/gotyftp/internal/verbose"
)

// RequireArgs validates the argument count of a command, printing usage (and
// any extra hint lines) when it is too short. It reports whether the command
// may proceed.
func RequireArgs(parts []string, minimum int, usage string, extra ...string) bool {
	if len(parts) >= minimum {
		return true
	}
	fmt.Fprintln(os.Stderr, color.Red(usage))
	for _, line := range extra {
		fmt.Fprintln(os.Stderr, line)
	}
	return false
}

// CheckBackground reports whether the command ends with "&" and how many
// arguments precede it.
func CheckBackground(parts []string) (background bool, argCount int) {
	if len(parts) > 0 && parts[len(parts)-1] == "&" {
		return true, len(parts) - 1
	}
	return false, len(parts)
}

// CmdJobs implements `jobs [id]`.
func CmdJobs(manager *transfer.Manager, parts []string) {
	switch len(parts) {
	case 1:
		PrintJobs(manager)
	case 2:
		id, err := strconv.Atoi(parts[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, color.Red("Usage: jobs [transfer_id]"))
			return
		}
		PrintJobDetails(manager, id)
	default:
		fmt.Fprintln(os.Stderr, color.Red("Usage: jobs [transfer_id]"))
	}
}

// CmdCancel implements `cancel <id>`, which accepts both single and batch
// transfer identifiers.
func CmdCancel(manager *transfer.Manager, parts []string) {
	if !RequireArgs(parts, 2, "Usage: cancel <transfer_id>") {
		return
	}

	id, err := strconv.Atoi(parts[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red("Invalid transfer ID"))
		return
	}

	cancelledTask := manager.CancelTransfer(id)
	cancelledBatch := manager.CancelBatchTransfer(id)

	if !cancelledTask && !cancelledBatch {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Transfer #%d not found or already completed", id)))
		return
	}

	kind := "transfer"
	if cancelledBatch {
		kind = "batch transfer"
	}
	fmt.Println(color.Yellow(fmt.Sprintf("Cancelled %s #%d", kind, id)))
}

// CmdClearJobs implements `clear-jobs`.
func CmdClearJobs(manager *transfer.Manager) {
	tasks := manager.ClearCompleted()
	batches := manager.ClearCompletedBatches()
	total := tasks + batches

	if total == 0 {
		fmt.Println(color.Yellow("No completed transfers to clear"))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf(
		"Cleared %d completed transfer(s) from history (%d individual, %d batch)", total, tasks, batches)))
}

// CmdVerbose implements `verbose [on|off]`.
func CmdVerbose(parts []string) {
	if len(parts) < 2 {
		status := "off"
		if verbose.IsEnabled() {
			status = "on"
		}
		fmt.Printf("Verbose mode is currently %s\n", color.Bold(status))
		fmt.Println("Usage: verbose on|off")
		return
	}

	switch strings.ToLower(parts[1]) {
	case "on", "true", "1":
		verbose.Enable()
		fmt.Println(color.Green("Verbose mode enabled"))
	case "off", "false", "0":
		verbose.Disable()
		fmt.Println(color.Green("Verbose mode disabled"))
	default:
		fmt.Fprintln(os.Stderr, color.Yellow("Usage: verbose on|off"))
	}
}

// CmdSaveConnection implements `save-connection <name> [description]`.
func CmdSaveConnection(parts []string, conn bookmarks.Connection) {
	if !RequireArgs(parts, 2, "Usage: save-connection <name> [description]") {
		return
	}

	name := parts[1]
	if len(parts) > 2 {
		conn.Description = strings.Join(parts[2:], " ")
	}

	config, err := bookmarks.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error loading connections config: %v", err)))
		return
	}

	if _, exists := config.Get(name); exists &&
		!Confirm(fmt.Sprintf("Connection '%s' already exists. Overwrite?", name)) {
		fmt.Println(color.Yellow("Save cancelled."))
		return
	}

	config.Add(name, conn)

	if err := config.Save(); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error saving connection: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("✓ Connection '%s' saved successfully", name)))
	fmt.Printf("  Connect using: %s\n", color.Cyan(fmt.Sprintf("gotyftp connect %s", name)))
}

// CmdDeleteConnection implements `delete-connection <name>`.
func CmdDeleteConnection(parts []string) {
	if !RequireArgs(parts, 2, "Usage: delete-connection <name>") {
		return
	}

	name := parts[1]

	config, err := bookmarks.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error loading connections config: %v", err)))
		return
	}

	if _, exists := config.Get(name); !exists {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Connection '%s' not found", name)))
		return
	}

	if !Confirm(fmt.Sprintf("Delete connection '%s'?", name)) {
		fmt.Println(color.Yellow("Deletion cancelled."))
		return
	}

	if !config.Remove(name) {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Failed to delete connection '%s'", name)))
		return
	}
	if err := config.Save(); err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error saving config: %v", err)))
		return
	}
	fmt.Println(color.Green(fmt.Sprintf("✓ Connection '%s' deleted successfully", name)))
}
