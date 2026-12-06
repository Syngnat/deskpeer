//go:build darwin

package terminal

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"syngnat.top/deskpeer/internal/protocol"
)

type UserToken uintptr

func Start(opts Options) (*Session, error) {
	target, args, dir, cols, rows, env, err := resolveExecTarget(opts)
	if err != nil {
		return nil, err
	}

	masterFD, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}
	if err := unix.SetNonblock(masterFD, true); err != nil {
		_ = unix.Close(masterFD)
		return nil, fmt.Errorf("set /dev/ptmx non-blocking: %w", err)
	}
	master := os.NewFile(uintptr(masterFD), "/dev/ptmx")

	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(masterFD), unix.TIOCPTYGRANT, 0); errno != 0 {
		_ = master.Close()
		return nil, fmt.Errorf("grant pty: %w", errno)
	}
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(masterFD), unix.TIOCPTYUNLK, 0); errno != 0 {
		_ = master.Close()
		return nil, fmt.Errorf("unlock pty: %w", errno)
	}
	var nameBuf [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(masterFD), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&nameBuf[0]))); errno != 0 {
		_ = master.Close()
		return nil, fmt.Errorf("resolve pty name: %w", errno)
	}
	slaveName := string(bytes.TrimRight(nameBuf[:], "\x00"))
	slaveFD, err := unix.Open(slaveName, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = master.Close()
		return nil, fmt.Errorf("open %s: %w", slaveName, err)
	}
	slave := os.NewFile(uintptr(slaveFD), slaveName)

	ws := &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}
	_ = unix.IoctlSetWinsize(masterFD, unix.TIOCSWINSZ, ws)

	cmd := exec.Command(target, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}

	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, fmt.Errorf("start %s: %w", target, err)
	}
	_ = slave.Close()

	sess := &Session{
		shell:  target,
		reader: master,
		writer: master,
		cmd:    cmd,
	}
	sess.startReaper()
	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	sess.closeHook = func() {
		terminateProcessGroup(pid, sess.waitDone)
	}
	return sess, nil
}

func (s *Session) Resize(cols, rows int) error {
	if s == nil {
		return os.ErrClosed
	}
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	ws := &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}
	s.mu.Lock()
	if s.closed || s.reader == nil {
		s.mu.Unlock()
		return os.ErrClosed
	}
	master := s.reader
	s.mu.Unlock()

	rawConn, err := master.SyscallConn()
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || s.reader == nil {
			return os.ErrClosed
		}
		return unix.IoctlSetWinsize(int(s.reader.Fd()), unix.TIOCSWINSZ, ws)
	}
	var ioctlErr error
	if cerr := rawConn.Control(func(fd uintptr) {
		ioctlErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, ws)
	}); cerr != nil {
		return cerr
	}
	return ioctlErr
}

func terminateProcessGroup(pid int, waitDone <-chan struct{}) {
	if pid <= 0 {
		return
	}
	select {
	case <-waitDone:
		return
	default:
	}
	_ = syscall.Kill(-pid, syscall.SIGHUP)
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	timer := time.NewTimer(400 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-waitDone:
		return
	case <-timer.C:
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		killWait := time.NewTimer(200 * time.Millisecond)
		defer killWait.Stop()
		select {
		case <-waitDone:
		case <-killWait.C:
		}
	}
}
