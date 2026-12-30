//go:build !windows

package lanshare

import "syscall"

func availableDiskSpace(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	if st.Bsize <= 0 {
		return 0, nil
	}
	avail := uint64(st.Bavail) * uint64(st.Bsize)
	if avail > uint64(^uint64(0)>>1) {
		return int64(^uint64(0) >> 1), nil
	}
	return int64(avail), nil
}
