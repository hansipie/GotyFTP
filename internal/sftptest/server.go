// Package sftptest provides a minimal in-process SSH/SFTP server for tests.
//
// It accepts any password, serves the real filesystem through pkg/sftp rooted
// at a chosen working directory, and exposes its host key so tests can seed a
// known_hosts file instead of answering the trust prompt.
package sftptest

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Server is a fake SFTP server bound to a loopback port.
type Server struct {
	listener net.Listener
	config   *ssh.ServerConfig
	workDir  string
	hostKey  ssh.PublicKey
}

// New starts a fake SFTP server serving workDir. It shuts down with the test.
func New(t *testing.T, workDir string) *Server {
	t.Helper()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating a host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("building the host key signer: %v", err)
	}

	config := &ssh.ServerConfig{
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			// Any password is accepted; authentication is not what we test.
			return nil, nil
		},
	}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}

	s := &Server{listener: listener, config: config, workDir: workDir, hostKey: signer.PublicKey()}

	go s.serve()
	t.Cleanup(func() { listener.Close() })
	return s
}

// Addr returns the host:port the server listens on.
func (s *Server) Addr() string { return s.listener.Addr().String() }

// KnownHostsLine returns an entry a client can trust this server with.
func (s *Server) KnownHostsLine() string {
	host, _, err := net.SplitHostPort(s.Addr())
	if err != nil {
		host = s.Addr()
	}
	addresses := []string{
		knownhosts.Normalize(s.Addr()),
		knownhosts.Normalize(host),
	}
	return knownhosts.Line(addresses, s.hostKey) + "\n"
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

	sshConn, chans, reqs, err := ssh.NewServerConn(conn, s.config)
	if err != nil {
		return
	}
	defer sshConn.Close()

	go ssh.DiscardRequests(reqs)

	for newChannel := range chans {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "unsupported channel type")
			continue
		}

		channel, requests, err := newChannel.Accept()
		if err != nil {
			return
		}
		go s.handleSession(channel, requests)
	}
}

// handleSession answers the "subsystem sftp" request and runs the SFTP server.
func (s *Server) handleSession(channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()

	started := make(chan struct{})
	go func() {
		defer close(started)
		for req := range requests {
			ok := req.Type == "subsystem" && len(req.Payload) >= 4 &&
				string(req.Payload[4:]) == "sftp"
			if req.WantReply {
				_ = req.Reply(ok, nil)
			}
			if ok {
				return
			}
		}
	}()
	<-started

	server, err := sftp.NewServer(channel, sftp.WithServerWorkingDirectory(s.workDir))
	if err != nil {
		return
	}
	defer server.Close()

	if err := server.Serve(); err != nil && err != io.EOF {
		return
	}
}
