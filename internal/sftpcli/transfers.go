package sftpcli

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pkg/sftp"

	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/common"
	"github.com/hansipie/gotyftp/internal/keys"
	"github.com/hansipie/gotyftp/internal/pattern"
	"github.com/hansipie/gotyftp/internal/progress"
	"github.com/hansipie/gotyftp/internal/sftptransfer"
	"github.com/hansipie/gotyftp/internal/transfer"
	"github.com/hansipie/gotyftp/internal/verbose"
)

// bufferSize is the chunk size used for foreground copies.
const bufferSize = 8192

// outcome describes how a foreground copy ended.
type outcome int

const (
	copyOK outcome = iota
	copyCancelled
	copyBackgrounded
	copyFailed
)

// copyMsgs are the bar messages used when a copy is interrupted.
type copyMsgs struct {
	cancel     string
	background string
	// abandon leaves the bar where it stopped instead of completing it,
	// which is what batch transfers do.
	abandon bool
}

// copyWithKeys copies src into dst while polling for ESC and Ctrl+B.
func copyWithKeys(src io.Reader, dst io.Writer, bar *progress.Bar, msgs copyMsgs) (uint64, outcome, error) {
	stop := func(msg string) {
		if msgs.abandon {
			bar.AbandonWithMessage(msg)
			return
		}
		bar.FinishWithMessage(msg)
	}

	buf := make([]byte, bufferSize)
	var total uint64

	for {
		switch keys.Check() {
		case keys.Cancel:
			stop(msgs.cancel)
			return total, copyCancelled, nil
		case keys.Background:
			stop(msgs.background)
			return total, copyBackgrounded, nil
		}

		n, readErr := src.Read(buf)
		if n > 0 {
			if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
				return total, copyFailed, fmt.Errorf("Error writing file: %w", writeErr)
			}
			total += uint64(n)
			bar.Inc(uint64(n))
		}
		if readErr == io.EOF {
			return total, copyOK, nil
		}
		if readErr != nil {
			return total, copyFailed, fmt.Errorf("Error reading file: %w", readErr)
		}
	}
}

// localSize returns the size of a local file, or 0 when it cannot be read.
func localSize(path string) uint64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return uint64(info.Size())
}

// remoteSize returns the size of a remote file, or 0 when it cannot be read.
func (s *session) remoteSize(path string) uint64 {
	info, err := s.client.Stat(path)
	if err != nil {
		return 0
	}
	return uint64(info.Size())
}

// cmdGet implements `get <remote> [local] [&]`.
func (s *session) cmdGet(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: get <remote_file> [local_file] [&]",
		"       Add & at the end to run in background") {
		return
	}

	background, argCount := common.CheckBackground(parts)
	if !common.RequireArgs(parts, argCount, "Usage: get <remote_file> [local_file] [&]") {
		return
	}

	remoteFile := parts[1]
	localFile := remoteFile
	if argCount > 2 {
		localFile = parts[2]
	}

	verbose.Info("Downloading '%s' to '%s'", remoteFile, localFile)

	remotePath := s.resolvePath(remoteFile)

	if background {
		task := s.manager.CreateTransfer(
			remoteFile, remotePath, localFile, transfer.Download, s.remoteSize(remotePath))
		fmt.Println(color.Cyan(fmt.Sprintf("Started background transfer #%d (%s)", task.ID, remoteFile)))
		fmt.Println("  Use 'jobs' to monitor progress")
		sftptransfer.BackgroundDownload(s.creds, remotePath, localFile, s.currentDir, task, s.manager)
		return
	}

	verbose.Cmd("OPEN %s", remotePath)
	remote, err := s.client.Open(remotePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error opening remote file: %v", err)))
		return
	}
	defer remote.Close()

	size, known := uint64(0), false
	if info, statErr := remote.Stat(); statErr == nil {
		size, known = uint64(info.Size()), true
		verbose.Resp("File size: %d bytes", size)
	}

	bar := common.CreateSimpleProgressBar(remoteFile, size, known)

	local, err := os.Create(localFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error creating local file: %v", err)))
		return
	}

	restore := keys.Begin()
	total, result, copyErr := copyWithKeys(remote, local, bar, copyMsgs{
		cancel:     "Download cancelled by user",
		background: "Moving to background...",
	})
	restore()
	local.Close()

	if copyErr != nil {
		fmt.Fprintln(os.Stderr, color.Red(copyErr.Error()))
	}

	switch result {
	case copyBackgrounded:
		resumeFrom := localSize(localFile)
		task := s.manager.CreateTransferWithResume(
			remoteFile, remotePath, localFile, transfer.Download, s.remoteSize(remotePath), resumeFrom)
		fmt.Println(color.Cyan(fmt.Sprintf("✓ Moved to background transfer #%d (%s, resuming from %s)",
			task.ID, remoteFile, transfer.FormatBytes(resumeFrom))))
		fmt.Println("  Use 'jobs' to monitor progress")
		sftptransfer.BackgroundDownload(s.creds, remotePath, localFile, s.currentDir, task, s.manager)

	case copyCancelled:
		fmt.Fprintln(os.Stderr, color.Yellow("✗ Transfer cancelled by user"))

	case copyOK:
		bar.FinishWithMessage(fmt.Sprintf("Downloaded %s", remoteFile))
		fmt.Println(color.Green(fmt.Sprintf("✓ Successfully downloaded %s (%d bytes) to %s",
			remoteFile, total, localFile)))
	}
}

