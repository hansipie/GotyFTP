// Package transfer tracks foreground and background file transfers.
//
// It is the Go counterpart of RustyFTP's `transfer_manager` module. Where the
// Rust code wraps every task in Arc<Mutex<...>>, the Go types guard their own
// mutable state internally: a *Task or *BatchTask is safe to share across
// goroutines and no lock is ever handed to callers.
package transfer

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hansipie/gotyftp/internal/color"
)

// Sentinel errors used to interrupt a transfer. They travel through the
// io.Reader / callback plumbing of both protocols, so the REPL can tell a user
// interruption apart from a genuine failure.
var (
	// ErrCancelled reports that the user pressed ESC, or cancelled a job.
	ErrCancelled = errors.New("Transfer cancelled by user")
	// ErrBackground reports that the user pressed Ctrl+B.
	ErrBackground = errors.New("Transfer moved to background")
)

// Direction is the direction of a transfer.
type Direction int

const (
	// Upload sends a local file to the server.
	Upload Direction = iota
	// Download retrieves a remote file.
	Download
)

func (d Direction) String() string {
	if d == Upload {
		return "Upload"
	}
	return "Download"
}

// Status is the state of a transfer.
type Status int

const (
	// Running means the transfer is in progress.
	Running Status = iota
	// Completed means the transfer finished successfully.
	Completed
	// Failed means the transfer stopped on an error.
	Failed
	// Cancelled means the user stopped the transfer.
	Cancelled
)

// String returns the colorized status label, matching RustyFTP's Display impl.
func (s Status) String() string {
	switch s {
	case Running:
		return color.Cyan("Running")
	case Completed:
		return color.Green("Completed")
	case Failed:
		return color.Red("Failed")
	default:
		return color.Yellow("Cancelled")
	}
}

// FileStatus is the state of one file inside a batch transfer.
type FileStatus int

const (
	// Pending means the file has not been started yet.
	Pending FileStatus = iota
	// InProgress means the file is being transferred.
	InProgress
	// FileCompleted means the file was transferred successfully.
	FileCompleted
	// FileFailed means the file could not be transferred.
	FileFailed
)

// String returns the colorized file status label.
func (s FileStatus) String() string {
	switch s {
	case Pending:
		return color.Dimmed("Pending")
	case InProgress:
		return color.Cyan("In Progress")
	case FileCompleted:
		return color.Green("Completed")
	default:
		return color.Red("Failed")
	}
}

// Progress is a snapshot of a transfer's progress.
type Progress struct {
	BytesTransferred uint64
	TotalBytes       uint64
	StartedAt        time.Time
}

// Percent returns the completion percentage, or 0 when the size is unknown.
func (p Progress) Percent() uint8 {
	if p.TotalBytes == 0 {
		return 0
	}
	pct := float64(p.BytesTransferred) / float64(p.TotalBytes) * 100
	if pct > 255 {
		return 255
	}
	return uint8(pct)
}

// Speed returns the average transfer speed in bytes per second.
func (p Progress) Speed() float64 {
	elapsed := time.Since(p.StartedAt).Seconds()
	if elapsed <= 0 {
		return 0
	}
	return float64(p.BytesTransferred) / elapsed
}

// ETA estimates the remaining time. The second result is false when no
// estimate can be made yet.
func (p Progress) ETA() (time.Duration, bool) {
	if p.BytesTransferred == 0 {
		return 0, false
	}
	speed := p.Speed()
	if speed <= 0 {
		return 0, false
	}
	var remaining uint64
	if p.TotalBytes > p.BytesTransferred {
		remaining = p.TotalBytes - p.BytesTransferred
	}
	return time.Duration(float64(remaining)/speed) * time.Second, true
}

// Task is a single-file transfer.
type Task struct {
	// Immutable identity, safe to read without locking.
	ID         int
	FileName   string
	RemotePath string
	LocalPath  string
	Direction  Direction
	ResumeFrom uint64
	StartedAt  time.Time

	cancelled atomic.Bool

	mu           sync.Mutex
	status       Status
	progress     Progress
	completedAt  time.Time
	hasCompleted bool
	errorMessage string
}

