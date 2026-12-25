package media

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"os"
	"strings"
	"testing"
)

func TestWindowsCaptureColorSpaceConstantsAndGUIDs(t *testing.T) {
	if d3d11CaptureFullRGBColorSpace != (2 << 4) {
		t.Fatalf("d3d11CaptureFullRGBColorSpace = %#x, want 0x20 (RGB_Range=0, Nominal_Range=2)", d3d11CaptureFullRGBColorSpace)
	}
	if d3d11CaptureBT709LimitedYCbCrColorSpace != ((1 << 2) | (1 << 4)) {
		t.Fatalf("d3d11CaptureBT709LimitedYCbCrColorSpace = %#x, want 0x14 (YCbCr_Matrix=1 BT.709, Nominal_Range=1 16_235)", d3d11CaptureBT709LimitedYCbCrColorSpace)
	}
	if dxgiColorSpaceRGBFullG22NoneP709 != 0x00 {
		t.Fatalf("dxgiColorSpaceRGBFullG22NoneP709 = %#x, want 0x00", dxgiColorSpaceRGBFullG22NoneP709)
	}
	if dxgiColorSpaceYCbCrStudioG22LeftP709 != 0x08 {
		t.Fatalf("dxgiColorSpaceYCbCrStudioG22LeftP709 = %#x, want 0x08", dxgiColorSpaceYCbCrStudioG22LeftP709)
	}

	// Verify exact Media Foundation color attribute GUIDs against Windows SDK mfapi.h.
	wantGUIDs := map[string]struct {
		spec mfGUIDSpec
		want string
	}{
		"MF_MT_YUV_MATRIX":          {mfMTYUVMatrixSpec, "3e23d450-2c75-4d25-a00e-b91670d12327"},
		"MF_MT_VIDEO_PRIMARIES":     {mfMTVideoPrimariesSpec, "dbfbe4d7-0740-4ee0-8192-850ab0e21935"},
		"MF_MT_TRANSFER_FUNCTION":   {mfMTTransferFunctionSpec, "5fb0fce9-be5c-4935-a811-ec838f8eed93"},
		"MF_MT_VIDEO_NOMINAL_RANGE": {mfMTVideoNominalRangeSpec, "c21b8ee5-b956-4071-8daf-325edf5cab11"},
	}
	for name, tc := range wantGUIDs {
		if got := tc.spec.String(); got != tc.want {
			t.Errorf("%s GUID = %s, want %s", name, got, tc.want)
		}
	}
	if mfVideoTransferMatrixBT709 != 1 || mfVideoPrimariesBT709 != 2 || mfVideoTransFunc709 != 5 || mfNominalRange16_235 != 2 {
		t.Fatalf("unexpected MF BT.709 limited enum values: matrix=%d primaries=%d trc=%d range=%d",
			mfVideoTransferMatrixBT709, mfVideoPrimariesBT709, mfVideoTransFunc709, mfNominalRange16_235)
	}

	var vui [28]uint32
	applyNVENCBT709LimitedVUI(&vui)
	if vui[2] != 1 || vui[3] != 5 || vui[4] != 0 || vui[5] != 1 || vui[6] != 1 || vui[7] != 1 || vui[8] != 1 || vui[9] != 1 {
		t.Fatalf("NVENC BT.709 limited VUI = %v, want signal=1 fmt=5 full=0 desc=1 pri=1 trc=1 mat=1 chroma=1", vui[:12])
	}
}

