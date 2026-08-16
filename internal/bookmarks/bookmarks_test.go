package bookmarks

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestConfigRoundTrip(t *testing.T) {
	t.Setenv(EnvConfigDir, t.TempDir())

	config, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(config.Connections) != 0 {
		t.Fatalf("a fresh config should be empty, got %+v", config.Connections)
	}

	config.Add("work", Connection{
		Protocol:    ProtocolSFTP,
		Host:        "example.com",
		Port:        22,
		User:        "testuser",
		Description: "Test server",
	})
	if err := config.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got, ok := reloaded.Get("work")
	if !ok {
		t.Fatal("the saved connection should come back")
	}
	if got.Host != "example.com" || got.Protocol != ProtocolSFTP || got.Port != 22 {
		t.Errorf("unexpected connection: %+v", got)
	}
	if got.Description != "Test server" {
		t.Errorf("Description = %q", got.Description)
	}
}

func TestConfigOperations(t *testing.T) {
	config := &Config{Connections: map[string]Connection{}}

	config.Add("test", Connection{Protocol: ProtocolFTP, Host: "ftp.example.com", Port: 21, User: "anonymous"})

	conn, ok := config.Get("test")
	if !ok || conn.Host != "ftp.example.com" {
		t.Fatalf("Get = %+v, %v", conn, ok)
	}

	if !config.Remove("test") {
		t.Error("Remove should report success")
	}
	if _, ok := config.Get("test"); ok {
		t.Error("the connection should be gone")
	}
	if config.Remove("test") {
		t.Error("removing twice should report failure")
	}
}

func TestNamesAreSorted(t *testing.T) {
	config := &Config{Connections: map[string]Connection{
		"zeta":  {},
		"alpha": {},
		"mid":   {},
	}}

	if got, want := config.Names(), []string{"alpha", "mid", "zeta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names = %v, want %v", got, want)
	}
}

// A connection without a description must not write an empty key, keeping the
// file readable and compatible with RustyFTP's optional field.
func TestDescriptionIsOmittedWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvConfigDir, dir)

	config := &Config{Connections: map[string]Connection{
		"plain": {Protocol: ProtocolFTP, Host: "h", Port: 21, User: "u"},
	}}
	if err := config.Save(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "description") {
		t.Errorf("the file should not mention description:\n%s", raw)
	}
}

func TestConfigFileIsPrivate(t *testing.T) {
	t.Setenv(EnvConfigDir, t.TempDir())

	config := &Config{Connections: map[string]Connection{}}
	if err := config.Save(); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("connections.toml mode = %o, want 600", perm)
	}
}
