//go:build linux

package uiauto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
)

func activeForegroundWindowOS(ctx context.Context) (protocol.UIWindowInfo, bool) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return protocol.UIWindowInfo{}, false
	}
	for _, w := range wins {
		if w.Focused {
			return w, true
		}
	}
	return protocol.UIWindowInfo{}, false
}

func moveWindowToMonitorOS(ctx context.Context, windowID, query string, targetBounds image.Rectangle) (protocol.UIWindowInfo, error) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return protocol.UIWindowInfo{}, err
	}
	matched, ok := MatchWindow(wins, windowID, query)
	if !ok {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, windowID, query)
	}
	dest := ComputeMovedWindowRect(matched, targetBounds)
	if _, err := exec.LookPath("wmctrl"); err == nil {
		geom := fmt.Sprintf("0,%d,%d,%d,%d", dest.Min.X, dest.Min.Y, dest.Dx(), dest.Dy())
		if _, cErr := runLinuxCLI(ctx, linuxCLITimeout, "wmctrl", "-i", "-r", matched.ID, "-e", geom); cErr == nil {
			matched.X = dest.Min.X
			matched.Y = dest.Min.Y
			matched.Width = dest.Dx()
			matched.Height = dest.Dy()
			matched.Minimized = false
			return SanitizeWindow(matched), nil
		}
	}
	if _, err := exec.LookPath("xdotool"); err == nil {
		targetArg := matched.ID
		if num, ok := NormalizeWindowID(matched.ID); ok {
			targetArg = strconv.FormatUint(num, 10)
		}
		_, errMove := runLinuxCLI(ctx, linuxCLITimeout, "xdotool", "windowmove", targetArg, strconv.Itoa(dest.Min.X), strconv.Itoa(dest.Min.Y))
		_, errSize := runLinuxCLI(ctx, linuxCLITimeout, "xdotool", "windowsize", targetArg, strconv.Itoa(dest.Dx()), strconv.Itoa(dest.Dy()))
		if errMove == nil && errSize == nil {
			matched.X = dest.Min.X
			matched.Y = dest.Min.Y
			matched.Width = dest.Dx()
			matched.Height = dest.Dy()
			matched.Minimized = false
			return SanitizeWindow(matched), nil
		}
	}
	return protocol.UIWindowInfo{}, fmt.Errorf("%w: install wmctrl or xdotool on Linux to move windows between monitors", ErrUnsupported)
}

