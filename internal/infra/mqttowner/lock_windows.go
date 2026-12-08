package mqttowner

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockDir takes a non-blocking exclusive lock until the handle closes.
func lockDir(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	var lock windows.Overlapped
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &lock); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
