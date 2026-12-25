//go:build windows

package display

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

func (p *windowsPresenter) presentBGRALocked(pixels []byte, stride, w, h int) error {
	if err := p.ensureUploadTexLocked(dxgiFormatBGRA8UNorm, w, h); err != nil {
		return err
	}
	// ID3D11DeviceContext::UpdateSubresource is slot 48.
	_, _, _ = syscall.SyscallN(
		p.devCtx.vtbl[48],
		uintptr(unsafe.Pointer(p.devCtx)),
		uintptr(unsafe.Pointer(p.uploadTex)),
		0, 0,
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(uint32(stride)),
		uintptr(uint32(stride*h)),
	)
	return p.presentTextureLocked(uintptr(unsafe.Pointer(p.uploadTex)), w, h)
}

func (p *windowsPresenter) presentRGBALocked(pixels []byte, stride, w, h int) error {
	if err := validateBGRAFrame(pixels, stride, w, h); err != nil {
		return fmt.Errorf("invalid RGBA frame: %w", err)
	}
	need := w * h * 4
	if cap(p.rgbaScratch) < need {
		p.rgbaScratch = make([]byte, need)
	}
	buf := p.rgbaScratch[:need]
	for y := 0; y < h; y++ {
		srcRow := pixels[y*stride : y*stride+w*4]
		dstRow := buf[y*w*4 : (y+1)*w*4]
		for x := 0; x < w*4; x += 4 {
			dstRow[x+0] = srcRow[x+2]
			dstRow[x+1] = srcRow[x+1]
			dstRow[x+2] = srcRow[x+0]
			dstRow[x+3] = srcRow[x+3]
		}
	}
	return p.presentBGRALocked(buf, w*4, w, h)
}

func (p *windowsPresenter) presentAYUVCPULocked(pixels []byte, stride, w, h int, fullRange, bt601 bool) error {
	if err := validateBGRAFrame(pixels, stride, w, h); err != nil {
		return fmt.Errorf("invalid AYUV frame: %w", err)
	}
	if err := p.ensureUploadTexLocked(dxgiFormatAYUV, w, h); err != nil {
		return err
	}
	_, _, _ = syscall.SyscallN(
		p.devCtx.vtbl[48],
		uintptr(unsafe.Pointer(p.devCtx)),
		uintptr(unsafe.Pointer(p.uploadTex)),
		0, 0,
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(uint32(stride)),
		uintptr(uint32(stride*h)),
	)
	return p.presentTextureWithColorLocked(uintptr(unsafe.Pointer(p.uploadTex)), w, h, fullRange, bt601)
}

func (p *windowsPresenter) presentY444CPULocked(yPlane []byte, yStride int, uPlane []byte, uStride int, vPlane []byte, vStride int, w, h int, fullRange, bt601 bool) error {
	if w <= 0 || h <= 0 || yStride < w || uStride < w || vStride < w {
		return fmt.Errorf("invalid Y444 dimensions/strides")
	}
	if len(yPlane) < (h-1)*yStride+w || len(uPlane) < (h-1)*uStride+w || len(vPlane) < (h-1)*vStride+w {
		return fmt.Errorf("Y444 plane buffer too small")
	}
	need := w * h * 4
	if cap(p.rgbaScratch) < need {
		p.rgbaScratch = make([]byte, need)
	}
	buf := p.rgbaScratch[:need]
	for y := 0; y < h; y++ {
		yr := yPlane[y*yStride : y*yStride+w]
		ur := uPlane[y*uStride : y*uStride+w]
		vr := vPlane[y*vStride : y*vStride+w]
		dstRow := buf[y*w*4 : (y+1)*w*4]
		for x := 0; x < w; x++ {
			off := x * 4
			dstRow[off+0] = vr[x]
			dstRow[off+1] = ur[x]
			dstRow[off+2] = yr[x]
			dstRow[off+3] = 255
		}
	}
	return p.presentAYUVCPULocked(buf, w*4, w, h, fullRange, bt601)
}

