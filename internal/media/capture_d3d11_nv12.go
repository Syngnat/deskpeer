package media

import "fmt"

// nv12FrameByteSize returns the tightly packed NV12 byte size for an even w x h frame.
func nv12FrameByteSize(w, h int) int {
	if w <= 0 || h <= 0 || (w&1) != 0 || (h&1) != 0 {
		return 0
	}
	return w * h * 3 / 2
}

// copyNV12FromStaging unpacks a Direct3D 11 DXGI_FORMAT_NV12 staging texture
// (Y plane of h rows followed immediately at h*pitch by UV plane of h/2 rows,
// each with stride pitch) into tightly packed NV12 dst (w*h + w*h/2 bytes).
func copyNV12FromStaging(dst, src []byte, pitch, w, h int) error {
	frameSize := nv12FrameByteSize(w, h)
	if frameSize <= 0 {
		return fmt.Errorf("invalid NV12 dimensions %dx%d", w, h)
	}
	if pitch < w {
		return fmt.Errorf("NV12 staging pitch %d < width %d", pitch, w)
	}
	uvH := h / 2
	needSrc := pitch * (h + uvH)
	if len(src) < needSrc {
		return fmt.Errorf("NV12 staging buffer too small: %d < %d", len(src), needSrc)
	}
	if len(dst) < frameSize {
		return fmt.Errorf("NV12 destination buffer too small: %d < %d", len(dst), frameSize)
	}
	if pitch == w {
		copy(dst[:frameSize], src[:frameSize])
		return nil
	}
	ySize := w * h
	for y := 0; y < h; y++ {
		copy(dst[y*w:(y+1)*w], src[y*pitch:y*pitch+w])
	}
	uvSrcOff := h * pitch
	for y := 0; y < uvH; y++ {
		copy(dst[ySize+y*w:ySize+(y+1)*w], src[uvSrcOff+y*pitch:uvSrcOff+y*pitch+w])
	}
	return nil
}
