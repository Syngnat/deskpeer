//go:build windows

package main

import (
	"os"
	"syscall"
)

const attachParentProcess = ^uint32(0)

var (
	modKernel32         = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole   = modKernel32.NewProc("AttachConsole")
	procGetFileType     = modKernel32.NewProc("GetFileType")
)

func hasValidStdHandle(fd uintptr) bool {
	if fd == 0 || fd == ^uintptr(0) {
		return false
	}
	ft, _, _ := procGetFileType.Call(fd)
	return ft != 0 // FILE_TYPE_UNKNOWN == 0 when no handle is attached under -H=windowsgui
}

// attachParentConsoleIfUnredirected attaches a -H=windowsgui DeskPeer.exe
// invocation to the parent PowerShell/cmd.exe console for interactive CLI flags
// (--mcp-status, --mcp-install, --mcp-uninstall, --mcp-login) without disturbing
// redirected stdio pipes.
func attachParentConsoleIfUnredirected() {
	outOK := os.Stdout != nil && hasValidStdHandle(os.Stdout.Fd())
	errOK := os.Stderr != nil && hasValidStdHandle(os.Stderr.Fd())
	inOK := os.Stdin != nil && hasValidStdHandle(os.Stdin.Fd())
	if outOK && errOK && inOK {
		return
	}
	r1, _, _ := procAttachConsole.Call(uintptr(attachParentProcess))
	if r1 == 0 {
		return
	}
	if !outOK {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout = f
		}
	}
	if !errOK {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stderr = f
		}
	}
	if !inOK {
		if f, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
			os.Stdin = f
		}
	}
}
