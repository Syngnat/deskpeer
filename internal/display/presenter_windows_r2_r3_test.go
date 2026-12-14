package display

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"strings"
	"testing"
	"unsafe"
)

func TestD3D11ChildSwapChainPolicyDisablesTearingAndWaitableMismatch(t *testing.T) {
	pol := d3d11ChildSwapChainPolicy()
	if pol.BufferCount < 3 {
		t.Fatalf("child swapchain BufferCount = %d, want >= 3", pol.BufferCount)
	}
	if pol.AllowTearing {
		t.Fatal("WS_CHILD swapchain must not enable DXGI_SWAP_CHAIN_FLAG_ALLOW_TEARING / DXGI_PRESENT_ALLOW_TEARING")
	}
	if pol.Flags != 0 {
		t.Fatalf("WS_CHILD swapchain Flags = 0x%x, want 0 (no tearing or unwaited waitable object)", pol.Flags)
	}
}

func TestD3D11ShaderUniformsCrop1920x1088To1920x1080WithoutBleed(t *testing.T) {
	if sz := unsafe.Sizeof(d3d11ShaderUniforms{}); sz != 64 || sz%16 != 0 {
		t.Fatalf("sizeof(d3d11ShaderUniforms) = %d, want 64 (16-byte aligned D3D11 cbuffer)", sz)
	}

	// Exact user field diagnostics case: 1920x1088 AV1 NV12 backing texture,
	// 1920x1080 visible aperture, 105% display scale viewport (2016x1134).
	srcRect, dstRect := computeBlitRects(1920, 1080, 2016, 1134, ScaleModeFit, 0.5, 0.5)
	sharpen := d3d11ShaderSharpenStrength(srcRect.W, srcRect.H, dstRect.W, dstRect.H)
	if math.Abs(float64(sharpen-0.28)) > 1e-6 {
		t.Fatalf("105%% upscale sharpen = %v, want 0.28", sharpen)
	}
	u := computeD3D11ShaderUniforms(2016, 1134, 1920, 1088, 1920, 1080, srcRect, dstRect, sharpen, false, false)

	wantV1 := float32(1080) / float32(1088)
	if u.UVRect[0] != 0 || u.UVRect[1] != 0 || math.Abs(float64(u.UVRect[2]-1.0)) > 1e-6 || math.Abs(float64(u.UVRect[3]-wantV1)) > 1e-6 {
		t.Fatalf("UVRect = %v, want [0, 0, 1, %v] (cropped to visible 1920x1080)", u.UVRect, wantV1)
	}
	if u.TexSize != [2]float32{1920, 1088} {
		t.Fatalf("TexSize = %v, want [1920, 1088]", u.TexSize)
	}
	if u.VisMaxTexel != [2]float32{1919, 1079} {
		t.Fatalf("VisMaxTexel = %v, want [1919, 1079] (clamps Catmull-Rom out of padded rows 1080..1087)", u.VisMaxTexel)
	}
	if u.IsFullRange != 0 || u.IsBT601 != 0 {
		t.Fatalf("color flags = (full=%d, bt601=%d), want (0, 0) BT.709 limited", u.IsFullRange, u.IsBT601)
	}

	// 1:1 native scale has sharpen=0; downscale has sharpen=0.15.
	if got := d3d11ShaderSharpenStrength(1920, 1080, 1920, 1080); got != 0 {
		t.Fatalf("1:1 sharpen = %v, want 0", got)
	}
	if got := d3d11ShaderSharpenStrength(1920, 1080, 1280, 720); math.Abs(float64(got-0.15)) > 1e-6 {
		t.Fatalf("downscale sharpen = %v, want 0.15", got)
	}
}

