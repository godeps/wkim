//go:build !windows

package backup

import (
	"fmt"
	"math"

	"golang.org/x/sys/unix"
)

func restoreAvailableBytes(path string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	if stat.Bsize <= 0 {
		return 0,
			fmt.Errorf("backup staged restore: invalid filesystem capacity")
	}
	blockSize := uint64(stat.Bsize)
	available := uint64(stat.Bavail)
	if available > math.MaxUint64/blockSize {
		available = math.MaxUint64
	} else {
		available *= blockSize
	}
	return available, nil
}
