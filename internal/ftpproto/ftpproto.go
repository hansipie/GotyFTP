// Package ftpproto implements the subset of RFC 959 that GotyFTP needs.
//
// It replaces the `suppaftp` crate used by RustyFTP and keeps the same shape:
// raw LIST lines (so permissions, owner and group survive to `ls -l`),
// a callback-driven RETR, a reader-driven STOR, and REST-based resume.
//
// Transfers always use passive mode and binary type. A *Conn is not safe for
// concurrent use: one data transfer may be in flight at a time.
package ftpproto

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// dialTimeout bounds both control and data connection establishment.
const dialTimeout = 30 * time.Second

// abortReplyTimeout bounds how long we wait for the closing reply of a
// transfer that the user interrupted.
const abortReplyTimeout = 5 * time.Second

// ConnError marks a network or TLS level failure. These are the errors that
// justify dropping the session and reconnecting.
type ConnError struct{ Err error }

func (e *ConnError) Error() string { return e.Err.Error() }
func (e *ConnError) Unwrap() error { return e.Err }

// ErrBadResponse is returned when the server sends something unparseable.
var ErrBadResponse = errors.New("bad response")

// IsConnectionError reports whether err warrants reconnecting, mirroring
// RustyFTP's is_connection_error helper.
func IsConnectionError(err error) bool {
	var connErr *ConnError
	return errors.As(err, &connErr) || errors.Is(err, ErrBadResponse)
}

// classify converts a textproto failure into the right error category.
func classify(err error) error {
	if err == nil {
		return nil
	}
	var protoErr *textproto.Error
	if errors.As(err, &protoErr) {
		// A negative completion reply: the server is fine, the command is not.
		return protoErr
	}
	var malformed textproto.ProtocolError
	if errors.As(err, &malformed) {
		return fmt.Errorf("%w: %v", ErrBadResponse, err)
	}
	return &ConnError{Err: err}
}

// Conn is a control connection to an FTP server.
type Conn struct {
	conn       net.Conn
	text       *textproto.Conn
	tlsConfig  *tls.Config // non-nil once the data channel is protected
	restOffset uint64
	// epsvFailed records that EPSV is unusable on this server, so later
	// transfers go straight to PASV.
	epsvFailed bool
}

// Connect opens a plain FTP control connection and waits for the greeting.
func Connect(addr string) (*Conn, error) {
	conn, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return nil, &ConnError{Err: err}
	}

	c := &Conn{conn: conn, text: textproto.NewConn(conn)}
	if _, _, err := c.readReply(220); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

// ConnectTLS opens an FTPS control connection using explicit TLS (AUTH TLS)
// and switches the data channel to protected mode.
func ConnectTLS(addr string) (*Conn, error) {
	c, err := Connect(addr)
	if err != nil {
		return nil, err
	}

	if _, _, err := c.cmd(234, "AUTH TLS"); err != nil {
		c.Close()
		return nil, err
	}

	host, _, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		host = addr
	}
	cfg := &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		ClientSessionCache: tls.NewLRUClientSessionCache(8),
	}

	tlsConn := tls.Client(c.conn, cfg)
	if err := tlsConn.Handshake(); err != nil {
		c.Close()
		return nil, &ConnError{Err: err}
	}
	c.conn, c.text, c.tlsConfig = tlsConn, textproto.NewConn(tlsConn), cfg

	// Protect the data channel too; without this the server would send file
	// contents in the clear.
	if _, _, err := c.cmd(200, "PBSZ 0"); err != nil {
		c.Close()
		return nil, err
	}
	if _, _, err := c.cmd(200, "PROT P"); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// readReply reads a server reply outside of any command window.
func (c *Conn) readReply(expect int) (int, string, error) {
	code, msg, err := c.text.ReadResponse(expect)
	return code, msg, classify(err)
}

// cmd sends a command and reads its reply. expect follows textproto's
// convention: 0 accepts anything, 2 accepts any 2xx, 250 accepts only 250.
func (c *Conn) cmd(expect int, format string, args ...any) (int, string, error) {
	id, err := c.text.Cmd(format, args...)
	if err != nil {
		return 0, "", &ConnError{Err: err}
	}
	c.text.StartResponse(id)
	defer c.text.EndResponse(id)

	code, msg, err := c.text.ReadResponse(expect)
	return code, msg, classify(err)
}

// Login authenticates with a username and password.
func (c *Conn) Login(user, password string) error {
	code, msg, err := c.cmd(0, "USER %s", user)
	if err != nil {
		return err
	}

	switch {
	case code == 230:
		// Some servers accept the user without a password.
		return nil
	case code == 331 || code == 332:
		_, _, err := c.cmd(2, "PASS %s", password)
		return err
	case code/100 == 2:
		return nil
	default:
		return &textproto.Error{Code: code, Msg: msg}
	}
}

