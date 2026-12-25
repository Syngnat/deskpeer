//go:build windows

package media

import (
	"syscall"
	"unsafe"
)

type dxgiOutputDesc struct {
	DeviceName         [32]uint16
	DesktopCoordinates d3d11Rect
	AttachedToDesktop  int32
	Rotation           uint32
	Monitor            uintptr
}

type dxgiOutDuplPointerPosition struct {
	Position d3d11Point
	Visible  int32
}

type dxgiOutDuplFrameInfo struct {
	LastPresentTime           int64
	LastMouseUpdateTime       int64
	AccumulatedFrames         uint32
	RectsCoalesced            int32
	ProtectedContentMaskedOut int32
	PointerPosition           dxgiOutDuplPointerPosition
	TotalMetadataBufferSize   uint32
	PointerShapeBufferSize    uint32
}

type dxgiOutDuplMoveRect struct {
	SourcePoint     d3d11Point
	DestinationRect d3d11Rect
}

type dxgiOutDuplPointerShapeInfo struct {
	Type    uint32
	Width   uint32
	Height  uint32
	Pitch   uint32
	HotSpot d3d11Point
}

type d3d11Rational struct {
	Numerator   uint32
	Denominator uint32
}

type d3d11VideoProcessorContentDesc struct {
	InputFrameFormat uint32
	InputFrameRate   d3d11Rational
	InputWidth       uint32
	InputHeight      uint32
	OutputFrameRate  d3d11Rational
	OutputWidth      uint32
	OutputHeight     uint32
	Usage            uint32
}

type d3d11VideoProcessorInputViewDesc struct {
	FourCC        uint32
	ViewDimension uint32
	MipSlice      uint32
	ArraySlice    uint32
}

type d3d11VideoProcessorOutputViewDesc struct {
	ViewDimension   uint32
	MipSlice        uint32
	FirstArraySlice uint32
	ArraySize       uint32
}

type d3d11VideoProcessorStream struct {
	Enable                int32
	OutputIndex           uint32
	InputFrameOrField     uint32
	PastFrames            uint32
	FutureFrames          uint32
	_                     uint32
	PpPastSurfaces        uintptr
	PInputSurface         uintptr
	PpFutureSurfaces      uintptr
	PpPastSurfacesRight   uintptr
	PInputSurfaceRight    uintptr
	PpFutureSurfacesRight uintptr
}

func extractDXGIDirtyAndMoveRects(
	dupl *comObject,
	metaBuf *[]byte,
	totalMetaSize uint32,
	width, height int,
) []DirtyRect {
	if dupl == nil || dupl.vtbl == nil || totalMetaSize == 0 {
		return nil
	}
	if uint32(len(*metaBuf)) < totalMetaSize {
		*metaBuf = make([]byte, totalMetaSize)
	}
	buf := *metaBuf
	var out []DirtyRect

	var dirtyBytes uint32
	// IDXGIOutputDuplication::GetFrameDirtyRects is slot 9.
	hr, _, _ := syscall.SyscallN(
		dupl.vtbl[9],
		uintptr(unsafe.Pointer(dupl)),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&dirtyBytes)),
	)
	if hresultOK(hr) && dirtyBytes >= uint32(unsafe.Sizeof(d3d11Rect{})) {
		count := int(dirtyBytes / uint32(unsafe.Sizeof(d3d11Rect{})))
		rects := unsafe.Slice((*d3d11Rect)(unsafe.Pointer(&buf[0])), count)
		for _, r := range rects {
			if dr, ok := clampDirtyRect(r, width, height); ok {
				out = append(out, dr)
			}
		}
	}

	var moveBytes uint32
	// IDXGIOutputDuplication::GetFrameMoveRects is slot 10.
	hr, _, _ = syscall.SyscallN(
		dupl.vtbl[10],
		uintptr(unsafe.Pointer(dupl)),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&moveBytes)),
	)
	if hresultOK(hr) && moveBytes >= uint32(unsafe.Sizeof(dxgiOutDuplMoveRect{})) {
		count := int(moveBytes / uint32(unsafe.Sizeof(dxgiOutDuplMoveRect{})))
		moves := unsafe.Slice((*dxgiOutDuplMoveRect)(unsafe.Pointer(&buf[0])), count)
		for _, m := range moves {
			if dr, ok := clampDirtyRect(m.DestinationRect, width, height); ok {
				out = append(out, dr)
			}
		}
	}
	return out
}

