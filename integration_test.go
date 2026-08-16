package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hansipie/gotyftp/internal/ftptest"
)

// buildBinary compiles gotyftp once for the end-to-end tests.
func buildBinary(t *testing.T) string {
	t.Helper()

	binary := filepath.Join(t.TempDir(), "gotyftp")
	cmd := exec.Command("go", "build", "-o", binary, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building gotyftp: %v\n%s", err, out)
	}
	return binary
}

// runSession drives the interactive shell with a scripted stdin and returns
// everything it printed. It fails the test if the session exits with an error.
func runSession(t *testing.T, binary, workDir string, args []string, script string) string {
	t.Helper()
	return runSessionWithHome(t, binary, workDir, t.TempDir(), args, script)
}

// runSessionWithHome is runSession with an explicit GOTYFTP_HOME, so a test can
// seed connections or known hosts beforehand.
func runSessionWithHome(t *testing.T, binary, workDir, home string, args []string, script string) string {
	t.Helper()

	out, err := runSessionExpectingFailure(t, binary, workDir, home, args, script)
	if err != nil {
		t.Fatalf("gotyftp exited with %v\n%s", err, out)
	}
	return out
}

// runSessionExpectingFailure runs a session and returns its output alongside
// the exit error, for the cases where failing is the expected behaviour.
func runSessionExpectingFailure(t *testing.T, binary, workDir, home string, args []string, script string) (string, error) {
	t.Helper()

	cmd := exec.Command(binary, args...)
	cmd.Dir = workDir
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append(os.Environ(), "GOTYFTP_HOME="+home)

	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		out, err = cmd.CombinedOutput()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the session did not finish within 30s")
	}

	// Assertions read plain text; styling is not what these tests check.
	return stripANSI(string(out)), err
}

// ansiPattern matches the SGR escape sequences the colour package emits.
var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return ansiPattern.ReplaceAllString(s, "") }

// ftpArgs builds the command line for the fake server.
func ftpArgs(server *ftptest.Server) []string {
	host, port, _ := strings.Cut(server.Addr(), ":")
	return []string{"ftp", "--host", host, "--port", port, "--user", "tester"}
}

func TestEndToEndFTPSession(t *testing.T) {
	server := ftptest.New(t)
	server.AddFile("hello.txt", "hello world")

	workDir := t.TempDir()
	binary := buildBinary(t)

	out := runSession(t, binary, workDir, ftpArgs(server), strings.Join([]string{
		"secret", // the password prompt
		"pwd",
		"ls",
		"get hello.txt",
		"quit",
	}, "\n")+"\n")

	for _, want := range []string{
		"Connected successfully!",
		"/home/test", // pwd
		"hello.txt",  // the listing
		"docs",       // the directory entry
		"Successfully downloaded hello.txt",
		"Disconnecting...",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("session output is missing %q\n---\n%s", want, out)
		}
	}

	downloaded, err := os.ReadFile(filepath.Join(workDir, "hello.txt"))
	if err != nil {
		t.Fatalf("the downloaded file is missing: %v", err)
	}
	if string(downloaded) != "hello world" {
		t.Errorf("downloaded %q, want %q", downloaded, "hello world")
	}
}

func TestEndToEndFTPUpload(t *testing.T) {
	server := ftptest.New(t)

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "upload.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := buildBinary(t)

	out := runSession(t, binary, workDir, ftpArgs(server), "secret\nput upload.txt\nquit\n")

	if !strings.Contains(out, "Successfully uploaded upload.txt") {
		t.Errorf("session output is missing the upload confirmation\n---\n%s", out)
	}

	got, ok := server.Uploaded("upload.txt")
	if !ok {
		t.Fatal("the server did not receive the upload")
	}
	if got != "payload" {
		t.Errorf("server stored %q, want %q", got, "payload")
	}
}

