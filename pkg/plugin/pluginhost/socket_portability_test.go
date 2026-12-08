package pluginhost

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPluginSocketKeepsRegularFile(t *testing.T) {
	// Keep the socket path within the AF_UNIX pathname limit.
	dir, err := os.MkdirTemp("", "wk-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "plugin.sock")
	if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := NewSocketServer(path).Start(); err == nil {
		t.Fatal("socket startup accepted a regular file")
	}
	if contents, err := os.ReadFile(path); err != nil || string(contents) != "keep" {
		t.Fatalf("socket path was altered: %q, %v", contents, err)
	}
}
