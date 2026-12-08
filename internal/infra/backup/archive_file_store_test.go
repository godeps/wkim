package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	artifact "github.com/godeps/wkim/pkg/backup"
)

func TestFileArchiveStoreAtomicPublication(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "archive")
	store, err := NewFileArchiveStore(root)
	if err != nil {
		t.Fatal(err)
	}
	const key = "backups/job/manifest.json"
	result := make(chan error, 2)
	for range 2 {
		go func() {
			result <- store.Put(ctx, artifact.PutObject{
				Key: key, Body: strings.NewReader("old"), ExpectedBytes: 3, IfAbsent: true,
			})
		}()
	}
	first, second := <-result, <-result
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, artifact.ErrObjectExists) {
		t.Fatalf("publish results: %v, %v", first, second)
	}
	old, _, err := store.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := store.Put(ctx, artifact.PutObject{
		Key: key, Body: strings.NewReader("short"), ExpectedBytes: 7,
	}); !errors.Is(err, artifact.ErrInvalidObject) {
		t.Fatalf("invalid length: %v", err)
	}
	if err := store.Put(ctx, artifact.PutObject{
		Key: key, Body: strings.NewReader("newer"), ExpectedBytes: 5,
	}); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(old)
	if err != nil || string(body) != "old" {
		t.Fatalf("old reader: %q, %v", body, err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	items, err := store.List(ctx, "backups")
	if err != nil || len(items) != 1 || items[0].Key != key || items[0].Bytes != 5 {
		t.Fatalf("repository listing: %+v, %v", items, err)
	}
	if err := store.DeletePrefix(ctx, "backups/job"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Open(ctx, key); !errors.Is(err, artifact.ErrObjectNotFound) {
		t.Fatalf("deleted object: %v", err)
	}
	if files, err := os.ReadDir(filepath.Join(root, ".tmp")); err != nil || len(files) != 0 {
		t.Fatalf("temporary files: %v, %v", files, err)
	}
}

func TestFileArchiveStoreRejectsLinks(t *testing.T) {
	ctx := context.Background()
	outside := t.TempDir()
	store, err := NewFileArchiveStore(filepath.Join(t.TempDir(), "archive"))
	if err != nil {
		t.Fatal(err)
	}
	canary := filepath.Join(outside, "object")
	if err := os.WriteFile(canary, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(store.root, "backups")
	if err := os.Mkdir(prefix, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(prefix, "link")); err != nil {
		t.Skipf("directory links unavailable: %v", err)
	}
	if err := os.Symlink(canary, filepath.Join(prefix, "leaf")); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"backups/link/object", "backups/leaf"} {
		if _, _, err := store.Open(ctx, key); !errors.Is(err, artifact.ErrInvalidObject) {
			t.Fatalf("open %q: %v", key, err)
		}
	}
	if err := store.Put(ctx, artifact.PutObject{
		Key: "backups/link/object", Body: strings.NewReader("bad"), ExpectedBytes: 3,
	}); !errors.Is(err, artifact.ErrInvalidObject) {
		t.Fatalf("put through link: %v", err)
	}
	if err := store.DeletePrefix(ctx, "backups"); !errors.Is(err, artifact.ErrInvalidObject) {
		t.Fatalf("delete prefix containing links: %v", err)
	}
	if _, err := NewFileArchiveStore(filepath.Join(prefix, "link")); err == nil {
		t.Fatal("opened linked repository root")
	}
	if data, err := os.ReadFile(canary); err != nil || string(data) != "outside" {
		t.Fatalf("outside file: %q, %v", data, err)
	}
}
