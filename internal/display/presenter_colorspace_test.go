package display

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Regression guard for the D3D11 VideoProcessorBlt color space ABI:
//   - vtable[28] VideoProcessorSetStreamColorSpace(this, pVideoProcessor, StreamIndex, pColorSpace) -> void (4 args)
//   - vtable[15] VideoProcessorSetOutputColorSpace(this, pVideoProcessor, pColorSpace) -> void (3 args)
//
// Neither method takes a BOOL Enable argument nor returns HRESULT; passing
// Enable=1 previously passed address 0x1 as pColorSpace and read garbage RAX
// as HRESULT, causing access-violation crashes or spurious blit failures (0 fps).
func TestWindowsVideoProcessorSetsColorSpaces(t *testing.T) {
	src, err := os.ReadFile("presenter_d3d11_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	start := strings.Index(body, "func (p *windowsPresenter) videoProcessorBlitLocked(")
	if start < 0 {
		t.Fatal("videoProcessorBlitLocked not found")
	}
	end := strings.Index(body[start:], "\n}\n")
	fn := body[start : start+end]
	if !strings.Contains(fn, "vtbl[28]") || !strings.Contains(fn, "bt709LimitedYCbCrInput") {
		t.Fatalf("videoProcessorBlitLocked must set the stream color space (vtbl[28] + bt709LimitedYCbCrInput):\n%s", fn)
	}
	if !strings.Contains(fn, "vtbl[15]") || !strings.Contains(fn, "bt709FullRGBOutput") {
		t.Fatalf("videoProcessorBlitLocked must set the output color space (vtbl[15] + bt709FullRGBOutput):\n%s", fn)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "presenter_d3d11_windows.go", src, 0)
	if err != nil {
		t.Fatalf("parse presenter_d3d11_windows.go: %v", err)
	}

	var foundStreamCS, foundOutputCS bool
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Name == nil || fd.Name.Name != "videoProcessorBlitLocked" || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || len(assign.Rhs) != 1 {
				return true
			}
			call, ok := assign.Rhs[0].(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "SyscallN" {
				return true
			}
			idx, ok := call.Args[0].(*ast.IndexExpr)
			if !ok {
				return true
			}
			lit, ok := idx.Index.(*ast.BasicLit)
			if !ok {
				return true
			}
			switch lit.Value {
			case "28":
				foundStreamCS = true
				// SyscallN(fn, this, pVideoProcessor, streamIndex, pColorSpace) => 1 fn + 4 args = 5.
				if got := len(call.Args); got != 5 {
					t.Errorf("vtbl[28] VideoProcessorSetStreamColorSpace passed %d SyscallN args (including fn), want 5 (no Enable arg)", got)
				}
				if id, ok := assign.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
					t.Errorf("vtbl[28] VideoProcessorSetStreamColorSpace returns void; must ignore RAX instead of assigning to %v", assign.Lhs[0])
				}
			case "15":
				foundOutputCS = true
				// SyscallN(fn, this, pVideoProcessor, pColorSpace) => 1 fn + 3 args = 4.
				if got := len(call.Args); got != 4 {
					t.Errorf("vtbl[15] VideoProcessorSetOutputColorSpace passed %d SyscallN args (including fn), want 4 (no Enable arg)", got)
				}
				if id, ok := assign.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
					t.Errorf("vtbl[15] VideoProcessorSetOutputColorSpace returns void; must ignore RAX instead of assigning to %v", assign.Lhs[0])
				}
			}
			return true
		})
	}
	if !foundStreamCS || !foundOutputCS {
		t.Fatalf("expected both vtbl[28] (%v) and vtbl[15] (%v) calls in videoProcessorBlitLocked", foundStreamCS, foundOutputCS)
	}
}

// The packed color-space constants must match the D3D11_VIDEO_PROCESSOR_COLOR_SPACE
// bitfield layout (d3d11.h, LSB first): Usage:1 (bit0), RGB_Range:1 (bit1, 0=full/1=studio),
// YCbCr_Matrix:1 (bit2, 0=BT.601/1=BT.709), YCbCr_xvYCC:1 (bit3),
// Nominal_Range:2 (bits4-5, D3D11_VIDEO_PROCESSOR_NOMINAL_RANGE: 0=UNDEFINED / 1=16_235 / 2=0_255).
func TestVideoProcessorColorSpaceBitLayout(t *testing.T) {
	// NV12/AYUV input from the host encoders is BT.709 limited: matrix bit set, nominal range 16_235 (1).
	if bt709LimitedYCbCrInput != (1<<2)|(1<<4) {
		t.Fatalf("bt709LimitedYCbCrInput = %#x, want YCbCr_Matrix=1 (BT.709) + Nominal_Range=1 (16_235) => 0x14", bt709LimitedYCbCrInput)
	}
	// BGRA8 back buffer is full-range RGB: RGB_Range=0 (full), Nominal_Range=2 (0_255).
	if bt709FullRGBOutput != 2<<4 {
		t.Fatalf("bt709FullRGBOutput = %#x, want RGB_Range=0 (full) + Nominal_Range=2 (0_255) => 0x20", bt709FullRGBOutput)
	}
}
