package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// WindowsPath makes a filesystem path absolute and preserves long paths for
// Win32 calls that do not go through the Go os package.
func WindowsPath(path string) (*uint16, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasPrefix(path, `\??\`), strings.HasPrefix(path, `\\?\`), strings.HasPrefix(path, `\\.\`):
	case strings.HasPrefix(path, `\\`):
		path = `\\?\UNC\` + path[2:]
	default:
		path = `\\?\` + path
	}
	return windows.UTF16PtrFromString(path)
}

// SyncDir opens a directory with the write access that FlushFileBuffers needs.
// Surface filesystem and ACL errors so callers can avoid acknowledging a
// durable update after a failed flush.
func SyncDir(path string) error {
	name, err := WindowsPath(path)
	if err != nil {
		return err
	}
	dir, err := windows.CreateFile(name, windows.GENERIC_WRITE|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return &os.PathError{Op: "open directory for flush", Path: path, Err: err}
	}
	var info windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(dir, &info)
	if err == nil {
		if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
			err = windows.ERROR_DIRECTORY
		} else {
			err = windows.FlushFileBuffers(dir)
		}
	}
	if err := errors.Join(err, windows.CloseHandle(dir)); err != nil {
		return &os.PathError{Op: "flush directory", Path: path, Err: err}
	}
	return nil
}