func (p *windowsPresenter) presentNV12CPULocked(yPlane []byte, yStride int, uvPlane []byte, uvStride int, w, h int, fullRange, bt601 bool) error {
	if w <= 0 || h <= 0 || yStride < w || uvStride < w {
		return fmt.Errorf("invalid NV12 dimensions/strides")
	}
	uvH := (h + 1) / 2
	if len(yPlane) < (h-1)*yStride+w || (uvH > 0 && len(uvPlane) < (uvH-1)*uvStride+w) {
		return fmt.Errorf("NV12 plane buffer too small")
	}
	if err := p.ensureNV12TexturesLocked(w, h); err != nil {
		return err
	}
	if err := p.writeNV12StagingLocked(yPlane, yStride, uvPlane, uvStride, w, h, uvH); err != nil {
		return err
	}
	// ID3D11DeviceContext::CopyResource is slot 47.
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[47], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(p.uploadTex)), uintptr(unsafe.Pointer(p.nv12StgTex)))
	return p.presentTextureWithColorLocked(uintptr(unsafe.Pointer(p.uploadTex)), w, h, fullRange, bt601)
}

func (p *windowsPresenter) writeNV12StagingLocked(yPlane []byte, yStride int, uvPlane []byte, uvStride int, w, h, uvH int) error {
	var mapped d3d11MappedSubresource
	// ID3D11DeviceContext::Map is slot 14; Unmap is slot 15.
	hr, _, _ := syscall.SyscallN(p.devCtx.vtbl[14], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(p.nv12StgTex)), 0, d3d11MapWrite, 0, uintptr(unsafe.Pointer(&mapped)))
	if !hresultOK(hr) {
		return fmt.Errorf("NV12 staging Map failed: 0x%08x", uint32(hr))
	}
	defer syscall.SyscallN(p.devCtx.vtbl[15], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(p.nv12StgTex)), 0)
	if mapped.PData == nil {
		return fmt.Errorf("NV12 staging Map returned nil data")
	}
	pitch := int(mapped.RowPitch)
	if pitch < w {
		return fmt.Errorf("NV12 staging RowPitch %d < width %d", pitch, w)
	}
	dst := unsafe.Slice((*byte)(mapped.PData), pitch*(h+uvH))
	for y := 0; y < h; y++ {
		copy(dst[y*pitch:y*pitch+w], yPlane[y*yStride:y*yStride+w])
	}
	for y := 0; y < uvH; y++ {
		off := (h + y) * pitch
		copy(dst[off:off+w], uvPlane[y*uvStride:y*uvStride+w])
	}
	return nil
}

func (p *windowsPresenter) presentTextureLocked(srcTexPtr uintptr, srcW, srcH int) error {
	return p.presentTextureWithColorLocked(srcTexPtr, srcW, srcH, false, false)
}

