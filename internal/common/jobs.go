package common

import (
	"fmt"
	"os"
	"strings"

	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/transfer"
)

// PrintJobs lists every transfer known to the manager.
func PrintJobs(manager *transfer.Manager) {
	transfers := manager.ListAllTransfers()
	batches := manager.ListAllBatchTransfers()
	total := len(transfers) + len(batches)

	if total == 0 {
		fmt.Println(color.Yellow("No transfers found"))
		fmt.Printf("  %s Use 'get <file> &' or 'put <file> &' to start background transfers\n", color.Cyan("Tip:"))
		fmt.Printf("  %s Use 'mget <pattern> &' or 'mput <pattern> &' for batch transfers\n", color.Cyan("Tip:"))
		return
	}

	separator := color.Dimmed(strings.Repeat("─", 100))

	fmt.Println(color.BrightCyan("Transfer Jobs:"))
	fmt.Println(separator)
	fmt.Printf("%-4s %-12s %-10s %-30s %-15s %-10s %-12s\n",
		"ID", "STATUS", "TYPE", "FILE", "SIZE", "PROGRESS", "SPEED")
	fmt.Println(separator)

	for _, task := range transfers {
		prog := task.Progress()
		status := task.Status()

		fmt.Printf("%-4d %-12s %-10s %-30s %-15s %-10s %-12s\n",
			task.ID,
			status.String(),
			task.Direction.String(),
			TruncateRunes(task.FileName, 30),
			transfer.FormatBytes(prog.TotalBytes),
			smallProgressBar(prog),
			speedColumn(status, prog),
		)

		if msg := task.ErrorMessage(); msg != "" {
			fmt.Printf("     %s: %s\n", color.Red("Error"), msg)
		}
	}

	for _, batch := range batches {
		prog := batch.GlobalProgress()
		status := batch.Status()
		display := fmt.Sprintf("%s (%d/%d)", batch.Pattern, batch.CompletedCount(), batch.FileCount())

		fmt.Printf("%-4d %-12s %-10s %-30s %-15s %-10s %-12s\n",
			batch.ID,
			status.String(),
			fmt.Sprintf("Batch %s", batch.Direction),
			TruncateRunes(display, 30),
			transfer.FormatBytes(prog.TotalBytes),
			smallProgressBar(prog),
			speedColumn(status, prog),
		)
	}

	fmt.Println(separator)
	fmt.Printf("  %s Active: %d (+ %d batch) | Total: %d | Use 'jobs <id>' for details | 'cancel <id>' to cancel\n",
		color.Cyan("Summary:"), manager.ActiveCount(), manager.ActiveBatchCount(), total)
}

// smallProgressBar renders the 20-character bar used in the jobs table.
func smallProgressBar(prog transfer.Progress) string {
	if prog.TotalBytes == 0 {
		return "[unknown]"
	}
	percent := prog.Percent()
	filled := clamp(int(percent)/5, 0, 20)
	return fmt.Sprintf("[%s%s] %d%%",
		strings.Repeat("█", filled), strings.Repeat("░", 20-filled), percent)
}

// wideProgressBar renders the 40-character bar used in the details view.
func wideProgressBar(prog transfer.Progress) string {
	percent := prog.Percent()
	filled := clamp(int(percent)*40/100, 0, 40)
	return fmt.Sprintf("[%s%s] %d%%",
		color.Cyan(strings.Repeat("█", filled)),
		color.Dimmed(strings.Repeat("░", 40-filled)),
		percent)
}