func TestWindowsD3D11CaptureVideoProcessorColorSpaceAndAutoProcessingABI(t *testing.T) {
	srcBytes, err := os.ReadFile("capture_d3d11_windows.go")
	if err != nil {
		t.Fatalf("read capture_d3d11_windows.go: %v", err)
	}
	src := string(srcBytes)

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "capture_d3d11_windows.go", srcBytes, 0)
	if err != nil {
		t.Fatalf("parse capture_d3d11_windows.go: %v", err)
	}

	var convertFn, colorFn *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		switch fn.Name.Name {
		case "convertBGRAtoOutputOnWorker":
			convertFn = fn
		case "configureCaptureVideoProcessorColorSpaceOnWorker":
			colorFn = fn
		}
	}
	if convertFn == nil {
		t.Fatal("convertBGRAtoOutputOnWorker not found in capture_d3d11_windows.go")
	}
	if colorFn == nil {
		t.Fatal("configureCaptureVideoProcessorColorSpaceOnWorker not found in capture_d3d11_windows.go")
	}

	convertSrc := src[fset.Position(convertFn.Pos()).Offset:fset.Position(convertFn.End()).Offset]
	colorCallPos := strings.Index(convertSrc, "configureCaptureVideoProcessorColorSpaceOnWorker(")
	bltPos := strings.Index(convertSrc, "vtbl[53]")
	if colorCallPos < 0 || bltPos < 0 || colorCallPos > bltPos {
		t.Fatalf("convertBGRAtoOutputOnWorker must call configureCaptureVideoProcessorColorSpaceOnWorker before VideoProcessorBlt (color=%d, blt=%d)", colorCallPos, bltPos)
	}

	wantSlots := map[string]int{
		"37": 5, // VideoProcessorSetStreamAutoProcessingMode(this, vp, idx, 0) -> 5 SyscallN args including fn
		"28": 5, // VideoProcessorSetStreamColorSpace(this, vp, idx, &inSpace)
		"15": 4, // VideoProcessorSetOutputColorSpace(this, vp, &outSpace)
		"74": 5, // ID3D11VideoContext1::VideoProcessorSetStreamColorSpace1(this, vp, idx, cs)
		"70": 4, // ID3D11VideoContext1::VideoProcessorSetOutputColorSpace1(this, vp, cs)
	}
	seenSlots := map[string]bool{}

	ast.Inspect(colorFn.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Rhs) != 1 {
			return true
		}
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "SyscallN" {
			return true
		}
		idxExpr, ok := call.Args[0].(*ast.IndexExpr)
		if !ok {
			return true
		}
		lit, ok := idxExpr.Index.(*ast.BasicLit)
		if !ok {
			return true
		}
		wantArgs, tracked := wantSlots[lit.Value]
		if !tracked {
			return true
		}
		seenSlots[lit.Value] = true
		if got := len(call.Args); got != wantArgs {
			t.Errorf("vtbl[%s] passed %d SyscallN args (including fn), want %d", lit.Value, got, wantArgs)
		}
		if id, ok := assign.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
			t.Errorf("vtbl[%s] is a void COM method; must discard RAX into _ instead of %v", lit.Value, assign.Lhs[0])
		}
		return true
	})

	for slot := range wantSlots {
		if !seenSlots[slot] {
			t.Errorf("configureCaptureVideoProcessorColorSpaceOnWorker missing required COM call vtbl[%s]", slot)
		}
	}
}

func TestWindowsEncodersAndDarwinDecoderColorMetadataWired(t *testing.T) {
	mftSrc, err := os.ReadFile("encoder_d3d11_mft_windows.go")
	if err != nil {
		t.Fatalf("read encoder_d3d11_mft_windows.go: %v", err)
	}
	if !strings.Contains(string(mftSrc), "applyMFBT709LimitedColorAttrs") {
		t.Fatal("encoder_d3d11_mft_windows.go must tag BT.709 limited color attributes on MFT media types")
	}

	nvencSrc, err := os.ReadFile("encoder_nvenc_windows.go")
	if err != nil {
		t.Fatalf("read encoder_nvenc_windows.go: %v", err)
	}
	if strings.Count(string(nvencSrc), "applyNVENCBT709LimitedVUI") < 2 {
		t.Fatal("encoder_nvenc_windows.go must tag BT.709 limited VUI on both H.264 and HEVC")
	}

	vtSrc, err := os.ReadFile("darwin_vt_decode_cgo.m")
	if err != nil {
		t.Fatalf("read darwin_vt_decode_cgo.m: %v", err)
	}
	if !strings.Contains(string(vtSrc), "kCMFormatDescriptionExtension_FullRangeVideo") {
		t.Fatal("darwin_vt_decode_cgo.m must honor kCMFormatDescriptionExtension_FullRangeVideo so full-range streams are not double-expanded")
	}
}

