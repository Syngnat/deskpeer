//go:build darwin && cgo

package media

import "testing"

func TestDarwinDecodedSurfaceCPUPlanesDirectCopyIntoGoSlice(t *testing.T) {
	cases := []struct {
		name       string
		wantFmt    PixelFormat
		wantPlanes int
		wantP0Byte byte
		wantP1Byte byte
	}{
		{"444v", PixelFormatY444, 2, 0xA1, 0x5B},
		{"420v", PixelFormatNV12, 2, 0xA1, 0x5B},
		{"BGRA", PixelFormatBGRA, 1, 0x3C, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			surf := newDarwinTestSurfaceForTest(tc.wantFmt, 32, 16)
			if surf == nil {
				t.Fatalf("failed to create %s test surface", tc.name)
			}
			defer surf.Release()

			planes, strides, ok := surf.CPUPlanes()
			if !ok {
				t.Fatalf("CPUPlanes() failed for %s", tc.name)
			}
			if len(planes) != tc.wantPlanes || len(strides) != tc.wantPlanes {
				t.Fatalf("planes=%d strides=%d, want %d", len(planes), len(strides), tc.wantPlanes)
			}
			if planes[0][0] != tc.wantP0Byte {
				t.Fatalf("plane 0 byte 0 = 0x%x, want 0x%x", planes[0][0], tc.wantP0Byte)
			}
			if tc.wantPlanes > 1 && planes[1][0] != tc.wantP1Byte {
				t.Fatalf("plane 1 byte 0 = 0x%x, want 0x%x", planes[1][0], tc.wantP1Byte)
			}
		})
	}
}
