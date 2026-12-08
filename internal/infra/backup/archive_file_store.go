// Modified for wkim: relocated pinned WuKongIM Go imports.
package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	artifact "github.com/godeps/wkim/pkg/backup"
)

// FileArchiveStore stores one archive repository below a fixed local or shared
// filesystem root. Every object operation is anchored to a directory handle
// and refuses symlinks so repository contents cannot redirect I/O elsewhere.
type FileArchiveStore struct {
	root string
}

// NewFileArchiveStore opens a fixed filesystem repository root.
func NewFileArchiveStore(root string) (*FileArchiveStore, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("backup file store: resolve root: %w", err)
	}
	absolute = filepath.Clean(absolute)
	if filepath.Dir(absolute) == absolute || absolute == filepath.VolumeName(absolute)+string(filepath.Separator) {
		return nil, fmt.Errorf("backup file store: filesystem root is forbidden")
	}
	directory, err := openArchiveRoot(absolute, true)
	if err != nil {
		return nil, fmt.Errorf("backup file store: securely open root: %w", err)
	}
	if err := directory.Close(); err != nil {
		return nil, fmt.Errorf("backup file store: close root: %w", err)
	}
	return &FileArchiveStore{root: absolute}, nil
}

// Put atomically publishes one object, optionally only when absent.
func (s *FileArchiveStore) Put(ctx context.Context, object artifact.PutObject) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if object.Body == nil {
		return fmt.Errorf("%w: object body is required", artifact.ErrInvalidObject)
	}
	parent, base, err := s.openObjectParent(object.Key, true)
	if err != nil {
		return err
	}
	defer parent.Close()
	tempDirectory, err := s.openDirectory(".tmp", true)
	if err != nil {
		return err
	}
	defer tempDirectory.Close()
	tempName, file, err := createSecureTemp(tempDirectory)
	if err != nil {
		return err
	}
	defer file.Close()
	published := false
	defer func() {
		if !published {
			discardArchiveTemp(tempDirectory, tempName, file)
		}
	}()
	written, err := copyExact(ctx, file, object.Body, object.ExpectedBytes)
	if err != nil {
		return err
	}
	if written != object.ExpectedBytes {
		return fmt.Errorf(
			"%w: object %q bytes %d, expected %d",
			artifact.ErrInvalidObject, object.Key, written, object.ExpectedBytes,
		)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("backup file store: sync object: %w", err)
	}
	published, err = publishArchiveObject(tempDirectory, tempName, file, parent, base, object.IfAbsent)
	return err
}

// Open returns one regular repository object.
func (s *FileArchiveStore) Open(
	ctx context.Context,
	key string,
) (io.ReadCloser, artifact.ArchiveObject, error) {
	if err := ctx.Err(); err != nil {
		return nil, artifact.ArchiveObject{}, err
	}
	parent, base, err := s.openObjectParent(key, false)
	if errors.Is(err, artifact.ErrObjectNotFound) {
		return nil, artifact.ArchiveObject{}, artifact.ErrObjectNotFound
	}
	if err != nil {
		return nil, artifact.ArchiveObject{}, err
	}
	defer parent.Close()
	file, err := openArchiveObject(parent, base)
	if errors.Is(err, os.ErrNotExist) {
		return nil, artifact.ArchiveObject{}, artifact.ErrObjectNotFound
	}
	if err != nil {
		return nil, artifact.ArchiveObject{},
			fmt.Errorf("%w: securely open object: %v", artifact.ErrInvalidObject, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, artifact.ArchiveObject{}, fmt.Errorf("backup file store: inspect object: %w", err)
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, artifact.ArchiveObject{},
			fmt.Errorf("%w: object is not regular", artifact.ErrInvalidObject)
	}
	return file, artifact.ArchiveObject{
		Key: key, Bytes: uint64(info.Size()), Modified: info.ModTime().UTC(),
	}, nil
}

// List returns sorted regular objects below prefix without following symlinks.
func (s *FileArchiveStore) List(
	ctx context.Context,
	prefix string,
) ([]artifact.ArchiveObject, error) {
	if err := artifact.ValidateRepositoryKey(prefix); err != nil {
		return nil, fmt.Errorf("%w: %v", artifact.ErrInvalidObject, err)
	}
	directory, err := s.openDirectory(prefix, false)
	if errors.Is(err, artifact.ErrObjectNotFound) {
		return []artifact.ArchiveObject{}, nil
	}
	if err != nil {
		return nil, err
	}
	items := make([]artifact.ArchiveObject, 0)
	if err := walkSecureDirectory(ctx, directory, prefix, &items); err != nil {
		return nil, fmt.Errorf("backup file store: list %q: %w", prefix, err)
	}
	sort.Slice(items, func(left, right int) bool {
		return items[left].Key < items[right].Key
	})
	return items, nil
}

// Delete removes one exact repository object without following symlinks.
func (s *FileArchiveStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent, base, err := s.openObjectParent(key, false)
	if errors.Is(err, artifact.ErrObjectNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := deleteArchiveObject(parent, base); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("backup file store: delete object: %w", err)
	}
	return nil
}

// DeletePrefix removes only the regular objects returned below one validated
// prefix. Empty directories are harmless and may remain for later reuse.
func (s *FileArchiveStore) DeletePrefix(ctx context.Context, prefix string) error {
	items, err := s.List(ctx, prefix)
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := s.Delete(ctx, item.Key); err != nil {
			return err
		}
	}
	return nil
}

