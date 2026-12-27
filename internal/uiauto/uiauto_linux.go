//go:build linux

package uiauto

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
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

const linuxPyatspiTreeScript = `
import json, os, sys
try:
    import pyatspi
except Exception:
    print("[]")
    sys.exit(0)

win_query = os.environ.get("ATSPI_WINDOW_QUERY", "").strip().lower()
max_depth = int(os.environ.get("ATSPI_MAX_DEPTH", "6") or "6")
max_nodes = int(os.environ.get("ATSPI_MAX_NODES", "120") or "120")
inter_only = os.environ.get("ATSPI_INTERACTIVE_ONLY", "1") == "1"

inter_roles = {
    "push button", "toggle button", "check box", "radio button", "text",
    "password text", "entry", "combo box", "menu item", "page tab",
    "link", "list item", "tree item", "spin button", "slider",
}

desktop = pyatspi.Registry.getDesktop(0)
out = []

def walk(acc, app_idx, path_parts, depth):
    if acc is None or depth > max_depth or len(out) >= max_nodes:
        return
    try:
        role = (acc.getRoleName() or "").lower()
        name = (acc.name or "").strip()
        if "password" in role:
            name = ""
        states = acc.getState()
        enabled = states.contains(pyatspi.STATE_ENABLED)
        focused = states.contains(pyatspi.STATE_FOCUSED)
        x = y = w = h = 0
        try:
            comp = acc.queryComponent()
            ext = comp.getExtents(pyatspi.DESKTOP_COORDS)
            x, y, w, h = int(ext.x), int(ext.y), int(ext.width), int(ext.height)
        except Exception:
            pass
        if (depth == 0 or not inter_only or role in inter_roles or focused) and w >= 2 and h >= 2:
            node_id = "atspi:%d:%s" % (app_idx, ".".join(str(p) for p in path_parts))
            out.append({
                "id": node_id, "role": role, "name": name,
                "x": x, "y": y, "width": w, "height": h,
                "enabled": bool(enabled), "focused": bool(focused), "depth": depth,
            })
        if depth < max_depth and len(out) < max_nodes:
            for ci in range(min(acc.childCount, 80)):
                if len(out) >= max_nodes:
                    break
                walk(acc.getChildAtIndex(ci), app_idx, path_parts + [ci], depth + 1)
    except Exception:
        return

for ai in range(desktop.childCount):
    if len(out) >= max_nodes:
        break
    app = desktop.getChildAtIndex(ai)
    if app is None:
        continue
    app_nm = (app.name or "").lower()
    for wi in range(min(app.childCount, 30)):
        if len(out) >= max_nodes:
            break
        win = app.getChildAtIndex(wi)
        if win is None:
            continue
        win_nm = (win.name or "").lower()
        if win_query and (win_query not in app_nm and win_query not in win_nm):
            continue
        walk(win, ai, [wi], 0)

print(json.dumps(out))
`

func inspectLinuxATSPITree(ctx context.Context, opts TreeOptions, winQuery string) ([]protocol.UITreeNode, bool) {
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		return nil, false
	}
	tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	inter := "0"
	if opts.InteractiveOnly {
		inter = "1"
	}
	cmd := exec.CommandContext(tCtx, pyBin, "-c", linuxPyatspiTreeScript)
	cmd.Env = append(terminal.SanitizeChildEnv(os.Environ()),
		"ATSPI_WINDOW_QUERY="+winQuery,
		fmt.Sprintf("ATSPI_MAX_DEPTH=%d", opts.MaxDepth),
		fmt.Sprintf("ATSPI_MAX_NODES=%d", opts.MaxNodes),
		"ATSPI_INTERACTIVE_ONLY="+inter,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	var raw []protocol.UITreeNode
	if err := json.Unmarshal(bytes.TrimSpace(out), &raw); err != nil || len(raw) == 0 {
		return nil, false
	}
	nodes := make([]protocol.UITreeNode, 0, len(raw))
	for _, n := range raw {
		nodes = append(nodes, SanitizeNode(n))
	}
	return nodes, true
}

func inspectTreeOS(ctx context.Context, opts TreeOptions) ([]protocol.UITreeNode, error) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return nil, err
	}
	targets := wins
	winQuery := strings.TrimSpace(opts.WindowQuery)
	if opts.WindowID != "" || winQuery != "" {
		targets = FilterWindows(wins, opts.WindowID, winQuery)
		if len(targets) == 0 {
			return nil, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, opts.WindowID, opts.WindowQuery)
		}
		if winQuery == "" {
			winQuery = strings.TrimSpace(targets[0].Title)
			if winQuery == "" {
				winQuery = strings.TrimSpace(targets[0].App)
			}
		}
	}
	if atspiNodes, ok := inspectLinuxATSPITree(ctx, opts, winQuery); ok {
		return atspiNodes, nil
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
