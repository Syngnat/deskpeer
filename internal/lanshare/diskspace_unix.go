//go:build !windows

package lanshare

import (
	"errors"
	"math"
	"syscall"
)

func availableDiskSpace(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	if st.Bsize <= 0 {
		return 0, errors.New("invalid filesystem block size")
	}
	if st.Bavail <= 0 {
		return 0, nil
	}
	bavail := uint64(st.Bavail)
	bsize := uint64(st.Bsize)
	if bavail > math.MaxUint64/bsize {
		return math.MaxInt64, nil
	}
	avail := bavail * bsize
	if avail > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(avail), nil
}

func isHardlinkUnsupported(err error) bool {
	if errors.Is(err, errors.ErrUnsupported) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		if errno == syscall.EOPNOTSUPP || errno == syscall.ENOTSUP || errno == syscall.EPERM || errno == syscall.EXDEV || errno == syscall.ENOSYS {
			return true
		}
	}
	return false
}