func (s *FileArchiveStore) openObjectParent(
	key string,
	create bool,
) (*os.File, string, error) {
	if err := artifact.ValidateRepositoryKey(key); err != nil {
		return nil, "", fmt.Errorf("%w: %v", artifact.ErrInvalidObject, err)
	}
	split := strings.LastIndexByte(key, '/')
	parentKey := ""
	if split >= 0 {
		parentKey = key[:split]
	}
	directory, err := s.openDirectory(parentKey, create)
	return directory, key[split+1:], err
}

func (s *FileArchiveStore) openDirectory(key string, create bool) (*os.File, error) {
	directory, err := openArchiveRoot(s.root, false)
	if err != nil {
		return nil, fmt.Errorf("backup file store: securely open root: %w", err)
	}
	if key == "" {
		return directory, nil
	}
	for _, part := range strings.Split(key, "/") {
		next, openErr := openArchiveDirectory(directory, part, create)
		_ = directory.Close()
		if errors.Is(openErr, os.ErrNotExist) {
			return nil, artifact.ErrObjectNotFound
		}
		if openErr != nil {
			return nil, fmt.Errorf(
				"%w: unsafe repository directory %q: %v",
				artifact.ErrInvalidObject, part, openErr,
			)
		}
		directory = next
	}
	return directory, nil
}

func createSecureTemp(directory *os.File) (string, *os.File, error) {
	for attempt := 0; attempt < 16; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return "", nil, fmt.Errorf("backup file store: random temporary name: %w", err)
		}
		name := "put-" + hex.EncodeToString(random[:])
		file, err := openArchiveTemp(directory, name)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", nil, fmt.Errorf("backup file store: create temporary object: %w", err)
		}
		return name, file, nil
	}
	return "", nil, fmt.Errorf("backup file store: temporary name collision")
}

func walkSecureDirectory(
	ctx context.Context,
	directory *os.File,
	relative string,
	items *[]artifact.ArchiveObject,
) error {
	defer directory.Close()
	entries, err := directory.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		key := relative + "/" + name
		if entry.IsDir() {
			child, err := openArchiveDirectory(directory, name, false)
			if err != nil {
				return fmt.Errorf("%w: unsafe repository directory %q: %v", artifact.ErrInvalidObject, key, err)
			}
			if err := walkSecureDirectory(ctx, child, key, items); err != nil {
				return err
			}
			continue
		}
		file, err := openArchiveObject(directory, name)
		if err != nil {
			return fmt.Errorf("%w: non-regular repository entry %q: %v", artifact.ErrInvalidObject, key, err)
		}
		info, statErr := file.Stat()
		if err := errors.Join(statErr, file.Close()); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: non-regular repository entry %q", artifact.ErrInvalidObject, key)
		}
		*items = append(*items, artifact.ArchiveObject{
			Key: key, Bytes: uint64(info.Size()), Modified: info.ModTime().UTC(),
		})
	}
	return nil
}

func copyExact(ctx context.Context, dst io.Writer, src io.Reader, expected uint64) (uint64, error) {
	buffer := make([]byte, 128<<10)
	var written uint64
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		remaining := expected + 1 - written
		if remaining == 0 {
			return written, fmt.Errorf("%w: object exceeds expected size", artifact.ErrInvalidObject)
		}
		readSize := uint64(len(buffer))
		if remaining < readSize {
			readSize = remaining
		}
		read, readErr := src.Read(buffer[:readSize])
		if read > 0 {
			count, writeErr := dst.Write(buffer[:read])
			written += uint64(count)
			if writeErr != nil {
				return written, fmt.Errorf("backup file store: write object: %w", writeErr)
			}
			if count != read {
				return written, io.ErrShortWrite
			}
		}
		if readErr == io.EOF {
			return written, nil
		}
		if readErr != nil {
			return written, fmt.Errorf("backup file store: read object: %w", readErr)
		}
	}
}
