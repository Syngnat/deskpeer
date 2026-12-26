//go:build darwin

package uiauto

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const darwinOSAScriptTimeout = 4 * time.Second

func runDarwinJXA(parent context.Context, timeout time.Duration, script string, args ...string) ([]byte, error) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmdArgs := make([]string, 0, 3+len(args))
	cmdArgs = append(cmdArgs, "-l", "JavaScript", "-e", script)
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.CommandContext(ctx, "osascript", cmdArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("osascript: %s (%w)", errMsg, err)
		}
		return nil, fmt.Errorf("osascript: %w", err)
	}
	return bytes.TrimSpace(stdout.Bytes()), nil
}

const jxaListWindowsScript = `
function run(argv) {
	var se = Application("System Events");
	var procs = se.applicationProcesses.whose({visible: true})();
	var out = [];
	for (var i = 0; i < procs.length && out.length < 200; i++) {
		var p = procs[i];
		var appName = "";
		var pid = 0;
		var front = false;
		try { appName = String(p.name() || ""); } catch (e) {}
		try { pid = Number(p.unixId() || 0); } catch (e) {}
		try { front = Boolean(p.frontmost()); } catch (e) {}
		var wins = [];
		try { wins = p.windows(); } catch (e) { continue; }
		for (var j = 0; j < wins.length && out.length < 200; j++) {
			var w = wins[j];
			var title = "";
			try { title = String(w.name() || ""); } catch (e) {}
			if (!title && !appName) continue;
			var pos = [0, 0];
			var sz = [0, 0];
			try { pos = w.position(); } catch (e) {}
			try { sz = w.size(); } catch (e) {}
			var min = false;
			try { min = Boolean(w.attributes.byName("AXMinimized").value()); } catch (e) {}
			var ww = Number(sz[0] || 0);
			var hh = Number(sz[1] || 0);
			if (!min && (ww <= 0 || hh <= 0)) continue;
			out.push({
				id: String(pid) + ":" + String(j),
				title: title || appName,
				app: appName,
				pid: pid,
				x: Math.round(Number(pos[0] || 0)),
				y: Math.round(Number(pos[1] || 0)),
				width: Math.round(ww),
				height: Math.round(hh),
				focused: Boolean(front && j === 0),
				minimized: min
			});
		}
	}
	return JSON.stringify(out);
}
`

func listWindowsOS(ctx context.Context) ([]protocol.UIWindowInfo, error) {
	raw, err := runDarwinJXA(ctx, darwinOSAScriptTimeout, jxaListWindowsScript)
	if err != nil {
		return nil, err
	}
	var wins []protocol.UIWindowInfo
	if len(raw) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &wins); err != nil {
		return nil, fmt.Errorf("parse macOS windows JSON: %w", err)
	}
	for i := range wins {
		wins[i] = SanitizeWindow(wins[i])
	}
	return wins, nil
}

const jxaFocusWindowScript = `
function run(argv) {
	var targetPid = Number(argv[0] || 0);
	var targetIdx = Number(argv[1] || 0);
	var targetTitle = String(argv[2] || "");
	var se = Application("System Events");
	var procs = se.applicationProcesses.whose({visible: true})();
	for (var i = 0; i < procs.length; i++) {
		var p = procs[i];
		var pid = 0;
		try { pid = Number(p.unixId() || 0); } catch (e) {}
		if (pid !== targetPid) continue;
		try { p.frontmost = true; } catch (e) {}
		var wins = [];
		try { wins = p.windows(); } catch (e) {}
		var chosen = null;
		if (targetIdx >= 0 && targetIdx < wins.length) {
			chosen = wins[targetIdx];
		}
		if (targetTitle) {
			for (var j = 0; j < wins.length; j++) {
				try {
					if (String(wins[j].name() || "") === targetTitle) {
						chosen = wins[j];
						break;
					}
				} catch (e) {}
			}
		}
		if (chosen) {
			try {
				if (Boolean(chosen.attributes.byName("AXMinimized").value())) {
					chosen.attributes.byName("AXMinimized").value = false;
				}
			} catch (e) {}
			try { chosen.actions.byName("AXRaise").perform(); } catch (e) {}
		}
		return "ok";
	}
	return "not_found";
}
`

func focusWindowOS(ctx context.Context, windowID, query string) (protocol.UIWindowInfo, error) {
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
	res, err := runDarwinJXA(
		ctx,
		darwinOSAScriptTimeout,
		jxaFocusWindowScript,
		strconv.Itoa(matched.PID),
		strconv.Itoa(winIdx),
		matched.Title,
	)
	if err != nil {
		return protocol.UIWindowInfo{}, err
	}
	if string(res) == "not_found" {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: pid=%d", ErrWindowNotFound, matched.PID)
	}
	matched.Focused = true
	matched.Minimized = false
	return matched, nil
}

