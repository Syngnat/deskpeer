//go:build windows

package filetransfer

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	fsKernel32DLL          = windows.NewLazySystemDLL("kernel32.dll")
	procSetThreadErrorMode = fsKernel32DLL.NewProc("SetThreadErrorMode")
)

func setThreadErrorMode(newMode uint32) (uint32, bool) {
	if err := procSetThreadErrorMode.Find(); err != nil {
		return 0, false
	}
	var oldMode uint32
	r1, _, _ := procSetThreadErrorMode.Call(uintptr(newMode), uintptr(unsafe.Pointer(&oldMode)))
	return oldMode, r1 != 0
}

func listOSDrives() []FSRoot {
	if oldMode, ok := setThreadErrorMode(windows.SEM_FAILCRITICALERRORS | windows.SEM_NOOPENFILEERRORBOX); ok {
		defer setThreadErrorMode(oldMode)
	}
	mask, err := windows.GetLogicalDrives()
	if err != nil || mask == 0 {
		return []FSRoot{{ID: "drive:C:", Label: "Local Disk (C:)", Path: `C:\`, Kind: "drive"}}
	}
	var out []FSRoot
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		root := letter + `:\`
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		driveType := windows.GetDriveType(rootPtr)
		if driveType == windows.DRIVE_NO_ROOT_DIR || driveType == windows.DRIVE_UNKNOWN {
			continue
		}
		// Never run synchronous volume/space probes on mapped network drives
		// because disconnected SMB shares block for 30-60s+ per drive.
		if driveType == windows.DRIVE_REMOTE {
			out = append(out, FSRoot{
				ID:    "drive:" + letter + ":",
				Label: fmt.Sprintf("Network Drive (%s:)", letter),
				Path:  root,
				Kind:  "drive",
			})
			continue
		}
		var volBuf [256]uint16
		var serial, maxComp, flags uint32
		volName := ""
		if err := windows.GetVolumeInformation(rootPtr, &volBuf[0], uint32(len(volBuf)), &serial, &maxComp, &flags, nil, 0); err == nil {
			volName = strings.TrimSpace(windows.UTF16ToString(volBuf[:]))
		} else if driveType == windows.DRIVE_CDROM || driveType == windows.DRIVE_REMOVABLE {
			// Skip empty optical/removable drives rather than listing phantom 0-byte disks.
			continue
		}
		label := fmt.Sprintf("Local Disk (%s:)", letter)
		if volName != "" {
			label = fmt.Sprintf("%s (%s:)", volName, letter)
		}
		var freeAvail, totalBytes, totalFree uint64
		_ = windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFree)
		_ = unsafe.Sizeof(freeAvail)
		out = append(out, FSRoot{
			ID:         "drive:" + letter + ":",
			Label:      label,
			Path:       root,
			Kind:       "drive",
			TotalBytes: int64(totalBytes),
			FreeBytes:  int64(freeAvail),
		})
	}
	return out
}