func newTask(id int, fileName, remotePath, localPath string, dir Direction, totalBytes, resumeFrom uint64) *Task {
	now := time.Now()
	return &Task{
		ID:         id,
		FileName:   fileName,
		RemotePath: remotePath,
		LocalPath:  localPath,
		Direction:  dir,
		ResumeFrom: resumeFrom,
		StartedAt:  now,
		status:     Running,
		progress: Progress{
			BytesTransferred: resumeFrom,
			TotalBytes:       totalBytes,
			StartedAt:        now,
		},
	}
}

// IsCancelled reports whether the transfer was cancelled.
func (t *Task) IsCancelled() bool { return t.cancelled.Load() }

// Cancel stops the transfer.
func (t *Task) Cancel() {
	t.cancelled.Store(true)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status = Cancelled
}

// MarkCompleted flags the transfer as successful.
func (t *Task) MarkCompleted() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status = Completed
	t.completedAt, t.hasCompleted = time.Now(), true
}

// MarkFailed flags the transfer as failed and records the error text.
func (t *Task) MarkFailed(errMsg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status = Failed
	t.completedAt, t.hasCompleted = time.Now(), true
	t.errorMessage = errMsg
}

// Status returns the current status.
func (t *Task) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

// Progress returns a snapshot of the current progress.
func (t *Task) Progress() Progress {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.progress
}

// UpdateProgress records the number of bytes transferred so far.
func (t *Task) UpdateProgress(bytesTransferred uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.progress.BytesTransferred = bytesTransferred
}

// SetTotalBytes records the total size once it is known.
func (t *Task) SetTotalBytes(total uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.progress.TotalBytes = total
}

// ErrorMessage returns the recorded error, or an empty string.
func (t *Task) ErrorMessage() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.errorMessage
}

// CompletedAt returns the completion time; ok is false while still running.
func (t *Task) CompletedAt() (at time.Time, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.completedAt, t.hasCompleted
}

// Duration returns how long the transfer ran, or has been running.
func (t *Task) Duration() time.Duration {
	if at, ok := t.CompletedAt(); ok {
		return at.Sub(t.StartedAt)
	}
	return time.Since(t.StartedAt)
}

// BatchFileInfo describes one file inside a batch transfer.
type BatchFileInfo struct {
	Filename         string
	RemotePath       string
	LocalPath        string
	Status           FileStatus
	BytesTransferred uint64
	TotalBytes       uint64
	ErrorMessage     string
}

// NewBatchFileInfo creates a pending batch entry.
func NewBatchFileInfo(filename, remotePath, localPath string, totalBytes uint64) BatchFileInfo {
	return BatchFileInfo{
		Filename:   filename,
		RemotePath: remotePath,
		LocalPath:  localPath,
		Status:     Pending,
		TotalBytes: totalBytes,
	}
}

// Percent returns the completion percentage of this file.
func (f BatchFileInfo) Percent() uint8 {
	if f.TotalBytes == 0 {
		return 0
	}
	return uint8(float64(f.BytesTransferred) / float64(f.TotalBytes) * 100)
}

// BatchTask is a multi-file transfer driven by a single pattern.
type BatchTask struct {
	// Immutable identity, safe to read without locking.
	ID        int
	Pattern   string
	Direction Direction
	StartedAt time.Time

	cancelled atomic.Bool

	mu             sync.Mutex
	files          []BatchFileInfo
	currentIndex   int
	status         Status
	globalProgress Progress
	completedAt    time.Time
	hasCompleted   bool
}

func newBatchTask(id int, pattern string, dir Direction, files []BatchFileInfo) *BatchTask {
	var total uint64
	for _, f := range files {
		total += f.TotalBytes
	}
	now := time.Now()
	return &BatchTask{
		ID:             id,
		Pattern:        pattern,
		Direction:      dir,
		StartedAt:      now,
		files:          files,
		status:         Running,
		globalProgress: Progress{TotalBytes: total, StartedAt: now},
	}
}

// IsCancelled reports whether the batch was cancelled.
func (b *BatchTask) IsCancelled() bool { return b.cancelled.Load() }

// Cancel stops the batch.
func (b *BatchTask) Cancel() {
	b.cancelled.Store(true)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status = Cancelled
}

// MarkCompleted flags the batch as finished.
func (b *BatchTask) MarkCompleted() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status = Completed
	b.completedAt, b.hasCompleted = time.Now(), true
}

// MarkFailed flags the batch as failed.
func (b *BatchTask) MarkFailed() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status = Failed
	b.completedAt, b.hasCompleted = time.Now(), true
}

// Status returns the current status.
func (b *BatchTask) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

