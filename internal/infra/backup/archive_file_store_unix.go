//go:build !windows

package backup

import (
	"errors"
	"fmt"
	"os"

	artifact "github.com/godeps/wkim/pkg/backup"
	"golang.org/x/sys/unix"
)

const secureDirectoryOpenFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW

func openArchiveRoot(path string, create bool) (*os.File, error) {
	if create {
		if err := os.MkdirAll(path, 0o700); err != nil {
			return nil, err
		}
	}
	fd, err := unix.Open(path, secureDirectoryOpenFlags, 0)
	return wrapArchiveFD(fd, path, err)
}

func openArchiveDirectory(parent *os.File, name string, create bool) (*os.File, error) {
	dir := int(parent.Fd())
	fd, err := unix.Openat(dir, name, secureDirectoryOpenFlags, 0)
	if errors.Is(err, unix.ENOENT) && create {
		if err := unix.Mkdirat(dir, name, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, err
		}
		fd, err = unix.Openat(dir, name, secureDirectoryOpenFlags, 0)
	}
	return wrapArchiveFD(fd, name, err)
}

func openArchiveObject(parent *os.File, name string) (*os.File, error) {
	// Nonblocking open also lets the caller reject a FIFO without waiting for a writer.
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	return wrapArchiveFD(fd, name, err)
}

func openArchiveTemp(parent *os.File, name string) (*os.File, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
	return wrapArchiveFD(fd, name, err)
}

func deleteArchiveObject(parent *os.File, name string) error {
	return unix.Unlinkat(int(parent.Fd()), name, 0)
}

func discardArchiveTemp(parent *os.File, name string, _ *os.File) {
	_ = deleteArchiveObject(parent, name)
}

func publishArchiveObject(tempDir *os.File, tempName string, file, parent *os.File, base string, ifAbsent bool) (bool, error) {
	if err := file.Close(); err != nil {
		return false, fmt.Errorf("backup file store: close object: %w", err)
	}
	if ifAbsent {
		if err := unix.Linkat(int(tempDir.Fd()), tempName, int(parent.Fd()), base, 0); err != nil {
			if errors.Is(err, unix.EEXIST) {
				return false, artifact.ErrObjectExists
			}
			return false, fmt.Errorf("backup file store: publish new object: %w", err)
		}
		if err := deleteArchiveObject(tempDir, tempName); err != nil {
			return false, fmt.Errorf("backup file store: remove linked temporary object: %w", err)
		}
	} else if err := unix.Renameat(int(tempDir.Fd()), tempName, int(parent.Fd()), base); err != nil {
		return false, fmt.Errorf("backup file store: replace object: %w", err)
	}
	if err := parent.Sync(); err != nil {
		return true, fmt.Errorf("backup file store: sync object directory: %w", err)
	}
	return true, nil
}

func wrapArchiveFD(fd int, name string, err error) (*os.File, error) {
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}
