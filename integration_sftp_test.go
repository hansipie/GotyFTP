package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hansipie/gotyftp/internal/sftptest"
)

// sftpSession starts a fake SFTP server serving remoteDir, trusts its host key
// in a throwaway GOTYFTP_HOME, and drives the shell from localDir.
func sftpSession(t *testing.T, binary, remoteDir, localDir, script string) string {
	t.Helper()

	server := sftptest.New(t, remoteDir)

	home := t.TempDir()
	knownHosts := filepath.Join(home, "known_hosts")
	if err := os.WriteFile(knownHosts, []byte(server.KnownHostsLine()), 0o600); err != nil {
		t.Fatal(err)
	}

	host, port, _ := strings.Cut(server.Addr(), ":")
	args := []string{"sftp", "--host", host, "--port", port, "--user", "tester"}

	return runSessionWithHome(t, binary, localDir, home, args, script)
}

func TestEndToEndSFTPSession(t *testing.T) {
	remoteDir := t.TempDir()
	localDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(remoteDir, "hello.txt"), []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(remoteDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}

	binary := buildBinary(t)
	out := sftpSession(t, binary, remoteDir, localDir, strings.Join([]string{
		"secret", // the password prompt
		"pwd",
		"ls -l",
		"get hello.txt",
		"stat hello.txt",
		"quit",
	}, "\n")+"\n")

	for _, want := range []string{
		"Connected successfully!",
		"hello.txt",
		"docs",
		"Successfully downloaded hello.txt",
		"Size: 11 bytes",
		"Disconnecting...",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("session output is missing %q\n---\n%s", want, out)
		}
	}

	downloaded, err := os.ReadFile(filepath.Join(localDir, "hello.txt"))
	if err != nil {
		t.Fatalf("the downloaded file is missing: %v", err)
	}
	if string(downloaded) != "hello world" {
		t.Errorf("downloaded %q, want %q", downloaded, "hello world")
	}
}

func TestEndToEndSFTPUploadAndDirectoryCommands(t *testing.T) {
	remoteDir := t.TempDir()
	localDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(localDir, "upload.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	binary := buildBinary(t)
	out := sftpSession(t, binary, remoteDir, localDir, strings.Join([]string{
		"secret",
		"mkdir uploads",
		"cd uploads",
		"put upload.txt",
		"ls",
		"rename upload.txt renamed.txt",
		"delete renamed.txt -f",
		"quit",
	}, "\n")+"\n")

	for _, want := range []string{
		"Created directory",
		"Changed directory to",
		"Successfully uploaded upload.txt",
		"Renamed",
		"Deleted",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("session output is missing %q\n---\n%s", want, out)
		}
	}

	// The rename and delete must have reached the real filesystem.
	if _, err := os.Stat(filepath.Join(remoteDir, "uploads")); err != nil {
		t.Errorf("the remote directory was not created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(remoteDir, "uploads", "renamed.txt")); err == nil {
		t.Error("the renamed file should have been deleted")
	}
}

func TestEndToEndSFTPBatchDownload(t *testing.T) {
	remoteDir := t.TempDir()
	localDir := t.TempDir()

	for name, content := range map[string]string{
		"a.txt": "alpha",
		"b.txt": "bravo",
		"c.pdf": "gamma",
	} {
		if err := os.WriteFile(filepath.Join(remoteDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	binary := buildBinary(t)
	out := sftpSession(t, binary, remoteDir, localDir, "secret\nmget *.txt\nquit\n")

	if !strings.Contains(out, "Found 2 file(s) matching '*.txt'") {
		t.Errorf("mget did not report the expected matches\n---\n%s", out)
	}
	if !strings.Contains(out, "Summary: 2 succeeded, 0 failed") {
		t.Errorf("mget did not report a clean summary\n---\n%s", out)
	}

	for name, want := range map[string]string{"a.txt": "alpha", "b.txt": "bravo"} {
		got, err := os.ReadFile(filepath.Join(localDir, name))
		if err != nil {
			t.Errorf("%s was not downloaded: %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// An unknown host key must stop the connection rather than be trusted
// silently, which is where GotyFTP deliberately differs from RustyFTP.
func TestEndToEndSFTPRejectsUntrustedHostKey(t *testing.T) {
	remoteDir := t.TempDir()
	server := sftptest.New(t, remoteDir)

	host, port, _ := strings.Cut(server.Addr(), ":")
	args := []string{"sftp", "--host", host, "--port", port, "--user", "tester"}

	binary := buildBinary(t)
	out, err := runSessionExpectingFailure(t, binary, t.TempDir(), t.TempDir(), args, "secret\nno\n")

	if err == nil {
		t.Fatalf("connecting to an untrusted host should fail\n---\n%s", out)
	}
	if !strings.Contains(out, "authenticity of host") {
		t.Errorf("the trust prompt was not shown\n---\n%s", out)
	}
}
