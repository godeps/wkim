package backup

import (
	"github.com/godeps/wkim/internal/fsutil"
	"golang.org/x/sys/windows"
)

func restoreAvailableBytes(path string) (uint64, error) {
	name, err := fsutil.WindowsPath(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	err = windows.GetDiskFreeSpaceEx(name, &available, nil, nil)
	return available, err
}
