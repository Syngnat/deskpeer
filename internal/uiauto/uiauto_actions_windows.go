//go:build windows

package uiauto

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	swShowNoActivate uintptr = 4
	swpNoZOrder      uintptr = 0x0004
	swpNoActivate    uintptr = 0x0010
	swpAsyncPos      uintptr = 0x4000

	gaRootWin32      uintptr = 2
	bsAutoCheck      uintptr = 0x03
	bsAuto3          uintptr = 0x06
	bsAutoRadio      uintptr = 0x09

	wmSetText        uintptr = 0x000C
	wmSetFocus       uintptr = 0x0007
	bmClick          uintptr = 0x00F5
	bmGetCheck       uintptr = 0x00F0
	bmSetCheck       uintptr = 0x00F1
	bstUnchecked     uintptr = 0
	bstChecked       uintptr = 1
	cbSelectString   uintptr = 0x014D
	lbSelectString   uintptr = 0x018C
	tcmSetCurSel     uintptr = 0x130C
)

var (
	procSetWindowPos = user32DLL.NewProc("SetWindowPos")
)

func activeForegroundWindowOS(_ context.Context) (protocol.UIWindowInfo, bool) {
	if ensureInteractiveDesktop() != nil {
		return protocol.UIWindowInfo{}, false
	}
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return protocol.UIWindowInfo{}, false
	}
	pidNames := make(map[uint32]string, 2)
	if info, ok := buildWin32WindowInfo(fg, fg, pidNames); ok {
		return info, true
	}
	pid, _ := getWindowPIDAndTID(fg)
	app := processExeName(pid, pidNames)
	title := strings.TrimSpace(getWindowTextFast(fg))
	if app == "" && title == "" {
		return protocol.UIWindowInfo{}, false
	}
	return SanitizeWindow(protocol.UIWindowInfo{
		ID:      formatHWND(fg),
		Title:   title,
		App:     app,
		PID:     int(pid),
		Focused: true,
	}), true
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
	numID, ok := NormalizeWindowID(matched.ID)
	if !ok || numID == 0 {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: invalid handle %q", ErrWindowNotFound, matched.ID)
	}
	hwnd := uintptr(numID)
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: window %q closed", ErrWindowNotFound, matched.ID)
	}

	if isWindowMinimized(hwnd) {
		_, _, _ = procShowWindow.Call(hwnd, swShowNoActivate)
	}
	dest := ComputeMovedWindowRect(matched, targetBounds)
	r, _, callErr := procSetWindowPos.Call(
		hwnd,
		0,
		uintptr(int32(dest.Min.X)),
		uintptr(int32(dest.Min.Y)),
		uintptr(int32(dest.Dx())),
		uintptr(int32(dest.Dy())),
		swpNoZOrder|swpNoActivate|swpAsyncPos,
	)
	if r == 0 {
		return protocol.UIWindowInfo{}, fmt.Errorf("SetWindowPos failed: %v", callErr)
	}
	matched.X = dest.Min.X
	matched.Y = dest.Min.Y
	matched.Width = dest.Dx()
	matched.Height = dest.Dy()
	matched.Minimized = false
	return SanitizeWindow(matched), nil
}

func sendMsgTimeoutWin32(hwnd, msg, wParam, lParam uintptr) (uintptr, bool) {
	if hwnd == 0 || procSendMessageTimeoutW.Find() != nil {
		return 0, false
	}
	var res uintptr
	ok, _, _ := procSendMessageTimeoutW.Call(
		hwnd, msg, wParam, lParam,
		smtoAbortIfHung, 250,
		uintptr(unsafe.Pointer(&res)),
	)
	return res, ok != 0
}

func hwndBelongsToRootWindow(hwnd, expectedRoot uintptr) bool {
	if expectedRoot == 0 || hwnd == 0 {
		return true
	}
	if hwnd == expectedRoot {
		return true
	}
	root, _, _ := procGetAncestor.Call(hwnd, gaRootWin32)
	return root == expectedRoot
}

