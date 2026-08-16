package ftpcli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/common"
	"github.com/hansipie/gotyftp/internal/ftpproto"
	"github.com/hansipie/gotyftp/internal/ftptransfer"
	"github.com/hansipie/gotyftp/internal/keys"
	"github.com/hansipie/gotyftp/internal/pattern"
	"github.com/hansipie/gotyftp/internal/progress"
	"github.com/hansipie/gotyftp/internal/transfer"
	"github.com/hansipie/gotyftp/internal/verbose"
)

// bufferSize is the chunk size used for foreground copies.
const bufferSize = 8192

// streamOpts configures the messages a foreground copy leaves on the bar.
type streamOpts struct {
	bar       *progress.Bar
	doneMsg   string
	cancelMsg string
	bgMsg     string
	// abandon leaves the bar where it stopped instead of completing it,
	// which is what batch transfers do.
	abandon bool
}

func (o streamOpts) stop(msg string) {
	if o.abandon {
		o.bar.AbandonWithMessage(msg)
		return
	}
	o.bar.FinishWithMessage(msg)
}

// streamWithKeys copies src into dst while polling for ESC and Ctrl+B.
func streamWithKeys(src io.Reader, dst io.Writer, opts streamOpts) error {
	buf := make([]byte, bufferSize)

	for {
		switch keys.Check() {
		case keys.Cancel:
			opts.stop(opts.cancelMsg)
			return transfer.ErrCancelled
		case keys.Background:
			opts.stop(opts.bgMsg)
			return transfer.ErrBackground
		}

		n, readErr := src.Read(buf)
		if n > 0 {
			if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
				return writeErr
			}
			opts.bar.Inc(uint64(n))
		}
		if readErr == io.EOF {
			opts.bar.FinishWithMessage(opts.doneMsg)
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// keyProgressReader feeds an upload while polling for ESC and Ctrl+B.
type keyProgressReader struct {
	inner io.Reader
	opts  streamOpts
}

func (p *keyProgressReader) Read(buf []byte) (int, error) {
	switch keys.Check() {
	case keys.Cancel:
		p.opts.stop(p.opts.cancelMsg)
		return 0, transfer.ErrCancelled
	case keys.Background:
		p.opts.stop(p.opts.bgMsg)
		return 0, transfer.ErrBackground
	}

	n, err := p.inner.Read(buf)
	p.opts.bar.Inc(uint64(n))
	return n, err
}

// localSize returns the size of a local file, or 0 when it cannot be read.
func localSize(path string) uint64 {
	info, err := os.Stat(path)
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

	if background {
		// The size is filled in by the background job once it connects.
		task := s.manager.CreateTransfer(remoteFile, remoteFile, localFile, transfer.Download, 0)
		fmt.Println(color.Cyan(fmt.Sprintf("Started background transfer #%d (%s)", task.ID, remoteFile)))
		fmt.Println("  Use 'jobs' to monitor progress")
		ftptransfer.BackgroundDownload(s.creds, remoteFile, localFile, s.currentDir, task, s.manager)
		return
	}

	verbose.Cmd("SIZE %s", remoteFile)
	fileSize, sizeErr := s.conn.Size(remoteFile)
	if sizeErr == nil {
		verbose.Resp("File size: %d bytes", fileSize)
	}

	verbose.Cmd("RETR %s", remoteFile)
	bar := common.CreateSimpleProgressBar(remoteFile, fileSize, sizeErr == nil)
	opts := streamOpts{
		bar:       bar,
		doneMsg:   fmt.Sprintf("Downloaded %s", remoteFile),
		cancelMsg: "Download cancelled by user",
		bgMsg:     "Moving to background...",
	}

	restore := keys.Begin()
	err := s.conn.Retr(remoteFile, func(r io.Reader) error {
		file, createErr := os.Create(localFile)
		if createErr != nil {
			return createErr
		}
		defer file.Close()
		return streamWithKeys(r, file, opts)
	})
	restore()

	switch {
	case err == nil:
		fmt.Println(color.Green(fmt.Sprintf("✓ Successfully downloaded %s to %s", remoteFile, localFile)))

	case errors.Is(err, transfer.ErrBackground):
		resumeFrom := localSize(localFile)
		var total uint64
		if sizeErr == nil {
			total = fileSize
		}

		task := s.manager.CreateTransferWithResume(
			remoteFile, remoteFile, localFile, transfer.Download, total, resumeFrom)
		fmt.Println(color.Cyan(fmt.Sprintf("✓ Moved to background transfer #%d (%s, resuming from %s)",
			task.ID, remoteFile, transfer.FormatBytes(resumeFrom))))
		fmt.Println("  Use 'jobs' to monitor progress")
		ftptransfer.BackgroundDownload(s.creds, remoteFile, localFile, s.currentDir, task, s.manager)

		if _, rerr := s.reconnectQuietly(); rerr != nil {
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ Failed to reconnect: %v", rerr)))
		}

	case errors.Is(err, transfer.ErrCancelled):
		fmt.Fprintln(os.Stderr, color.Yellow("✗ Transfer cancelled by user"))
		fmt.Fprintln(os.Stderr, color.Cyan("Reconnecting to server..."))
		s.reportReconnect()

	default:
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error downloading file: %v", err)))
	}
}

// reportReconnect reconnects after an aborted transfer and describes the
// outcome to the user.
func (s *session) reportReconnect() {
	restored, err := s.reconnectQuietly()
	switch {
	case err != nil:
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ Failed to reconnect: %v", err)))
	case restored:
		fmt.Fprintln(os.Stderr, color.Green("✓ Reconnected successfully"))
	default:
		fmt.Fprintln(os.Stderr, color.Green(fmt.Sprintf("✓ Reconnected (directory reset to %s)", s.currentDir)))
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

	if background {
		task := s.manager.CreateTransfer(
			localFile, remoteFile, localFile, transfer.Upload, localSize(localFile))
		fmt.Println(color.Cyan(fmt.Sprintf("Started background transfer #%d (%s)", task.ID, localFile)))
		fmt.Println("  Use 'jobs' to monitor progress")
		ftptransfer.BackgroundUpload(s.creds, localFile, remoteFile, s.currentDir, task, s.manager)
		return
	}

	file, err := os.Open(localFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error opening local file: %v", err)))
		return
	}
	defer file.Close()

	size, known := uint64(0), false
	if info, statErr := file.Stat(); statErr == nil {
		size, known = uint64(info.Size()), true
	}

	bar := common.CreateSimpleProgressBar(localFile, size, known)
	bar.SetMessage(fmt.Sprintf("Uploading %s", localFile))
	opts := streamOpts{
		bar:       bar,
		doneMsg:   fmt.Sprintf("Uploaded %s", localFile),
		cancelMsg: "Upload cancelled by user",
		bgMsg:     "Moving to background...",
	}

	restore := keys.Begin()
	err = s.conn.PutFile(remoteFile, &keyProgressReader{inner: file, opts: opts})
	restore()

	switch {
	case err == nil:
		bar.FinishWithMessage(opts.doneMsg)
		fmt.Println(color.Green(fmt.Sprintf("✓ Successfully uploaded %s to %s", localFile, remoteFile)))

	case errors.Is(err, transfer.ErrBackground):
		// Whatever the server already stored is where the job resumes.
		resumeFrom, sizeErr := s.conn.Size(remoteFile)
		if sizeErr != nil {
			resumeFrom = 0
		}

		task := s.manager.CreateTransferWithResume(
			localFile, remoteFile, localFile, transfer.Upload, localSize(localFile), resumeFrom)
		fmt.Println(color.Cyan(fmt.Sprintf("✓ Moved to background transfer #%d (%s, resuming from %s)",
			task.ID, localFile, transfer.FormatBytes(resumeFrom))))
		fmt.Println("  Use 'jobs' to monitor progress")
		ftptransfer.BackgroundUpload(s.creds, localFile, remoteFile, s.currentDir, task, s.manager)

		if _, rerr := s.reconnectQuietly(); rerr != nil {
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ Failed to reconnect: %v", rerr)))
		}

	case errors.Is(err, transfer.ErrCancelled):
		fmt.Fprintln(os.Stderr, color.Yellow("✗ Transfer cancelled by user"))
		fmt.Fprintln(os.Stderr, color.Cyan("Reconnecting to server..."))
		s.reportReconnect()

	default:
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error uploading file: %v", err)))
	}
}

// listFileNames extracts file names (never directories) from raw LIST output.
func listFileNames(lines []string) []string {
	var names []string
	for _, line := range lines {
		fields := strings.Fields(line)
		switch {
		case len(fields) >= 9 && !strings.HasPrefix(fields[0], "d"):
			names = append(names, strings.Join(fields[8:], " "))
		case len(fields) >= 4 && !strings.HasPrefix(fields[0], "d"):
			names = append(names, fields[len(fields)-1])
		}
	}
	return names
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

	var lines []string
	err := s.retry(func(conn *ftpproto.Conn) error {
		var err error
		lines, err = conn.List("")
		return err
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error listing files: %v", err)))
		return
	}

	matching := pattern.Filter(listFileNames(lines), pat)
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
		ftptransfer.BackgroundBatchDownload(s.creds, s.currentDir, task, s.manager)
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

		fmt.Println(color.Cyan(fmt.Sprintf("Downloading %s...", remoteFile)))

		fileSize, sizeErr := s.conn.Size(remoteFile)
		bar := common.CreateSimpleProgressBar(remoteFile, fileSize, sizeErr == nil)
		opts := streamOpts{
			bar:       bar,
			doneMsg:   fmt.Sprintf("Downloaded %s", remoteFile),
			cancelMsg: fmt.Sprintf("Cancelled %s", remoteFile),
			bgMsg:     "Moving to background...",
			abandon:   true,
		}

		restore := keys.Begin()
		fileErr := s.conn.Retr(remoteFile, func(r io.Reader) error {
			file, createErr := os.Create(remoteFile)
			if createErr != nil {
				return createErr
			}
			defer file.Close()
			return streamWithKeys(r, file, opts)
		})
		restore()

		if fileErr == nil {
			fmt.Println(color.Green(fmt.Sprintf("✓ %s", remoteFile)))
			successCount++
			continue
		}

		switch {
		case errors.Is(fileErr, transfer.ErrCancelled):
			fmt.Fprintln(os.Stderr, color.Yellow(fmt.Sprintf("✗ %s: Cancelled", remoteFile)))
			cancelled = true

		case errors.Is(fileErr, transfer.ErrBackground):
			backgrounded = true
			s.continueBatchDownloadInBackground(pat, matching[idx:])

		default:
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ %s: %v", remoteFile, fileErr)))
		}
		errorCount++
	}

	if cancelled {
		fmt.Println()
		fmt.Println(color.Yellow("Reconnecting to restore connection..."))
		if _, rerr := s.reconnectQuietly(); rerr != nil {
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error reconnecting: %v", rerr)))
			fmt.Fprintln(os.Stderr, color.Yellow("Connection may be unstable. Consider restarting."))
		} else {
			fmt.Println(color.Green("Reconnected successfully."))
		}
	}

	if !backgrounded {
		fmt.Println()
		fmt.Println(color.Bold(fmt.Sprintf("Summary: %d succeeded, %d failed", successCount, errorCount)))
	}
}

// batchDownloadFiles describes remote files for a batch download.
func (s *session) batchDownloadFiles(names []string) []transfer.BatchFileInfo {
	files := make([]transfer.BatchFileInfo, 0, len(names))
	for _, name := range names {
		size, err := s.conn.Size(name)
		if err != nil {
			size = 0
		}
		files = append(files, transfer.NewBatchFileInfo(name, name, name, size))
	}
	return files
}

// continueBatchDownloadInBackground hands the remaining files of an
// interrupted mget to a background job, after restoring a clean connection.
func (s *session) continueBatchDownloadInBackground(pat string, remaining []string) {
	fmt.Println()
	fmt.Println(color.Yellow("Moving batch transfer to background..."))
	fmt.Println(color.Dimmed("Reconnecting main connection..."))

	restored, err := s.reconnectQuietly()
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ Failed to reconnect: %v", err)))
		fmt.Fprintln(os.Stderr, color.Yellow("Connection may be unstable. Use 'quit' to exit."))
		return
	}
	if !restored {
		fmt.Fprintln(os.Stderr, color.Yellow(
			fmt.Sprintf("Warning: Could not restore directory %s", s.currentDir)))
	}

	// Sizes are collected over the fresh connection.
	task := s.manager.CreateBatchTransfer(pat, transfer.Download, s.batchDownloadFiles(remaining))
	ftptransfer.BackgroundBatchDownload(s.creds, s.currentDir, task, s.manager)

	fmt.Println(color.Green(fmt.Sprintf("✓ Batch transfer #%d continues in background", task.ID)))
	fmt.Println(color.Dimmed("  Use 'jobs' to monitor progress"))
}

// cmdMput implements `mput [-r] <pattern> [&]`.
func (s *session) cmdMput(parts []string) {
	if len(parts) < 2 {
		fmt.Fprintln(os.Stderr, color.Red("Usage: mput [-r] <pattern> [&]"))
		fmt.Fprintln(os.Stderr, "  Options:")
		fmt.Fprintln(os.Stderr, "    -r  Recursive - include files in subdirectories")
		fmt.Fprintln(os.Stderr, "  Examples:")
		fmt.Fprintln(os.Stderr, "    mput *.txt")
		fmt.Fprintln(os.Stderr, "    mput -r *.pdf")
		fmt.Fprintln(os.Stderr, "    mput -r *.jpg & (background mode)")
		return
	}

	recursive, background, patternIdx := parseMputOptions(parts)
	if patternIdx >= len(parts) {
		fmt.Fprintln(os.Stderr, color.Red("Error: Pattern required after -r"))
		return
	}
	pat := parts[patternIdx]

	matching, err := collectMputFiles(pat, recursive)
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(err.Error()))
		return
	}
	if len(matching) == 0 {
		fmt.Println(color.Yellow(fmt.Sprintf("No files matching pattern '%s'", pat)))
		return
	}

	fmt.Println(color.Cyan(fmt.Sprintf("Found %d file(s) matching '%s':", len(matching), pat)))
	for _, file := range matching {
		fmt.Printf("  - %s\n", file.RelPath)
	}
	if recursive {
		fmt.Println(color.Dimmed("  (recursive mode - includes subdirectories)"))
	}
	fmt.Println()

	if background {
		task := s.manager.CreateBatchTransfer(pat, transfer.Upload, batchUploadFiles(matching, recursive))
		ftptransfer.BackgroundBatchUpload(s.creds, s.currentDir, task, s.manager)
		fmt.Println(color.Green(fmt.Sprintf(
			"✓ Batch transfer #%d started in background for pattern '%s'", task.ID, pat)))
		fmt.Println(color.Dimmed("  Use 'jobs' to monitor progress, 'cancel <id>' to cancel"))
		return
	}

	successCount, errorCount := 0, 0
	cancelled, backgrounded := false, false

	for idx, file := range matching {
		if cancelled || backgrounded {
			if cancelled {
				fmt.Println(color.Yellow("Skipped remaining files due to cancellation"))
			}
			break
		}

		remoteFile := remoteNameFor(file, recursive)
		fmt.Println(color.Cyan(fmt.Sprintf("Uploading %s...", file.RelPath)))

		if recursive {
			s.createRemoteParents(remoteFile)
		}

		fileErr := s.uploadOne(file, remoteFile)
		if fileErr == nil {
			fmt.Println(color.Green(fmt.Sprintf("✓ %s", file.RelPath)))
			successCount++
			continue
		}

		switch {
		case errors.Is(fileErr, transfer.ErrCancelled):
			fmt.Fprintln(os.Stderr, color.Yellow(fmt.Sprintf("✗ %s: Cancelled", file.RelPath)))
			cancelled = true

		case errors.Is(fileErr, transfer.ErrBackground):
			backgrounded = true
			s.continueBatchUploadInBackground(pat, matching[idx:], recursive)

		default:
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ %s: %v", file.RelPath, fileErr)))
		}
		errorCount++
	}

	if cancelled {
		fmt.Println()
		fmt.Println(color.Yellow("Reconnecting to restore connection..."))
		if _, rerr := s.reconnectQuietly(); rerr != nil {
			fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("Error reconnecting: %v", rerr)))
			fmt.Fprintln(os.Stderr, color.Yellow("Connection may be unstable. Consider restarting."))
		} else {
			fmt.Println(color.Green("Reconnected successfully."))
		}
	}

	if !backgrounded {
		fmt.Println()
		fmt.Println(color.Bold(fmt.Sprintf("Summary: %d succeeded, %d failed", successCount, errorCount)))
	}
}