func (p *windowsPresenter) presentTextureWithColorLocked(srcTexPtr uintptr, srcW, srcH int, fullRange, bt601 bool) error {
	if p.swapChain == nil || p.device == nil || p.devCtx == nil {
		return ErrPresenterNotInitialized
	}
	var backBuf *comObject
	// IDXGISwapChain::GetBuffer is slot 9.
	hr, _, _ := syscall.SyscallN(p.swapChain.vtbl[9], uintptr(unsafe.Pointer(p.swapChain)), 0, uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&backBuf)))
	if !hresultOK(hr) || backBuf == nil {
		return fmt.Errorf("IDXGISwapChain::GetBuffer failed: 0x%08x", uint32(hr))
	}
	defer comRelease(backBuf)

	var srcDesc d3d11Texture2DDesc
	if fnGetDesc, ok := readCOMSlot(srcTexPtr, 10); ok {
		_, _, _ = syscall.SyscallN(fnGetDesc, srcTexPtr, uintptr(unsafe.Pointer(&srcDesc)))
	}

	srcRect, dstRect := computeBlitRects(srcW, srcH, p.bufW, p.bufH, p.vp.Mode, p.vp.PanX, p.vp.PanY)
	if srcDesc.Format == dxgiFormatBGRA8UNorm && srcRect.W == dstRect.W && srcRect.H == dstRect.H {
		if dstRect.W < p.bufW || dstRect.H < p.bufH {
			p.clearBackBufferBlackLocked(backBuf)
		}
		box := d3d11Box{
			Left: uint32(srcRect.X), Top: uint32(srcRect.Y), Front: 0,
			Right: uint32(srcRect.X + srcRect.W), Bottom: uint32(srcRect.Y + srcRect.H), Back: 1,
		}
		// ID3D11DeviceContext::CopySubresourceRegion is slot 46.
		_, _, _ = syscall.SyscallN(
			p.devCtx.vtbl[46],
			uintptr(unsafe.Pointer(p.devCtx)),
			uintptr(unsafe.Pointer(backBuf)), 0,
			uintptr(uint32(dstRect.X)), uintptr(uint32(dstRect.Y)), 0,
			srcTexPtr, 0,
			uintptr(unsafe.Pointer(&box)),
		)
	} else if err := p.shaderBlitLocked(srcTexPtr, backBuf, srcDesc, srcW, srcH, srcRect, dstRect, fullRange, bt601); err != nil {
		// Log unexpected shader fallback on NV12/BGRA/RGBA (AYUV intentionally uses VideoProcessorBlt).
		if srcDesc.Format == dxgiFormatNV12 || srcDesc.Format == dxgiFormatBGRA8UNorm || srcDesc.Format == dxgiFormatRGBA8UNorm {
			p.recordShaderFallbackLocked(err)
		}
		// Fallback to VideoProcessorBlt (used for AYUV 4:4:4 or if D3DCompile is unavailable).
		texW := max(int(srcDesc.Width), srcW)
		texH := max(int(srcDesc.Height), srcH)
		if vpErr := p.videoProcessorBlitLocked(srcTexPtr, backBuf, srcDesc.Format, texW, texH, srcRect, dstRect, fullRange, bt601); vpErr != nil {
			return fmt.Errorf("shader (%v) + videoProcessor (%w)", err, vpErr)
		}
	}
	return p.presentSwapChainLocked()
}

func (p *windowsPresenter) clearBackBufferBlackLocked(backBuf *comObject) {
	var rtv *comObject
	hr, _, _ := syscall.SyscallN(p.device.vtbl[9], uintptr(unsafe.Pointer(p.device)), uintptr(unsafe.Pointer(backBuf)), 0, uintptr(unsafe.Pointer(&rtv)))
	if !hresultOK(hr) || rtv == nil {
		return
	}
	defer comRelease(rtv)
	black := [4]float32{0, 0, 0, 1}
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[50], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(rtv)), uintptr(unsafe.Pointer(&black[0])))
}