func performUIActionOS(ctx context.Context, opts ActionOptions) (protocol.UIActionResult, error) {
	if err := ensureInteractiveDesktop(); err != nil {
		return protocol.UIActionResult{}, err
	}
	var expectedRoot uintptr
	if opts.WindowID != "" {
		if rid, ok := NormalizeWindowID(opts.WindowID); ok && rid != 0 {
			expectedRoot = uintptr(rid)
		}
	}
	// Fast zero-overhead Win32 background path when NodeID is a live child/window HWND.
	if opts.NodeID != "" {
		if numID, ok := NormalizeWindowID(opts.NodeID); ok && numID != 0 {
			hwnd := uintptr(numID)
			if r, _, _ := procIsWindow.Call(hwnd); r != 0 {
				if expectedRoot != 0 && !hwndBelongsToRootWindow(hwnd, expectedRoot) {
					return protocol.UIActionResult{}, errors.New("target control does not belong to the authorized window")
				}
				res, handled, err := performWin32DirectAction(hwnd, opts)
				if handled || err != nil {
					return res, err
				}
			}
		}
	}
	// Modern UI Automation fallback (WPF, WinUI, Electron, Chromium, UWP) via System.Windows.Automation.
	return performWindowsUIAAction(ctx, opts)
}

func performWin32DirectAction(hwnd uintptr, opts ActionOptions) (protocol.UIActionResult, bool, error) {
	cls := getClassName(hwnd)
	realCls := getRealClassName(hwnd)
	style := getWindowStyle(hwnd)
	role, _ := ClassifyWin32Class(cls, realCls, style)
	name := strings.TrimSpace(getWindowTextFast(hwnd))
	if role == "edit" && style&esPassword != 0 {
		name = ""
	}
	nodeID := formatHWND(hwnd)

	switch opts.Action {
	case UIActionInvoke:
		if role == "button" || role == "checkbox" || role == "radiobutton" {
			if _, ok := sendMsgTimeoutWin32(hwnd, bmClick, 0, 0); ok {
				return protocol.UIActionResult{
					OK: true, NodeID: nodeID, Action: opts.Action, Role: role, Name: name,
					Background: true, Message: "Invoked Win32 control in background",
				}, true, nil
			}
		}
		return protocol.UIActionResult{}, false, nil

	case UIActionToggle:
		if role == "checkbox" || role == "radiobutton" {
			btnType := uintptr(style) & 0x0F
			isAuto := btnType == bsAutoCheck || btnType == bsAuto3 || btnType == bsAutoRadio
			if isAuto {
				if _, ok := sendMsgTimeoutWin32(hwnd, bmClick, 0, 0); ok {
					after, _ := sendMsgTimeoutWin32(hwnd, bmGetCheck, 0, 0)
					val := "unchecked"
					if after == bstChecked {
						val = "checked"
					}
					return protocol.UIActionResult{
						OK: true, NodeID: nodeID, Action: opts.Action, Role: role, Name: name, Value: val,
						Background: true, Message: "Toggled Win32 auto control in background",
					}, true, nil
				}
			} else if cur, ok := sendMsgTimeoutWin32(hwnd, bmGetCheck, 0, 0); ok {
				next := bstChecked
				if cur == bstChecked {
					next = bstUnchecked
				}
				if _, setOK := sendMsgTimeoutWin32(hwnd, bmSetCheck, next, 0); setOK {
					val := "unchecked"
					if next == bstChecked {
						val = "checked"
					}
					return protocol.UIActionResult{
						OK: true, NodeID: nodeID, Action: opts.Action, Role: role, Name: name, Value: val,
						Background: true, Message: "Toggled Win32 control in background",
					}, true, nil
				}
			}
		}
		return protocol.UIActionResult{}, false, nil

	case UIActionSetValue:
		if role == "edit" || role == "combobox" {
			ptr, err := windows.UTF16PtrFromString(opts.Value)
			if err != nil {
				return protocol.UIActionResult{}, true, err
			}
			_, ok := sendMsgTimeoutWin32(hwnd, wmSetText, 0, uintptr(unsafe.Pointer(ptr)))
			runtime.KeepAlive(ptr)
			if ok {
				reportedVal := opts.Value
				if style&esPassword != 0 {
					reportedVal = ""
				}
				return protocol.UIActionResult{
					OK: true, NodeID: nodeID, Action: opts.Action, Role: role, Name: name, Value: reportedVal,
					Background: true, Message: "Updated Win32 text value in background",
				}, true, nil
			}
		}
		return protocol.UIActionResult{}, false, nil

	case UIActionSelect:
		if role == "combobox" || role == "listbox" {
			ptr, err := windows.UTF16PtrFromString(opts.Value)
			if err != nil {
				return protocol.UIActionResult{}, true, err
			}
			msg := cbSelectString
			if role == "listbox" {
				msg = lbSelectString
			}
			res, ok := sendMsgTimeoutWin32(hwnd, msg, ^uintptr(0), uintptr(unsafe.Pointer(ptr)))
			runtime.KeepAlive(ptr)
			if ok && int32(res) >= 0 {
				return protocol.UIActionResult{
					OK: true, NodeID: nodeID, Action: opts.Action, Role: role, Name: name, Value: opts.Value,
					Background: true, Message: "Selected Win32 list/combo item in background",
				}, true, nil
			}
		}
		return protocol.UIActionResult{}, false, nil

	case UIActionFocus:
		if _, ok := sendMsgTimeoutWin32(hwnd, wmSetFocus, 0, 0); ok {
			return protocol.UIActionResult{
				OK: true, NodeID: nodeID, Action: opts.Action, Role: role, Name: name,
				Background: true, Message: "Focused Win32 control",
			}, true, nil
		}
		return protocol.UIActionResult{}, false, nil
	}
	return protocol.UIActionResult{}, false, nil
}

const winUIAActionScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes

$winHwndHex = $env:UIA_WIN_HWND
$nodeSpec = $env:UIA_NODE
$action = $env:UIA_ACTION
$val = $env:UIA_VALUE

$root = [System.Windows.Automation.AutomationElement]::RootElement
$scopedRoot = $false
$target = $null
if (-not [string]::IsNullOrWhiteSpace($winHwndHex)) {
  $h = [IntPtr]::new([Convert]::ToInt64($winHwndHex.Replace('0x',''), 16))
  $root = [System.Windows.Automation.AutomationElement]::FromHandle($h)
  $scopedRoot = $true
}
if (-not [string]::IsNullOrWhiteSpace($nodeSpec)) {
  if ($nodeSpec -match '^0x[0-9a-fA-F]+$') {
    try {
      $nh = [IntPtr]::new([Convert]::ToInt64($nodeSpec.Replace('0x',''), 16))
      $cand = [System.Windows.Automation.AutomationElement]::FromHandle($nh)
      if ($null -ne $cand) {
        if (-not $scopedRoot) {
          $target = $cand
        } elseif ($cand.Current.ProcessId -eq $root.Current.ProcessId) {
          $walker = [System.Windows.Automation.TreeWalker]::RawViewWalker
          $cur = $cand
          for ($d = 0; $d -lt 32 -and $null -ne $cur; $d++) {
            if ($cur -eq $root) { $target = $cand; break }
            $cur = $walker.GetParent($cur)
          }
        }
      }
    } catch {}
  }
  if ($null -eq $target) {
    $condId = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::AutomationIdProperty, $nodeSpec)
    $target = $root.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condId)
  }
  if ($null -eq $target) {
    $condName = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::NameProperty, $nodeSpec)
    $target = $root.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condName)
  }
} else {
  $target = $root
}
if ($null -eq $target) {
  Write-Output '{"ok":false,"message":"matching UI Automation element not found"}'
  exit 0
}
$role = [string]$target.Current.ControlType.ProgrammaticName
$name = [string]$target.Current.Name
if ($target.Current.IsPassword) { $name = '' }

