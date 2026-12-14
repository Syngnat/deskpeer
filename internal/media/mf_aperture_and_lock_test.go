package media

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
	"unsafe"
)

func TestResolveMFDisplayApertureCrops1920x1088To1920x1080(t *testing.T) {
	// 1. MF_MT_MINIMUM_DISPLAY_APERTURE takes highest priority (1920x1080 inside 1920x1088 AV1 texture).
	minAp := &mfVideoArea{AreaCX: 1920, AreaCY: 1080}
	geoAp := &mfVideoArea{AreaCX: 1920, AreaCY: 1084}
	w, h := resolveMFDisplayAperture(minAp, geoAp, 1920, 1088, 1920, 1080, 1920, 1088)
	if w != 1920 || h != 1080 {
		t.Fatalf("minAperture priority: got %dx%d, want 1920x1080", w, h)
	}

	// 2. Fallback to MF_MT_GEOMETRIC_APERTURE when minAperture is absent.
	w, h = resolveMFDisplayAperture(nil, &mfVideoArea{AreaCX: 1920, AreaCY: 1080}, 1920, 1088, 1920, 1080, 1920, 1088)
	if w != 1920 || h != 1080 {
		t.Fatalf("geoAperture fallback: got %dx%d, want 1920x1080", w, h)
	}

	// 3. Fallback when MFT omits both aperture attributes and only reports padded
	// MF_MT_FRAME_SIZE=1920x1088 for configured 1920x1080 stream (<=16px padding).
	w, h = resolveMFDisplayAperture(nil, nil, 1920, 1088, 1920, 1080, 1920, 1088)
	if w != 1920 || h != 1080 {
		t.Fatalf("macroblock padding fallback: got %dx%d, want 1920x1080", w, h)
	}

	// 3b. 32px/64px HEVC CTU & AV1 superblock alignment padding (<64px on 16-aligned
	// dimensions, e.g. 2560x1440->2560x1472, 1280x720->1280x768, 1366x768->1408x768).
	for _, tc := range []struct {
		mfW, mfH, cfgW, cfgH int
	}{
		{2560, 1472, 2560, 1440},
		{1280, 768, 1280, 720},
		{1408, 768, 1366, 768},
	} {
		w, h = resolveMFDisplayAperture(nil, nil, tc.mfW, tc.mfH, tc.cfgW, tc.cfgH, tc.mfW, tc.mfH)
		if w != tc.cfgW || h != tc.cfgH {
			t.Fatalf("superblock padding %dx%d -> %dx%d: got %dx%d", tc.mfW, tc.mfH, tc.cfgW, tc.cfgH, w, h)
		}
	}

	// 4. Genuine mid-session resolution change (e.g. 1920x1080 -> 2560x1440) must NOT clamp to stale cfg.
	w, h = resolveMFDisplayAperture(nil, nil, 2560, 1440, 1920, 1080, 2560, 1440)
	if w != 2560 || h != 1440 {
		t.Fatalf("resolution change: got %dx%d, want 2560x1440", w, h)
	}

	// 5. Aperture larger than backing texture is safely clamped to backing texture bounds.
	w, h = resolveMFDisplayAperture(&mfVideoArea{AreaCX: 3840, AreaCY: 2160}, nil, 1920, 1080, 1920, 1080, 1920, 1080)
	if w != 1920 || h != 1080 {
		t.Fatalf("clamp to backing texture: got %dx%d, want 1920x1080", w, h)
	}
}

