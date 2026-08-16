package transfer

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDirectionString(t *testing.T) {
	if Upload.String() != "Upload" || Download.String() != "Download" {
		t.Errorf("unexpected direction labels: %q, %q", Upload, Download)
	}
}

func TestStatusStringIsColorized(t *testing.T) {
	cases := map[Status]string{
		Running:   "Running",
		Completed: "Completed",
		Failed:    "Failed",
		Cancelled: "Cancelled",
	}
	for status, label := range cases {
		if !strings.Contains(status.String(), label) {
			t.Errorf("Status(%d).String() = %q, want it to contain %q", status, status.String(), label)
		}
	}
}

func TestProgressPercent(t *testing.T) {
	if got := (Progress{BytesTransferred: 50, TotalBytes: 100}).Percent(); got != 50 {
		t.Errorf("Percent = %d, want 50", got)
	}
	// An unknown total must not divide by zero.
	if got := (Progress{BytesTransferred: 50}).Percent(); got != 0 {
		t.Errorf("Percent(unknown total) = %d, want 0", got)
	}
}

func TestProgressSpeed(t *testing.T) {
	progress := Progress{BytesTransferred: 500, TotalBytes: 1000, StartedAt: time.Now().Add(-time.Second)}
	if speed := progress.Speed(); speed <= 0 {
		t.Errorf("Speed = %f, want > 0", speed)
	}
}

func TestProgressETA(t *testing.T) {
	// Nothing transferred yet: no estimate is possible.
	if _, ok := (Progress{TotalBytes: 1000, StartedAt: time.Now()}).ETA(); ok {
		t.Error("ETA should not be available before any byte moved")
	}

	progress := Progress{BytesTransferred: 100, TotalBytes: 1000, StartedAt: time.Now().Add(-time.Second)}
	if _, ok := progress.ETA(); !ok {
		t.Error("ETA should be available once bytes moved")
	}
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	return NewManager()
}

func TestTaskCreation(t *testing.T) {
	manager := newTestManager(t)
	task := manager.CreateTransfer("test.txt", "/remote/test.txt", "/local/test.txt", Download, 1000)

	if task.FileName != "test.txt" || task.Direction != Download {
		t.Errorf("unexpected task: %+v", task)
	}
	if task.Status() != Running {
		t.Errorf("Status = %v, want Running", task.Status())
	}
	if task.IsCancelled() {
		t.Error("a new task must not be cancelled")
	}
}

func TestTaskCancel(t *testing.T) {
	manager := newTestManager(t)
	task := manager.CreateTransfer("test.txt", "/r", "/l", Download, 1000)

	task.Cancel()

	if !task.IsCancelled() {
		t.Error("IsCancelled = false after Cancel")
	}
	if task.Status() != Cancelled {
		t.Errorf("Status = %v, want Cancelled", task.Status())
	}
}

func TestTaskUpdateProgress(t *testing.T) {
	manager := newTestManager(t)
	task := manager.CreateTransfer("test.txt", "/r", "/l", Download, 1000)

	task.UpdateProgress(500)

	progress := task.Progress()
	if progress.BytesTransferred != 500 || progress.TotalBytes != 1000 {
		t.Errorf("unexpected progress: %+v", progress)
	}
}

func TestTaskResumeStartsAtOffset(t *testing.T) {
	manager := newTestManager(t)
	task := manager.CreateTransferWithResume("test.txt", "/r", "/l", Download, 1000, 400)

	if task.ResumeFrom != 400 {
		t.Errorf("ResumeFrom = %d, want 400", task.ResumeFrom)
	}
	if got := task.Progress().BytesTransferred; got != 400 {
		t.Errorf("BytesTransferred = %d, want 400", got)
	}
}

func TestManagerUniqueIDs(t *testing.T) {
	manager := newTestManager(t)

	seen := map[int]bool{}
	for i := 0; i < 3; i++ {
		task := manager.CreateTransfer("f", "/r", "/l", Download, 1000)
		if seen[task.ID] {
			t.Fatalf("duplicate transfer ID %d", task.ID)
		}
		seen[task.ID] = true
	}
}

func TestManagerCreateAndGet(t *testing.T) {
	manager := newTestManager(t)
	task := manager.CreateTransfer("test.txt", "/r", "/l", Download, 1000)

	got, ok := manager.GetTransfer(task.ID)
	if !ok {
		t.Fatal("the transfer should be retrievable")
	}
	if got.FileName != "test.txt" {
		t.Errorf("FileName = %q", got.FileName)
	}

	if _, ok := manager.GetTransfer(9999); ok {
		t.Error("an unknown ID should not resolve")
	}
}

func TestManagerActiveCount(t *testing.T) {
	manager := newTestManager(t)
	first := manager.CreateTransfer("a.txt", "/r", "/l", Download, 1000)
	manager.CreateTransfer("b.txt", "/r", "/l", Upload, 2000)

	if got := manager.ActiveCount(); got != 2 {
		t.Fatalf("ActiveCount = %d, want 2", got)
	}

	first.MarkCompleted()
	manager.CompleteTransfer(first.ID)

	if got := manager.ActiveCount(); got != 1 {
		t.Errorf("ActiveCount = %d, want 1", got)
	}
	// A completed transfer stays visible in the job list.
	if got := len(manager.ListAllTransfers()); got != 2 {
		t.Errorf("ListAllTransfers = %d, want 2", got)
	}
}