// cmdPut implements `put <local> [remote] [&]`.
func (s *session) cmdPut(parts []string) {
	if !common.RequireArgs(parts, 2, "Usage: put <local_file> [remote_file] [&]",
		"       Add & at the end to run in background") {
		return
	}

	background, argCount := common.CheckBackground(parts)
	if !common.RequireArgs(parts, argCount, "Usage: put <local_file> [remote_file] [&]") {
		return
	}

	localFile := parts[1]
	remoteFile := localFile
	if argCount > 2 {
		remoteFile = parts[2]
	}

	remotePath := s.resolvePath(remoteFile)

	if background {
		task := s.manager.CreateTransfer(
			localFile, remotePath, localFile, transfer.Upload, localSize(localFile))
		fmt.Println(color.Cyan(fmt.Sprintf("Started background transfer #%d (%s)", task.ID, localFile)))
		fmt.Println("  Use 'jobs' to monitor progress")
		sftptransfer.BackgroundUpload(s.creds, localFile, remotePath, s.currentDir, task, s.manager)
		return
	}

	local, err := os.Open(localFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error opening local file: %v", err)))
		return
	}
	defer local.Close()

	size, known := uint64(0), false
	if info, statErr := local.Stat(); statErr == nil {
		size, known = uint64(info.Size()), true
	}

	bar := common.CreateSimpleProgressBar(localFile, size, known)

	remote, err := s.client.Create(remotePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error creating remote file: %v", err)))
		return
	}

	restore := keys.Begin()
	total, result, copyErr := copyWithKeys(local, remote, bar, copyMsgs{
		cancel:     "Upload cancelled by user",
		background: "Moving to background...",
	})
	restore()
	remote.Close()

	if copyErr != nil {
		fmt.Fprintln(os.Stderr, color.Red(copyErr.Error()))
	}

	switch result {
	case copyBackgrounded:
		// Whatever the server already stored is where the job resumes.
		resumeFrom := s.remoteSize(remotePath)
		task := s.manager.CreateTransferWithResume(
			localFile, remotePath, localFile, transfer.Upload, localSize(localFile), resumeFrom)
		fmt.Println(color.Cyan(fmt.Sprintf("✓ Moved to background transfer #%d (%s, resuming from %s)",
			task.ID, localFile, transfer.FormatBytes(resumeFrom))))
		fmt.Println("  Use 'jobs' to monitor progress")
		sftptransfer.BackgroundUpload(s.creds, localFile, remotePath, s.currentDir, task, s.manager)

	case copyCancelled:
		fmt.Fprintln(os.Stderr, color.Yellow("✗ Transfer cancelled by user"))

	case copyOK:
		bar.FinishWithMessage(fmt.Sprintf("Uploaded %s", localFile))
		fmt.Println(color.Green(fmt.Sprintf("✓ Successfully uploaded %s (%d bytes) to %s",
			localFile, total, remotePath)))
	}
}

