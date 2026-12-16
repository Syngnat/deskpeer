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

// copyYUV420PFromStaging unpacks a Direct3D 11 DXGI_FORMAT_NV12 staging texture
// directly into tightly packed planar YUV420P (I420: Y plane of w*h bytes, U
// plane of (w/2)*(h/2) bytes, V plane of (w/2)*(h/2) bytes). De-interleaving UV
// during the staging readback removes FFmpeg's single-threaded NV12->YUV420P
// swscale pass (~1.5-2.0 ms/frame CPU saved on 2K60/2K90 libsvtav1/libvpx-vp9).
func copyYUV420PFromStaging(dst, src []byte, pitch, w, h int) error {
	frameSize := nv12FrameByteSize(w, h)
	if frameSize <= 0 {
		return fmt.Errorf("invalid YUV420P dimensions %dx%d", w, h)
	}
	if pitch < w {
		return fmt.Errorf("NV12 staging pitch %d < width %d", pitch, w)
	}
	uvH := h / 2
	halfW := w / 2
	needSrc := pitch * (h + uvH)
	if len(src) < needSrc {
		return fmt.Errorf("NV12 staging buffer too small: %d < %d", len(src), needSrc)
	}
	if len(dst) < frameSize {
		return fmt.Errorf("YUV420P destination buffer too small: %d < %d", len(dst), frameSize)
	}
	ySize := w * h
	if pitch == w {
		copy(dst[:ySize], src[:ySize])
	} else {
		for y := 0; y < h; y++ {
			copy(dst[y*w:(y+1)*w], src[y*pitch:y*pitch+w])
		}
	}
	uvPlaneSize := halfW * uvH
	uDst := dst[ySize : ySize+uvPlaneSize]
	vDst := dst[ySize+uvPlaneSize : frameSize]
	uvSrcOff := h * pitch
	for y := 0; y < uvH; y++ {
		sRow := src[uvSrcOff+y*pitch : uvSrcOff+y*pitch+w]
		uRow := uDst[y*halfW : (y+1)*halfW]
		vRow := vDst[y*halfW : (y+1)*halfW]
		_ = sRow[w-1]
		_ = uRow[halfW-1]
		_ = vRow[halfW-1]
		x := 0
		for ; x+7 < halfW; x += 8 {
			sx := x << 1
			uRow[x] = sRow[sx]
			vRow[x] = sRow[sx+1]
			uRow[x+1] = sRow[sx+2]
			vRow[x+1] = sRow[sx+3]
			uRow[x+2] = sRow[sx+4]
			vRow[x+2] = sRow[sx+5]
			uRow[x+3] = sRow[sx+6]
			vRow[x+3] = sRow[sx+7]
			uRow[x+4] = sRow[sx+8]
			vRow[x+4] = sRow[sx+9]
			uRow[x+5] = sRow[sx+10]
			vRow[x+5] = sRow[sx+11]
			uRow[x+6] = sRow[sx+12]
			vRow[x+6] = sRow[sx+13]
			uRow[x+7] = sRow[sx+14]
			vRow[x+7] = sRow[sx+15]
		}
		for ; x < halfW; x++ {
			sx := x << 1
			uRow[x] = sRow[sx]
			vRow[x] = sRow[sx+1]
		}
	}
	return nil
}