func TestManagerCancel(t *testing.T) {
	manager := newTestManager(t)
	task := manager.CreateTransfer("test.txt", "/r", "/l", Download, 1000)

	if !manager.CancelTransfer(task.ID) {
		t.Fatal("CancelTransfer should report success")
	}
	if task.Status() != Cancelled {
		t.Errorf("Status = %v, want Cancelled", task.Status())
	}
	if manager.CancelTransfer(999) {
		t.Error("cancelling an unknown ID should report failure")
	}
}

func TestManagerClearCompleted(t *testing.T) {
	manager := newTestManager(t)
	done := manager.CreateTransfer("completed.txt", "/r", "/l", Download, 1000)
	manager.CreateTransfer("running.txt", "/r", "/l", Download, 2000)

	done.MarkCompleted()
	manager.CompleteTransfer(done.ID)

	if got := manager.ClearCompleted(); got != 1 {
		t.Errorf("ClearCompleted = %d, want 1", got)
	}

	remaining := manager.ListAllTransfers()
	if len(remaining) != 1 || remaining[0].FileName != "running.txt" {
		t.Errorf("unexpected remaining transfers: %+v", remaining)
	}
}

func TestManagerListAllTransfersIsSortedByID(t *testing.T) {
	manager := newTestManager(t)
	for i := 0; i < 5; i++ {
		manager.CreateTransfer("f", "/r", "/l", Download, 0)
	}

	transfers := manager.ListAllTransfers()
	for i := 1; i < len(transfers); i++ {
		if transfers[i-1].ID > transfers[i].ID {
			t.Fatalf("transfers are not sorted by ID: %d before %d", transfers[i-1].ID, transfers[i].ID)
		}
	}
}

func TestBatchLifecycle(t *testing.T) {
	manager := newTestManager(t)
	batch := manager.CreateBatchTransfer("*.txt", Download, []BatchFileInfo{
		NewBatchFileInfo("a.txt", "a.txt", "a.txt", 100),
		NewBatchFileInfo("b.txt", "b.txt", "b.txt", 200),
	})

	if got := batch.GlobalProgress().TotalBytes; got != 300 {
		t.Errorf("total bytes = %d, want 300", got)
	}

	idx, file, ok := batch.StartNextFile()
	if !ok || idx != 0 || file.Filename != "a.txt" {
		t.Fatalf("StartNextFile = %d, %+v, %v", idx, file, ok)
	}
	batch.MarkFileResult(idx, 100, nil)
	batch.AdvanceIndex()

	idx, _, ok = batch.StartNextFile()
	if !ok || idx != 1 {
		t.Fatalf("second StartNextFile = %d, %v", idx, ok)
	}
	batch.MarkFileResult(idx, 0, errors.New("boom"))
	batch.AdvanceIndex()

	if _, _, ok := batch.StartNextFile(); ok {
		t.Error("the batch should be exhausted")
	}
	if got := batch.CompletedCount(); got != 1 {
		t.Errorf("CompletedCount = %d, want 1", got)
	}
	if got := batch.FailedCount(); got != 1 {
		t.Errorf("FailedCount = %d, want 1", got)
	}
	if msg := batch.Files()[1].ErrorMessage; msg != "boom" {
		t.Errorf("error message = %q, want boom", msg)
	}
}

// A cancelled batch must keep pointing at the file it stopped on, so that the
// job details still show which one was interrupted.
func TestBatchCancelDoesNotAdvance(t *testing.T) {
	manager := newTestManager(t)
	batch := manager.CreateBatchTransfer("*.txt", Download, []BatchFileInfo{
		NewBatchFileInfo("a.txt", "a.txt", "a.txt", 100),
		NewBatchFileInfo("b.txt", "b.txt", "b.txt", 100),
	})

	idx, _, _ := batch.StartNextFile()
	batch.MarkFileResult(idx, 0, ErrCancelled)

	nextIdx, _, ok := batch.StartNextFile()
	if !ok || nextIdx != 0 {
		t.Errorf("StartNextFile after cancel = %d, %v; want 0, true", nextIdx, ok)
	}
}

func TestBatchCancelViaManager(t *testing.T) {
	manager := newTestManager(t)
	batch := manager.CreateBatchTransfer("*.txt", Upload, nil)

	if !manager.CancelBatchTransfer(batch.ID) {
		t.Fatal("CancelBatchTransfer should report success")
	}
	if !batch.IsCancelled() || batch.Status() != Cancelled {
		t.Error("the batch should be cancelled")
	}
}

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		bytes uint64
		want  string
	}{
		{0, "0 B"},
		{100, "100 B"},
		{1024, "1.00 KB"},
		{1048576, "1.00 MB"},
		{1073741824, "1.00 GB"},
	}
	for _, tc := range cases {
		if got := FormatBytes(tc.bytes); got != tc.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}
}

func TestFormatSpeed(t *testing.T) {
	if got := FormatSpeed(1024); !strings.Contains(got, "KB/s") {
		t.Errorf("FormatSpeed(1024) = %q, want KB/s", got)
	}
	if got := FormatSpeed(1048576); !strings.Contains(got, "MB/s") {
		t.Errorf("FormatSpeed(1MiB) = %q, want MB/s", got)
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "30s"},
		{90 * time.Second, "1m 30s"},
		{3665 * time.Second, "1h 1m 5s"},
	}
	for _, tc := range cases {
		if got := FormatDuration(tc.d); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}