// parseMputOptions reads the -r flag, the trailing & and the pattern position.
func parseMputOptions(parts []string) (recursive, background bool, patternIdx int) {
	patternIdx = 1
	for i, part := range parts {
		if i == 0 {
			continue
		}
		switch part {
		case "-r":
			recursive = true
			patternIdx = i + 1
		case "&":
			background = true
		}
	}
	return recursive, background, patternIdx
}

// collectMputFiles resolves the pattern to local files, walking
// subdirectories in recursive mode and using a plain glob otherwise.
func collectMputFiles(pat string, recursive bool) ([]common.LocalFile, error) {
	if recursive {
		cwd, err := os.Getwd()
		if err != nil {
			cwd = "."
		}
		files, err := common.CollectLocalFilesRecursive(cwd, pat)
		if err != nil {
			return nil, fmt.Errorf("Error collecting files: %w", err)
		}
		return files, nil
	}

	paths, err := filepath.Glob(pat)
	if err != nil {
		return nil, fmt.Errorf("Invalid pattern: %w", err)
	}

	var files []common.LocalFile
	for _, path := range paths {
		info, statErr := os.Stat(path)
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, common.LocalFile{RelPath: filepath.Base(path), FullPath: path})
	}
	return files, nil
}

// remoteNameFor decides the remote path of a local file: recursive uploads
// keep the directory structure, plain ones flatten to the base name.
func remoteNameFor(file common.LocalFile, recursive bool) string {
	if recursive {
		return file.RelPath
	}
	if base := filepath.Base(file.FullPath); base != "" {
		return base
	}
	return file.RelPath
}