func TestEndToEndBatchDownload(t *testing.T) {
	server := ftptest.New(t)
	server.SetListing([]string{
		"-rw-r--r-- 1 user group 5 Jan 15 2024 a.txt",
		"-rw-r--r-- 1 user group 5 Jan 15 2024 b.txt",
		"-rw-r--r-- 1 user group 5 Jan 15 2024 c.pdf",
	})
	server.AddFile("a.txt", "alpha")
	server.AddFile("b.txt", "bravo")
	server.AddFile("c.pdf", "gamma")

	workDir := t.TempDir()
	binary := buildBinary(t)

	out := runSession(t, binary, workDir, ftpArgs(server), "secret\nmget *.txt\nquit\n")

	if !strings.Contains(out, "Found 2 file(s) matching '*.txt'") {
		t.Errorf("mget did not report the expected matches\n---\n%s", out)
	}
	if !strings.Contains(out, "Summary: 2 succeeded, 0 failed") {
		t.Errorf("mget did not report a clean summary\n---\n%s", out)
	}

	for name, want := range map[string]string{"a.txt": "alpha", "b.txt": "bravo"} {
		got, err := os.ReadFile(filepath.Join(workDir, name))
		if err != nil {
			t.Errorf("%s was not downloaded: %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	// The pattern must not pull in unrelated files.
	if _, err := os.Stat(filepath.Join(workDir, "c.pdf")); err == nil {
		t.Error("c.pdf should not have been downloaded")
	}
}

func TestEndToEndLocalCommands(t *testing.T) {
	server := ftptest.New(t)

	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "local.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	binary := buildBinary(t)

	out := runSession(t, binary, workDir, ftpArgs(server), "secret\nlpwd\nlls\njobs\nhelp\nquit\n")

	for _, want := range []string{
		"local.txt",           // lls
		"No transfers found",  // jobs
		"Available commands:", // help
	} {
		if !strings.Contains(out, want) {
			t.Errorf("session output is missing %q\n---\n%s", want, out)
		}
	}
}

func TestEndToEndUnknownCommandSuggests(t *testing.T) {
	server := ftptest.New(t)
	binary := buildBinary(t)

	out := runSession(t, binary, t.TempDir(), ftpArgs(server), "secret\nlss\nquit\n")

	if !strings.Contains(out, "Unknown command: lss") {
		t.Errorf("the unknown command was not reported\n---\n%s", out)
	}
	if !strings.Contains(out, "Did you mean 'ls'?") {
		t.Errorf("no suggestion was offered\n---\n%s", out)
	}
}

func TestEndToEndSaveAndListConnections(t *testing.T) {
	server := ftptest.New(t)
	binary := buildBinary(t)

	home := t.TempDir()
	env := append(os.Environ(), "GOTYFTP_HOME="+home)

	// Save a connection from inside the shell.
	save := exec.Command(binary, ftpArgs(server)...)
	save.Env = env
	save.Stdin = strings.NewReader("secret\nsave-connection myserver My test box\nquit\n")
	if out, err := save.CombinedOutput(); err != nil {
		t.Fatalf("saving the connection failed: %v\n%s", err, out)
	} else if !strings.Contains(string(out), "Connection 'myserver' saved successfully") {
		t.Fatalf("the save was not confirmed\n---\n%s", out)
	}

	// It must then show up in list-connections.
	list := exec.Command(binary, "list-connections")
	list.Env = env
	out, err := list.CombinedOutput()
	if err != nil {
		t.Fatalf("list-connections failed: %v\n%s", err, out)
	}
	for _, want := range []string{"myserver", "tester", "My test box"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("list-connections output is missing %q\n---\n%s", want, out)
		}
	}

	// And removing it must take effect.
	remove := exec.Command(binary, "remove-connection", "myserver")
	remove.Env = env
	if out, err := remove.CombinedOutput(); err != nil {
		t.Fatalf("remove-connection failed: %v\n%s", err, out)
	} else if !strings.Contains(string(out), "removed successfully") {
		t.Errorf("the removal was not confirmed\n---\n%s", out)
	}

	list = exec.Command(binary, "list-connections")
	list.Env = env
	out, _ = list.CombinedOutput()
	if !strings.Contains(string(out), "No saved connections found") {
		t.Errorf("the connection was not actually removed\n---\n%s", out)
	}
}
