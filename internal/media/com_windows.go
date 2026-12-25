//go:build windows

package media

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	d3dDriverTypeUnknown  uintptr = 0
	d3dDriverTypeHardware uintptr = 1
	d3d11SDKVersion       uintptr = 7

	d3d11UsageDefault     uint32  = 0
	d3d11UsageStaging     uint32  = 3
	d3d11BindShaderRes    uint32  = 0x8
	d3d11BindRenderTarget uint32  = 0x20
	d3d11CPUAccessRead    uint32  = 0x20000
	d3d11CPUAccessWrite   uint32  = 0x10000
	d3d11MapRead          uintptr = 1
	d3d11MapWrite         uintptr = 2
	d3d11MapWriteDiscard  uintptr = 4

	dxgiFormatBGRA8UNorm     uint32 = 87
	dxgiFormatBGRA8UNormSRGB uint32 = 91
	dxgiFormatNV12           uint32 = 103
	dxgiFormatAYUV           uint32 = 100

	dxgiErrInvalidCall         uint32 = 0x887A0001
	dxgiErrMoreData            uint32 = 0x887A0003
	dxgiErrNotAvailable        uint32 = 0x887A0022
	dxgiErrWaitTimeout         uint32 = 0x887A0027
	dxgiErrAccessLost          uint32 = 0x887A0026
	dxgiErrSessionDisconnected uint32 = 0x887A0028
	winErrAccessDenied         uint32 = 0x80070005

	dxgiOutDuplPointerMonochrome  uint32 = 1
	dxgiOutDuplPointerColor       uint32 = 2
	dxgiOutDuplPointerMaskedColor uint32 = 4

	dxgiUOIDesktopName uintptr = 2
)

