// Package sftptransfer runs SFTP transfers in the background.
//
// It is the Go counterpart of RustyFTP's `sftp_transfer` module: every job
// opens its own SSH session so the interactive one stays usable.
package sftptransfer

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pkg/sftp"

	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/sshclient"
	"github.com/hansipie/gotyftp/internal/transfer"
)

// bufferSize is the chunk size used for all copies, matching RustyFTP.
const bufferSize = 8192

// Credentials describe how a background job reconnects to the server.
type Credentials = sshclient.Credentials

// ResolvePath resolves a possibly relative remote path against a directory.
func ResolvePath(remoteDir, path string) string {
	if strings.HasPrefix(path, "/") {
		return path
	}
	return strings.TrimRight(remoteDir, "/") + "/" + path
}

// BackgroundDownload downloads a file in a new goroutine.
func BackgroundDownload(creds Credentials, remoteFile, localFile, remoteDir string, task *transfer.Task, manager *transfer.Manager) {
	go func() {
		err := performDownload(creds, remoteFile, localFile, remoteDir, task)
		finishTask(task, manager, err)
	}()
}

// BackgroundUpload uploads a file in a new goroutine.
func BackgroundUpload(creds Credentials, localFile, remoteFile, remoteDir string, task *transfer.Task, manager *transfer.Manager) {
	go func() {
		err := performUpload(creds, localFile, remoteFile, remoteDir, task)
		finishTask(task, manager, err)
	}()
}

// finishTask records the outcome of a single-file job and retires it.
func finishTask(task *transfer.Task, manager *transfer.Manager, err error) {
	switch {
	case err == nil:
		task.MarkCompleted()
		fmt.Printf("\n%s\n", color.Green(fmt.Sprintf("✓ Transfer #%d completed: %s", task.ID, task.FileName)))
	case errors.Is(err, transfer.ErrCancelled):
		// The cancellation was already reported to the user.
	default:
		task.MarkFailed(err.Error())
		fmt.Fprintf(os.Stderr, "\n%s\n", color.Red(fmt.Sprintf("✗ Transfer #%d failed: %s", task.ID, err)))
	}
	manager.CompleteTransfer(task.ID)
}

// dial opens a non-interactive session for a background job.
func dial(creds Credentials) (*sftp.Client, func(), error) {
	ssh, client, err := sshclient.Dial(creds, false)
	if err != nil {
		return nil, nil, err
	}
	return client, func() {
		client.Close()
		ssh.Close()
	}, nil
}

func performDownload(creds Credentials, remoteFile, localFile, remoteDir string, task *transfer.Task) error {
	resumeOffset := task.ResumeFrom

	client, closeSession, err := dial(creds)
	if err != nil {
		return err
	}
	defer closeSession()

	remotePath := ResolvePath(remoteDir, remoteFile)
	remote, err := client.Open(remotePath)
	if err != nil {
		return err
	}
	defer remote.Close()

	if info, err := remote.Stat(); err == nil {
		task.SetTotalBytes(uint64(info.Size()))
	}

	local, err := openLocalForWrite(localFile, resumeOffset)
	if err != nil {
		return err
	}
	defer local.Close()

	if resumeOffset > 0 {
		if _, err := remote.Seek(int64(resumeOffset), io.SeekStart); err != nil {
			return err
		}
	}

	return copyWithProgress(remote, local, resumeOffset, task)
}

// openLocalForWrite creates the destination file, or opens it for append when
// resuming a partial download.
func openLocalForWrite(path string, resumeOffset uint64) (*os.File, error) {
	if resumeOffset > 0 {
		return os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	}
	return os.Create(path)
}

func performUpload(creds Credentials, localFile, remoteFile, remoteDir string, task *transfer.Task) error {
	resumeOffset := task.ResumeFrom

	client, closeSession, err := dial(creds)
	if err != nil {
		return err
	}
	defer closeSession()

	local, err := os.Open(localFile)
	if err != nil {
		return err
	}
	defer local.Close()

	info, err := local.Stat()
	if err != nil {
		return err
	}
	task.SetTotalBytes(uint64(info.Size()))

	remotePath := ResolvePath(remoteDir, remoteFile)
	remote, err := openRemoteForWrite(client, remotePath, resumeOffset)
	if err != nil {
		return err
	}
	defer remote.Close()

	if resumeOffset > 0 {
		if _, err := local.Seek(int64(resumeOffset), io.SeekStart); err != nil {
			return err
		}
	}

	return copyWithProgress(local, remote, resumeOffset, task)
}

// openRemoteForWrite creates the remote file, or reopens it positioned at
// resumeOffset when continuing a partial upload.
func openRemoteForWrite(client *sftp.Client, path string, resumeOffset uint64) (*sftp.File, error) {
	if resumeOffset == 0 {
		return client.Create(path)
	}

	remote, err := client.OpenFile(path, os.O_WRONLY)
	if err != nil {
		return nil, err
	}
	if _, err := remote.Seek(int64(resumeOffset), io.SeekStart); err != nil {
		remote.Close()
		return nil, err
	}
	return remote, nil
}