// batchUploadFiles describes local files for a batch upload.
func batchUploadFiles(files []common.LocalFile, recursive bool) []transfer.BatchFileInfo {
	out := make([]transfer.BatchFileInfo, 0, len(files))
	for _, file := range files {
		out = append(out, transfer.NewBatchFileInfo(
			file.RelPath, remoteNameFor(file, recursive), file.FullPath, localSize(file.FullPath)))
	}
	return out
}

// createRemoteParents creates each directory leading to remotePath, ignoring
// the errors raised by directories that already exist.
func (s *session) createRemoteParents(remotePath string) {
	parent := filepath.Dir(remotePath)
	if parent == "" || parent == "." || parent == string(filepath.Separator) {
		return
	}

	_ = s.retry(func(conn *ftpproto.Conn) error {
		var current string
		for _, component := range strings.FieldsFunc(parent, func(r rune) bool { return r == '/' || r == '\\' }) {
			if current != "" {
				current += "/"
			}
			current += component
			_ = conn.Mkdir(current)
		}
		return nil
	})
}

// uploadOne streams a single file of an mput batch.
func (s *session) uploadOne(file common.LocalFile, remoteFile string) error {
	local, err := os.Open(file.FullPath)
	if err != nil {
		return err
	}
	defer local.Close()

	size, known := uint64(0), false
	if info, statErr := local.Stat(); statErr == nil {
		size, known = uint64(info.Size()), true
	}

	bar := common.CreateSimpleProgressBar(file.RelPath, size, known)
	opts := streamOpts{
		bar:       bar,
		doneMsg:   fmt.Sprintf("Uploaded %s", file.RelPath),
		cancelMsg: "Cancelled",
		bgMsg:     "Moving to background...",
		abandon:   true,
	}

	restore := keys.Begin()
	defer restore()

	if err := s.conn.PutFile(remoteFile, &keyProgressReader{inner: local, opts: opts}); err != nil {
		return err
	}
	bar.FinishWithMessage(opts.doneMsg)
	return nil
}