func TestCopyNV12VisibleFromMappedUsesTextureHeightForUVOffset(t *testing.T) {
	// Model a 16x24 macroblock-padded NV12 texture (like 1920x1088) whose visible
	// aperture is 16x16 (like 1920x1080) with RowPitch = 32.
	const (
		pitch = 32
		texH  = 24
		visW  = 16
		visH  = 16
	)
	texUVH := (texH + 1) / 2
	src := make([]byte, pitch*(texH+texUVH))
	// Fill visible luma rows 0..15 with 0x20+y.
	for y := 0; y < visH; y++ {
		for x := 0; x < visW; x++ {
			src[y*pitch+x] = byte(0x20 + y)
		}
	}
	// Fill padded luma rows 16..23 with poison sentinel 0xEE.
	for y := visH; y < texH; y++ {
		for x := 0; x < pitch; x++ {
			src[y*pitch+x] = 0xEE
		}
	}
	// Fill UV plane starting at texH*pitch (row 24!) with 0x80 / 0x81 pairs.
	for y := 0; y < visH/2; y++ {
		off := (texH + y) * pitch
		for x := 0; x < visW; x += 2 {
			src[off+x] = 0x80
			src[off+x+1] = 0x81
		}
	}

	dstY := make([]byte, visW*visH)
	dstUV := make([]byte, visW*(visH/2))
	if !copyNV12VisibleFromMapped(dstY, dstUV, src, pitch, texH, visW, visH) {
		t.Fatal("copyNV12VisibleFromMapped returned false")
	}
	for y := 0; y < visH; y++ {
		for x := 0; x < visW; x++ {
			if got := dstY[y*visW+x]; got != byte(0x20+y) {
				t.Fatalf("Y[%d,%d] = 0x%02x, want 0x%02x", x, y, got, byte(0x20+y))
			}
		}
	}
	for y := 0; y < visH/2; y++ {
		for x := 0; x < visW; x += 2 {
			if dstUV[y*visW+x] != 0x80 || dstUV[y*visW+x+1] != 0x81 {
				t.Fatalf("UV[%d,%d] = (0x%02x,0x%02x), want (0x80,0x81) — UV offset used visH instead of texH!",
					x, y, dstUV[y*visW+x], dstUV[y*visW+x+1])
			}
		}
	}

	// Odd visible width (e.g. 15 inside even 16x24 NV12 texture): UV stride MUST
	// stay even (2*((15+1)/2) = 16) so trailing Cr byte is preserved and MyGo's
	// Bitmap.UpdateYUV (Strides[1]%2 == 0) never panics.
	const oddVisW = 15
	oddUVStride := 2 * ((oddVisW + 1) / 2)
	oddY := make([]byte, oddVisW*visH)
	oddUV := make([]byte, oddUVStride*(visH/2))
	if !copyNV12VisibleFromMapped(oddY, oddUV, src, pitch, texH, oddVisW, visH) {
		t.Fatal("copyNV12VisibleFromMapped(oddVisW=15) returned false")
	}
	for y := 0; y < visH/2; y++ {
		if oddUV[y*oddUVStride+oddUVStride-2] != 0x80 || oddUV[y*oddUVStride+oddUVStride-1] != 0x81 {
			t.Fatalf("odd-width NV12 truncated trailing Cr at row %d: got (0x%02x,0x%02x)",
				y, oddUV[y*oddUVStride+oddUVStride-2], oddUV[y*oddUVStride+oddUVStride-1])
		}
	}
}

