// Package ftptest provides a minimal in-process FTP server for tests.
//
// It speaks just enough of RFC 959 to exercise GotyFTP end to end: login,
// passive data connections over both EPSV and PASV, LIST, SIZE, RETR with
// REST-based resume, STOR, and the directory commands.
package ftptest

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Server is a minimal FTP server used to exercise the client end to end.
type Server struct {
	listener net.Listener

	mu       sync.Mutex
	files    map[string][]byte
	uploaded map[string][]byte
	listing  []string
	commands []string
}

// New starts a fake FTP server that shuts down when the test ends.
func New(t *testing.T) *Server {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{
		listener: listener,
		files:    map[string][]byte{},
		uploaded: map[string][]byte{},
		listing: []string{
			"drwxr-xr-x 2 user group 4096 Jan 15 2024 docs",
			"-rw-r--r-- 1 user group   11 Jan 15 2024 hello.txt",
		},
	}

	go s.serve()
	t.Cleanup(func() { listener.Close() })
	return s
}

func (s *Server) Addr() string { return s.listener.Addr().String() }

func (s *Server) SawCommand(prefix string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, cmd := range s.commands {
		if strings.HasPrefix(cmd, prefix) {
			return true
		}
	}
	return false
}

func (s *Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()

	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)

	reply := func(format string, args ...any) {
		fmt.Fprintf(writer, format+"\r\n", args...)
		writer.Flush()
	}

	reply("220 Fake FTP server ready")

	var (
		dataListener net.Listener
		restOffset   int
	)
	defer func() {
		if dataListener != nil {
			dataListener.Close()
		}
	}()

	// openData accepts the data connection the client opened after PASV/EPSV.
	openData := func() net.Conn {
		if dataListener == nil {
			return nil
		}
		conn, err := dataListener.Accept()
		dataListener.Close()
		dataListener = nil
		if err != nil {
			return nil
		}
		return conn
	}

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")

		s.mu.Lock()
		s.commands = append(s.commands, line)
		s.mu.Unlock()

		command, arg, _ := strings.Cut(line, " ")

		switch strings.ToUpper(command) {
		case "USER":
			reply("331 Password required")
		case "PASS":
			reply("230 User logged in")
		case "TYPE":
			reply("200 Type set to %s", arg)
		case "PWD":
			reply(`257 "/home/test" is the current directory`)
		case "CWD":
			reply("250 CWD command successful")
		case "MKD":
			reply(`257 "%s" created`, arg)
		case "RMD", "DELE", "RNTO":
			reply("250 Command okay")
		case "RNFR":
			reply("350 Ready for destination name")
		case "REST":
			restOffset, _ = strconv.Atoi(arg)
			reply("350 Restarting at %s", arg)

		case "SIZE":
			s.mu.Lock()
			content, ok := s.files[arg]
			s.mu.Unlock()
			if !ok {
				reply("550 No such file")
				continue
			}
			reply("213 %d", len(content))

		case "EPSV":
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				reply("425 Cannot open data connection")
				continue
			}
			dataListener = listener
			reply("229 Entering Extended Passive Mode (|||%d|)",
				listener.Addr().(*net.TCPAddr).Port)

		case "PASV":
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				reply("425 Cannot open data connection")
				continue
			}
			dataListener = listener
			port := listener.Addr().(*net.TCPAddr).Port
			reply("227 Entering Passive Mode (127,0,0,1,%d,%d)", port>>8, port&0xff)

		case "LIST":
			reply("150 Opening data connection")
			data := openData()
			if data == nil {
				reply("425 Cannot open data connection")
				continue
			}
			s.mu.Lock()
			for _, entry := range s.listing {
				fmt.Fprintf(data, "%s\r\n", entry)
			}
			s.mu.Unlock()
			data.Close()
			reply("226 Transfer complete")

		case "RETR":
			s.mu.Lock()
			content, ok := s.files[arg]
			s.mu.Unlock()
			if !ok {
				reply("550 No such file")
				continue
			}
			reply("150 Opening data connection")
			data := openData()
			if data == nil {
				reply("425 Cannot open data connection")
				continue
			}
			if restOffset > 0 && restOffset <= len(content) {
				content = content[restOffset:]
			}
			restOffset = 0
			data.Write(content)
			data.Close()
			reply("226 Transfer complete")

		case "STOR":
			reply("150 Opening data connection")
			data := openData()
			if data == nil {
				reply("425 Cannot open data connection")
				continue
			}
			body, _ := io.ReadAll(data)
			data.Close()
			s.mu.Lock()
			if restOffset > 0 {
				body = append(append([]byte{}, s.uploaded[arg][:restOffset]...), body...)
			}
			s.uploaded[arg] = body
			s.mu.Unlock()
			restOffset = 0
			reply("226 Transfer complete")

		case "QUIT":
			reply("221 Goodbye")
			return

		default:
			reply("500 Unknown command")
		}
	}
}

// AddFile makes a file available for download.
func (s *Server) AddFile(name, content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[name] = []byte(content)
}

// Uploaded returns the content the client stored under name.
func (s *Server) Uploaded(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	content, ok := s.uploaded[name]
	return string(content), ok
}

// SetListing replaces the raw LIST output the server returns.
func (s *Server) SetListing(lines []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listing = lines
}
