//go:build !windows

package filetransfer

import (
	"errors"
	"math"
	"strings"
	"syscall"
)

// AvailableDiskSpace returns the number of free bytes available to the caller
// on the filesystem containing dir.
func AvailableDiskSpace(dir string) (int64, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return 0, errors.New("directory is required")
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	if stat.Bsize <= 0 {
		return 0, errors.New("invalid filesystem block size")
	}
	if stat.Bavail <= 0 {
		return 0, nil
	}
	bavail := uint64(stat.Bavail)
	bsize := uint64(stat.Bsize)
	if bavail > uint64(math.MaxInt64)/bsize {
		return math.MaxInt64, nil
	}
	return int64(bavail * bsize), nil
}
