//go:build windows

package filetransfer

import (
	"errors"
	"math"
	"strings"

	"golang.org/x/sys/windows"
)

// AvailableDiskSpace returns the number of free bytes available to the caller
// on the filesystem containing dir.
func AvailableDiskSpace(dir string) (int64, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return 0, errors.New("directory is required")
	}
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var freeAvail, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &freeAvail, &totalBytes, &totalFree); err != nil {
		return 0, err
	}
	if freeAvail > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(freeAvail), nil
}