// TransferTypeBinary switches the session to binary (image) transfers, which
// is required for resuming and for any non-text file.
func (c *Conn) TransferTypeBinary() error {
	_, _, err := c.cmd(200, "TYPE I")
	return err
}

// Pwd returns the current remote working directory.
func (c *Conn) Pwd() (string, error) {
	_, msg, err := c.cmd(257, "PWD")
	if err != nil {
		return "", err
	}
	return parseQuotedPath(msg)
}

// Cwd changes the remote working directory.
func (c *Conn) Cwd(path string) error {
	_, _, err := c.cmd(250, "CWD %s", path)
	return err
}

// Mkdir creates a remote directory.
func (c *Conn) Mkdir(path string) error {
	_, _, err := c.cmd(257, "MKD %s", path)
	return err
}

// Rmdir removes an empty remote directory.
func (c *Conn) Rmdir(path string) error {
	_, _, err := c.cmd(250, "RMD %s", path)
	return err
}

// Rm deletes a remote file.
func (c *Conn) Rm(path string) error {
	_, _, err := c.cmd(250, "DELE %s", path)
	return err
}

// Rename renames or moves a remote file.
func (c *Conn) Rename(from, to string) error {
	if _, _, err := c.cmd(350, "RNFR %s", from); err != nil {
		return err
	}
	_, _, err := c.cmd(250, "RNTO %s", to)
	return err
}

// Size returns the size of a remote file in bytes.
func (c *Conn) Size(path string) (uint64, error) {
	_, msg, err := c.cmd(213, "SIZE %s", path)
	if err != nil {
		return 0, err
	}
	size, convErr := strconv.ParseUint(strings.TrimSpace(msg), 10, 64)
	if convErr != nil {
		return 0, fmt.Errorf("%w: SIZE returned %q", ErrBadResponse, msg)
	}
	return size, nil
}

// ResumeTransfer arranges for the next transfer to restart at offset.
func (c *Conn) ResumeTransfer(offset uint64) { c.restOffset = offset }

// List returns the raw LIST output lines. Pass an empty path to list the
// current directory.
func (c *Conn) List(path string) ([]string, error) {
	var lines []string

	err := c.transfer("LIST", path, func(r io.Reader) error {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			lines = append(lines, strings.TrimRight(scanner.Text(), "\r"))
		}
		return scanner.Err()
	})
	if err != nil {
		return nil, err
	}
	return lines, nil
}

// Retr downloads a remote file, handing the data stream to fn. An error
// returned by fn aborts the transfer and is propagated unchanged, so callers
// can recognise their own cancellation errors.
func (c *Conn) Retr(path string, fn func(io.Reader) error) error {
	return c.transfer("RETR", path, fn)
}

// PutFile uploads r to a remote path. An error returned by r aborts the
// transfer and is propagated unchanged.
func (c *Conn) PutFile(path string, r io.Reader) error {
	return c.dataCommand("STOR", path, func(dc net.Conn) error {
		_, err := io.Copy(dc, r)
		return err
	})
}

// transfer runs a server-to-client data command.
func (c *Conn) transfer(command, path string, fn func(io.Reader) error) error {
	return c.dataCommand(command, path, func(dc net.Conn) error { return fn(dc) })
}

// dataCommand opens a data connection, issues command, runs body over the data
// connection and then reads the closing reply.
func (c *Conn) dataCommand(command, path string, body func(net.Conn) error) error {
	dc, err := c.openDataConn()
	if err != nil {
		return err
	}
	defer dc.Close()

	if err := c.sendRest(); err != nil {
		return err
	}

	line := command
	if path != "" {
		line = command + " " + path
	}

	id, err := c.text.Cmd("%s", line)
	if err != nil {
		return &ConnError{Err: err}
	}
	c.text.StartResponse(id)
	defer c.text.EndResponse(id)

	// 1xx: the server is about to open the data connection.
	if _, _, err := c.text.ReadResponse(1); err != nil {
		return classify(err)
	}

	bodyErr := body(dc)

	// Closing the data connection signals end-of-transfer to the server.
	_ = dc.Close()

	if bodyErr != nil {
		// The caller aborted (cancel, background, local I/O error). Give the
		// server a bounded chance to reply, then surface the original error;
		// the session is left dirty on purpose and the REPL reconnects.
		c.drainReply()
		return bodyErr
	}

	if _, _, err := c.text.ReadResponse(2); err != nil {
		return classify(err)
	}
	return nil
}

// drainReply consumes a pending reply without blocking the REPL for long.
func (c *Conn) drainReply() {
	_ = c.conn.SetReadDeadline(time.Now().Add(abortReplyTimeout))
	_, _, _ = c.text.ReadResponse(0)
	_ = c.conn.SetReadDeadline(time.Time{})
}

