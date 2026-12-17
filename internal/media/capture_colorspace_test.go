package media

import (
	"go/ast"
	"go/parser"
	"go/token"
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
