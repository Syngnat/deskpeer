//go:build windows

package media

import (
	"image"
	"testing"
	"unsafe"
)

func TestWindowsD3D11CursorCompositorStructABISizes(t *testing.T) {
	checks := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"d3d11CursorUVUniforms", unsafe.Sizeof(d3d11CursorUVUniforms{}), 16},
		{"d3d11CapBox", unsafe.Sizeof(d3d11CapBox{}), 24},
		{"d3d11CapBufferDesc", unsafe.Sizeof(d3d11CapBufferDesc{}), 24},
		{"d3d11CapSRVDescTex2D", unsafe.Sizeof(d3d11CapSRVDescTex2D{}), 24},
		{"d3d11CapRTBlendDesc", unsafe.Sizeof(d3d11CapRTBlendDesc{}), 32},
		{"d3d11CapBlendDesc", unsafe.Sizeof(d3d11CapBlendDesc{}), 264},
		{"d3d11CapRasterizerDesc", unsafe.Sizeof(d3d11CapRasterizerDesc{}), 40},
		{"d3d11CapSamplerDesc", unsafe.Sizeof(d3d11CapSamplerDesc{}), 52},
		{"d3d11CapViewport", unsafe.Sizeof(d3d11CapViewport{}), 24},
		{"d3d11Win32CursorInfo", unsafe.Sizeof(d3d11Win32CursorInfo{}), 24},
		{"d3d11Win32IconInfo", unsafe.Sizeof(d3d11Win32IconInfo{}), 32},
		{"d3d11Win32Bitmap", unsafe.Sizeof(d3d11Win32Bitmap{}), 32},
		{"d3d11Win32BitmapInfoHeader", unsafe.Sizeof(d3d11Win32BitmapInfoHeader{}), 40},
		{"d3d11Win32MonoBitmapInfo", unsafe.Sizeof(d3d11Win32MonoBitmapInfo{}), 48},
	}
	for _, tc := range checks {
		if tc.got != tc.want {
			t.Errorf("sizeof(%s) = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}

func TestD3D11CheckStaleDXGIPointerAndSyncFallbackSingleQueryAndDemotion(t *testing.T) {
	queries := 0
	cur := d3d11Win32CursorInfo{
		Flags:       win32CursorShowing,
		PtScreenPos: d3d11Point{X: 300, Y: 200},
	}
	s := &D3D11CaptureStream{
		srcBounds:       image.Rect(0, 0, 1920, 1080),
		srcWidth:        1920,
		srcHeight:       1080,
		hasFrame:        true,
		ptrVisible:      true,
		seenDXGIVisible: true,
		hasPointer:      true,
		cursorTex:       &comObject{},
		queryCursorFn: func() (d3d11Win32CursorInfo, bool) {
			queries++
			return cur, true
		},
	}

	// 1. First observation records baseline with a single GetCursorInfo call.
	demoted, fbChanged := s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
	if demoted || fbChanged || queries != 1 || !s.ptrVisible {
		t.Fatalf("baseline call = (demoted=%v fbChanged=%v queries=%d ptrVisible=%v), want (false false 1 true)", demoted, fbChanged, queries, s.ptrVisible)
	}

	// 2. Stationary cursor does not demote and still uses a single query.
	demoted, fbChanged = s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
	if demoted || fbChanged || queries != 2 || !s.ptrVisible {
		t.Fatalf("stationary call = (demoted=%v fbChanged=%v queries=%d ptrVisible=%v), want (false false 2 true)", demoted, fbChanged, queries, s.ptrVisible)
	}

	// 3. Moving off-monitor with CURSOR_SUPPRESSED demotes stale DXGI pointer in a
	// single GetCursorInfo call (no duplicate syscall) and clears ptrVisible/hasPointer
	// so the caller emits a clean frame erasing the ghost cursor.
	cur = d3d11Win32CursorInfo{
		Flags:       win32CursorSuppressed,
		PtScreenPos: d3d11Point{X: 2500, Y: 200},
	}
	demoted, fbChanged = s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
	if !demoted || fbChanged || queries != 3 || s.ptrVisible || s.seenDXGIVisible || s.hasPointer {
		t.Fatalf("demote call = (demoted=%v fbChanged=%v queries=%d ptrVis=%v seen=%v hasPtr=%v), want (true false 3 false false false)", demoted, fbChanged, queries, s.ptrVisible, s.seenDXGIVisible, s.hasPointer)
	}
}