$ok = $false
$msg = ''
switch ($action) {
  'invoke' {
    $pat = $null
    if ($target.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern, [ref]$pat)) {
      $pat.Invoke()
      $ok = $true; $msg = 'Invoked via UIA InvokePattern'
    } elseif ($target.TryGetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern, [ref]$pat)) {
      $pat.Toggle()
      $ok = $true; $msg = 'Toggled via UIA TogglePattern'
    } elseif ($target.TryGetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern, [ref]$pat)) {
      $pat.Select()
      $ok = $true; $msg = 'Selected via UIA SelectionItemPattern'
    } else {
      $msg = 'Element does not support Invoke/Toggle/SelectionItem UIA patterns'
    }
  }
  'toggle' {
    $pat = $null
    if ($target.TryGetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern, [ref]$pat)) {
      $pat.Toggle()
      $ok = $true; $msg = 'Toggled via UIA TogglePattern'
    } else {
      $msg = 'Element does not support UIA TogglePattern'
    }
  }
  'select' {
    $pat = $null
    if ($target.TryGetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern, [ref]$pat)) {
      $pat.Select()
      $ok = $true; $msg = 'Selected via UIA SelectionItemPattern'
    } else {
      $msg = 'Element does not support UIA SelectionItemPattern'
    }
  }
  'set_value' {
    $pat = $null
    if ($target.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$pat)) {
      $pat.SetValue($val)
      $ok = $true; $msg = 'Set value via UIA ValuePattern'
    } else {
      $msg = 'Element does not support UIA ValuePattern'
    }
  }
  'focus' {
    $target.SetFocus()
    $ok = $true; $msg = 'Focused via UIA SetFocus'
  }
}
[pscustomobject]@{
  ok = $ok
  node_id = $nodeSpec
  action = $action
  role = $role
  name = $name
  background = $true
  message = $msg
} | ConvertTo-Json -Compress
`

func windowsUIAHostPowerShell() string {
	root := strings.TrimSpace(os.Getenv("SystemRoot"))
	if root == "" {
		root = `C:\Windows`
	}
	cand := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`
}

func wrapPowerShellStdinScript(script string) string {
	var b strings.Builder
	b.WriteString("& {\n")
	for _, rawLine := range strings.Split(strings.ReplaceAll(script, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(rawLine) == "" {
			continue
		}
		b.WriteString(rawLine)
		b.WriteByte('\n')
	}
	b.WriteString("}\n\n")
	return b.String()
}

func performWindowsUIAAction(parent context.Context, opts ActionOptions) (protocol.UIActionResult, error) {
	if winlock.IsRunningAsSystem() {
		return protocol.UIActionResult{}, errors.New("windows UIA fallback requires an interactive user session rather than LocalSystem")
	}
	winHWND := opts.WindowID
	if winHWND == "" && opts.WindowQuery != "" {
		if wins, err := listWindowsOS(parent); err == nil {
			if matched, ok := MatchWindow(wins, "", opts.WindowQuery); ok {
				winHWND = matched.ID
			}
		}
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, windowsUIAHostPowerShell(), "-NoProfile", "-NonInteractive", "-Command", "-")
	cmd.Stdin = strings.NewReader(wrapPowerShellStdinScript(winUIAActionScript))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	cmd.Env = append(terminal.SanitizeChildEnv(os.Environ()),
		"UIA_WIN_HWND="+winHWND,
		"UIA_NODE="+opts.NodeID,
		"UIA_ACTION="+opts.Action,
		"UIA_VALUE="+opts.Value,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return protocol.UIActionResult{}, fmt.Errorf("windows UIA action: %s (%w)", msg, err)
		}
		return protocol.UIActionResult{}, fmt.Errorf("windows UIA action: %w", err)
	}
	var res protocol.UIActionResult
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &res); err != nil {
		return protocol.UIActionResult{}, fmt.Errorf("parse UIA action result: %w", err)
	}
	if !res.OK {
		return res, errors.New(strings.TrimSpace(res.Message))
	}
	return res, nil
}

const winUIATreeWalkScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes

$winHwndHex = $env:UIA_WIN_HWND
$maxDepth = [int]$env:UIA_MAX_DEPTH
$maxNodes = [int]$env:UIA_MAX_NODES
$interOnly = ($env:UIA_INTERACTIVE_ONLY -eq '1')
if ($maxDepth -lt 1) { $maxDepth = 5 }
if ($maxNodes -lt 1) { $maxNodes = 80 }

