//go:build linux

package uiauto

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const linuxCLITimeout = 3 * time.Second

func runLinuxCLI(parent context.Context, timeout time.Duration, bin string, args ...string) (string, error) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return "", fmt.Errorf("%s: %s (%w)", bin, errMsg, err)
		}
		return "", fmt.Errorf("%s: %w", bin, err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func linuxProcComm(pid int) string {
	if pid <= 0 {
		return ""
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func linuxActiveWindowID(ctx context.Context) uint64 {
	if _, err := exec.LookPath("xdotool"); err == nil {
		if out, cErr := runLinuxCLI(ctx, 1500*time.Millisecond, "xdotool", "getactivewindow"); cErr == nil {
			if id, ok := NormalizeWindowID(out); ok {
				return id
			}
		}
	}
	if _, err := exec.LookPath("xprop"); err == nil {
		if out, cErr := runLinuxCLI(ctx, 1500*time.Millisecond, "xprop", "-root", "_NET_ACTIVE_WINDOW"); cErr == nil {
			if idx := strings.LastIndex(out, "0x"); idx >= 0 {
				token := strings.Fields(out[idx:])[0]
				token = strings.TrimRight(token, ",")
				if id, ok := NormalizeWindowID(token); ok {
					return id
				}
			}
		}
	}
	return 0
}

func listWindowsViaXdotool(ctx context.Context, activeID uint64) ([]protocol.UIWindowInfo, error) {
	out, err := runLinuxCLI(ctx, linuxCLITimeout, "xdotool", "search", "--onlyvisible", "--name", ".")
	if err != nil {
		return nil, err
	}
	var wins []protocol.UIWindowInfo
	for _, rawID := range strings.Fields(out) {
		if len(wins) >= 128 || ctx.Err() != nil {
			break
		}
		winNum, ok := NormalizeWindowID(rawID)
		if !ok {
			continue
		}
		title, tErr := runLinuxCLI(ctx, 800*time.Millisecond, "xdotool", "getwindowname", rawID)
		if tErr != nil || strings.TrimSpace(title) == "" {
			continue
		}
		geomOut, gErr := runLinuxCLI(ctx, 800*time.Millisecond, "xdotool", "getwindowgeometry", "--shell", rawID)
		if gErr != nil {
			continue
		}
		kv := ParseXdotoolShellKV(geomOut)
		w := kv["WIDTH"]
		h := kv["HEIGHT"]
		if w <= 0 || h <= 0 {
			continue
		}
		pid := 0
		if pidOut, pErr := runLinuxCLI(ctx, 500*time.Millisecond, "xdotool", "getwindowpid", rawID); pErr == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(pidOut))
		}
		wins = append(wins, SanitizeWindow(protocol.UIWindowInfo{
			ID:      fmt.Sprintf("0x%x", winNum),
			Title:   title,
			App:     linuxProcComm(pid),
			PID:     pid,
			X:       kv["X"],
			Y:       kv["Y"],
			Width:   w,
			Height:  h,
			Focused: activeID != 0 && winNum == activeID,
		}))
	}
	return wins, nil
}

func listWindowsOS(ctx context.Context) ([]protocol.UIWindowInfo, error) {
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		return nil, fmt.Errorf("%w: no active X11 DISPLAY or WAYLAND_DISPLAY", ErrUnsupported)
	}
	activeID := linuxActiveWindowID(ctx)
	if _, err := exec.LookPath("wmctrl"); err == nil {
		out, cErr := runLinuxCLI(ctx, linuxCLITimeout, "wmctrl", "-lpG")
		if cErr == nil {
			return ParseWmctrlOutput(out, activeID, linuxProcComm), nil
		}
	}
	if _, err := exec.LookPath("xdotool"); err == nil {
		return listWindowsViaXdotool(ctx, activeID)
	}
	return nil, fmt.Errorf("%w: install wmctrl or xdotool on the Linux host for window enumeration", ErrUnsupported)
}

func focusWindowOS(ctx context.Context, windowID, query string) (protocol.UIWindowInfo, error) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return protocol.UIWindowInfo{}, err
	}
	matched, ok := MatchWindow(wins, windowID, query)
	if !ok {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, windowID, query)
	}
	if _, err := exec.LookPath("wmctrl"); err == nil {
		if _, cErr := runLinuxCLI(ctx, linuxCLITimeout, "wmctrl", "-i", "-a", matched.ID); cErr == nil {
			matched.Focused = true
			matched.Minimized = false
			return matched, nil
		}
	}
	if _, err := exec.LookPath("xdotool"); err == nil {
		targetArg := matched.ID
		if num, ok := NormalizeWindowID(matched.ID); ok {
			targetArg = strconv.FormatUint(num, 10)
		}
		if _, cErr := runLinuxCLI(ctx, linuxCLITimeout, "xdotool", "windowactivate", targetArg); cErr == nil {
			matched.Focused = true
			matched.Minimized = false
			return matched, nil
		}
	}
	return protocol.UIWindowInfo{}, fmt.Errorf("%w: neither wmctrl nor xdotool could activate window %s", ErrUnsupported, matched.ID)
}

func inspectTreeOS(ctx context.Context, opts TreeOptions) ([]protocol.UITreeNode, error) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return nil, err
	}
	targets := wins
	if opts.WindowID != "" || opts.WindowQuery != "" {
		targets = FilterWindows(wins, opts.WindowID, opts.WindowQuery)
		if len(targets) == 0 {
			return nil, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, opts.WindowID, opts.WindowQuery)
		}
	}
	nodes := make([]protocol.UITreeNode, 0, min(len(targets), opts.MaxNodes))
	for _, w := range targets {
		if len(nodes) >= opts.MaxNodes {
			break
		}
		nodes = append(nodes, SanitizeNode(protocol.UITreeNode{
			ID:      w.ID,
			Role:    "window",
			Name:    w.Title,
			Value:   w.App,
			X:       w.X,
			Y:       w.Y,
			Width:   w.Width,
			Height:  w.Height,
			Enabled: true,
			Focused: w.Focused,
			Depth:   0,
		}))
	}
	return nodes, nil
}

func cursorPositionOS() (int, int, bool) {
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		return 0, 0, false
	}
	if _, err := exec.LookPath("xdotool"); err != nil {
		return 0, 0, false
	}
	out, err := runLinuxCLI(context.Background(), 1500*time.Millisecond, "xdotool", "getmouselocation", "--shell")
	if err != nil {
		return 0, 0, false
	}
	kv := ParseXdotoolShellKV(out)
	x, okX := kv["X"]
	y, okY := kv["Y"]
	if !okX || !okY {
		return 0, 0, false
	}
	return x, y, true
}
