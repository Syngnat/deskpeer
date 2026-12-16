//go:build windows

package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/autostart"
	"syngnat.top/deskpeer/internal/winlock"
)

const createNoWindow = 0x08000000

type managedProcessGuard struct {
	mu  sync.Mutex
	job windows.Handle
}

func configureManagedAgentProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

func attachManagedAgentProcess(cmd *exec.Cmd) *managedProcessGuard {
	if cmd == nil || cmd.Process == nil {
		return &managedProcessGuard{}
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		log.Printf("create managed agent job object: %v", err)
		return &managedProcessGuard{}
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		log.Printf("configure managed agent job object: %v", err)
		_ = windows.CloseHandle(job)
		return &managedProcessGuard{}
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		log.Printf("open managed agent process for job object: %v", err)
		_ = windows.CloseHandle(job)
		return &managedProcessGuard{}
	}
	assignErr := windows.AssignProcessToJobObject(job, proc)
	_ = windows.CloseHandle(proc)
	if assignErr != nil {
		log.Printf("assign managed agent to job object: %v", assignErr)
		_ = windows.CloseHandle(job)
		return &managedProcessGuard{}
	}
	return &managedProcessGuard{job: job}
}

func (g *managedProcessGuard) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	job := g.job
	g.job = 0
	g.mu.Unlock()
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
}

func (g *managedProcessGuard) Terminate(cmd *exec.Cmd, _ <-chan struct{}) {
	terminatedByJob := false
	if g != nil {
		g.mu.Lock()
		job := g.job
		g.job = 0
		g.mu.Unlock()
		if job != 0 {
			if err := windows.TerminateJobObject(job, 1); err != nil {
				if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
					log.Printf("terminate managed agent job object: %v", err)
				}
			} else {
				terminatedByJob = true
			}
			_ = windows.CloseHandle(job)
		}
	}
	if !terminatedByJob && cmd != nil && cmd.Process != nil {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			log.Printf("stop managed agent: %v", err)
		}
	}
}

func shouldStageManagedAgent() bool { return true }

func queryWindowsProcessImageAndCmdLine(pid int) (string, string, error) {
	if pid <= 0 {
		return "", "", errors.New("invalid pid")
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", "", err
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", "", err
	}
	imgPath := windows.UTF16ToString(buf[:size])
	cmdLine, _ := winlock.QueryProcessCommandLine(h)
	return imgPath, cmdLine, nil
}

func verifyOrphanManagedAgentProcess(pid int, expectedExe string) bool {
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	imgPath, cmdLine, err := queryWindowsProcessImageAndCmdLine(pid)
	if err != nil || strings.TrimSpace(imgPath) == "" {
		return false
	}
	if strings.EqualFold(filepath.Base(imgPath), "deskpeer-agent.exe") {
		return true
	}
	if autostart.IsEmbeddedAgentExecutable(imgPath) {
		return winlock.IsEmbeddedAgentCommandLine(cmdLine)
	}
	if expected := strings.TrimSpace(expectedExe); expected != "" {
		return strings.EqualFold(filepath.Clean(imgPath), filepath.Clean(expected))
	}
	return false
}

func orphanProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	res, werr := windows.WaitForSingleObject(h, 0)
	return werr == nil && res == uint32(windows.WAIT_TIMEOUT)
}

func terminateOrphanManagedAgentProcess(pid int) error {
	if pid <= 0 {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil {
		return err
	}
	_, _ = windows.WaitForSingleObject(h, 500)
	return nil
}