$h = [IntPtr]::new([Convert]::ToInt64($winHwndHex.Replace('0x',''), 16))
$root = [System.Windows.Automation.AutomationElement]::FromHandle($h)
if ($null -eq $root) { Write-Output '[]'; exit 0 }

$walker = [System.Windows.Automation.TreeWalker]::ControlViewWalker
$out = New-Object System.Collections.Generic.List[object]
$queue = New-Object System.Collections.Queue
$queue.Enqueue(@($root, 0))

$interRoles = @('Button','Edit','CheckBox','RadioButton','ComboBox','Hyperlink','MenuItem','TabItem','ListItem','TreeItem','Slider','SplitButton','Document')

while ($queue.Count -gt 0 -and $out.Count -lt $maxNodes) {
  $pair = $queue.Dequeue()
  $el = $pair[0]
  $depth = [int]$pair[1]
  if ($depth -gt 0) {
    try {
      $cur = $el.Current
      $rect = $cur.BoundingRectangle
      if (-not $cur.IsOffscreen -and $rect.Width -ge 2 -and $rect.Height -ge 2 -and -not [double]::IsInfinity($rect.X)) {
        $role = ([string]$cur.ControlType.ProgrammaticName) -replace '^ControlType\.', ''
        $isInter = $interRoles -contains $role
        if (-not $interOnly -or $isInter -or $cur.HasKeyboardFocus) {
          $aid = [string]$cur.AutomationId
          $nm = [string]$cur.Name
          if ($cur.IsPassword) { $nm = '' }
          $id = if (-not [string]::IsNullOrWhiteSpace($aid)) { $aid } else { $nm }
          if (-not [string]::IsNullOrWhiteSpace($id)) {
            $out.Add([pscustomobject]@{
              id = $id
              role = $role.ToLower()
              name = $nm
              x = [int][math]::Round($rect.X)
              y = [int][math]::Round($rect.Y)
              width = [int][math]::Round($rect.Width)
              height = [int][math]::Round($rect.Height)
              enabled = [bool]$cur.IsEnabled
              focused = [bool]$cur.HasKeyboardFocus
              depth = $depth
            })
          }
        }
      }
    } catch {}
  }
  if ($depth -lt $maxDepth) {
    try {
      $child = $walker.GetFirstChild($el)
      $sibs = 0
      while ($null -ne $child -and $sibs -lt 80 -and $out.Count -lt $maxNodes) {
        $queue.Enqueue(@($child, $depth + 1))
        $child = $walker.GetNextSibling($child)
        $sibs++
      }
    } catch {}
  }
}
if ($out.Count -eq 0) { Write-Output '[]' } elseif ($out.Count -eq 1) { Write-Output ('[' + ($out[0] | ConvertTo-Json -Compress) + ']') } else { $out | ConvertTo-Json -Compress -Depth 4 }
`

func inspectWindowsUIAFallback(parent context.Context, winHWNDHex string, opts TreeOptions, remaining int) []protocol.UITreeNode {
	if winlock.IsRunningAsSystem() || remaining <= 0 || strings.TrimSpace(winHWNDHex) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	inter := "0"
	if opts.InteractiveOnly {
		inter = "1"
	}
	cmd := exec.CommandContext(ctx, windowsUIAHostPowerShell(), "-NoProfile", "-NonInteractive", "-Command", "-")
	cmd.Stdin = strings.NewReader(wrapPowerShellStdinScript(winUIATreeWalkScript))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	cmd.Env = append(terminal.SanitizeChildEnv(os.Environ()),
		"UIA_WIN_HWND="+winHWNDHex,
		fmt.Sprintf("UIA_MAX_DEPTH=%d", opts.MaxDepth),
		fmt.Sprintf("UIA_MAX_NODES=%d", remaining),
		"UIA_INTERACTIVE_ONLY="+inter,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var raw []protocol.UITreeNode
	if err := json.Unmarshal(bytes.TrimSpace(out), &raw); err != nil {
		return nil
	}
	res := make([]protocol.UITreeNode, 0, len(raw))
	for _, n := range raw {
		res = append(res, SanitizeNode(n))
	}
	return res
}
