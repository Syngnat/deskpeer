package repoguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestWindowsHiddenSubprocessesUseCreateNoWindow ensures every production
// Windows subprocess in *_windows.go either sets CREATE_NO_WINDOW (0x08000000)
// or calls mediaexec.ConfigureProcess, that no SysProcAttr{HideWindow: true}
// omits CREATE_NO_WINDOW, and that cross-platform background exec sites
// (mobilebridge/adb.go, agentapp/doctor.go) apply mediaexec.ConfigureProcess
// so Windows 11 with Windows Terminal as Default Terminal never flashes black
// console windows during install, service setup, or runtime probing.
func TestWindowsHiddenSubprocessesUseCreateNoWindow(t *testing.T) {
	root := repoPath()
	fset := token.NewFileSet()

	for _, relRoot := range []string{"cmd", "internal"} {
		absRoot := filepath.Join(root, relRoot)
		err := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, "_windows.go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", path, parseErr)
			}
			rel, _ := filepath.Rel(root, path)
			slashRel := filepath.ToSlash(rel)

			// 1. Every SysProcAttr{HideWindow: true} composite literal must also include CREATE_NO_WINDOW.
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				sel, ok := lit.Type.(*ast.SelectorExpr)
				if !ok || sel.Sel == nil || sel.Sel.Name != "SysProcAttr" {
					return true
				}
				hasHideWindow := false
				hasCreateNoWindow := false
				for _, elt := range lit.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok {
						continue
					}
					switch key.Name {
					case "HideWindow":
						if ident, ok := kv.Value.(*ast.Ident); ok && ident.Name == "true" {
							hasHideWindow = true
						}
					case "CreationFlags":
						if exprHasCreateNoWindow(kv.Value) {
							hasCreateNoWindow = true
						}
					}
				}
				if hasHideWindow && !hasCreateNoWindow {
					pos := fset.Position(lit.Pos())
					t.Errorf("%s:%d sets SysProcAttr{HideWindow: true} without CREATE_NO_WINDOW in CreationFlags (flashes black console on Windows 11 Terminal)", slashRel, pos.Line)
				}
				return true
			})

			// 2. Every production *_windows.go function invoking exec.Command / exec.CommandContext
			// must configure CREATE_NO_WINDOW or mediaexec.ConfigureProcess (prevents silent omission
			// of SysProcAttr on newly added Windows helpers).
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				var execLine int
				hasNoWindow := false
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if n == nil {
						return false
					}
					if call, ok := n.(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
							if pkg, ok := sel.X.(*ast.Ident); ok {
								if pkg.Name == "exec" && (sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext") {
									if execLine == 0 {
										execLine = fset.Position(call.Pos()).Line
									}
								}
								if pkg.Name == "mediaexec" && sel.Sel.Name == "ConfigureProcess" {
									hasNoWindow = true
								}
							}
						}
					}
					if exprHasCreateNoWindow(n) {
						hasNoWindow = true
					}
					return true
				})
				if execLine > 0 && !hasNoWindow {
					t.Errorf("%s:%d (%s) calls exec.Command* without CREATE_NO_WINDOW or mediaexec.ConfigureProcess", slashRel, execLine, fn.Name.Name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", relRoot, err)
		}
	}

	adbSrc := stripCStyleComments(readRepoFile(t, "internal", "mobilebridge", "adb.go"))
	if !strings.Contains(adbSrc, "mediaexec.ConfigureProcess(cmd)") {
		t.Errorf("internal/mobilebridge/adb.go must call mediaexec.ConfigureProcess(cmd) so Windows does not flash a console window when running adb")
	}

	doctorSrc := stripCStyleComments(readRepoFile(t, "internal", "agentapp", "doctor.go"))
	if !strings.Contains(doctorSrc, "mediaexec.ConfigureProcess(") {
		t.Errorf("internal/agentapp/doctor.go must call mediaexec.ConfigureProcess(...) on ffmpeg probes so Windows does not flash a console window")
	}
}

func exprHasCreateNoWindow(node ast.Node) bool {
	if node == nil {
		return false
	}
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		switch v := n.(type) {
		case *ast.Ident:
			lower := strings.ToLower(v.Name)
			if strings.Contains(lower, "createnowindow") || strings.Contains(lower, "create_no_window") {
				found = true
			}
		case *ast.SelectorExpr:
			if v.Sel != nil {
				lower := strings.ToLower(v.Sel.Name)
				if strings.Contains(lower, "createnowindow") || strings.Contains(lower, "create_no_window") {
					found = true
				}
			}
		case *ast.BasicLit:
			if strings.EqualFold(strings.TrimSpace(v.Value), "0x08000000") || strings.EqualFold(strings.TrimSpace(v.Value), "0x8000000") {
				found = true
			}
		}
		return true
	})
	return found
}

// stripCStyleComments strips // line comments and /* */ block comments (preserving
// string literals) so source-level contract assertions cannot be satisfied by comments.
func stripCStyleComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	inString := byte(0)
	escaped := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inString != 0 {
			b.WriteByte(c)
			if inString == '`' {
				if c == '`' {
					inString = 0
				}
				continue
			}
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == inString {
				inString = 0
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			inString = c
			b.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				for i < len(src) && src[i] != '\n' {
					i++
				}
				if i < len(src) {
					b.WriteByte('\n')
				}
				continue
			}
			if src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				i++
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// TestWindowsLockScreenAndAndroidImeInputContracts guards against regressions
// where mobile text/key input fails on Windows Lock Screen (LogonUI ignores
// KEYEVENTF_UNICODE / missing WScan / stale Winlogon desktop check) or is
// silently dropped/corrupted by Android 13/14+ InputConnectionWrapper methods
// and hardware/software KeyEvents.
func TestWindowsLockScreenAndAndroidImeInputContracts(t *testing.T) {
	winInput := stripCStyleComments(readRepoFile(t, "internal", "input", "input_windows.go"))
	for _, required := range []string{
		"ki.Ki.WScan = scanCodeForVK(vk)",
		"w.forceDesktopCheck.Store(true)",
		"injectTextForCurrentDesktop(",
	} {
		if !strings.Contains(winInput, required) {
			t.Errorf("internal/input/input_windows.go missing lock-screen input hardening (%q)", required)
		}
	}

	winText := stripCStyleComments(readRepoFile(t, "internal", "input", "text_windows.go"))
	for _, required := range []string{
		"winlogonTextSettleDelayForBatch(",
		"readWindowsModifierState()",
		"executeWinTextSteps(",
	} {
		if !strings.Contains(winText, required) {
			t.Errorf("internal/input/text_windows.go missing lock-screen text execution guard (%q)", required)
		}
	}

	androidBridge := stripCStyleComments(readRepoFile(t, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "components", "SystemImeBridge.kt"))
	for _, required := range []string{
		"override fun setComposingRegion(",
		"textAttribute: TextAttribute?",
		"override fun replaceText(",
		"RemoteImeKeyEventMapper",
		"ImePassthroughKeyTracker",
		"isCtrlPressed = event.isCtrlPressed",
		"override fun onKeyDown(",
	} {
		if !strings.Contains(androidBridge, required) {
			t.Errorf("Android SystemImeBridge.kt missing API 33/34 InputConnection or KeyEvent guard (%q)", required)
		}
	}
}
