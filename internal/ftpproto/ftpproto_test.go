package ftpproto

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/hansipie/gotyftp/internal/ftptest"
)

func TestParseQuotedPath(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{`"/home/user" is the current directory`, "/home/user"},
		{`"/" is current directory`, "/"},
		{`"/a""b" created`, `/a"b`},
		{`/no/quotes`, "/no/quotes"},
	}
	for _, tc := range cases {
		got, err := parseQuotedPath(tc.in)
		if err != nil {
			t.Errorf("parseQuotedPath(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseQuotedPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if _, err := parseQuotedPath(`"unterminated`); err == nil {
		t.Error("an unterminated path should fail")
	}
}

func TestParseEPSV(t *testing.T) {
	got, err := parseEPSV("Entering Extended Passive Mode (|||6446|)")
	if err != nil || got != 6446 {
		t.Errorf("parseEPSV = %d, %v; want 6446", got, err)
	}

	for _, bad := range []string{"no parens", "()", "(|||abc|)", "(|||0|)", "(|||99999|)"} {
		if _, err := parseEPSV(bad); err == nil {
			t.Errorf("parseEPSV(%q) should fail", bad)
		}
	}
}

func TestParsePASV(t *testing.T) {
	got, err := parsePASV("Entering Passive Mode (127,0,0,1,195,149)")
	if err != nil || got != 195<<8|149 {
		t.Errorf("parsePASV = %d, %v; want %d", got, err, 195<<8|149)
	}

	for _, bad := range []string{"no parens", "(1,2,3)", "(1,2,3,4,x,6)"} {
		if _, err := parsePASV(bad); err == nil {
			t.Errorf("parsePASV(%q) should fail", bad)
		}
	}
}

func TestIsConnectionError(t *testing.T) {
	if !IsConnectionError(&ConnError{Err: errors.New("boom")}) {
		t.Error("a ConnError is a connection error")
	}
	if !IsConnectionError(fmt.Errorf("wrapped: %w", ErrBadResponse)) {
		t.Error("a bad response is a connection error")
	}
	if IsConnectionError(errors.New("550 No such file")) {
		t.Error("a plain error is not a connection error")
	}
	if IsConnectionError(nil) {
		t.Error("nil is not a connection error")
	}
}

// dialFake connects a client to the fake server and logs in.
func dialFake(t *testing.T, s *ftptest.Server) *Conn {
	t.Helper()

	conn, err := Connect(s.Addr())
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	if err := conn.Login("user", "secret"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := conn.TransferTypeBinary(); err != nil {
		t.Fatalf("TransferTypeBinary: %v", err)
	}
	return conn
}

func TestClientSessionBasics(t *testing.T) {
	server := ftptest.New(t)
	conn := dialFake(t, server)

	dir, err := conn.Pwd()
	if err != nil {
		t.Fatalf("Pwd: %v", err)
	}
	if dir != "/home/test" {
		t.Errorf("Pwd = %q, want /home/test", dir)
	}

	for name, call := range map[string]func() error{
		"Cwd":    func() error { return conn.Cwd("/tmp") },
		"Mkdir":  func() error { return conn.Mkdir("newdir") },
		"Rmdir":  func() error { return conn.Rmdir("olddir") },
		"Rm":     func() error { return conn.Rm("gone.txt") },
		"Rename": func() error { return conn.Rename("a.txt", "b.txt") },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestClientListReturnsRawLines(t *testing.T) {
	server := ftptest.New(t)
	conn := dialFake(t, server)

	lines, err := conn.List("")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("List returned %d lines: %v", len(lines), lines)
	}
	// Permissions, owner and group must survive, which is why GotyFTP speaks
	// FTP directly instead of using a parsed-entry library.
	if !strings.HasPrefix(lines[0], "drwxr-xr-x 2 user group") {
		t.Errorf("first line = %q", lines[0])
	}
	if !strings.HasSuffix(lines[1], "hello.txt") {
		t.Errorf("second line = %q", lines[1])
	}
}

func TestClientSize(t *testing.T) {
	server := ftptest.New(t)
	server.AddFile("hello.txt", "hello world")

	conn := dialFake(t, server)

	size, err := conn.Size("hello.txt")
	if err != nil {
		t.Fatalf("Size: %v", err)
	}
	if size != 11 {
		t.Errorf("Size = %d, want 11", size)
	}

	if _, err := conn.Size("missing.txt"); err == nil {
		t.Error("Size on a missing file should fail")
	} else if IsConnectionError(err) {
		t.Error("a 550 reply must not be treated as a connection error")
	}
}

func TestClientRetr(t *testing.T) {
	server := ftptest.New(t)
	server.AddFile("hello.txt", "hello world")

	conn := dialFake(t, server)

	var got bytes.Buffer
	if err := conn.Retr("hello.txt", func(r io.Reader) error {
		_, err := io.Copy(&got, r)
		return err
	}); err != nil {
		t.Fatalf("Retr: %v", err)
	}

	if got.String() != "hello world" {
		t.Errorf("downloaded %q, want %q", got.String(), "hello world")
	}
}

func TestClientRetrResume(t *testing.T) {
	server := ftptest.New(t)
	server.AddFile("hello.txt", "hello world")

	conn := dialFake(t, server)
	conn.ResumeTransfer(6)

	var got bytes.Buffer
	if err := conn.Retr("hello.txt", func(r io.Reader) error {
		_, err := io.Copy(&got, r)
		return err
	}); err != nil {
		t.Fatalf("Retr: %v", err)
	}

	if got.String() != "world" {
		t.Errorf("resumed download = %q, want %q", got.String(), "world")
	}
	if !server.SawCommand("REST 6") {
		t.Error("the client should have sent REST 6")
	}
}

// An error raised by the callback (ESC, Ctrl+B, a local write failure) must
// reach the caller unchanged so the REPL can tell them apart.
func TestClientRetrPropagatesCallbackError(t *testing.T) {
	server := ftptest.New(t)
	server.AddFile("hello.txt", "hello world")

	conn := dialFake(t, server)

	sentinel := errors.New("Transfer cancelled by user")
	err := conn.Retr("hello.txt", func(io.Reader) error { return sentinel })

	if !errors.Is(err, sentinel) {
		t.Errorf("Retr error = %v, want the callback error", err)
	}
}

func TestClientRetrMissingFile(t *testing.T) {
	server := ftptest.New(t)
	conn := dialFake(t, server)

	called := false
	err := conn.Retr("missing.txt", func(io.Reader) error { called = true; return nil })

	if err == nil {
		t.Fatal("Retr on a missing file should fail")
	}
	if called {
		t.Error("the callback must not run when the server refuses")
	}
}

func TestClientPutFile(t *testing.T) {
	server := ftptest.New(t)
	conn := dialFake(t, server)

	if err := conn.PutFile("upload.txt", strings.NewReader("payload")); err != nil {
		t.Fatalf("PutFile: %v", err)
	}

	got, ok := server.Uploaded("upload.txt")
	if !ok {
		t.Fatal("the server did not record the upload")
	}
	if got != "payload" {
		t.Errorf("server stored %q, want %q", got, "payload")
	}
}

func TestClientPutFilePropagatesReaderError(t *testing.T) {
	server := ftptest.New(t)
	conn := dialFake(t, server)

	sentinel := errors.New("Transfer moved to background")
	err := conn.PutFile("upload.txt", &failingReader{err: sentinel})

	if !errors.Is(err, sentinel) {
		t.Errorf("PutFile error = %v, want the reader error", err)
	}
}

func TestClientFallsBackToPASV(t *testing.T) {
	server := ftptest.New(t)
	server.AddFile("hello.txt", "hello world")

	conn := dialFake(t, server)
	// Force the EPSV path to fail so the client retries with PASV.
	conn.epsvFailed = true

	var got bytes.Buffer
	if err := conn.Retr("hello.txt", func(r io.Reader) error {
		_, err := io.Copy(&got, r)
		return err
	}); err != nil {
		t.Fatalf("Retr: %v", err)
	}

	if got.String() != "hello world" {
		t.Errorf("downloaded %q over PASV", got.String())
	}
	if !server.SawCommand("PASV") {
		t.Error("the client should have fallen back to PASV")
	}
}

func TestClientQuit(t *testing.T) {
	server := ftptest.New(t)
	conn := dialFake(t, server)

	if err := conn.Quit(); err != nil {
		t.Errorf("Quit: %v", err)
	}
	if !server.SawCommand("QUIT") {
		t.Error("the server should have received QUIT")
	}
}

// failingReader always fails, standing in for an interrupted upload.
type failingReader struct{ err error }

func (r *failingReader) Read([]byte) (int, error) { return 0, r.err }
