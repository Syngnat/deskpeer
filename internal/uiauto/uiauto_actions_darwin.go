//go:build darwin

package uiauto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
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

const jxaMoveWindowScript = `
function run(argv) {
	var targetPid = Number(argv[0] || 0);
	var targetIdx = Number(argv[1] || 0);
	var x = Number(argv[2] || 0);
	var y = Number(argv[3] || 0);
	var w = Number(argv[4] || 800);
	var h = Number(argv[5] || 600);
	var se = Application("System Events");
	var procs = se.applicationProcesses.whose({visible: true})();
	for (var i = 0; i < procs.length; i++) {
		var p = procs[i];
		if (Number(p.unixId() || 0) !== targetPid) continue;
		var wins = p.windows();
		if (targetIdx < 0 || targetIdx >= wins.length) return "not_found";
		var win = wins[targetIdx];
		try { win.attributes.byName("AXMinimized").value = false; } catch (e) {}
		win.position = [x, y];
		win.size = [w, h];
		return "ok";
	}
	return "not_found";
}
`

func moveWindowToMonitorOS(ctx context.Context, windowID, query string, targetBounds image.Rectangle) (protocol.UIWindowInfo, error) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return protocol.UIWindowInfo{}, err
	}
	matched, ok := MatchWindow(wins, windowID, query)
	if !ok {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, windowID, query)
	}
	winIdx := 0
	if _, idxStr, hasColon := strings.Cut(matched.ID, ":"); hasColon {
		if parsed, pErr := strconv.Atoi(idxStr); pErr == nil && parsed >= 0 {
			winIdx = parsed
		}
	}
	dest := ComputeMovedWindowRect(matched, targetBounds)
	res, err := runDarwinJXA(
		ctx, darwinOSAScriptTimeout, jxaMoveWindowScript,
		strconv.Itoa(matched.PID), strconv.Itoa(winIdx),
		strconv.Itoa(dest.Min.X), strconv.Itoa(dest.Min.Y),
		strconv.Itoa(dest.Dx()), strconv.Itoa(dest.Dy()),
	)
	if err != nil {
		return protocol.UIWindowInfo{}, err
	}
	if string(res) == "not_found" {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: pid=%d", ErrWindowNotFound, matched.PID)
	}
	matched.X = dest.Min.X
	matched.Y = dest.Min.Y
	matched.Width = dest.Dx()
	matched.Height = dest.Dy()
	matched.Minimized = false
	return SanitizeWindow(matched), nil
}

const jxaUIActionScript = `
function run(argv) {
	var nodePath = String(argv[0] || "");
	var action = String(argv[1] || "invoke");
	var val = String(argv[2] || "");
	var parts = nodePath.split(":");
	if (parts.length < 2) {
		return JSON.stringify({ok: false, message: "invalid macOS AX node_id"});
	}
	var targetPid = Number(parts[0] || 0);
	var idxPath = parts[1].split(".");
	var winIdx = Number(idxPath[0] || 0);
	var se = Application("System Events");
	var procs = se.applicationProcesses.whose({visible: true})();
	var proc = null;
	for (var i = 0; i < procs.length; i++) {
		if (Number(procs[i].unixId() || 0) === targetPid) { proc = procs[i]; break; }
	}
	if (!proc) return JSON.stringify({ok: false, message: "target process not found"});
	var wins = proc.windows();
	if (winIdx < 0 || winIdx >= wins.length) return JSON.stringify({ok: false, message: "target window not found"});
	var el = wins[winIdx];
	for (var k = 1; k < idxPath.length; k++) {
		var ci = Number(idxPath[k]);
		var kids = el.uiElements();
		if (ci < 0 || ci >= kids.length) return JSON.stringify({ok: false, message: "UI element path stale"});
		el = kids[ci];
	}
	var role = ""; try { role = String(el.role() || ""); } catch (e) {}
	var subrole = ""; try { subrole = String(el.subrole() || ""); } catch (e) {}
	var name = ""; try { name = String(el.name() || el.title() || ""); } catch (e) {}
	if (subrole === "AXSecureTextField") name = "";

	if (action === "invoke" || action === "toggle") {
		try { el.actions.byName("AXPress").perform(); } catch (e) { el.click(); }
		return JSON.stringify({ok: true, node_id: nodePath, action: action, role: role, name: name, background: true, message: "Performed AXPress"});
	}
	if (action === "select") {
		try { el.actions.byName("AXPick").perform(); } catch (e) { el.actions.byName("AXPress").perform(); }
		return JSON.stringify({ok: true, node_id: nodePath, action: action, role: role, name: name, background: true, message: "Performed AXPick"});
	}
	if (action === "set_value") {
		el.value = val;
		return JSON.stringify({ok: true, node_id: nodePath, action: action, role: role, name: name, background: true, message: "Set AXValue"});
	}
	if (action === "focus") {
		el.focused = true;
		return JSON.stringify({ok: true, node_id: nodePath, action: action, role: role, name: name, background: true, message: "Set AXFocused"});
	}
	return JSON.stringify({ok: false, message: "unsupported action"});
}
`

func performUIActionOS(ctx context.Context, opts ActionOptions) (protocol.UIActionResult, error) {
	nodePath := strings.TrimSpace(opts.NodeID)
	expectedWinID := strings.TrimSpace(opts.WindowID)
	if expectedWinID == "" && strings.TrimSpace(opts.WindowQuery) != "" {
		if wins, err := listWindowsOS(ctx); err == nil {
			if matched, ok := MatchWindow(wins, "", opts.WindowQuery); ok {
				expectedWinID = strings.TrimSpace(matched.ID)
			}
		}
	}
	if nodePath == "" {
		if expectedWinID == "" {
			return protocol.UIActionResult{}, errors.New("node_id, window_id, or window_query is required on macOS")
		}
		nodePath = expectedWinID
	}
	// Enforce window containment when a guardrail-verified WindowID is supplied
	// (macOS NodeID format: "pid:winIdx" or "pid:winIdx.childIdx...").
	if expectedWinID != "" {
		expPID, expWin, hasExpWin := strings.Cut(expectedWinID, ":")
		gotPID, gotRest, hasGotWin := strings.Cut(nodePath, ":")
		if expPID != "" && (!hasGotWin || gotPID != expPID) {
			return protocol.UIActionResult{}, errors.New("target node_id does not belong to the authorized macOS window")
		}
		if hasExpWin && expWin != "" {
			gotWin := strings.SplitN(gotRest, ".", 2)[0]
			if gotWin != expWin {
				return protocol.UIActionResult{}, errors.New("target node_id does not belong to the authorized macOS window")
			}
		}
	}
	raw, err := runDarwinJXA(ctx, darwinOSAScriptTimeout, jxaUIActionScript, nodePath, opts.Action, opts.Value)
	if err != nil {
		return protocol.UIActionResult{}, err
	}
	var res protocol.UIActionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return protocol.UIActionResult{}, fmt.Errorf("parse macOS AX action JSON: %w", err)
	}
	if !res.OK {
		return res, errors.New(strings.TrimSpace(res.Message))
	}
	return res, nil
}
