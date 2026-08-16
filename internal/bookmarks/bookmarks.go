// Package bookmarks stores reusable connection definitions on disk.
//
// Connections live in ~/.gotyftp/connections.toml. Passwords are never saved.
package bookmarks

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/BurntSushi/toml"
)

// Protocol identifies the transfer protocol of a saved connection.
type Protocol string

const (
	// ProtocolFTP is plain FTP.
	ProtocolFTP Protocol = "ftp"
	// ProtocolFTPS is FTP over TLS.
	ProtocolFTPS Protocol = "ftps"
	// ProtocolSFTP is SSH file transfer.
	ProtocolSFTP Protocol = "sftp"
)

func (p Protocol) String() string { return string(p) }

// Connection is one saved server definition.
type Connection struct {
	Protocol    Protocol `toml:"protocol"`
	Host        string   `toml:"host"`
	Port        uint16   `toml:"port"`
	User        string   `toml:"user"`
	Description string   `toml:"description,omitempty"`
}

// Config is the on-disk connections file.
type Config struct {
	Connections map[string]Connection `toml:"connections"`
}

// EnvConfigDir overrides the location of GotyFTP's user data.
const EnvConfigDir = "GOTYFTP_HOME"

// ConfigDir returns the directory holding GotyFTP's user data (connections,
// command history and known hosts), creating it if needed. It honors
// GOTYFTP_HOME and falls back to the current directory when no home is
// available.
func ConfigDir() string {
	dir := os.Getenv(EnvConfigDir)
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, ".gotyftp")
	}
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

// ConfigPath returns the path of the connections file.
func ConfigPath() string { return filepath.Join(ConfigDir(), "connections.toml") }

// Load reads the connections file, creating an empty one on first use.
func Load() (*Config, error) {
	path := ConfigPath()

	if _, err := os.Stat(path); os.IsNotExist(err) {
		cfg := &Config{Connections: map[string]Connection{}}
		if err := cfg.Save(); err != nil {
			return nil, err
		}
		return cfg, nil
	}

	var cfg Config
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse connections config file: %w", err)
	}
	if cfg.Connections == nil {
		cfg.Connections = map[string]Connection{}
	}
	return &cfg, nil
}

// Save writes the connections file.
func (c *Config) Save() error {
	path := ConfigPath()

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("failed to write connections config file: %w", err)
	}
	defer f.Close()

	if err := toml.NewEncoder(f).Encode(c); err != nil {
		return fmt.Errorf("failed to serialize connections config: %w", err)
	}
	return nil
}

// Add inserts or replaces a connection.
func (c *Config) Add(name string, conn Connection) {
	if c.Connections == nil {
		c.Connections = map[string]Connection{}
	}
	c.Connections[name] = conn
}

// Get looks a connection up by name.
func (c *Config) Get(name string) (Connection, bool) {
	conn, ok := c.Connections[name]
	return conn, ok
}

// Remove deletes a connection, reporting whether it existed.
func (c *Config) Remove(name string) bool {
	if _, ok := c.Connections[name]; !ok {
		return false
	}
	delete(c.Connections, name)
	return true
}

// Names returns every connection name, sorted alphabetically.
func (c *Config) Names() []string {
	names := make([]string, 0, len(c.Connections))
	for name := range c.Connections {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