func TestWindowsD3D11VADisplayApertureAndDeviceManagerABIGuards(t *testing.T) {
	if sz := unsafe.Sizeof(mfVideoArea{}); sz != 16 {
		t.Fatalf("sizeof(mfVideoArea) = %d, want 16 (Windows MFVideoArea ABI)", sz)
	}
	if got := mfMTMinimumDisplayApertureSpec.String(); got != "d7388766-18fe-48c6-a177-ee894867c8c4" {
		t.Fatalf("MF_MT_MINIMUM_DISPLAY_APERTURE GUID = %s", got)
	}
	if got := mfMTGeometricApertureSpec.String(); got != "66758743-7e5f-400d-980a-aa8596c85696" {
		t.Fatalf("MF_MT_GEOMETRIC_APERTURE GUID = %s", got)
	}
	if got := iidID3D11DeviceSpec.String(); got != "db6f6ddb-ac77-4e88-8253-819df9bbf140" {
		t.Fatalf("IID_ID3D11Device GUID = %s", got)
	}

	fset := token.NewFileSet()
	helpersSrc, err := os.ReadFile("mf_helpers_windows.go")
	if err != nil {
		t.Fatalf("read mf_helpers_windows.go: %v", err)
	}
	helpersFile, err := parser.ParseFile(fset, "mf_helpers_windows.go", helpersSrc, 0)
	if err != nil {
		t.Fatalf("parse mf_helpers_windows.go: %v", err)
	}

	assertFuncUsesSlot := func(file *ast.File, fnName, slotLit string, minSyscallArgs int) {
		t.Helper()
		found := false
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != fnName || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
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
				if ok && lit.Value == slotLit && len(call.Args) >= minSyscallArgs {
					found = true
				}
				return true
			})
		}
		if !found {
			t.Fatalf("%s missing syscall.SyscallN on vtbl[%s] with >= %d args", fnName, slotLit, minSyscallArgs)
		}
	}

	// IMFAttributes: GetUINT64=8 (4 args), GetBlob=15 (6 args).
	assertFuncUsesSlot(helpersFile, "mfGetAttributeUINT64", "8", 4)
	assertFuncUsesSlot(helpersFile, "mfGetAttributeVideoArea", "15", 6)
	// IMFDXGIDeviceManager: CloseDeviceHandle=3 (3 args), LockDevice=5 (6 args),
	// OpenDeviceHandle=6 (3 args), UnlockDevice=9 (4 args).
	assertFuncUsesSlot(helpersFile, "lock", "5", 6)
	assertFuncUsesSlot(helpersFile, "lock", "6", 3)
	assertFuncUsesSlot(helpersFile, "lock", "9", 4)
	assertFuncUsesSlot(helpersFile, "release", "3", 3)

	// Guard: mfDXGIDeviceGuard.lock MUST pin the OS thread across LockDevice..UnlockDevice
	// and serialize DeskPeer goroutines with lockMu (IMFDXGIDeviceManager::LockDevice uses
	// an OS-thread-affine Win32 CRITICAL_SECTION), and must clear hDev=0 after
	// CloseDeviceHandle so a failed OpenDeviceHandle never retries LockDevice on a closed handle.
	helpersText := string(helpersSrc)
	for _, want := range []string{
		"lockMu",
		"runtime.LockOSThread()",
		"runtime.UnlockOSThread()",
		"func (g *mfDXGIDeviceGuard) retainLocker()",
	} {
		if !strings.Contains(helpersText, want) {
			t.Fatalf("mf_helpers_windows.go missing %q", want)
		}
	}
	clearedLocalHDev := false
	for _, decl := range helpersFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "lock" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
				return true
			}
			id, ok := assign.Lhs[0].(*ast.Ident)
			if !ok || id.Name != "hDev" {
				return true
			}
			lit, ok := assign.Rhs[0].(*ast.BasicLit)
			if ok && lit.Value == "0" {
				clearedLocalHDev = true
			}
			return true
		})
	}
	if !clearedLocalHDev {
		t.Fatal("mfDXGIDeviceGuard.lock must reset hDev = 0 after CloseDeviceHandle so failed OpenDeviceHandle never retries LockDevice on a closed handle")
	}

	// Guard: decoder_d3d11va_windows.go queries aperture attributes (including
	// GetOutputCurrentType vtbl[18]) and implements DXGIDeviceLockerRetainer.
	decSrc, err := os.ReadFile("decoder_d3d11va_windows.go")
	if err != nil {
		t.Fatalf("read decoder_d3d11va_windows.go: %v", err)
	}
	decFile, err := parser.ParseFile(fset, "decoder_d3d11va_windows.go", decSrc, 0)
	if err != nil {
		t.Fatalf("parse decoder_d3d11va_windows.go: %v", err)
	}
	assertFuncUsesSlot(decFile, "selectOutputType", "18", 4)
	decText := string(decSrc)
	for _, want := range []string{
		"mfMTMinimumDisplayAperture",
		"mfMTGeometricAperture",
		"resolveMFDisplayAperture",
		"copyNV12VisibleFromMapped",
		"func (s *d3d11DecodedSurface) LockDXGIDevice()",
		"func (s *d3d11DecodedSurface) RetainDXGIDeviceLocker()",
	} {
		if !strings.Contains(decText, want) {
			t.Fatalf("decoder_d3d11va_windows.go missing %q", want)
		}
	}
}