func TestWindowsPresenterR2R3ABIGuards(t *testing.T) {
	fset := token.NewFileSet()

	// 1. presenter_d3d11_windows.go: VideoProcessor fallback disables driver auto-processing (vtbl[37])
	//    and presentTextureWithColorLocked prefers shaderBlitLocked before VideoProcessorBlt.
	d3dSrc, err := os.ReadFile("presenter_d3d11_windows.go")
	if err != nil {
		t.Fatalf("read presenter_d3d11_windows.go: %v", err)
	}
	d3dFile, err := parser.ParseFile(fset, "presenter_d3d11_windows.go", d3dSrc, 0)
	if err != nil {
		t.Fatalf("parse presenter_d3d11_windows.go: %v", err)
	}
	sawAutoProcOff := false
	for _, decl := range d3dFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "videoProcessorBlitLocked" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || len(assign.Rhs) != 1 || len(assign.Lhs) < 1 {
				return true
			}
			call, ok := assign.Rhs[0].(*ast.CallExpr)
			if !ok || len(call.Args) != 5 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "SyscallN" {
				return true
			}
			idx, ok := call.Args[0].(*ast.IndexExpr)
			if !ok {
				return true
			}
			lit, ok := idx.Index.(*ast.BasicLit)
			if ok && lit.Value == "37" {
				if id, ok := assign.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
					t.Fatal("VideoProcessorSetStreamAutoProcessingMode (void, vtbl[37]) must discard return value")
				}
				sawAutoProcOff = true
			}
			return true
		})
	}
	if !sawAutoProcOff {
		t.Fatal("videoProcessorBlitLocked must disable driver auto-processing via vtbl[37] (5 SyscallN args)")
	}
	if !strings.Contains(string(d3dSrc), "p.shaderBlitLocked(") {
		t.Fatal("presenter_d3d11_windows.go must prefer shaderBlitLocked before videoProcessorBlitLocked")
	}
	if !strings.Contains(string(d3dSrc), "p.recordShaderFallbackLocked(") || !strings.Contains(string(d3dSrc), "p.clearDevLockerLocked()") {
		t.Fatal("presenter_d3d11_windows.go must log shader fallback errors and release retained devLocker on teardown")
	}

	// 2. presenter_windows.go: retains media.DXGIDeviceLockerRetainer and guards
	//    SetViewport/ResizeBuffers, zero-copy present, CPU fallback, PresentBGRA, and Close.
	winSrc, err := os.ReadFile("presenter_windows.go")
	if err != nil {
		t.Fatalf("read presenter_windows.go: %v", err)
	}
	winText := string(winSrc)
	for _, want := range []string{
		"media.DXGIDeviceLocker",
		"media.DXGIDeviceLockerRetainer",
		"LockDXGIDevice()",
		"lockSharedDeviceLocked()",
		"recordErrLocked",
		"recordSlowLocked",
		"recordShaderFallbackLocked",
	} {
		if !strings.Contains(winText, want) {
			t.Fatalf("presenter_windows.go missing %q", want)
		}
	}
	winFile, err := parser.ParseFile(fset, "presenter_windows.go", winSrc, 0)
	if err != nil {
		t.Fatalf("parse presenter_windows.go: %v", err)
	}
	for _, fnName := range []string{"SetViewport", "presentSurface", "presentNativeTextureLocked", "PresentBGRA", "Close", "rebindToDeviceLocked"} {
		foundLock := false
		for _, decl := range winFile.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != fnName || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "lockSharedDeviceLocked" {
					foundLock = true
				}
				return true
			})
		}
		if !foundLock {
			t.Fatalf("windowsPresenter.%s must acquire lockSharedDeviceLocked() when sharing MF DXGI device", fnName)
		}
	}
	if err := checkReleaseDeviceResourcesGuarded(winFile, []string{"Close", "rebindToDeviceLocked"}); err != nil {
		t.Fatal(err)
	}
	if err := checkZeroCopyUnlockDeferred(winFile, "presentNativeTextureLocked"); err != nil {
		t.Fatal(err)
	}

	// 3. presenter_d3d11_shader_windows.go: verifies key D3D11 slots, error logging,
	//    and unbinding SRVs/RTV after Draw(4, 0).
	shSrc, err := os.ReadFile("presenter_d3d11_shader_windows.go")
	if err != nil {
		t.Fatalf("read presenter_d3d11_shader_windows.go: %v", err)
	}
	shText := string(shSrc)
	for _, want := range []string{
		"device.vtbl[12]",   // CreateVertexShader
		"device.vtbl[15]",   // CreatePixelShader
		"device.vtbl[3]",    // CreateBuffer
		"device.vtbl[7]",    // CreateShaderResourceView
		"device.vtbl[9]",    // CreateRenderTargetView
		"p.devCtx.vtbl[13]", // Draw(4, 0)
		"nullSRVs",
		"nullRTV",
		"log.Printf",
	} {
		if !strings.Contains(shText, want) {
			t.Fatalf("presenter_d3d11_shader_windows.go missing expected D3D11 call/cleanup %q", want)
		}
	}
}

