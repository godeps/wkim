package raftlog

import (
	"github.com/godeps/wkim/internal/fsutil"
	"golang.org/x/sys/windows"
)

func renameNoOverwrite(oldPath, newPath string) error {
	from, err := fsutil.WindowsPath(oldPath)
	if err != nil {
		return err
	}
	to, err := fsutil.WindowsPath(newPath)
	if err != nil {
		return err
	}
	return normalizeNoOverwriteRenameError(windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH))
}