type darwinRawAXNode struct {
	ID      string `json:"id"`
	AXRole  string `json:"ax_role"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Enabled bool   `json:"enabled"`
	Focused bool   `json:"focused"`
	Depth   int    `json:"depth"`
}

const jxaInspectTreeScript = `
function run(argv) {
	var targetPid = Number(argv[0] || 0);
	var targetIdx = Number(argv[1] || -1);
	var maxDepth = Number(argv[2] || 6);
	var maxNodes = Number(argv[3] || 120);
	var se = Application("System Events");
	var procs = se.applicationProcesses.whose({visible: true})();
	var out = [];

	function walk(el, idPrefix, depth) {
		if (out.length >= maxNodes || depth > maxDepth) return;
		var role = "";
		try { role = String(el.role() || ""); } catch (e) { return; }
		var subrole = "";
		try { subrole = String(el.subrole() || ""); } catch (e) {}
		if (subrole === "AXSecureTextField") {
			// Redact password contents while preserving element bounds.
		}
		var name = "";
		try { name = String(el.name() || ""); } catch (e) {}
		if (!name) {
			try { name = String(el.title() || ""); } catch (e) {}
		}
		if (!name) {
			try { name = String(el.description() || ""); } catch (e) {}
		}
		var val = "";
		if (subrole !== "AXSecureTextField") {
			try {
				var rawVal = el.value();
				if (rawVal !== null && rawVal !== undefined && typeof rawVal !== "object") {
					val = String(rawVal);
				}
			} catch (e) {}
		}
		var pos = [0, 0];
		var sz = [0, 0];
		try { pos = el.position(); } catch (e) {}
		try { sz = el.size(); } catch (e) {}
		var w = Math.round(Number(sz[0] || 0));
		var h = Math.round(Number(sz[1] || 0));
		var en = true;
		var foc = false;
		try { en = Boolean(el.enabled()); } catch (e) {}
		try { foc = Boolean(el.focused()); } catch (e) {}
		if (depth === 0 || (w > 0 && h > 0)) {
			out.push({
				id: idPrefix,
				ax_role: role,
				name: name.slice(0, 200),
				value: val.slice(0, 300),
				x: Math.round(Number(pos[0] || 0)),
				y: Math.round(Number(pos[1] || 0)),
				width: w,
				height: h,
				enabled: en,
				focused: foc,
				depth: depth
			});
		}
		if (depth >= maxDepth || out.length >= maxNodes) return;
		var kids = [];
		try { kids = el.uiElements(); } catch (e) { return; }
		for (var k = 0; k < kids.length && out.length < maxNodes; k++) {
			walk(kids[k], idPrefix + "." + String(k), depth + 1);
		}
	}

	for (var i = 0; i < procs.length && out.length < maxNodes; i++) {
		var p = procs[i];
		var pid = 0;
		var front = false;
		try { pid = Number(p.unixId() || 0); } catch (e) {}
		try { front = Boolean(p.frontmost()); } catch (e) {}
		if (targetPid > 0 && pid !== targetPid) continue;
		if (targetPid === 0 && !front) continue;
		var wins = [];
		try { wins = p.windows(); } catch (e) { continue; }
		for (var j = 0; j < wins.length && out.length < maxNodes; j++) {
			if (targetIdx >= 0 && j !== targetIdx) continue;
			walk(wins[j], String(pid) + ":" + String(j), 0);
		}
	}
	return JSON.stringify(out);
}
`

func inspectTreeOS(ctx context.Context, opts TreeOptions) ([]protocol.UITreeNode, error) {
	targetPID := 0
	targetIdx := -1
	if opts.WindowID != "" || opts.WindowQuery != "" {
		wins, err := listWindowsOS(ctx)
		if err != nil {
			return nil, err
		}
		matched, ok := MatchWindow(wins, opts.WindowID, opts.WindowQuery)
		if !ok {
			return nil, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, opts.WindowID, opts.WindowQuery)
		}
		targetPID = matched.PID
		if _, idxStr, hasColon := strings.Cut(matched.ID, ":"); hasColon {
			if parsed, pErr := strconv.Atoi(idxStr); pErr == nil && parsed >= 0 {
				targetIdx = parsed
			}
		}
	}

	// Over-fetch slightly before Go-side interactive filtering when InteractiveOnly is set.
	fetchCap := opts.MaxNodes
	if opts.InteractiveOnly && fetchCap < MaxAllowedNodes {
		fetchCap = min(MaxAllowedNodes, opts.MaxNodes*3)
	}
	raw, err := runDarwinJXA(
		ctx,
		darwinOSAScriptTimeout,
		jxaInspectTreeScript,
		strconv.Itoa(targetPID),
		strconv.Itoa(targetIdx),
		strconv.Itoa(opts.MaxDepth),
		strconv.Itoa(fetchCap),
	)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var rawNodes []darwinRawAXNode
	if err := json.Unmarshal(raw, &rawNodes); err != nil {
		return nil, fmt.Errorf("parse macOS UI tree JSON: %w", err)
	}

	nodes := make([]protocol.UITreeNode, 0, min(len(rawNodes), opts.MaxNodes))
	for _, rn := range rawNodes {
		if len(nodes) >= opts.MaxNodes {
			break
		}
		role, interactive := MapDarwinAXRole(rn.AXRole)
		if opts.InteractiveOnly && rn.Depth > 0 && !interactive && !rn.Focused {
			continue
		}
		nodes = append(nodes, SanitizeNode(protocol.UITreeNode{
			ID:      rn.ID,
			Role:    role,
			Name:    rn.Name,
			Value:   rn.Value,
			X:       rn.X,
			Y:       rn.Y,
			Width:   rn.Width,
			Height:  rn.Height,
			Enabled: rn.Enabled,
			Focused: rn.Focused,
			Depth:   rn.Depth,
		}))
	}
	return nodes, nil
}

const jxaCursorPositionScript = `
ObjC.import("CoreGraphics");
function run(argv) {
	var ev = $.CGEventCreate($());
	var pt = $.CGEventGetLocation(ev);
	return JSON.stringify({x: Math.round(Number(pt.x)), y: Math.round(Number(pt.y))});
}
`

func cursorPositionOS() (int, int, bool) {
	raw, err := runDarwinJXA(context.Background(), 1500*time.Millisecond, jxaCursorPositionScript)
	if err != nil || len(raw) == 0 {
		return 0, 0, false
	}
	var pt struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	if err := json.Unmarshal(raw, &pt); err != nil {
		return 0, 0, false
	}
	return pt.X, pt.Y, true
}