// Regression guard for Windows lock-screen / screen-edge VideoProcessorBlt
// E_INVALIDARG (0x80070057) loops: cursor overlay stream 1 must clip both its
// source and destination rectangles strictly inside texture bounds, and if
// 2-stream VideoProcessorBlt still fails, convertBGRAtoOutputOnWorker must fall
// back to a 1-stream desktop blit instead of failing the whole frame.
func TestWindowsD3D11CaptureCursorRectClippingAndFallbackABI(t *testing.T) {
	srcBytes, err := os.ReadFile("capture_d3d11_windows.go")
	if err != nil {
		t.Fatalf("read capture_d3d11_windows.go: %v", err)
	}
	src := string(srcBytes)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "capture_d3d11_windows.go", srcBytes, 0)
	if err != nil {
		t.Fatalf("parse capture_d3d11_windows.go: %v", err)
	}

	var convertFn *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Body != nil && fn.Name.Name == "convertBGRAtoOutputOnWorker" {
			convertFn = fn
			break
		}
	}
	if convertFn == nil {
		t.Fatal("convertBGRAtoOutputOnWorker not found in capture_d3d11_windows.go")
	}
	convertSrc := src[fset.Position(convertFn.Pos()).Offset:fset.Position(convertFn.End()).Offset]
	if !strings.Contains(convertSrc, "clipD3D11CursorRects(") {
		t.Fatal("convertBGRAtoOutputOnWorker must clip cursor rects via clipD3D11CursorRects before VideoProcessorBlt")
	}
	if strings.Count(convertSrc, "vtbl[30]") < 2 {
		t.Fatal("convertBGRAtoOutputOnWorker must call VideoProcessorSetStreamSourceRect (vtbl[30]) for both stream 0 and cursor stream 1")
	}
	if strings.Count(convertSrc, "vtbl[53]") < 2 {
		t.Fatal("convertBGRAtoOutputOnWorker must fall back to a 1-stream VideoProcessorBlt (vtbl[53]) if 2-stream cursor compositing fails")
	}
}

// Regression guard for L-222 (user screenshot media_1798162071229_68ea3ce5.png:
// 32x32 solid black square around white arrow cursor on dxgi-d3d11-zerocopy):
// ID3D11VideoContext::VideoProcessorSetStreamAlpha defaults to Enable=FALSE,
// causing 2-stream VideoProcessorBlt without explicit alpha enablement to blit
// transparent (0,0,0,0) cursor pixels as opaque black, and some GPU drivers
// lack D3D11_VIDEO_PROCESSOR_FEATURE_CAPS_ALPHA_STREAM altogether.
// D3D11CaptureStream must blend the straight-alpha BGRA cursor via D3D11 3D
// SRC_ALPHA/INV_SRC_ALPHA with patch save/restore (unbinding RTV before
// VideoProcessorBlt) and enable VideoProcessorSetStreamAlpha (vtbl[32]) in the
// 2-stream VideoProcessorBlt fallback.
func TestWindowsD3D11CaptureCursorAlphaBlendingContract(t *testing.T) {
	capBytes, err := os.ReadFile("capture_d3d11_windows.go")
	if err != nil {
		t.Fatalf("read capture_d3d11_windows.go: %v", err)
	}
	cursorBytes, _ := os.ReadFile("capture_d3d11_cursor_windows.go")
	combined := string(capBytes) + "\n" + string(cursorBytes)

	for _, required := range []string{
		"blendCursorOntoDesktopOnWorker",
		"SrcBlend:",
		"DestBlend:",
		"vtbl[46]", // CopySubresourceRegion save/restore of desktop patch under cursor
		"vtbl[33]", // OMSetRenderTargets bind + explicit unbind before VideoProcessorBlt
		"&& videoProcessorEnableStreamAlpha(",
	} {
		if !strings.Contains(combined, required) {
			t.Fatalf("D3D11CaptureStream cursor alpha compositing missing required guard %q (causes solid black square around remote cursor)", required)
		}
	}
	if strings.Contains(string(capBytes), "if !hresultOK(hr) || view == nil {\n\t\tcomRelease(tex)\n\t\treturn") {
		t.Fatal("updatePointerTextureOnWorker must keep s.cursorTex when CreateVideoProcessorInputView fails so the 3D cursor compositor still renders")
	}
	amd64Bytes, err := os.ReadFile("ffi_guid_windows_amd64.go")
	if err != nil {
		t.Fatalf("read ffi_guid_windows_amd64.go: %v", err)
	}
	arm64Bytes, err := os.ReadFile("ffi_guid_windows_arm64.go")
	if err != nil {
		t.Fatalf("read ffi_guid_windows_arm64.go: %v", err)
	}
	if !strings.Contains(string(amd64Bytes), "func videoProcessorEnableStreamAlpha(videoCtx, vp *comObject, streamIndex uintptr) bool") {
		t.Fatal("amd64 videoProcessorEnableStreamAlpha must return bool")
	}
	if !strings.Contains(string(arm64Bytes), "func videoProcessorEnableStreamAlpha(_, _ *comObject, _ uintptr) bool { return false }") {
		t.Fatal("arm64 videoProcessorEnableStreamAlpha must return false so 2-stream VP fallback never draws an opaque black cursor box")
	}
}