func clampDirtyRect(r d3d11Rect, width, height int) (DirtyRect, bool) {
	x0 := max(int(r.Left), 0)
	y0 := max(int(r.Top), 0)
	x1 := min(int(r.Right), width)
	y1 := min(int(r.Bottom), height)
	if x1 <= x0 || y1 <= y0 {
		return DirtyRect{}, false
	}
	return DirtyRect{
		X:      int32(x0),
		Y:      int32(y0),
		Width:  int32(x1 - x0),
		Height: int32(y1 - y0),
	}, true
}

func convertPointerShapeToBGRA(info dxgiOutDuplPointerShapeInfo, shape []byte, dst []byte) (int, int, bool) {
	cw := int(info.Width)
	ch := int(info.Height)
	pitch := int(info.Pitch)
	if cw <= 0 || ch <= 0 || pitch <= 0 {
		return 0, 0, false
	}
	if info.Type == dxgiOutDuplPointerMonochrome {
		ch /= 2
		if ch <= 0 || (cw+7)/8 > pitch || len(shape) < ch*pitch*2 {
			return 0, 0, false
		}
		if len(dst) < cw*ch*4 {
			return 0, 0, false
		}
		xorOff := ch * pitch
		for y := 0; y < ch; y++ {
			for x := 0; x < cw; x++ {
				bIdx := x >> 3
				mask := byte(0x80 >> (uint(x) & 7))
				andBit := (shape[y*pitch+bIdx] & mask) != 0
				xorBit := (shape[xorOff+y*pitch+bIdx] & mask) != 0
				off := (y*cw + x) * 4
				if !andBit {
					if xorBit {
						dst[off], dst[off+1], dst[off+2], dst[off+3] = 255, 255, 255, 255
					} else {
						dst[off], dst[off+1], dst[off+2], dst[off+3] = 0, 0, 0, 255
					}
				} else if xorBit {
					// High-contrast neutral slate stays clearly visible on both
					// light (white IDE/browser) and dark backgrounds when
					// composited with straight alpha.
					dst[off], dst[off+1], dst[off+2], dst[off+3] = 96, 96, 96, 235
				} else {
					dst[off], dst[off+1], dst[off+2], dst[off+3] = 0, 0, 0, 0
				}
			}
		}
		return cw, ch, true
	}
	if pitch < cw*4 || len(shape) < ch*pitch || len(dst) < cw*ch*4 {
		return 0, 0, false
	}
	if info.Type == dxgiOutDuplPointerMaskedColor {
		for y := 0; y < ch; y++ {
			srcRow := shape[y*pitch : y*pitch+cw*4]
			dstRow := dst[y*cw*4 : (y+1)*cw*4]
			for x := 0; x < cw*4; x += 4 {
				b, g, r, mask := srcRow[x], srcRow[x+1], srcRow[x+2], srcRow[x+3]
				if mask == 0x00 {
					dstRow[x], dstRow[x+1], dstRow[x+2], dstRow[x+3] = b, g, r, 255
				} else if mask == 0xFF {
					if b == 0 && g == 0 && r == 0 {
						dstRow[x], dstRow[x+1], dstRow[x+2], dstRow[x+3] = 0, 0, 0, 0
					} else {
						// XOR-masked color pixel (e.g. I-beam cursor): render visible fallback.
						dstRow[x], dstRow[x+1], dstRow[x+2], dstRow[x+3] = b, g, r, 255
					}
				} else {
					dstRow[x], dstRow[x+1], dstRow[x+2], dstRow[x+3] = b, g, r, mask
				}
			}
		}
		return cw, ch, true
	}
	for y := 0; y < ch; y++ {
		copy(dst[y*cw*4:(y+1)*cw*4], shape[y*pitch:y*pitch+cw*4])
	}
	return cw, ch, true
}