// cmdMget implements `mget <pattern> [&]`.
func (s *session) cmdMget(parts []string) {
	if len(parts) < 2 {
		fmt.Fprintln(os.Stderr, color.Red("Usage: mget <pattern> [&]"))
		fmt.Fprintln(os.Stderr, "  Example: mget *.txt")
		fmt.Fprintln(os.Stderr, "  Example: mget *.pdf & (background mode)")
		return
	}

	pat := parts[1]
	background := len(parts) > 2 && parts[2] == "&"

	var infos []fs.FileInfo
	err := s.retry(func(client *sftp.Client) error {
		var err error
		infos, err = client.ReadDir(s.currentDir)
		if err != nil {
			return fmt.Errorf("failed to list directory: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error listing files: %v", err)))
		return
	}

	// Directories are not candidates for mget.
	var names []string
	for _, info := range infos {
		if !info.IsDir() {
			names = append(names, info.Name())
		}
	}

	matching := pattern.Filter(names, pat)
	if len(matching) == 0 {
		fmt.Println(color.Yellow(fmt.Sprintf("No files matching pattern '%s'", pat)))
		return
	}

	fmt.Println(color.Cyan(fmt.Sprintf("Found %d file(s) matching '%s':", len(matching), pat)))
	for _, name := range matching {
		fmt.Printf("  - %s\n", name)
	}
	fmt.Println()

	if background {
		task := s.manager.CreateBatchTransfer(pat, transfer.Download, s.batchDownloadFiles(matching))
		sftptransfer.BackgroundBatchDownload(s.creds, s.currentDir, task, s.manager)
		fmt.Println(color.Green(fmt.Sprintf(
			"✓ Batch transfer #%d started in background for pattern '%s'", task.ID, pat)))
		fmt.Println(color.Dimmed("  Use 'jobs' to monitor progress, 'cancel <id>' to cancel"))
		return
	}

	successCount, errorCount := 0, 0
	cancelled, backgrounded := false, false

	for idx, remoteFile := range matching {
		if cancelled || backgrounded {
			if cancelled {
				fmt.Println(color.Yellow("Skipped remaining files due to cancellation"))
			}
			break
		}

		remotePath := s.resolvePath(remoteFile)
		fmt.Println(color.Cyan(fmt.Sprintf("Downloading %s...", remoteFile)))

		result, fileErr := s.downloadOne(remotePath, remoteFile)
		if fileErr != nil {
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ %s: %v", remoteFile, fileErr)))
			errorCount++
			continue
		}

		switch result {
		case copyOK:
			fmt.Println(color.Green(fmt.Sprintf("✓ %s", remoteFile)))
			successCount++

		case copyCancelled:
			fmt.Fprintln(os.Stderr, color.Yellow(fmt.Sprintf("✗ %s: Cancelled", remoteFile)))
			cancelled = true
			errorCount++

		case copyBackgrounded:
			backgrounded = true
			fmt.Println()
			fmt.Println(color.Yellow("Moving batch transfer to background..."))

			task := s.manager.CreateBatchTransfer(pat, transfer.Download, s.batchDownloadFiles(matching[idx:]))
			sftptransfer.BackgroundBatchDownload(s.creds, s.currentDir, task, s.manager)

			fmt.Println(color.Green(fmt.Sprintf("✓ Batch transfer #%d continues in background", task.ID)))
			fmt.Println(color.Dimmed("  Use 'jobs' to monitor progress"))

		default:
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ %s: Transfer error", remoteFile)))
			errorCount++
		}
	}

	if !backgrounded {
		fmt.Println()
		fmt.Println(color.Bold(fmt.Sprintf("Summary: %d succeeded, %d failed", successCount, errorCount)))
	}
}

// downloadOne streams a single file of an mget batch.
func (s *session) downloadOne(remotePath, remoteFile string) (outcome, error) {
	remote, err := s.client.Open(remotePath)
	if err != nil {
		return copyFailed, err
	}
	defer remote.Close()

	size, known := uint64(0), false
	if info, statErr := remote.Stat(); statErr == nil {
		size, known = uint64(info.Size()), true
	}

	bar := common.CreateSimpleProgressBar(remoteFile, size, known)

	local, err := os.Create(remoteFile)
	if err != nil {
		return copyFailed, err
	}
	defer local.Close()

	restore := keys.Begin()
	_, result, _ := copyWithKeys(remote, local, bar, copyMsgs{
		cancel:     fmt.Sprintf("Cancelled %s", remoteFile),
		background: "Moving to background...",
		abandon:    true,
	})
	restore()

	if result == copyOK {
		bar.FinishWithMessage(fmt.Sprintf("Downloaded %s", remoteFile))
	}
	return result, nil
}

// batchDownloadFiles describes remote files for a batch download.
func (s *session) batchDownloadFiles(names []string) []transfer.BatchFileInfo {
	files := make([]transfer.BatchFileInfo, 0, len(names))
	for _, name := range names {
		files = append(files, transfer.NewBatchFileInfo(name, name, name, s.remoteSize(s.resolvePath(name))))
	}
	return files
}

