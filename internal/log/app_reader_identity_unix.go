//go:build unix

package log

import (
	"os"
	"runtime"
	"strconv"
	"syscall"
)

func fileIdentity(_ *os.File, info os.FileInfo) string {
	if info == nil {
		return ""
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return runtime.GOOS + ":size=" + strconv.FormatInt(info.Size(), 10)
	}
	return runtime.GOOS + ":dev=" + strconv.FormatUint(uint64(stat.Dev), 10) + ":ino=" + strconv.FormatUint(uint64(stat.Ino), 10)
}
