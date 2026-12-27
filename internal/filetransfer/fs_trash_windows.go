//go:build windows

package filetransfer

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	foDelete           uint32 = 0x0003
	fofSilent          uint16 = 0x0004
	fofNoConfirmation  uint16 = 0x0010
	fofAllowUndo       uint16 = 0x0040
	fofNoErrorUI       uint16 = 0x0400
)

type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

var (
	shell32DLL          = windows.NewLazySystemDLL("shell32.dll")
	procSHFileOperation = shell32DLL.NewProc("SHFileOperationW")
)

func movePathToOSTrash(absPath, _ string) error {
	if procSHFileOperation.Find() != nil {
		return syscall.ENOSYS
	}
	utf16Path, err := windows.UTF16FromString(absPath)
	if err != nil {
		return err
	}
	// SHFileOperationW requires double-NUL-terminated string list.
	utf16Path = append(utf16Path, 0)
	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &utf16Path[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI,
	}
	r1, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if r1 != 0 || op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("SHFileOperationW recycle failed: code=%d aborted=%d", r1, op.fAnyOperationsAborted)
	}
	return nil
}