// sendRest issues a pending REST command, if resume was requested.
func (c *Conn) sendRest() error {
	if c.restOffset == 0 {
		return nil
	}
	offset := c.restOffset
	c.restOffset = 0
	_, _, err := c.cmd(350, "REST %d", offset)
	return err
}

// openDataConn establishes a passive-mode data connection, preferring EPSV
// and falling back to PASV.
func (c *Conn) openDataConn() (net.Conn, error) {
	if !c.epsvFailed {
		if _, msg, err := c.cmd(229, "EPSV"); err == nil {
			if port, perr := parseEPSV(msg); perr == nil {
				return c.dialData(port)
			}
			c.epsvFailed = true
		} else if IsConnectionError(err) {
			return nil, err
		} else {
			// The server rejected EPSV; do not ask again.
			c.epsvFailed = true
		}
	}

	_, msg, err := c.cmd(227, "PASV")
	if err != nil {
		return nil, err
	}
	port, err := parsePASV(msg)
	if err != nil {
		return nil, err
	}
	return c.dialData(port)
}

// dialData connects to the passive port on the same host as the control
// connection. Using the control host rather than the address advertised by
// the server keeps things working behind NAT.
func (c *Conn) dialData(port int) (net.Conn, error) {
	host, _, err := net.SplitHostPort(c.conn.RemoteAddr().String())
	if err != nil {
		return nil, &ConnError{Err: err}
	}

	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), dialTimeout)
	if err != nil {
		return nil, &ConnError{Err: err}
	}

	if c.tlsConfig == nil {
		return conn, nil
	}

	tlsConn := tls.Client(conn, c.tlsConfig)
	if err := tlsConn.Handshake(); err != nil {
		conn.Close()
		return nil, &ConnError{Err: err}
	}
	return tlsConn, nil
}

// Quit ends the session politely and closes the connection.
func (c *Conn) Quit() error {
	_, _, err := c.cmd(2, "QUIT")
	c.conn.Close()
	return err
}

// Close drops the connection without a QUIT.
func (c *Conn) Close() error { return c.conn.Close() }

// parseQuotedPath extracts the path from a 257 reply, for example:
//
//	"/home/user" is the current directory
func parseQuotedPath(msg string) (string, error) {
	start := strings.Index(msg, `"`)
	if start < 0 {
		// Some servers answer without quotes.
		return strings.TrimSpace(msg), nil
	}

	var path strings.Builder
	for i := start + 1; i < len(msg); i++ {
		if msg[i] != '"' {
			path.WriteByte(msg[i])
			continue
		}
		// A doubled quote inside the path is an escaped quote.
		if i+1 < len(msg) && msg[i+1] == '"' {
			path.WriteByte('"')
			i++
			continue
		}
		return path.String(), nil
	}
	return "", fmt.Errorf("%w: unterminated path in %q", ErrBadResponse, msg)
}

// parseEPSV reads the port out of "Entering Extended Passive Mode (|||port|)".
func parseEPSV(msg string) (int, error) {
	start := strings.LastIndex(msg, "(")
	end := strings.LastIndex(msg, ")")
	if start < 0 || end < start {
		return 0, fmt.Errorf("%w: cannot parse EPSV reply %q", ErrBadResponse, msg)
	}

	inner := msg[start+1 : end]
	if len(inner) < 4 {
		return 0, fmt.Errorf("%w: cannot parse EPSV reply %q", ErrBadResponse, msg)
	}

	// The first character is the field delimiter, repeated three times before
	// the port and once after it.
	fields := strings.Split(inner, string(inner[0]))
	if len(fields) < 4 {
		return 0, fmt.Errorf("%w: cannot parse EPSV reply %q", ErrBadResponse, msg)
	}

	port, err := strconv.Atoi(fields[3])
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("%w: bad EPSV port in %q", ErrBadResponse, msg)
	}
	return port, nil
}

// parsePASV reads the port out of "Entering Passive Mode (h1,h2,h3,h4,p1,p2)".
func parsePASV(msg string) (int, error) {
	start := strings.LastIndex(msg, "(")
	end := strings.LastIndex(msg, ")")
	if start < 0 || end < start {
		return 0, fmt.Errorf("%w: cannot parse PASV reply %q", ErrBadResponse, msg)
	}

	fields := strings.Split(msg[start+1:end], ",")
	if len(fields) != 6 {
		return 0, fmt.Errorf("%w: cannot parse PASV reply %q", ErrBadResponse, msg)
	}

	high, err1 := strconv.Atoi(strings.TrimSpace(fields[4]))
	low, err2 := strconv.Atoi(strings.TrimSpace(fields[5]))
	if err1 != nil || err2 != nil {
		return 0, fmt.Errorf("%w: bad PASV port in %q", ErrBadResponse, msg)
	}

	port := high<<8 | low
	if port <= 0 || port > 65535 {
		return 0, fmt.Errorf("%w: bad PASV port in %q", ErrBadResponse, msg)
	}
	return port, nil
}