func (p *windowsPresenter) videoProcessorBlitLocked(srcTexPtr uintptr, backBuf *comObject, srcFmt uint32, srcW, srcH int, srcRect, dstRect rectI, fullRange, bt601 bool) error {
	if err := p.ensureVideoProcessorLocked(srcW, srcH, p.bufW, p.bufH); err != nil {
		return err
	}
	inDesc := d3d11VideoProcessorInputViewDesc{ViewDimension: 1}
	var inView *comObject
	hr, _, _ := syscall.SyscallN(p.videoDev.vtbl[8], uintptr(unsafe.Pointer(p.videoDev)), srcTexPtr, uintptr(unsafe.Pointer(p.vpEnum)), uintptr(unsafe.Pointer(&inDesc)), uintptr(unsafe.Pointer(&inView)))
	if !hresultOK(hr) || inView == nil {
		return fmt.Errorf("CreateVideoProcessorInputView failed: 0x%08x", uint32(hr))
	}
	defer comRelease(inView)

	outDesc := d3d11VideoProcessorOutputViewDesc{ViewDimension: 1}
	var outView *comObject
	hr, _, _ = syscall.SyscallN(p.videoDev.vtbl[9], uintptr(unsafe.Pointer(p.videoDev)), uintptr(unsafe.Pointer(backBuf)), uintptr(unsafe.Pointer(p.vpEnum)), uintptr(unsafe.Pointer(&outDesc)), uintptr(unsafe.Pointer(&outView)))
	if !hresultOK(hr) || outView == nil {
		return fmt.Errorf("CreateVideoProcessorOutputView failed: 0x%08x", uint32(hr))
	}
	defer comRelease(outView)

	targetRect := d3d11Rect{Left: 0, Top: 0, Right: int32(p.bufW), Bottom: int32(p.bufH)}
	sRect := d3d11Rect{Left: int32(srcRect.X), Top: int32(srcRect.Y), Right: int32(srcRect.X + srcRect.W), Bottom: int32(srcRect.Y + srcRect.H)}
	dRect := d3d11Rect{Left: int32(dstRect.X), Top: int32(dstRect.Y), Right: int32(dstRect.X + dstRect.W), Bottom: int32(dstRect.Y + dstRect.H)}
	bgBlack := [4]float32{0, 0, 0, 1}

	// Color spaces: the decoded NV12/AYUV frames are BT.709 limited-range (what
	// the host encoders emit); the swapchain back buffer is full-range RGB.
	// Without these, the VideoProcessor defaults to BT.601 and the whole
	// picture renders grey/dark (2026-12-12 field report: AV1/HEVC/H.264 grey,
	// VP9/VP8 fine because they took the CPU path with correct metadata).
	// ID3D11VideoContext vtable slots (stable d3d11.h ABI): [13]=VideoProcessorSetOutputTargetRect,
	// [14]=VideoProcessorSetOutputBackgroundColor, [30]=VideoProcessorSetStreamSourceRect,
	// [31]=VideoProcessorSetStreamDestRect, [53]=VideoProcessorBlt,
	// [15]=VideoProcessorSetOutputColorSpace, [28]=VideoProcessorSetStreamColorSpace.
	// Order matters: configure the output/stream rects FIRST, then the color spaces —
	// calling SetStreamColorSpace(Enable=1) before the stream has a source rect makes some
	// drivers access-violate (2026-12-12 field report: AV1 zero-copy blit crashed on Windows
	// only when the native presenter was visible, i.e. exactly this path).
	_, _, _ = syscall.SyscallN(p.videoCtx.vtbl[13], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), 1, uintptr(unsafe.Pointer(&targetRect)))
	_, _, _ = syscall.SyscallN(p.videoCtx.vtbl[14], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), 0, uintptr(unsafe.Pointer(&bgBlack[0])))
	_, _, _ = syscall.SyscallN(p.videoCtx.vtbl[30], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), 0, 1, uintptr(unsafe.Pointer(&sRect)))
	_, _, _ = syscall.SyscallN(p.videoCtx.vtbl[31], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), 0, 1, uintptr(unsafe.Pointer(&dRect)))
	// Disable driver auto-processing (noise reduction / edge softening) on desktop text:
	// void VideoProcessorSetStreamAutoProcessingMode(ID3D11VideoProcessor*, UINT StreamIndex, BOOL Enable) [vtbl 37].
	if p.videoCtx.vtbl[37] != 0 {
		_, _, _ = syscall.SyscallN(p.videoCtx.vtbl[37], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), 0, 0)
	}

	// Color spaces: decoded NV12/AYUV frames are BT.709 limited-range while the
	// swapchain back buffer (and BGRA upload textures) are full-range RGB.
	// Guard the slots before invoking the void COM methods:
	//   void VideoProcessorSetStreamColorSpace(ID3D11VideoProcessor*, UINT StreamIndex, const D3D11_VIDEO_PROCESSOR_COLOR_SPACE*) [vtbl 28]
	//   void VideoProcessorSetOutputColorSpace(ID3D11VideoProcessor*, const D3D11_VIDEO_PROCESSOR_COLOR_SPACE*) [vtbl 15]
	// Neither method takes a BOOL Enable argument nor returns an HRESULT —
	// passing Enable=1 previously passed address 0x1 as pColorSpace (AV crash)
	// and checked uninitialized RAX as HRESULT (spurious blit failure / 0 fps).
	if p.videoCtx == nil || p.videoCtx.vtbl == nil || p.videoCtx.vtbl[28] == 0 || p.videoCtx.vtbl[15] == 0 || p.vproc == nil {
		return fmt.Errorf("video context/processor not ready for color space setup")
	}
	inSpace := d3d11VideoProcessorColorSpace{Usage: bt709LimitedYCbCrInput}
	if srcFmt == dxgiFormatBGRA8UNorm || srcFmt == dxgiFormatRGBA8UNorm {
		inSpace.Usage = bt709FullRGBOutput
	} else if fullRange || bt601 {
		var matrixBit uint32 = 1 << 2 // BT.709
		if bt601 {
			matrixBit = 0 // BT.601
		}
		var rangeBits uint32 = 1 << 4 // 16_235 limited
		if fullRange {
			rangeBits = 2 << 4 // 0_255 full
		}
		inSpace.Usage = matrixBit | rangeBits
	}
	_, _, _ = syscall.SyscallN(p.videoCtx.vtbl[28], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), 0, uintptr(unsafe.Pointer(&inSpace)))
	outSpace := d3d11VideoProcessorColorSpace{Usage: bt709FullRGBOutput}
	_, _, _ = syscall.SyscallN(p.videoCtx.vtbl[15], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), uintptr(unsafe.Pointer(&outSpace)))

	stream := d3d11VideoProcessorStream{Enable: 1, PInputSurface: uintptr(unsafe.Pointer(inView))}
	hr, _, _ = syscall.SyscallN(p.videoCtx.vtbl[53], uintptr(unsafe.Pointer(p.videoCtx)), uintptr(unsafe.Pointer(p.vproc)), uintptr(unsafe.Pointer(outView)), 0, 1, uintptr(unsafe.Pointer(&stream)))
	if !hresultOK(hr) {
		return fmt.Errorf("VideoProcessorBlt failed: 0x%08x", uint32(hr))
	}
	return nil
}