func TestD3D11CursorQuadUVAndStraightAlphaPatchBlend(t *testing.T) {
	if _, ok := computeD3D11CursorQuadUV(0, 0, 32, 32, 0, 32); ok {
		t.Fatal("expected zero cursorW to fail")
	}
	if _, ok := computeD3D11CursorQuadUV(-1, 0, 32, 32, 32, 32); ok {
		t.Fatal("expected negative srcL to fail")
	}
	uv, ok := computeD3D11CursorQuadUV(8, 4, 32, 20, 32, 32)
	if !ok || uv.U0 != 0.25 || uv.V0 != 0.125 || uv.U1 != 1.0 || uv.V1 != 0.625 {
		t.Fatalf("computeD3D11CursorQuadUV = (%+v, %v), want (0.25,0.125,1.0,0.625,true)", uv, ok)
	}

	// Reproduce exact user screenshot scenario (media_1798162071229_68ea3ce5.png):
	// 32x32 cursor with opaque white arrow at (0,0), 25% shadow at (1,0), and
	// transparent (0,0,0,0) everywhere else over a light (249,251,252) desktop.
	const dstW, dstH = 64, 64
	dst := make([]byte, dstW*dstH*4)
	for i := 0; i < len(dst); i += 4 {
		dst[i+0] = 252 // B
		dst[i+1] = 251 // G
		dst[i+2] = 249 // R
		dst[i+3] = 255 // A
	}
	cursor := make([]byte, 32*32*4) // default (0,0,0,0) transparent
	// (0,0) = opaque white arrow tip
	cursor[0], cursor[1], cursor[2], cursor[3] = 255, 255, 255, 255
	// (1,0) = semi-transparent black shadow (alpha = 64)
	cursor[4], cursor[5], cursor[6], cursor[7] = 0, 0, 0, 64

	if !blendStraightAlphaCursorPatchBGRA(dst, dstW*4, dstW, dstH, cursor, 32, 32, 10, 12) {
		t.Fatal("expected blendStraightAlphaCursorPatchBGRA to succeed")
	}
	// Arrow tip at (10,12) must be white (255,255,255,255).
	tipOff := (12*dstW + 10) * 4
	if dst[tipOff] != 255 || dst[tipOff+1] != 255 || dst[tipOff+2] != 255 || dst[tipOff+3] != 255 {
		t.Fatalf("arrow tip BGRA = %v, want [255 255 255 255]", dst[tipOff:tipOff+4])
	}
	// Shadow pixel at (11,12) must blend smoothly (~189), never solid black 0 or untouched 252.
	shOff := (12*dstW + 11) * 4
	if dst[shOff] < 180 || dst[shOff] > 195 {
		t.Fatalf("shadow pixel B = %d, want ~189 blended shadow", dst[shOff])
	}
	// Surrounding transparent cursor pixel at (25,25) inside the 32x32 box MUST
	// remain light desktop (252,251,249,255), NEVER opaque black (0,0,0)!
	bgOff := (25*dstW + 25) * 4
	if dst[bgOff] != 252 || dst[bgOff+1] != 251 || dst[bgOff+2] != 249 || dst[bgOff+3] != 255 {
		t.Fatalf("transparent cursor pixel turned into %v, want untouched desktop [252 251 249 255] (no 32x32 black square)", dst[bgOff:bgOff+4])
	}

	// Edge clipping (negative X/Y and off-screen) must not panic or write out-of-bounds.
	if !blendStraightAlphaCursorPatchBGRA(dst, dstW*4, dstW, dstH, cursor, 32, 32, -8, dstH-4) {
		t.Fatal("expected partially clipped edge cursor blend to succeed")
	}
	if blendStraightAlphaCursorPatchBGRA(dst, dstW*4, dstW, dstH, cursor, 32, 32, -40, -40) {
		t.Fatal("expected completely off-screen cursor blend to report not visible")
	}
}

