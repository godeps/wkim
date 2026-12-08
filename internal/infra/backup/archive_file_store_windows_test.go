package backup

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	artifact "github.com/godeps/wkim/pkg/backup"
)

func TestFileArchiveStoreRejectsWindowsAliases(t *testing.T) {
	store, err := NewFileArchiveStore(filepath.Join(t.TempDir(), "archive"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, key := range []string{"backups/NUL", "backups/AUX/leaf", "backups/object:alternate", "backups/object.", "backups/object "} {
		if err := store.Put(ctx, artifact.PutObject{
			Key: key, Body: strings.NewReader("x"), ExpectedBytes: 1,
		}); !errors.Is(err, artifact.ErrInvalidObject) {
			t.Fatalf("put %q: %v", key, err)
		}
	}
}