func windowsPresentSyncParams(vrr, tearingSupported bool) (syncInterval, flags uint32) {
	if vrr && tearingSupported {
		return 0, dxgiPresentAllowTearing
	}
	// PresentSurface runs inside MyGo's UI Draw callback whose parent window
	// already paces on display VSync. Calling Present(1, 0) here would block
	// the UI thread on a second serial VSync and cut 120 fps to 60–90 fps;
	// Flip-Discard Present(0, 0) hands the latest frame to DWM non-blockingly
	// without tearing.
	return 0, 0
}

func (p *windowsPresenter) presentSwapChainLocked() error {
	syncInterval, flags := windowsPresentSyncParams(p.vrr, p.tearingSupported)
	start := time.Now()
	hr, _, _ := syscall.SyscallN(
		p.swapChain.vtbl[8],
		uintptr(unsafe.Pointer(p.swapChain)),
		uintptr(syncInterval),
		uintptr(flags),
	)
	p.recordSlowLocked("Present", time.Since(start))
	if !hresultOK(hr) {
		err := fmt.Errorf("IDXGISwapChain::Present(sync=%d,flags=0x%x) failed: 0x%08x", syncInterval, flags, uint32(hr))
		p.recordErrLocked("Present", err)
		return err
	}
	needFlush := !p.visible || p.pendingPos || (p.dcomp != nil && (p.dcomp.needsCommit || !p.dcomp.contentAttached))
	if needFlush && p.devCtx != nil && p.devCtx.vtbl != nil && p.devCtx.vtbl[111] != 0 {
		// ID3D11DeviceContext::Flush is slot 111: push primed/resized blit
		// commands to the GPU before DirectComposition commits or SetPos runs.
		_, _, _ = syscall.SyscallN(p.devCtx.vtbl[111], uintptr(unsafe.Pointer(p.devCtx)))
	}
	if p.dcomp != nil && p.visible {
		var err error
		if !p.dcomp.contentAttached {
			err = p.dcomp.setContentVisible(p.swapChain, true)
		} else {
			err = p.dcomp.commitIfNeeded()
		}
		if err != nil {
			p.recordErrLocked("DCompCommit", err)
		}
	}
	return nil
}