// UpdateGlobalProgress records the total bytes transferred across all files.
func (b *BatchTask) UpdateGlobalProgress(totalTransferred uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.globalProgress.BytesTransferred = totalTransferred
}

// GlobalProgress returns a snapshot of the aggregate progress.
func (b *BatchTask) GlobalProgress() Progress {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.globalProgress
}

// Files returns a copy of the batch entries.
func (b *BatchTask) Files() []BatchFileInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]BatchFileInfo, len(b.files))
	copy(out, b.files)
	return out
}

// FileCount returns the number of files in the batch.
func (b *BatchTask) FileCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.files)
}

// StartNextFile marks the file at the current index as in progress and returns
// it. ok is false once every file has been processed.
func (b *BatchTask) StartNextFile() (idx int, info BatchFileInfo, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.currentIndex >= len(b.files) {
		return 0, BatchFileInfo{}, false
	}
	idx = b.currentIndex
	b.files[idx].Status = InProgress
	return idx, b.files[idx], true
}

// MarkFileResult records the outcome of the file at idx without moving the
// cursor, so a cancelled batch keeps pointing at the file it stopped on.
func (b *BatchTask) MarkFileResult(idx int, bytes uint64, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if idx >= len(b.files) {
		return
	}
	if err != nil {
		b.files[idx].Status = FileFailed
		b.files[idx].ErrorMessage = err.Error()
		return
	}
	b.files[idx].Status = FileCompleted
	b.files[idx].BytesTransferred = bytes
}

// AdvanceIndex moves the cursor to the next file of the batch.
func (b *BatchTask) AdvanceIndex() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.currentIndex++
}

// CompletedCount returns how many files were transferred successfully.
func (b *BatchTask) CompletedCount() int { return b.countStatus(FileCompleted) }

// FailedCount returns how many files failed.
func (b *BatchTask) FailedCount() int { return b.countStatus(FileFailed) }

func (b *BatchTask) countStatus(s FileStatus) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, f := range b.files {
		if f.Status == s {
			n++
		}
	}
	return n
}

// CompletedAt returns the completion time; ok is false while still running.
func (b *BatchTask) CompletedAt() (at time.Time, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.completedAt, b.hasCompleted
}

// Duration returns how long the batch ran, or has been running.
func (b *BatchTask) Duration() time.Duration {
	if at, ok := b.CompletedAt(); ok {
		return at.Sub(b.StartedAt)
	}
	return time.Since(b.StartedAt)
}

// maxHistory is the number of finished transfers kept for `jobs`.
const maxHistory = 50

// Manager owns the active and finished transfers of a session.
type Manager struct {
	mu             sync.Mutex
	active         map[int]*Task
	completed      []*Task
	activeBatch    map[int]*BatchTask
	completedBatch []*BatchTask
	nextID         int
}

// NewManager creates an empty transfer manager.
func NewManager() *Manager {
	return &Manager{
		active:      make(map[int]*Task),
		activeBatch: make(map[int]*BatchTask),
		nextID:      1,
	}
}

func (m *Manager) takeID() int {
	id := m.nextID
	m.nextID++
	return id
}

// CreateTransfer registers a new single-file transfer.
func (m *Manager) CreateTransfer(fileName, remotePath, localPath string, dir Direction, totalBytes uint64) *Task {
	return m.CreateTransferWithResume(fileName, remotePath, localPath, dir, totalBytes, 0)
}

// CreateTransferWithResume registers a transfer that restarts at resumeFrom.
func (m *Manager) CreateTransferWithResume(fileName, remotePath, localPath string, dir Direction, totalBytes, resumeFrom uint64) *Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	task := newTask(m.takeID(), fileName, remotePath, localPath, dir, totalBytes, resumeFrom)
	m.active[task.ID] = task
	return task
}

// CompleteTransfer moves a transfer out of the active set and into history.
func (m *Manager) CompleteTransfer(id int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.active[id]
	if !ok {
		return
	}
	delete(m.active, id)
	m.completed = append(m.completed, task)
	if len(m.completed) > maxHistory {
		m.completed = m.completed[len(m.completed)-maxHistory:]
	}
}

// CancelTransfer cancels an active transfer, reporting whether it was found.
func (m *Manager) CancelTransfer(id int) bool {
	m.mu.Lock()
	task, ok := m.active[id]
	m.mu.Unlock()
	if !ok {
		return false
	}
	task.Cancel()
	return true
}

