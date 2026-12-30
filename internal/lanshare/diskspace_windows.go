//go:build windows

package lanshare

import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	kernel32DLL        = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeExW = kernel32DLL.NewProc("GetDiskFreeSpaceExW")
)

const (
	winErrInvalidFunction syscall.Errno = 1
	winErrNotSameDevice   syscall.Errno = 17
	winErrNotSupported    syscall.Errno = 50
)

func availableDiskSpace(dir string) (int64, error) {
	pathPtr, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var freeBytesAvailable uint64
	var totalBytes uint64
	var totalFreeBytes uint64
	r1, _, callErr := procGetDiskFreeExW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&freeBytesAvailable)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFreeBytes)),
	)
	if r1 == 0 {
		return 0, callErr
	}
	if freeBytesAvailable > uint64(^uint64(0)>>1) {
		return int64(^uint64(0) >> 1), nil
	}
	return int64(freeBytesAvailable), nil
}

func isHardlinkUnsupported(err error) bool {
	if errors.Is(err, errors.ErrUnsupported) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case winErrInvalidFunction, winErrNotSameDevice, winErrNotSupported:
			return true
		}
	}
	return false
}