// d3d11UploadTextureBindFlagsOrder returns the ordered BindFlags used for the
// CPU upload texture. VideoProcessorBlt needs D3D11_BIND_RENDER_TARGET for its
// input view; SHADER_RESOURCE is optional and not accepted by AYUV on most
// drivers. The trailing 0 keeps a best-effort path for drivers that refuse a
// render-target NV12/AYUV texture.
func d3d11UploadTextureBindFlagsOrder(fmtCode uint32) []uint32 {
	switch fmtCode {
	case dxgiFormatAYUV:
		return []uint32{d3d11BindRenderTarget, 0}
	case dxgiFormatNV12:
		return []uint32{d3d11BindRenderTarget | d3d11BindShaderRes, d3d11BindRenderTarget, 0}
	default:
		return []uint32{d3d11BindRenderTarget | d3d11BindShaderRes, d3d11BindRenderTarget, 0}
	}
}

func (p *windowsPresenter) ensureUploadTexLocked(fmtCode uint32, w, h int) error {
	if p.device == nil || p.devCtx == nil {
		return ErrPresenterNotInitialized
	}
	if p.uploadTex != nil && p.uploadFmt == fmtCode && p.uploadW == w && p.uploadH == h {
		return nil
	}
	comRelease(p.uploadTex)
	p.uploadTex = nil
	// ID3D11VideoDevice::CreateVideoProcessorInputView requires the texture to be
	// created with D3D11_BIND_RENDER_TARGET; SHADER_RESOURCE alone makes the
	// VideoProcessorBlt fail with E_INVALIDARG (used for AYUV/NV12 and for BGRA
	// when scaling or panning is needed). AYUV rejects SHADER_RESOURCE on most
	// drivers, planar NV12 render targets are refused by some drivers, so keep
	// an ordered fallback instead of dropping RENDER_TARGET entirely.
	bindAttempts := d3d11UploadTextureBindFlagsOrder(fmtCode)
	var tex *comObject
	var lastHR uintptr
	for _, bindFlags := range bindAttempts {
		desc := d3d11Texture2DDesc{
			Width: uint32(w), Height: uint32(h), MipLevels: 1, ArraySize: 1,
			Format: fmtCode, SampleDesc: dxgiSampleDesc{Count: 1},
			Usage: d3d11UsageDefault, BindFlags: bindFlags,
		}
		hr, _, _ := syscall.SyscallN(p.device.vtbl[5], uintptr(unsafe.Pointer(p.device)), uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&tex)))
		if hresultOK(hr) && tex != nil {
			break
		}
		lastHR = hr
		comRelease(tex)
		tex = nil
	}
	if tex == nil {
		return fmt.Errorf("CreateTexture2D upload failed: 0x%08x", uint32(lastHR))
	}
	p.uploadTex = tex
	p.uploadFmt = fmtCode
	p.uploadW = w
	p.uploadH = h
	return nil
}

func (p *windowsPresenter) ensureNV12TexturesLocked(w, h int) error {
	if err := p.ensureUploadTexLocked(dxgiFormatNV12, w, h); err != nil {
		return err
	}
	if p.nv12StgTex != nil && p.nv12StgW == w && p.nv12StgH == h {
		return nil
	}
	comRelease(p.nv12StgTex)
	p.nv12StgTex = nil
	desc := d3d11Texture2DDesc{
		Width: uint32(w), Height: uint32(h), MipLevels: 1, ArraySize: 1,
		Format: dxgiFormatNV12, SampleDesc: dxgiSampleDesc{Count: 1},
		Usage: d3d11UsageStaging, CPUAccessFlags: d3d11CPUAccessWrite,
	}
	var tex *comObject
	hr, _, _ := syscall.SyscallN(p.device.vtbl[5], uintptr(unsafe.Pointer(p.device)), uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&tex)))
	if !hresultOK(hr) || tex == nil {
		return fmt.Errorf("CreateTexture2D staging failed: 0x%08x", uint32(hr))
	}
	p.nv12StgTex = tex
	p.nv12StgW = w
	p.nv12StgH = h
	return nil
}