// cmdMput implements `mput <pattern> [&]`.
func (s *session) cmdMput(parts []string) {
	if len(parts) < 2 {
		fmt.Fprintln(os.Stderr, color.Red("Usage: mput <pattern> [&]"))
		fmt.Fprintln(os.Stderr, "  Example: mput *.txt")
		fmt.Fprintln(os.Stderr, "  Example: mput *.pdf & (background mode)")
		return
	}

	pat := parts[1]
	background := len(parts) > 2 && parts[2] == "&"

	matching, err := filepath.Glob(pat)
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error reading pattern: %v", err)))
		return
	}
	if len(matching) == 0 {
		fmt.Println(color.Yellow(fmt.Sprintf("No files matching pattern '%s'", pat)))
		return
	}

	fmt.Println(color.Cyan(fmt.Sprintf("Found %d file(s) matching '%s':", len(matching), pat)))
	for _, name := range matching {
		fmt.Printf("  - %s\n", name)
	}
	fmt.Println()

	if background {
		task := s.manager.CreateBatchTransfer(pat, transfer.Upload, batchUploadFiles(matching))
		sftptransfer.BackgroundBatchUpload(s.creds, s.currentDir, task, s.manager)
		fmt.Println(color.Green(fmt.Sprintf(
			"✓ Batch transfer #%d started in background for pattern '%s'", task.ID, pat)))
		fmt.Println(color.Dimmed("  Use 'jobs' to monitor progress, 'cancel <id>' to cancel"))
		return
	}

	successCount, errorCount := 0, 0
	cancelled, backgrounded := false, false

	for idx, localFile := range matching {
		if cancelled || backgrounded {
			if cancelled {
				fmt.Println(color.Yellow("Skipped remaining files due to cancellation"))
			}
			break
		}

		// Only the base name is used remotely; mput does not recurse.
		remotePath := s.resolvePath(filepath.Base(localFile))
		fmt.Println(color.Cyan(fmt.Sprintf("Uploading %s...", localFile)))

		result, fileErr := s.uploadOne(localFile, remotePath)
		if fileErr != nil {
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ %s: %v", localFile, fileErr)))
			errorCount++
			continue
		}

		switch result {
		case copyOK:
			fmt.Println(color.Green(fmt.Sprintf("✓ %s", localFile)))
			successCount++

		case copyCancelled:
			fmt.Fprintln(os.Stderr, color.Yellow(fmt.Sprintf("✗ %s: Cancelled", localFile)))
			cancelled = true
			errorCount++

		case copyBackgrounded:
			backgrounded = true
			fmt.Println()
			fmt.Println(color.Yellow("Moving batch transfer to background..."))

			task := s.manager.CreateBatchTransfer(pat, transfer.Upload, batchUploadFiles(matching[idx:]))
			sftptransfer.BackgroundBatchUpload(s.creds, s.currentDir, task, s.manager)

			fmt.Println(color.Green(fmt.Sprintf("✓ Batch transfer #%d continues in background", task.ID)))
			fmt.Println(color.Dimmed("  Use 'jobs' to monitor progress"))

		default:
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ %s: Transfer error", localFile)))
			errorCount++
		}
	}

	if !backgrounded {
		fmt.Println()
		fmt.Println(color.Bold(fmt.Sprintf("Summary: %d succeeded, %d failed", successCount, errorCount)))
	}
}

// uploadOne streams a single file of an mput batch.
func (s *session) uploadOne(localFile, remotePath string) (outcome, error) {
	local, err := os.Open(localFile)
	if err != nil {
		return copyFailed, err
	}
	defer local.Close()

	size, known := uint64(0), false
	if info, statErr := local.Stat(); statErr == nil {
		size, known = uint64(info.Size()), true
	}

	bar := common.CreateSimpleProgressBar(localFile, size, known)

	remote, err := s.client.Create(remotePath)
	if err != nil {
		return copyFailed, err
	}
	defer remote.Close()

	restore := keys.Begin()
	_, result, _ := copyWithKeys(local, remote, bar, copyMsgs{
		cancel:     fmt.Sprintf("Cancelled %s", localFile),
		background: "Moving to background...",
		abandon:    true,
	})
	restore()

	if result == copyOK {
		bar.FinishWithMessage(fmt.Sprintf("Uploaded %s", localFile))
	}
	return result, nil
}

// batchUploadFiles describes local files for a batch upload.
func batchUploadFiles(paths []string) []transfer.BatchFileInfo {
	files := make([]transfer.BatchFileInfo, 0, len(paths))
	for _, path := range paths {
		files = append(files, transfer.NewBatchFileInfo(
			path, filepath.Base(path), path, localSize(path)))
	}
	return files
}