// GetTransfer looks a transfer up by ID, active or finished.
func (m *Manager) GetTransfer(id int) (*Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if task, ok := m.active[id]; ok {
		return task, true
	}
	for _, task := range m.completed {
		if task.ID == id {
			return task, true
		}
	}
	return nil, false
}

// ListAllTransfers returns every known transfer, sorted by ID.
func (m *Manager) ListAllTransfers() []*Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Task, 0, len(m.active)+len(m.completed))
	for _, task := range m.active {
		out = append(out, task)
	}
	out = append(out, m.completed...)
	sortByID(out, func(t *Task) int { return t.ID })
	return out
}

// ClearCompleted empties the finished-transfer history and returns its size.
func (m *Manager) ClearCompleted() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.completed)
	m.completed = nil
	return n
}

// ActiveCount returns the number of running transfers.
func (m *Manager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

// CreateBatchTransfer registers a new batch transfer.
func (m *Manager) CreateBatchTransfer(pattern string, dir Direction, files []BatchFileInfo) *BatchTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	task := newBatchTask(m.takeID(), pattern, dir, files)
	m.activeBatch[task.ID] = task
	return task
}

// CompleteBatchTransfer moves a batch out of the active set and into history.
func (m *Manager) CompleteBatchTransfer(id int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task, ok := m.activeBatch[id]
	if !ok {
		return
	}
	delete(m.activeBatch, id)
	m.completedBatch = append(m.completedBatch, task)
	if len(m.completedBatch) > maxHistory {
		m.completedBatch = m.completedBatch[len(m.completedBatch)-maxHistory:]
	}
}

// CancelBatchTransfer cancels an active batch, reporting whether it was found.
func (m *Manager) CancelBatchTransfer(id int) bool {
	m.mu.Lock()
	task, ok := m.activeBatch[id]
	m.mu.Unlock()
	if !ok {
		return false
	}
	task.Cancel()
	return true
}

// GetBatchTransfer looks a batch up by ID, active or finished.
func (m *Manager) GetBatchTransfer(id int) (*BatchTask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if task, ok := m.activeBatch[id]; ok {
		return task, true
	}
	for _, task := range m.completedBatch {
		if task.ID == id {
			return task, true
		}
	}
	return nil, false
}

// ListAllBatchTransfers returns every known batch, sorted by ID.
func (m *Manager) ListAllBatchTransfers() []*BatchTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*BatchTask, 0, len(m.activeBatch)+len(m.completedBatch))
	for _, task := range m.activeBatch {
		out = append(out, task)
	}
	out = append(out, m.completedBatch...)
	sortByID(out, func(t *BatchTask) int { return t.ID })
	return out
}

// ClearCompletedBatches empties the finished-batch history and returns its size.
func (m *Manager) ClearCompletedBatches() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.completedBatch)
	m.completedBatch = nil
	return n
}

// ActiveBatchCount returns the number of running batches.
func (m *Manager) ActiveBatchCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.activeBatch)
}

// sortByID orders items by their transfer ID with a simple insertion sort;
// the job list is bounded by maxHistory so this stays cheap.
func sortByID[T any](items []T, id func(T) int) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && id(items[j]) < id(items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

var byteUnits = []string{"B", "KB", "MB", "GB", "TB"}

// FormatBytes renders a byte count as a human-readable string.
func FormatBytes(bytes uint64) string {
	size := float64(bytes)
	unit := 0
	for size >= 1024 && unit < len(byteUnits)-1 {
		size /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", bytes, byteUnits[0])
	}
	return fmt.Sprintf("%.2f %s", size, byteUnits[unit])
}

// FormatSpeed renders a transfer rate as a human-readable string.
func FormatSpeed(bytesPerSec float64) string {
	if bytesPerSec < 0 {
		bytesPerSec = 0
	}
	return FormatBytes(uint64(bytesPerSec)) + "/s"
}

// FormatDuration renders a duration as a human-readable string.
func FormatDuration(d time.Duration) string {
	secs := int64(d.Seconds())
	if secs < 0 {
		secs = 0
	}
	switch {
	case secs < 60:
		return fmt.Sprintf("%ds", secs)
	case secs < 3600:
		return fmt.Sprintf("%dm %ds", secs/60, secs%60)
	default:
		return fmt.Sprintf("%dh %dm %ds", secs/3600, (secs%3600)/60, secs%60)
	}
}