func speedColumn(status transfer.Status, prog transfer.Progress) string {
	if status == transfer.Running {
		return transfer.FormatSpeed(prog.Speed())
	}
	return "-"
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

const timeLayout = "2006-01-02 15:04:05"

// PrintJobDetails prints everything known about one transfer or batch.
func PrintJobDetails(manager *transfer.Manager, id int) {
	if task, ok := manager.GetTransfer(id); ok {
		printTransferDetails(task)
		return
	}
	if batch, ok := manager.GetBatchTransfer(id); ok {
		printBatchDetails(batch)
		return
	}
	fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Transfer #%d not found", id)))
}

func printTransferDetails(task *transfer.Task) {
	prog := task.Progress()
	status := task.Status()

	heavy := color.Dimmed(strings.Repeat("═", 60))
	light := color.Dimmed(strings.Repeat("─", 60))

	fmt.Println(color.BrightCyan(fmt.Sprintf("Transfer #%d", task.ID)))
	fmt.Println(heavy)
	fmt.Printf("  %s: %s\n", color.BrightWhite("File"), task.FileName)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Direction"), task.Direction)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Status"), status)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Remote Path"), task.RemotePath)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Local Path"), task.LocalPath)
	fmt.Println(light)

	if prog.TotalBytes > 0 {
		fmt.Printf("  %s: %s / %s (%d%%)\n",
			color.BrightWhite("Progress"),
			transfer.FormatBytes(prog.BytesTransferred),
			transfer.FormatBytes(prog.TotalBytes),
			prog.Percent())
		fmt.Printf("  %s\n", wideProgressBar(prog))
	} else {
		fmt.Printf("  %s: Unknown size\n", color.BrightWhite("Progress"))
	}

	if status == transfer.Running {
		fmt.Printf("  %s: %s\n", color.BrightWhite("Speed"), transfer.FormatSpeed(prog.Speed()))
		if eta, ok := prog.ETA(); ok {
			fmt.Printf("  %s: %s\n", color.BrightWhite("ETA"), transfer.FormatDuration(eta))
		}
	}

	fmt.Println(light)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Started"), task.StartedAt.Format(timeLayout))
	if at, ok := task.CompletedAt(); ok {
		fmt.Printf("  %s: %s\n", color.BrightWhite("Completed"), at.Format(timeLayout))
	}
	fmt.Printf("  %s: %s\n", color.BrightWhite("Duration"), transfer.FormatDuration(task.Duration()))

	if msg := task.ErrorMessage(); msg != "" {
		fmt.Println(light)
		fmt.Printf("  %s: %s\n", color.Red("Error"), msg)
	}

	fmt.Println(heavy)
}

func printBatchDetails(batch *transfer.BatchTask) {
	prog := batch.GlobalProgress()
	status := batch.Status()
	files := batch.Files()

	heavy := color.Dimmed(strings.Repeat("═", 60))
	light := color.Dimmed(strings.Repeat("─", 60))

	fmt.Println(color.BrightCyan(fmt.Sprintf("Batch Transfer #%d", batch.ID)))
	fmt.Println(heavy)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Pattern"), batch.Pattern)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Direction"), batch.Direction)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Status"), status)
	fmt.Printf("  %s: %d total\n", color.BrightWhite("Files"), len(files))
	fmt.Printf("  %s: %s completed, %s failed\n",
		color.BrightWhite("Progress"),
		color.Green(fmt.Sprint(batch.CompletedCount())),
		color.Red(fmt.Sprint(batch.FailedCount())))
	fmt.Println(light)

	if prog.TotalBytes > 0 {
		fmt.Printf("  %s: %s / %s (%d%%)\n",
			color.BrightWhite("Total Size"),
			transfer.FormatBytes(prog.BytesTransferred),
			transfer.FormatBytes(prog.TotalBytes),
			prog.Percent())
		fmt.Printf("  %s\n", wideProgressBar(prog))
	}

	if status == transfer.Running {
		fmt.Printf("  %s: %s\n", color.BrightWhite("Speed"), transfer.FormatSpeed(prog.Speed()))
		if eta, ok := prog.ETA(); ok {
			fmt.Printf("  %s: %s\n", color.BrightWhite("ETA"), transfer.FormatDuration(eta))
		}
	}

	fmt.Println(light)
	fmt.Printf("  %s: %s\n", color.BrightWhite("Started"), batch.StartedAt.Format(timeLayout))
	if at, ok := batch.CompletedAt(); ok {
		fmt.Printf("  %s: %s\n", color.BrightWhite("Completed"), at.Format(timeLayout))
	}
	fmt.Printf("  %s: %s\n", color.BrightWhite("Duration"), transfer.FormatDuration(batch.Duration()))

	fmt.Println(light)
	fmt.Printf("  %s\n", color.BrightWhite("Files:"))
	for idx, file := range files {
		fmt.Printf("    %s %s ", fileStatusIcon(file.Status), file.Filename)

		if file.TotalBytes > 0 {
			if file.Status == transfer.InProgress {
				fmt.Printf("(%s - %d%%)", color.Dimmed(transfer.FormatBytes(file.TotalBytes)), file.Percent())
			} else {
				fmt.Printf("(%s)", color.Dimmed(transfer.FormatBytes(file.TotalBytes)))
			}
		}

		if file.ErrorMessage != "" {
			fmt.Printf(" - %s: %s", color.Red("Error"), file.ErrorMessage)
		}

		fmt.Println()

		// Only the first 20 files are listed when the batch is large.
		if idx == 19 && len(files) > 20 {
			fmt.Printf("    %s ... and %d more files\n", color.Dimmed("⋮"), len(files)-20)
			break
		}
	}

	fmt.Println(heavy)
}

func fileStatusIcon(s transfer.FileStatus) string {
	switch s {
	case transfer.FileCompleted:
		return color.Green("✓")
	case transfer.FileFailed:
		return color.Red("✗")
	case transfer.InProgress:
		return color.Cyan("⋯")
	default:
		return color.Dimmed("○")
	}
}