// copyWithProgress streams src into dst, reporting progress and stopping as
// soon as the task is cancelled.
func copyWithProgress(src io.Reader, dst io.Writer, startAt uint64, task *transfer.Task) error {
	buf := make([]byte, bufferSize)
	total := startAt

	for {
		if task.IsCancelled() {
			return transfer.ErrCancelled
		}

		n, readErr := src.Read(buf)
		if n > 0 {
			if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
				return writeErr
			}
			total += uint64(n)
			task.UpdateProgress(total)
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// BackgroundBatchDownload downloads every file of a batch in a new goroutine.
func BackgroundBatchDownload(creds Credentials, remoteDir string, task *transfer.BatchTask, manager *transfer.Manager) {
	go func() {
		err := runBatch(creds, remoteDir, task, downloadBatchFile)
		finishBatch(task, manager, err)
	}()
}

// BackgroundBatchUpload uploads every file of a batch in a new goroutine.
func BackgroundBatchUpload(creds Credentials, remoteDir string, task *transfer.BatchTask, manager *transfer.Manager) {
	go func() {
		err := runBatch(creds, remoteDir, task, uploadBatchFile)
		finishBatch(task, manager, err)
	}()
}

// finishBatch records the outcome of a batch job and retires it.
func finishBatch(task *transfer.BatchTask, manager *transfer.Manager, err error) {
	if err == nil {
		task.MarkCompleted()
		fmt.Printf("\n%s\n", color.Green(fmt.Sprintf("✓ Batch transfer #%d completed: %d succeeded, %d failed",
			task.ID, task.CompletedCount(), task.FailedCount())))
	} else {
		task.MarkFailed()
		if !errors.Is(err, transfer.ErrCancelled) {
			fmt.Fprintf(os.Stderr, "\n%s\n", color.Red(fmt.Sprintf("✗ Batch transfer #%d failed: %s", task.ID, err)))
		}
	}
	manager.CompleteBatchTransfer(task.ID)
}

// batchFileFunc transfers one file of a batch and returns its byte count.
type batchFileFunc func(client *sftp.Client, file transfer.BatchFileInfo, remoteDir string, task *transfer.BatchTask, total *uint64) (uint64, error)

// runBatch walks the batch from its current index, applying step to each file.
func runBatch(creds Credentials, remoteDir string, task *transfer.BatchTask, step batchFileFunc) error {
	client, closeSession, err := dial(creds)
	if err != nil {
		return err
	}
	defer closeSession()

	var total uint64
	for {
		if task.IsCancelled() {
			return transfer.ErrCancelled
		}

		idx, file, ok := task.StartNextFile()
		if !ok {
			return nil
		}

		bytes, stepErr := step(client, file, remoteDir, task, &total)
		task.MarkFileResult(idx, bytes, stepErr)

		if stepErr != nil && errors.Is(stepErr, transfer.ErrCancelled) {
			// Stop on the file we were interrupted on, without advancing.
			return stepErr
		}
		task.AdvanceIndex()
	}
}

func downloadBatchFile(client *sftp.Client, file transfer.BatchFileInfo, remoteDir string, task *transfer.BatchTask, total *uint64) (uint64, error) {
	remote, err := client.Open(ResolvePath(remoteDir, file.RemotePath))
	if err != nil {
		return 0, err
	}
	defer remote.Close()

	local, err := os.Create(file.LocalPath)
	if err != nil {
		return 0, err
	}
	defer local.Close()

	return copyBatchFile(remote, local, task, total)
}

func uploadBatchFile(client *sftp.Client, file transfer.BatchFileInfo, remoteDir string, task *transfer.BatchTask, total *uint64) (uint64, error) {
	local, err := os.Open(file.LocalPath)
	if err != nil {
		return 0, err
	}
	defer local.Close()

	info, err := local.Stat()
	if err != nil {
		return 0, err
	}

	remote, err := client.Create(ResolvePath(remoteDir, file.RemotePath))
	if err != nil {
		return 0, err
	}
	defer remote.Close()

	if _, err := copyBatchFile(local, remote, task, total); err != nil {
		return 0, err
	}
	// RustyFTP reports the file's size rather than the number of bytes copied.
	return uint64(info.Size()), nil
}

// copyBatchFile streams one batch file, accumulating batch-wide progress.
func copyBatchFile(src io.Reader, dst io.Writer, task *transfer.BatchTask, total *uint64) (uint64, error) {
	buf := make([]byte, bufferSize)
	var fileBytes uint64

	for {
		if task.IsCancelled() {
			return fileBytes, transfer.ErrCancelled
		}

		n, readErr := src.Read(buf)
		if n > 0 {
			if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
				return fileBytes, writeErr
			}
			fileBytes += uint64(n)
			*total += uint64(n)
			task.UpdateGlobalProgress(*total)
		}
		if readErr == io.EOF {
			return fileBytes, nil
		}
		if readErr != nil {
			return fileBytes, readErr
		}
	}
}