func stmtCallsMethodOutsideFuncLit(stmt ast.Stmt, method string) bool {
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if n == nil || found {
			return false
		}
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == method {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func stmtCallsIdentNonDeferred(stmt ast.Stmt, ident string) bool {
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if n == nil || found {
			return false
		}
		if _, isDefer := n.(*ast.DeferStmt); isDefer {
			return false
		}
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == ident {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func assignedLockSharedDeviceIdent(stmt ast.Stmt) string {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return ""
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok {
		return ""
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "lockSharedDeviceLocked" {
		return ""
	}
	id, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || id.Name == "_" {
		return ""
	}
	return id.Name
}

func isDeferredIdentCall(stmt ast.Stmt, ident string) bool {
	ds, ok := stmt.(*ast.DeferStmt)
	if !ok || ident == "" {
		return false
	}
	id, ok := ds.Call.Fun.(*ast.Ident)
	return ok && id.Name == ident
}

// checkReleaseDeviceResourcesGuarded enforces that EVERY call to
// releaseDeviceResourcesLocked() inside file is protected within the same
// lexical block by `unlock := <recv>.lockSharedDeviceLocked()` followed by
// `defer unlock()` BEFORE releaseDeviceResourcesLocked() (with no early manual
// `unlock()` in between). For Close(), it additionally verifies that the lock
// block finishes before `childWin.Close()` so MF's CRITICAL_SECTION and
// runtime.LockOSThread() are never held across cross-thread HWND teardown.
func checkReleaseDeviceResourcesGuarded(file *ast.File, requiredFuncs []string) error {
	seen := make(map[string]bool)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		var childWinClosePos token.Pos
		if fn.Name.Name == "Close" {
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Close" {
					return true
				}
				if recvSel, ok := sel.X.(*ast.SelectorExpr); ok && recvSel.Sel.Name == "childWin" {
					childWinClosePos = call.Pos()
				}
				return true
			})
		}

		var fnErr error
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if fnErr != nil {
				return false
			}
			blk, ok := n.(*ast.BlockStmt)
			if !ok {
				return true
			}
			for relIdx, stmt := range blk.List {
				if !stmtCallsMethodOutsideFuncLit(stmt, "releaseDeviceResourcesLocked") {
					continue
				}
				seen[fn.Name.Name] = true
				lockIdx := -1
				unlockIdent := ""
				for i := 0; i < relIdx; i++ {
					if id := assignedLockSharedDeviceIdent(blk.List[i]); id != "" {
						lockIdx = i
						unlockIdent = id
					}
				}
				if lockIdx < 0 || unlockIdent == "" {
					fnErr = fmt.Errorf("windowsPresenter.%s must acquire lockSharedDeviceLocked() in the same lexical block before releaseDeviceResourcesLocked()", fn.Name.Name)
					return false
				}
				deferIdx := -1
				for i := lockIdx + 1; i < relIdx; i++ {
					if isDeferredIdentCall(blk.List[i], unlockIdent) {
						deferIdx = i
						break
					}
				}
				if deferIdx < 0 {
					fnErr = fmt.Errorf("windowsPresenter.%s must defer %s() before releaseDeviceResourcesLocked() in the same lexical block", fn.Name.Name, unlockIdent)
					return false
				}
				for i := lockIdx + 1; i < relIdx; i++ {
					if stmtCallsIdentNonDeferred(blk.List[i], unlockIdent) {
						fnErr = fmt.Errorf("windowsPresenter.%s must not invoke %s() before releaseDeviceResourcesLocked()", fn.Name.Name, unlockIdent)
						return false
					}
				}
				if fn.Name.Name == "Close" && childWinClosePos.IsValid() && blk.End() >= childWinClosePos {
					fnErr = fmt.Errorf("windowsPresenter.Close must release shared device lock before childWin.Close() (lock block end %d >= childWin.Close pos %d)", blk.End(), childWinClosePos)
					return false
				}
			}
			return true
		})
		if fnErr != nil {
			return fnErr
		}
	}
	for _, want := range requiredFuncs {
		if !seen[want] {
			return fmt.Errorf("expected windowsPresenter.%s to call releaseDeviceResourcesLocked() under lockSharedDeviceLocked()", want)
		}
	}
	return nil
}

