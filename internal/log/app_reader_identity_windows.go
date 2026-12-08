package log

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func fileIdentity(file *os.File, _ os.FileInfo) string {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		// The cursor still checks the contents near its offset.
		return ""
	}
	index := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	return fmt.Sprintf("windows:vol=%d:file=%d", info.VolumeSerialNumber, index)
}