var (
	modD3D11                = windows.NewLazySystemDLL("d3d11.dll")
	procD3D11CreateDevice   = modD3D11.NewProc("D3D11CreateDevice")
	modDXGI                 = windows.NewLazySystemDLL("dxgi.dll")
	procCreateDXGIFactory1  = modDXGI.NewProc("CreateDXGIFactory1")
	modUser32               = windows.NewLazySystemDLL("user32.dll")
	procGetThreadDesktop    = modUser32.NewProc("GetThreadDesktop")
	procOpenInputDesktop    = modUser32.NewProc("OpenInputDesktop")
	procSetThreadDesktop    = modUser32.NewProc("SetThreadDesktop")
	procCloseDesktop        = modUser32.NewProc("CloseDesktop")
	procGetUserObjInfoW     = modUser32.NewProc("GetUserObjectInformationW")
	procGetDC               = modUser32.NewProc("GetDC")
	procReleaseDC           = modUser32.NewProc("ReleaseDC")
	procEnumDisplayMonitors = modUser32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW     = modUser32.NewProc("GetMonitorInfoW")
	modGDI32                = windows.NewLazySystemDLL("gdi32.dll")
	procCreateDCW           = modGDI32.NewProc("CreateDCW")
	procDeleteDC            = modGDI32.NewProc("DeleteDC")
	procGetDeviceCaps       = modGDI32.NewProc("GetDeviceCaps")
	modShcore               = windows.NewLazySystemDLL("shcore.dll")
	procGetDpiForMonitor    = modShcore.NewProc("GetDpiForMonitor")

	iidIDXGIFactory1     = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIDevice       = windows.GUID{Data1: 0x54ec77fa, Data2: 0x1377, Data3: 0x44e6, Data4: [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}
	iidIDXGIOutput1      = windows.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidID3D11Texture2D   = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
	iidID3D11Multithread = windows.GUID{Data1: 0x9b7e4e00, Data2: 0x342c, Data3: 0x4106, Data4: [8]byte{0xa1, 0x9f, 0x4f, 0x27, 0x04, 0xf6, 0x89, 0xf0}}
	iidID3D11VideoDevice = windows.GUID{Data1: 0x10ec4d5b, Data2: 0x975a, Data3: 0x4689, Data4: [8]byte{0xb9, 0xe4, 0xd0, 0xaa, 0xc3, 0x0f, 0xe3, 0x33}}
	iidID3D11VideoCtx    = windows.GUID{Data1: 0x61f21c45, Data2: 0x3c0e, Data3: 0x4a74, Data4: [8]byte{0x9c, 0xea, 0x67, 0x10, 0x0d, 0x9a, 0xd5, 0xe4}}
	iidID3D11VideoCtx1   = windows.GUID{Data1: 0xa7f026da, Data2: 0xa5f8, Data3: 0x4487, Data4: [8]byte{0xa5, 0x64, 0x15, 0xe3, 0x43, 0x57, 0x65, 0x1e}}
)

type comObject struct {
	vtbl *[128]uintptr
}

type dxgiSampleDesc struct {
	Count   uint32
	Quality uint32
}

type d3d11Texture2DDesc struct {
	Width          uint32
	Height         uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleDesc     dxgiSampleDesc
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

type d3d11MappedSubresource struct {
	PData      unsafe.Pointer
	RowPitch   uint32
	DepthPitch uint32
}

type d3d11Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type d3d11Point struct {
	X int32
	Y int32
}

type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorID              uint32
	DeviceID              uint32
	SubSysID              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	AdapterLuidLow        uint32
	AdapterLuidHigh       int32
	Flags                 uint32
}

func hresultOK(hr uintptr) bool {
	return int32(hr) >= 0
}

func comQueryInterface(obj *comObject, iid *windows.GUID) (*comObject, uintptr) {
	if obj == nil || obj.vtbl == nil || iid == nil {
		return nil, 0x80004003
	}
	var out *comObject
	hr, _, _ := syscall.SyscallN(obj.vtbl[0], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

func comAddRef(obj *comObject) {
	if obj != nil && obj.vtbl != nil {
		_, _, _ = syscall.SyscallN(obj.vtbl[1], uintptr(unsafe.Pointer(obj)))
	}
}

func comRelease(obj *comObject) {
	if obj != nil && obj.vtbl != nil {
		_, _, _ = syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	}
}

func createD3D11Device(adapter *comObject) (*comObject, *comObject, error) {
	if err := procD3D11CreateDevice.Find(); err != nil {
		return nil, nil, fmt.Errorf("%w: d3d11.dll unavailable: %v", ErrNativeUnavailable, err)
	}
	driverType := d3dDriverTypeHardware
	adapterPtr := uintptr(0)
	if adapter != nil {
		driverType = d3dDriverTypeUnknown
		adapterPtr = uintptr(unsafe.Pointer(adapter))
	}
	var lastHR uintptr
	for _, flags := range d3d11DeviceCreateFlagsOrder() {
		var device, devCtx *comObject
		var featureLevel uintptr
		hr, _, _ := procD3D11CreateDevice.Call(
			adapterPtr,
			driverType,
			0,
			flags,
			0,
			0,
			d3d11SDKVersion,
			uintptr(unsafe.Pointer(&device)),
			uintptr(unsafe.Pointer(&featureLevel)),
			uintptr(unsafe.Pointer(&devCtx)),
		)
		if hresultOK(hr) && device != nil && devCtx != nil {
			if mt, hrMT := comQueryInterface(device, &iidID3D11Multithread); hresultOK(hrMT) && mt != nil && mt.vtbl != nil {
				// ID3D11Multithread inherits IUnknown (0..2): Enter(3), Leave(4), SetMultithreadProtected(5).
				_, _, _ = syscall.SyscallN(mt.vtbl[5], uintptr(unsafe.Pointer(mt)), 1)
				comRelease(mt)
			}
			return device, devCtx, nil
		}
		lastHR = hr
		comRelease(device)
		comRelease(devCtx)
	}
	return nil, nil, fmt.Errorf("%w: D3D11CreateDevice failed: 0x%08x", ErrNativeUnavailable, uint32(lastHR))
}

func createD3D11Texture2D(device *comObject, desc *d3d11Texture2DDesc) (*comObject, error) {
	if device == nil || device.vtbl == nil {
		return nil, errors.New("nil D3D11 device")
	}
	var tex *comObject
	hr, _, _ := syscall.SyscallN(device.vtbl[5], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(desc)), 0, uintptr(unsafe.Pointer(&tex)))
	if !hresultOK(hr) || tex == nil {
		return nil, fmt.Errorf("ID3D11Device.CreateTexture2D failed: 0x%08x", uint32(hr))
	}
	return tex, nil
}

func comObjectFromPtr(ptr uintptr) *comObject {
	if ptr == 0 {
		return nil
	}
	var p unsafe.Pointer
	*(*uintptr)(unsafe.Pointer(&p)) = ptr
	return (*comObject)(p)
}

func acquireOrCreateD3D11Device(deviceHandle uintptr) (*comObject, *comObject, error) {
	if deviceHandle != 0 {
		dev := comObjectFromPtr(deviceHandle)
		if dev != nil && dev.vtbl != nil {
			comAddRef(dev)
			var devCtx *comObject
			// ID3D11Device::GetImmediateContext is slot 40.
			_, _, _ = syscall.SyscallN(dev.vtbl[40], uintptr(unsafe.Pointer(dev)), uintptr(unsafe.Pointer(&devCtx)))
			if devCtx != nil {
				if mt, hrMT := comQueryInterface(dev, &iidID3D11Multithread); hresultOK(hrMT) && mt != nil && mt.vtbl != nil {
					_, _, _ = syscall.SyscallN(mt.vtbl[5], uintptr(unsafe.Pointer(mt)), 1)
					comRelease(mt)
				}
				return dev, devCtx, nil
			}
			comRelease(dev)
		}
	}
	return createD3D11Device(nil)
}

// createNVIDIAD3D11Device enumerates DXGI adapters via IDXGIFactory1::EnumAdapters1
// and creates a D3D11 device on the hardware NVIDIA adapter (VendorID 0x10DE).
// This allows NVENC probing and encoding to succeed on Optimus dual-GPU laptops
// where Adapter 0 is the Intel/AMD integrated GPU.
func createNVIDIAD3D11Device() (*comObject, *comObject, error) {
	if err := procCreateDXGIFactory1.Find(); err != nil {
		return nil, nil, fmt.Errorf("%w: dxgi.dll unavailable: %v", ErrNativeUnavailable, err)
	}
	var factory *comObject
	hr, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory)))
	if !hresultOK(hr) || factory == nil {
		return nil, nil, fmt.Errorf("%w: CreateDXGIFactory1 failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	defer comRelease(factory)

	var adapters []*comObject
	var infos []dxgiAdapterInfo
	defer func() {
		for _, a := range adapters {
			comRelease(a)
		}
	}()

	for idx := uint32(0); idx < 16; idx++ {
		var adapter *comObject
		// IDXGIFactory1::EnumAdapters1 is slot 12.
		hr, _, _ = syscall.SyscallN(factory.vtbl[12], uintptr(unsafe.Pointer(factory)), uintptr(idx), uintptr(unsafe.Pointer(&adapter)))
		if !hresultOK(hr) || adapter == nil {
			break
		}
		var desc dxgiAdapterDesc1
		// IDXGIAdapter1::GetDesc1 is slot 10.
		dhr, _, _ := syscall.SyscallN(adapter.vtbl[10], uintptr(unsafe.Pointer(adapter)), uintptr(unsafe.Pointer(&desc)))
		if !hresultOK(dhr) {
			comRelease(adapter)
			continue
		}
		adapters = append(adapters, adapter)
		infos = append(infos, dxgiAdapterInfo{
			VendorID:             desc.VendorID,
			DedicatedVideoMemory: uint64(desc.DedicatedVideoMemory),
			Flags:                desc.Flags,
		})
	}
	picked := selectNVENCDXGIAdapterIndex(infos)
	if picked < 0 || picked >= len(adapters) {
		return nil, nil, fmt.Errorf("%w: no hardware NVIDIA DXGI adapter found", ErrNativeUnavailable)
	}
	return createD3D11Device(adapters[picked])
}

func flushD3D11Context(devCtx *comObject) {
	if devCtx != nil && devCtx.vtbl != nil {
		// ID3D11DeviceContext::Flush is slot 111.
		_, _, _ = syscall.SyscallN(devCtx.vtbl[111], uintptr(unsafe.Pointer(devCtx)))
	}
}

type d3d11CPUUploader struct {
	ringSize      int
	texRing       []*comObject
	ringIdx       int
	stagingTex    [2]*comObject
	stagingIdx    int
	lastContentID uint64
	lastTex       *comObject
	width         int
	height        int
	dxgiFmt       uint32
	scratch       []byte
}

func (u *d3d11CPUUploader) Close() {
	for i := range u.texRing {
		comRelease(u.texRing[i])
		u.texRing[i] = nil
	}
	u.texRing = nil
	u.ringIdx = 0
	for i := range u.stagingTex {
		comRelease(u.stagingTex[i])
		u.stagingTex[i] = nil
	}
	u.stagingIdx = 0
	u.lastContentID = 0
	u.lastTex = nil
	u.width = 0
	u.height = 0
	u.dxgiFmt = 0
}

func (u *d3d11CPUUploader) ensureTextures(device *comObject, w, h int, dxgiFmt uint32) error {
	needRing := u.ringSize
	if needRing <= 0 {
		needRing = 1
	}
	if len(u.texRing) == needRing && u.width == w && u.height == h && u.dxgiFmt == dxgiFmt &&
		(dxgiFmt != dxgiFormatNV12 || (u.stagingTex[0] != nil && u.stagingTex[1] != nil)) {
		return nil
	}
	u.Close()
	ring := make([]*comObject, 0, needRing)
	bindFlags := d3d11BindShaderRes
	if dxgiFmt == dxgiFormatAYUV {
		bindFlags = 0
	}
	desc := d3d11Texture2DDesc{
		Width:      uint32(w),
		Height:     uint32(h),
		MipLevels:  1,
		ArraySize:  1,
		Format:     dxgiFmt,
		SampleDesc: dxgiSampleDesc{Count: 1},
		Usage:      d3d11UsageDefault,
		BindFlags:  bindFlags,
	}
	for i := 0; i < needRing; i++ {
		tex, err := createD3D11Texture2D(device, &desc)
		if err != nil {
			for _, t := range ring {
				comRelease(t)
			}
			return err
		}
		ring = append(ring, tex)
	}
	var stgs [2]*comObject
	if dxgiFmt == dxgiFormatNV12 {
		stgDesc := d3d11Texture2DDesc{
			Width:          uint32(w),
			Height:         uint32(h),
			MipLevels:      1,
			ArraySize:      1,
			Format:         dxgiFormatNV12,
			SampleDesc:     dxgiSampleDesc{Count: 1},
			Usage:          d3d11UsageStaging,
			BindFlags:      0,
			CPUAccessFlags: d3d11CPUAccessWrite,
		}
		for i := range stgs {
			stg, err := createD3D11Texture2D(device, &stgDesc)
			if err != nil {
				for j := 0; j < i; j++ {
					comRelease(stgs[j])
				}
				for _, t := range ring {
					comRelease(t)
				}
				return err
			}
			stgs[i] = stg
		}
	}
	u.texRing = ring
	u.ringIdx = 0
	u.stagingTex = stgs
	u.stagingIdx = 0
	u.lastContentID = 0
	u.lastTex = nil
	u.width = w
	u.height = h
	u.dxgiFmt = dxgiFmt
	return nil
}

func (u *d3d11CPUUploader) writeNV12Staging(devCtx, staging *comObject, yPlane []byte, yStride int, uvPlane []byte, uvStride int, w, h int) error {
	var mapped d3d11MappedSubresource
	// ID3D11DeviceContext::Map is slot 14; Unmap is slot 15.
	hr, _, _ := syscall.SyscallN(
		devCtx.vtbl[14],
		uintptr(unsafe.Pointer(devCtx)),
		uintptr(unsafe.Pointer(staging)),
		0,
		d3d11MapWrite,
		0,
		uintptr(unsafe.Pointer(&mapped)),
	)
	if !hresultOK(hr) {
		return fmt.Errorf("NV12 staging Map failed: 0x%08x", uint32(hr))
	}
	defer syscall.SyscallN(devCtx.vtbl[15], uintptr(unsafe.Pointer(devCtx)), uintptr(unsafe.Pointer(staging)), 0)
	if mapped.PData == nil {
		return fmt.Errorf("NV12 staging Map returned nil data")
	}
	pitch := int(mapped.RowPitch)
	uvH := (h + 1) / 2
	if pitch < w {
		return fmt.Errorf("NV12 staging RowPitch %d < width %d", pitch, w)
	}
	dst := unsafe.Slice((*byte)(mapped.PData), pitch*(h+uvH))
	return copyNV12ToStaging(dst, pitch, w, h, yPlane, yStride, uvPlane, uvStride)
}

func (u *d3d11CPUUploader) Upload(device, devCtx *comObject, frame FrameSurface) (*comObject, error) {
	planes, strides, ok := frame.CPUPlanes()
	if !ok || len(planes) == 0 {
		return nil, fmt.Errorf("frame has neither D3D11 texture nor CPU planes")
	}
	dxgiFmt, ok := dxgiFormatForPixelFormat(frame.Format())
	if !ok {
		return nil, fmt.Errorf("unsupported CPU pixel format for D3D11 upload: %v", frame.Format())
	}
	w, h := frame.Size()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid frame dimensions %dx%d", w, h)
	}
	if err := u.ensureTextures(device, w, h, dxgiFmt); err != nil {
		return nil, err
	}
	var contentID uint64
	if idSurf, hasID := frame.(ContentIdentitySurface); hasID {
		contentID = idSurf.ContentID()
	}
	// Repeat frames of an unchanged desktop carry the same non-zero ContentID:
	// reuse the already-uploaded GPU texture instead of copying 5-15 MB over
	// PCIe 60 times per second.
	if contentID != 0 && contentID == u.lastContentID && u.lastTex != nil {
		return u.lastTex, nil
	}

	targetTex := u.texRing[u.ringIdx]
	u.ringIdx = (u.ringIdx + 1) % len(u.texRing)

	if frame.Format() == PixelFormatNV12 {
		if len(planes) < 2 || len(strides) < 2 {
			u.lastContentID = 0
			u.lastTex = nil
			return nil, fmt.Errorf("NV12 frame requires 2 planes")
		}
		staging := u.stagingTex[u.stagingIdx]
		u.stagingIdx = (u.stagingIdx + 1) % len(u.stagingTex)
		// D3D11 silently drops UpdateSubresource on planar DXGI_FORMAT_NV12
		// DEFAULT textures; upload via double-buffered D3D11_USAGE_STAGING + CopyResource.
		if err := u.writeNV12Staging(devCtx, staging, planes[0], strides[0], planes[1], strides[1], w, h); err != nil {
			u.lastContentID = 0
			u.lastTex = nil
			return nil, err
		}
		// ID3D11DeviceContext::CopyResource is slot 47.
		_, _, _ = syscall.SyscallN(devCtx.vtbl[47], uintptr(unsafe.Pointer(devCtx)), uintptr(unsafe.Pointer(targetTex)), uintptr(unsafe.Pointer(staging)))
		flushD3D11Context(devCtx)
		if contentID != 0 {
			u.lastContentID = contentID
			u.lastTex = targetTex
		} else {
			u.lastContentID = 0
			u.lastTex = nil
		}
		return targetTex, nil
	}

	rowBytes := w * 4
	if strides[0] < rowBytes {
		u.lastContentID = 0
		u.lastTex = nil
		return nil, fmt.Errorf("frame plane stride %d < row bytes %d", strides[0], rowBytes)
	}
	total := rowBytes * h
	if len(planes[0]) < strides[0]*(h-1)+rowBytes {
		u.lastContentID = 0
		u.lastTex = nil
		return nil, fmt.Errorf("frame plane truncated")
	}
	// Fast path: tightly-packed BGRA/AYUV uploads straight from caller plane
	// into D3D11 UpdateSubresource without copying 14+ MB per frame via scratch.
	var uploadPtr unsafe.Pointer
	if strides[0] == rowBytes {
		uploadPtr = unsafe.Pointer(&planes[0][0])
	} else {
		if cap(u.scratch) < total {
			u.scratch = make([]byte, total)
		}
		buf := u.scratch[:total]
		for row := 0; row < h; row++ {
			srcOff := row * strides[0]
			copy(buf[row*rowBytes:(row+1)*rowBytes], planes[0][srcOff:srcOff+rowBytes])
		}
		uploadPtr = unsafe.Pointer(&buf[0])
	}
	// ID3D11DeviceContext::UpdateSubresource is slot 48.
	_, _, _ = syscall.SyscallN(devCtx.vtbl[48], uintptr(unsafe.Pointer(devCtx)), uintptr(unsafe.Pointer(targetTex)), 0, 0, uintptr(uploadPtr), uintptr(rowBytes), 0)
	flushD3D11Context(devCtx)
	if contentID != 0 {
		u.lastContentID = contentID
		u.lastTex = targetTex
	} else {
		u.lastContentID = 0
		u.lastTex = nil
	}
	return targetTex, nil
}

func dxgiFormatForPixelFormat(pf PixelFormat) (uint32, bool) {
	switch pf {
	case PixelFormatBGRA:
		return dxgiFormatBGRA8UNorm, true
	case PixelFormatNV12:
		return dxgiFormatNV12, true
	case PixelFormatAYUV:
		return dxgiFormatAYUV, true
	default:
		return 0, false
	}
}
