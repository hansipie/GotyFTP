// Package sshclient opens authenticated SSH/SFTP sessions.
//
// Unlike RustyFTP, which accepts any server key, GotyFTP verifies the host key
// against known_hosts and asks before trusting a new one. Accepted keys are
// written to ~/.gotyftp/known_hosts; ~/.ssh/known_hosts is read as well.
package sshclient

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/hansipie/gotyftp/internal/bookmarks"
	"github.com/hansipie/gotyftp/internal/color"
	"github.com/hansipie/gotyftp/internal/verbose"
)

// dialTimeout bounds the TCP connect and SSH handshake.
const dialTimeout = 30 * time.Second

// Credentials describe an SSH endpoint and its password.
type Credentials struct {
	Host     string
	Port     uint16
	User     string
	Password string
}

// Address returns the host:port to dial.
func (c Credentials) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port)))
}

// Dial performs the TCP connect, SSH handshake, password authentication and
// opens the SFTP subsystem. Set interactive to allow prompting the user about
// an unknown host key; background jobs must pass false.
func Dial(creds Credentials, interactive bool) (*ssh.Client, *sftp.Client, error) {
	verbose.Info("Reconnecting to %s:%d via SSH", creds.Host, creds.Port)

	config := &ssh.ClientConfig{
		User:            creds.User,
		Auth:            []ssh.AuthMethod{ssh.Password(creds.Password)},
		HostKeyCallback: hostKeyCallback(interactive),
		Timeout:         dialTimeout,
	}

	verbose.Info("Performing SSH handshake")
	client, err := ssh.Dial("tcp", creds.Address(), config)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to connect to SSH server: %w", err)
	}
	verbose.Resp("Authentication successful")

	verbose.Info("Opening SFTP subsystem")
	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		client.Close()
		return nil, nil, fmt.Errorf("failed to create SFTP session: %w", err)
	}
	verbose.Resp("SFTP session established")

	return client, sftpClient, nil
}

// knownHostsPath returns GotyFTP's own known_hosts file.
func knownHostsPath() string { return filepath.Join(bookmarks.ConfigDir(), "known_hosts") }

// hostKeyCallback builds the verification callback for a session.
func hostKeyCallback(interactive bool) ssh.HostKeyCallback {
	ownPath := knownHostsPath()

	// knownhosts.New fails on a missing file, so make sure ours exists.
	if f, err := os.OpenFile(ownPath, os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	}

	files := []string{ownPath}
	if home, err := os.UserHomeDir(); err == nil {
		sysPath := filepath.Join(home, ".ssh", "known_hosts")
		if _, err := os.Stat(sysPath); err == nil {
			files = append(files, sysPath)
		}
	}

	verify, err := knownhosts.New(files...)
	if err != nil {
		return func(string, net.Addr, ssh.PublicKey) error {
			return fmt.Errorf("cannot read known_hosts: %w", err)
		}
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if err := verify(hostname, remote, key); err == nil {
			return nil
		} else if isKeyMismatch(err) {
			return fmt.Errorf(
				"host key mismatch for %s: the server presented a %s key with fingerprint %s "+
					"that does not match known_hosts; remove the stale entry if this is expected",
				hostname, key.Type(), ssh.FingerprintSHA256(key))
		}

		// The host is unknown.
		if !interactive {
			return fmt.Errorf(
				"unknown host key for %s (%s); connect interactively once to trust it",
				hostname, ssh.FingerprintSHA256(key))
		}
		if !promptTrust(hostname, key) {
			return errors.New("host key rejected by user")
		}
		return appendKnownHost(ownPath, hostname, remote, key)
	}
}

// isKeyMismatch reports whether err says a *different* key is already trusted.
func isKeyMismatch(err error) bool {
	var keyErr *knownhosts.KeyError
	return errors.As(err, &keyErr) && len(keyErr.Want) > 0
}

// promptTrust asks the user whether to trust a newly seen host key.
func promptTrust(hostname string, key ssh.PublicKey) bool {
	fmt.Println(color.Yellow(fmt.Sprintf("The authenticity of host '%s' can't be established.", hostname)))
	fmt.Printf("%s key fingerprint is %s\n", key.Type(), ssh.FingerprintSHA256(key))
	fmt.Print(color.Yellow("Are you sure you want to continue connecting (yes/no)? "))

	var answer string
	if _, err := fmt.Scanln(&answer); err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(answer), "yes")
}

// appendKnownHost records a newly trusted key.
func appendKnownHost(path, hostname string, remote net.Addr, key ssh.PublicKey) error {
	addresses := []string{knownhosts.Normalize(hostname)}
	if remote != nil {
		if normalized := knownhosts.Normalize(remote.String()); normalized != addresses[0] {
			addresses = append(addresses, normalized)
		}
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("cannot record host key: %w", err)
	}
	defer f.Close()

	if _, err := fmt.Fprintln(f, knownhosts.Line(addresses, key)); err != nil {
		return fmt.Errorf("cannot record host key: %w", err)
	}

	fmt.Println(color.Green(fmt.Sprintf("Permanently added '%s' to the list of known hosts.", hostname)))
	return nil
}