func TestWindowsD3D11CursorWin32FallbackAndCPUStagingContract(t *testing.T) {
	// 1. Cursor source policy covers DXGI live, missing DXGI shape, headless
	// CURSOR_SUPPRESSED, fresh-duplication CURSOR_SHOWING, and explicit hide.
	if got := resolveD3D11CursorSourceMode(true, true, true, true, true, win32CursorShowing); got != d3d11CursorDrawNone {
		t.Fatalf("hideCursor=true mode = %v, want None", got)
	}
	if got := resolveD3D11CursorSourceMode(false, true, true, true, true, win32CursorShowing); got != d3d11CursorDrawDXGI {
		t.Fatalf("dxgiVisible+hasShape mode = %v, want DXGI", got)
	}
	if got := resolveD3D11CursorSourceMode(false, true, false, true, true, win32CursorShowing); got != d3d11CursorDrawWin32ShapeAtDXGIPos {
		t.Fatalf("dxgiVisible without shape mode = %v, want Win32ShapeAtDXGIPos", got)
	}
	if got := resolveD3D11CursorSourceMode(false, false, false, true, true, win32CursorSuppressed); got != d3d11CursorDrawWin32Full {
		t.Fatalf("CURSOR_SUPPRESSED headless/SendInput mode = %v, want Win32Full", got)
	}
	if got := resolveD3D11CursorSourceMode(false, false, false, false, true, win32CursorShowing); got != d3d11CursorDrawWin32Full {
		t.Fatalf("unseen DXGI + CURSOR_SHOWING mode = %v, want Win32Full", got)
	}
	if got := resolveD3D11CursorSourceMode(false, false, false, true, true, win32CursorShowing); got != d3d11CursorDrawNone {
		t.Fatalf("seenDXGIVisible + dxgiVisible=false + CURSOR_SHOWING mode = %v, want None (avoid double software cursor)", got)
	}
	if got := resolveD3D11CursorSourceMode(false, false, false, false, true, 0); got != d3d11CursorDrawNone {
		t.Fatalf("app-hidden flags=0 mode = %v, want None", got)
	}

	// 2. Multi-monitor hotspot coordinate mapping.
	mon2 := image.Rect(1920, 0, 4480, 1440)
	px, py, ok := mapWin32CursorToMonitor(2000, 100, 4, 6, 32, 32, mon2)
	if !ok || px != 76 || py != 94 {
		t.Fatalf("mapWin32CursorToMonitor(mon2) = (%d,%d,%v), want (76,94,true)", px, py, ok)
	}
	if _, _, ok := mapWin32CursorToMonitor(500, 100, 0, 0, 32, 32, mon2); ok {
		t.Fatal("cursor on monitor 1 must not map onto monitor 2")
	}

	// 3. Premultiplied color cursor un-premultiplication and 1-bpp mask fallback.
	premul := []byte{
		64, 64, 64, 128, // premultiplied 50% gray -> straight ~128, alpha 128
		0, 0, 0, 0,
	}
	dstColor := make([]byte, 8)
	if !decodeWin32ColorCursorBGRA(dstColor, premul, nil, 2, 1, 0) {
		t.Fatal("decodeWin32ColorCursorBGRA(premul) failed")
	}
	if dstColor[0] < 126 || dstColor[0] > 129 || dstColor[3] != 128 {
		t.Fatalf("unpremul pixel 0 = %v, want [~128 ~128 ~128 128]", dstColor[:4])
	}
	noAlpha := []byte{
		10, 20, 30, 0, // mask 0 -> opaque
		0, 0, 0, 0, // mask 1 + rgb 0 -> transparent
	}
	mask := []byte{0x40, 0, 0, 0} // bit0=0, bit1=1
	if !decodeWin32ColorCursorBGRA(dstColor, noAlpha, mask, 2, 1, 4) {
		t.Fatal("decodeWin32ColorCursorBGRA(mask fallback) failed")
	}
	if dstColor[3] != 255 || dstColor[7] != 0 {
		t.Fatalf("mask fallback alpha = (%d, %d), want (255, 0)", dstColor[3], dstColor[7])
	}

	// 4. Monochrome cursor decoding keeps XOR pixels visible on both white & black.
	monoBits := []byte{
		0x40, 0, 0, 0, // AND: px0=0, px1=1
		0x40, 0, 0, 0, // XOR: px0=0 (black), px1=1 (XOR invert)
	}
	dstMono := make([]byte, 8)
	if !decodeWin32MonoCursorBGRA(dstMono, monoBits, 2, 1, 4) {
		t.Fatal("decodeWin32MonoCursorBGRA failed")
	}
	if dstMono[0] != 0 || dstMono[3] != 255 {
		t.Fatalf("mono black pixel = %v, want [0 0 0 255]", dstMono[:4])
	}
	if dstMono[4] == 255 || dstMono[4] == 0 || dstMono[7] < 200 {
		t.Fatalf("mono XOR pixel = %v, want mid-contrast non-white/non-black visible pixel", dstMono[4:8])
	}

	// 5. Builtin fallback arrow and subrect CPU staging patch blend.
	arrow, aw, ah, _, _ := builtinFallbackArrowCursorBGRA()
	if aw != 16 || ah != 16 || len(arrow) != 16*16*4 || arrow[3] != 255 {
		t.Fatalf("builtinFallbackArrowCursorBGRA invalid: %dx%d len=%d tipAlpha=%d", aw, ah, len(arrow), arrow[3])
	}
	patch := make([]byte, 4*4*4)
	for i := 0; i < len(patch); i += 4 {
		patch[i], patch[i+1], patch[i+2], patch[i+3] = 240, 240, 240, 255
	}
	if !blendStraightAlphaCursorSubrectBGRA(patch, 4, 4, arrow, aw, ah, 0, 0) {
		t.Fatal("blendStraightAlphaCursorSubrectBGRA failed")
	}
	if patch[0] != 0 || patch[1] != 0 || patch[2] != 0 || patch[3] != 255 {
		t.Fatalf("blended arrow tip = %v, want black outline [0 0 0 255]", patch[:4])
	}
	// Transparent corner (3,0) in arrow must preserve desktop (240,240,240,255).
	cOff := 3 * 4
	if patch[cOff] != 240 || patch[cOff+1] != 240 || patch[cOff+2] != 240 {
		t.Fatalf("transparent subrect corner = %v, want [240 240 240]", patch[cOff:cOff+3])
	}

	// 6. Static contract: live SetHideCursor, Win32 fallback, CPU staging-patch
	// fallback, DXGI_ERROR_MORE_DATA retry, and 3D context state reset are wired.
	capBytes, err := os.ReadFile("capture_d3d11_windows.go")
	if err != nil {
		t.Fatalf("read capture_d3d11_windows.go: %v", err)
	}
	curBytes, err := os.ReadFile("capture_d3d11_cursor_windows.go")
	if err != nil {
		t.Fatalf("read capture_d3d11_cursor_windows.go: %v", err)
	}
	win32Bytes, err := os.ReadFile("capture_d3d11_win32cursor_windows.go")
	if err != nil {
		t.Fatalf("read capture_d3d11_win32cursor_windows.go: %v", err)
	}
	combined := string(capBytes) + "\n" + string(curBytes) + "\n" + string(win32Bytes)
	for _, needle := range []string{
		"func (s *D3D11CaptureStream) SetHideCursor(",
		"syncWin32CursorFallbackOnWorker()",
		"blendCursorOntoDesktopCPUStagingOnWorker(",
		"dxgiErrMoreData",
		"s.devCtx.vtbl[23]", // GSSetShader(nil)
		"s.devCtx.vtbl[36]", // OMSetDepthStencilState(nil, 0)
		"s.devCtx.vtbl[45]", // RSSetScissorRects(0, nil)
	} {
		if !strings.Contains(combined, needle) {
			t.Fatalf("D3D11CaptureStream cursor pipeline missing required safeguard %q", needle)
		}
	}
}
