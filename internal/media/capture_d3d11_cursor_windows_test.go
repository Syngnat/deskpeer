//go:build windows

package media

import (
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
