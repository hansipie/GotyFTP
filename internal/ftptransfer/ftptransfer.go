// Package ftptransfer runs FTP transfers in the background.
//
// It is the Go counterpart of RustyFTP's `ftp_transfer` module: every job opens
// its own control connection so the interactive session stays usable, and the
// only way to interrupt it is the task's cancellation flag.
package ftptransfer

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"

	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/ftpproto"
	"github.com/hansipie/gotyftp/internal/transfer"
)

// bufferSize is the chunk size used for all copies, matching RustyFTP.
const bufferSize = 8192

// Credentials describe how a background job reconnects to the server.
type Credentials struct {
	Host     string
	Port     uint16
	User     string
	Password string
	Secure   bool
}

// Address returns the host:port the job dials.
func (c Credentials) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port)))
}

// Dial opens a fresh control connection, logs in and selects binary mode.
func (c Credentials) Dial() (*ftpproto.Conn, error) {
	var (
		conn *ftpproto.Conn
		err  error
	)
	if c.Secure {
		conn, err = ftpproto.ConnectTLS(c.Address())
	} else {
		conn, err = ftpproto.Connect(c.Address())
	}
	if err != nil {
		return nil, err
	}

	if err := conn.Login(c.User, c.Password); err != nil {
		conn.Close()
		return nil, err
	}
	// Binary mode is required for resume and for any non-text file.
	if err := conn.TransferTypeBinary(); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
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

func performDownload(creds Credentials, remoteFile, localFile, remoteDir string, task *transfer.Task) error {
	resumeOffset := task.ResumeFrom

	conn, err := creds.Dial()
	if err != nil {
		return err
	}
	defer conn.Close()

	if err := conn.Cwd(remoteDir); err != nil {
		return err
	}

	if size, err := conn.Size(remoteFile); err == nil {
		task.SetTotalBytes(size)
	}

	file, err := openLocalForWrite(localFile, resumeOffset)
	if err != nil {
		return err
	}
	defer file.Close()

	if resumeOffset > 0 {
		conn.ResumeTransfer(resumeOffset)
	}

	total := resumeOffset
	return conn.Retr(remoteFile, func(r io.Reader) error {
		buf := make([]byte, bufferSize)
		for {
			if task.IsCancelled() {
				return transfer.ErrCancelled
			}

			n, readErr := r.Read(buf)
			if n > 0 {
				if _, writeErr := file.Write(buf[:n]); writeErr != nil {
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
	})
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

	conn, err := creds.Dial()
	if err != nil {
		return err
	}
	defer conn.Close()

	if err := conn.Cwd(remoteDir); err != nil {
		return err
	}

	file, err := os.Open(localFile)
	if err != nil {
		return err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return err
	}
	task.SetTotalBytes(uint64(info.Size()))

	if resumeOffset > 0 {
		if _, err := file.Seek(int64(resumeOffset), io.SeekStart); err != nil {
			return err
		}
		conn.ResumeTransfer(resumeOffset)
	}

	reader := &taskProgressReader{inner: file, task: task, total: resumeOffset}
	return conn.PutFile(remoteFile, reader)
}

// taskProgressReader reports progress and honors cancellation while a file is
// streamed to the server.
type taskProgressReader struct {
	inner io.Reader
	task  *transfer.Task
	total uint64
}

func (p *taskProgressReader) Read(buf []byte) (int, error) {
	if p.task.IsCancelled() {
		return 0, transfer.ErrCancelled
	}

	n, err := p.inner.Read(buf)
	if n > 0 {
		p.total += uint64(n)
		p.task.UpdateProgress(p.total)
	}
	return n, err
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
type batchFileFunc func(conn *ftpproto.Conn, file transfer.BatchFileInfo, task *transfer.BatchTask, total *uint64) (uint64, error)

// runBatch walks the batch from its current index, applying step to each file.
func runBatch(creds Credentials, remoteDir string, task *transfer.BatchTask, step batchFileFunc) error {
	conn, err := creds.Dial()
	if err != nil {
		return err
	}
	defer conn.Close()

	if err := conn.Cwd(remoteDir); err != nil {
		return err
	}

	var total uint64
	for {
		if task.IsCancelled() {
			_ = conn.Quit()
			return transfer.ErrCancelled
		}

		idx, file, ok := task.StartNextFile()
		if !ok {
			break
		}

		bytes, stepErr := step(conn, file, task, &total)
		task.MarkFileResult(idx, bytes, stepErr)

		if stepErr != nil && errors.Is(stepErr, transfer.ErrCancelled) {
			// Stop on the file we were interrupted on, without advancing.
			_ = conn.Quit()
			return stepErr
		}
		task.AdvanceIndex()
	}

	_ = conn.Quit()
	return nil
}

func downloadBatchFile(conn *ftpproto.Conn, file transfer.BatchFileInfo, task *transfer.BatchTask, total *uint64) (uint64, error) {
	local, err := os.Create(file.LocalPath)
	if err != nil {
		return 0, err
	}
	defer local.Close()

	var fileBytes uint64
	err = conn.Retr(file.RemotePath, func(r io.Reader) error {
		buf := make([]byte, bufferSize)
		for {
			if task.IsCancelled() {
				return transfer.ErrCancelled
			}

			n, readErr := r.Read(buf)
			if n > 0 {
				if _, writeErr := local.Write(buf[:n]); writeErr != nil {
					return writeErr
				}
				fileBytes += uint64(n)
				*total += uint64(n)
				task.UpdateGlobalProgress(*total)
			}
			if readErr == io.EOF {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	})
	if err != nil {
		return 0, err
	}
	return fileBytes, nil
}

func uploadBatchFile(conn *ftpproto.Conn, file transfer.BatchFileInfo, task *transfer.BatchTask, total *uint64) (uint64, error) {
	local, err := os.Open(file.LocalPath)
	if err != nil {
		return 0, err
	}
	defer local.Close()

	info, err := local.Stat()
	if err != nil {
		return 0, err
	}

	reader := &batchProgressReader{inner: local, task: task, total: total}
	if err := conn.PutFile(file.RemotePath, reader); err != nil {
		return 0, err
	}
	return uint64(info.Size()), nil
}

// batchProgressReader accumulates batch-wide progress while streaming a file.
type batchProgressReader struct {
	inner io.Reader
	task  *transfer.BatchTask
	total *uint64
}

func (p *batchProgressReader) Read(buf []byte) (int, error) {
	if p.task.IsCancelled() {
		return 0, transfer.ErrCancelled
	}

	n, err := p.inner.Read(buf)
	if n > 0 {
		*p.total += uint64(n)
		p.task.UpdateGlobalProgress(*p.total)
	}
	return n, err
}