func (p *windowsPresenter) ensureVideoProcessorLocked(inW, inH, outW, outH int) error {
	if p.device == nil || p.devCtx == nil {
		return ErrPresenterNotInitialized
	}
	if p.videoDev == nil {
		vd, hr := comQueryInterface(p.device, &iidID3D11VideoDevice)
		if !hresultOK(hr) || vd == nil {
			return fmt.Errorf("QueryInterface(ID3D11VideoDevice) failed: 0x%08x", uint32(hr))
		}
		vc, hr2 := comQueryInterface(p.devCtx, &iidID3D11VideoCtx)
		if !hresultOK(hr2) || vc == nil {
			comRelease(vd)
			return fmt.Errorf("QueryInterface(ID3D11VideoContext) failed: 0x%08x", uint32(hr2))
		}
		p.videoDev = vd
		p.videoCtx = vc
	}
	if p.vproc != nil && p.vpEnum != nil && p.vpInW == inW && p.vpInH == inH && p.vpOutW == outW && p.vpOutH == outH {
		return nil
	}
	comRelease(p.vproc)
	p.vproc = nil
	comRelease(p.vpEnum)
	p.vpEnum = nil
	content := d3d11VideoProcessorContentDesc{
		InputFrameRate:  d3d11Rational{Numerator: 60, Denominator: 1},
		InputWidth:      uint32(inW),
		InputHeight:     uint32(inH),
		OutputFrameRate: d3d11Rational{Numerator: 60, Denominator: 1},
		OutputWidth:     uint32(outW),
		OutputHeight:    uint32(outH),
		Usage:           1,
	}
	hr, _, _ := syscall.SyscallN(p.videoDev.vtbl[10], uintptr(unsafe.Pointer(p.videoDev)), uintptr(unsafe.Pointer(&content)), uintptr(unsafe.Pointer(&p.vpEnum)))
	if !hresultOK(hr) || p.vpEnum == nil {
		return fmt.Errorf("CreateVideoProcessorEnumerator failed: 0x%08x", uint32(hr))
	}
	hr, _, _ = syscall.SyscallN(p.videoDev.vtbl[4], uintptr(unsafe.Pointer(p.videoDev)), uintptr(unsafe.Pointer(p.vpEnum)), 0, uintptr(unsafe.Pointer(&p.vproc)))
	if !hresultOK(hr) || p.vproc == nil {
		comRelease(p.vpEnum)
		p.vpEnum = nil
		return fmt.Errorf("CreateVideoProcessor failed: 0x%08x", uint32(hr))
	}
	p.vpInW = inW
	p.vpInH = inH
	p.vpOutW = outW
	p.vpOutH = outH
	return nil
}

func (p *windowsPresenter) releaseDeviceResourcesLocked() {
	p.initialized = false
	p.shader.release()
	comRelease(p.nv12StgTex)
	p.nv12StgTex = nil
	comRelease(p.uploadTex)
	p.uploadTex = nil
	comRelease(p.vproc)
	p.vproc = nil
	comRelease(p.vpEnum)
	p.vpEnum = nil
	comRelease(p.videoCtx)
	p.videoCtx = nil
	comRelease(p.videoDev)
	p.videoDev = nil
	if p.dcomp != nil {
		p.dcomp.release()
		p.dcomp = nil
	}
	comRelease(p.swapChain)
	p.swapChain = nil
	comRelease(p.factory2)
	p.factory2 = nil
	comRelease(p.devCtx)
	p.devCtx = nil
	comRelease(p.device)
	p.device = nil
	p.clearDevLockerLocked()
}