const linuxPyatspiActionScript = `
import json, os, sys
try:
    import pyatspi
except Exception as e:
    print(json.dumps({"ok": False, "message": "pyatspi unavailable: " + str(e)}))
    sys.exit(0)

node_spec = os.environ.get("ATSPI_NODE", "").strip()
win_query = os.environ.get("ATSPI_WINDOW_QUERY", "").strip().lower()
action = os.environ.get("ATSPI_ACTION", "invoke").strip()
val = os.environ.get("ATSPI_VALUE", "")

desktop = pyatspi.Registry.getDesktop(0)

def resolve_path(spec):
    if not spec.startswith("atspi:"):
        return None
    rest = spec[len("atspi:"):]
    parts = rest.split(":", 1)
    if len(parts) != 2:
        return None
    try:
        app_idx = int(parts[0])
        idx_chain = [int(x) for x in parts[1].split(".") if x != ""]
        if not idx_chain:
            return None
        acc = desktop.getChildAtIndex(app_idx)
        for idx in idx_chain:
            acc = acc.getChildAtIndex(idx)
        return acc
    except Exception:
        return None

def matches_window(app, win):
    if not win_query:
        return True
    app_name = (app.name or "").lower() if app else ""
    win_name = (win.name or "").lower() if win else ""
    return (win_query in app_name) or (win_query in win_name)

found = resolve_path(node_spec)
if found is not None and win_query:
    # Verify resolved path still belongs to the guardrail-checked target window/app.
    anc = found
    ok_win = False
    for _ in range(32):
        if anc is None:
            break
        nm = (anc.name or "").lower()
        if win_query in nm:
            ok_win = True
            break
        try:
            anc = anc.parent
        except Exception:
            break
    if not ok_win:
        print(json.dumps({"ok": False, "message": "target AT-SPI2 node does not belong to authorized window"}))
        sys.exit(0)

def walk(acc, depth=0):
    global found
    if found is not None or depth > 10 or acc is None:
        return
    try:
        nm = (acc.name or "").strip()
        if node_spec and nm.lower() == node_spec.lower():
            found = acc
            return
        for i in range(min(acc.childCount, 200)):
            walk(acc.getChildAtIndex(i), depth + 1)
    except Exception:
        return

if found is None:
    for i in range(desktop.childCount):
        app = desktop.getChildAtIndex(i)
        if app is None:
            continue
        for wi in range(min(app.childCount, 50)):
            win = app.getChildAtIndex(wi)
            if not matches_window(app, win):
                continue
            if not node_spec:
                found = win
                break
            walk(win, 0)
            if found is not None:
                break
        if found is not None:
            break

if found is None:
    print(json.dumps({"ok": False, "message": "AT-SPI2 element not found"}))
    sys.exit(0)

role = ""
try:
    role = found.getRoleName()
except Exception:
    pass

safe_name = ""
try:
    safe_name = found.name or ""
except Exception:
    pass
if "password" in role.lower():
    safe_name = ""

try:
    if action in ("invoke", "toggle", "select"):
        act = found.queryAction()
        act.doAction(0)
        print(json.dumps({"ok": True, "node_id": node_spec, "action": action, "role": role, "name": safe_name, "background": True, "message": "AT-SPI2 doAction(0) succeeded"}))
    elif action == "set_value":
        et = found.queryEditableText()
        et.setTextContents(val)
        print(json.dumps({"ok": True, "node_id": node_spec, "action": action, "role": role, "name": safe_name, "background": True, "message": "AT-SPI2 setTextContents succeeded"}))
    elif action == "focus":
        comp = found.queryComponent()
        comp.grabFocus()
        print(json.dumps({"ok": True, "node_id": node_spec, "action": action, "role": role, "name": safe_name, "background": True, "message": "AT-SPI2 grabFocus succeeded"}))
    else:
        print(json.dumps({"ok": False, "message": "unsupported action"}))
except Exception as e:
    print(json.dumps({"ok": False, "message": str(e)}))
`

func performUIActionOS(ctx context.Context, opts ActionOptions) (protocol.UIActionResult, error) {
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		return protocol.UIActionResult{}, fmt.Errorf("%w: no active X11/Wayland display", ErrUnsupported)
	}
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		return protocol.UIActionResult{}, fmt.Errorf("%w: python3 + pyatspi required on Linux for semantic UI actions", ErrUnsupported)
	}
	winQuery := strings.TrimSpace(opts.WindowQuery)
	if winQuery == "" && strings.TrimSpace(opts.WindowID) != "" {
		if wins, lErr := listWindowsOS(ctx); lErr == nil {
			if matched, ok := MatchWindow(wins, opts.WindowID, ""); ok {
				winQuery = strings.TrimSpace(matched.Title)
				if winQuery == "" {
					winQuery = strings.TrimSpace(matched.App)
				}
			}
		}
	}
	cmd := exec.CommandContext(ctx, pyBin, "-c", linuxPyatspiActionScript)
	cmd.Env = append(terminal.SanitizeChildEnv(os.Environ()),
		"ATSPI_NODE="+opts.NodeID,
		"ATSPI_WINDOW_QUERY="+winQuery,
		"ATSPI_ACTION="+opts.Action,
		"ATSPI_VALUE="+opts.Value,
	)
	out, err := cmd.Output()
	if err != nil {
		return protocol.UIActionResult{}, fmt.Errorf("linux AT-SPI2 action: %w", err)
	}
	var res protocol.UIActionResult
	if err := json.Unmarshal(out, &res); err != nil {
		return protocol.UIActionResult{}, err
	}
	if !res.OK {
		return res, errors.New(strings.TrimSpace(res.Message))
	}
	return res, nil
}