func checkZeroCopyUnlockDeferred(file *ast.File, fnName string) error {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != fnName || fn.Body == nil {
			continue
		}
		var deferredUnlock bool
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			ds, ok := n.(*ast.DeferStmt)
			if !ok {
				return true
			}
			if id, ok := ds.Call.Fun.(*ast.Ident); ok && id.Name == "unlockDev" {
				deferredUnlock = true
			}
			return true
		})
		if !deferredUnlock {
			return fmt.Errorf("windowsPresenter.%s must defer unlockDev() so panics never leak MF DXGI device lock or OS thread pin", fnName)
		}
		return nil
	}
	return fmt.Errorf("windowsPresenter.%s not found in presenter_windows.go", fnName)
}

func TestCheckReleaseDeviceResourcesGuardedRejectsBrokenPatterns(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "Close without lockSharedDeviceLocked",
			src: `package display
func (p *windowsPresenter) Close() error {
	p.releaseDeviceResourcesLocked()
	p.childWin.Close()
	return nil
}
func (p *windowsPresenter) rebindToDeviceLocked() error {
	func() {
		u := p.lockSharedDeviceLocked()
		defer u()
		p.releaseDeviceResourcesLocked()
	}()
	return nil
}`,
			wantErr: "Close must acquire lockSharedDeviceLocked()",
		},
		{
			name: "Close unlocks IIFE before releaseDeviceResourcesLocked",
			src: `package display
func (p *windowsPresenter) Close() error {
	func() {
		u := p.lockSharedDeviceLocked()
		defer u()
	}()
	p.releaseDeviceResourcesLocked()
	p.childWin.Close()
	return nil
}
func (p *windowsPresenter) rebindToDeviceLocked() error {
	func() {
		u := p.lockSharedDeviceLocked()
		defer u()
		p.releaseDeviceResourcesLocked()
	}()
	return nil
}`,
			wantErr: "Close must acquire lockSharedDeviceLocked() in the same lexical block",
		},
		{
			name: "Close manually unlocks before releaseDeviceResourcesLocked",
			src: `package display
func (p *windowsPresenter) Close() error {
	func() {
		u := p.lockSharedDeviceLocked()
		defer u()
		u()
		p.releaseDeviceResourcesLocked()
	}()
	p.childWin.Close()
	return nil
}
func (p *windowsPresenter) rebindToDeviceLocked() error {
	func() {
		u := p.lockSharedDeviceLocked()
		defer u()
		p.releaseDeviceResourcesLocked()
	}()
	return nil
}`,
			wantErr: "must not invoke u() before releaseDeviceResourcesLocked()",
		},
		{
			name: "Close holds device lock across childWin.Close",
			src: `package display
func (p *windowsPresenter) Close() error {
	u := p.lockSharedDeviceLocked()
	defer u()
	p.releaseDeviceResourcesLocked()
	p.childWin.Close()
	return nil
}
func (p *windowsPresenter) rebindToDeviceLocked() error {
	func() {
		u := p.lockSharedDeviceLocked()
		defer u()
		p.releaseDeviceResourcesLocked()
	}()
	return nil
}`,
			wantErr: "must release shared device lock before childWin.Close()",
		},
		{
			name: "rebindToDeviceLocked without lockSharedDeviceLocked",
			src: `package display
func (p *windowsPresenter) Close() error {
	func() {
		u := p.lockSharedDeviceLocked()
		defer u()
		p.releaseDeviceResourcesLocked()
	}()
	p.childWin.Close()
	return nil
}
func (p *windowsPresenter) rebindToDeviceLocked() error {
	p.releaseDeviceResourcesLocked()
	return nil
}`,
			wantErr: "rebindToDeviceLocked must acquire lockSharedDeviceLocked()",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "synthetic.go", tc.src, 0)
			if err != nil {
				t.Fatalf("parse synthetic: %v", err)
			}
			err = checkReleaseDeviceResourcesGuarded(file, []string{"Close", "rebindToDeviceLocked"})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}