// continueBatchUploadInBackground hands the remaining files of an interrupted
// mput to a background job, after restoring a clean connection.
func (s *session) continueBatchUploadInBackground(pat string, remaining []common.LocalFile, recursive bool) {
	fmt.Println()
	fmt.Println(color.Yellow("Moving batch transfer to background..."))
	fmt.Println(color.Dimmed("Reconnecting main connection..."))

	restored, err := s.reconnectQuietly()
	if err != nil {
		fmt.Fprintln(os.Stderr, color.Red(fmt.Sprintf("✗ Failed to reconnect: %v", err)))
		fmt.Fprintln(os.Stderr, color.Yellow("Connection may be unstable. Use 'quit' to exit."))
		return
	}
	if !restored {
		fmt.Fprintln(os.Stderr, color.Yellow(
			fmt.Sprintf("Warning: Could not restore directory %s", s.currentDir)))
	}

	task := s.manager.CreateBatchTransfer(pat, transfer.Upload, batchUploadFiles(remaining, recursive))
	ftptransfer.BackgroundBatchUpload(s.creds, s.currentDir, task, s.manager)

	fmt.Println(color.Green(fmt.Sprintf("✓ Batch transfer #%d continues in background", task.ID)))
	fmt.Println(color.Dimmed("  Use 'jobs' to monitor progress"))
}
