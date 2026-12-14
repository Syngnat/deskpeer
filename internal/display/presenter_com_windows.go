//go:build windows

package display

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	d3dDriverTypeHardware  uintptr = 1
	d3d11SDKVersion        uintptr = 7
	d3d11CreateBgraSupport uintptr = 0x20

	d3d11UsageDefault uint32 = 0
	d3d11UsageStaging uint32 = 3

	d3d11BindShaderRes    uint32  = 0x8
	d3d11BindRenderTarget uint32  = 0x20
	d3d11CPUAccessWrite   uint32  = 0x10000
	d3d11MapWrite         uintptr = 2

	dxgiFormatBGRA8UNorm uint32 = 87
	dxgiFormatRGBA8UNorm uint32 = 28
	dxgiFormatAYUV       uint32 = 100
	dxgiFormatNV12       uint32 = 103

	dxgiUsageRenderTargetOutput uint32 = 0x20
	dxgiScalingStretch          uint32 = 0
	dxgiSwapEffectFlipDiscard   uint32 = 4
	dxgiAlphaModeUnspecified    uint32 = 0

	dxgiSwapChainFlagWaitableObject uint32  = 0x40
	dxgiSwapChainFlagAllowTearing   uint32  = 0x800
	dxgiPresentAllowTearing         uint32  = 0x200
	dxgiMWANoAltEnter               uintptr = 0x2
	dxgiFeaturePresentAllowTearing  uintptr = 0

	wsChild        uintptr = 0x40000000
	wsClipSiblings uintptr = 0x04000000
	wsDisabled     uintptr = 0x08000000
	wsExNoNotify   uintptr = 0x00000004

	swHide   uintptr = 0
	swShowNA uintptr = 8

	hwndTop           uintptr = 0
	swpNoSize         uintptr = 0x0001
	swpNoMove         uintptr = 0x0002
	swpNoZOrder       uintptr = 0x0004
	swpNoActivate     uintptr = 0x0010
	swpShowWindow     uintptr = 0x0040
	swpHideWindow     uintptr = 0x0080
	swpAsyncWindowPos uintptr = 0x4000
	wmClose           uintptr = 0x0010
	wmQuit            uintptr = 0x0012
	wmAppDispatch     uintptr = 0x8001
)

var (
	modUser32              = windows.NewLazySystemDLL("user32.dll")
	procRegisterClassExW   = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW    = modUser32.NewProc("CreateWindowExW")
	procFindWindowExW      = modUser32.NewProc("FindWindowExW")
	procDestroyWindow      = modUser32.NewProc("DestroyWindow")
	procShowWindow         = modUser32.NewProc("ShowWindow")
	procShowWindowAsync    = modUser32.NewProc("ShowWindowAsync")
	procSetWindowPos       = modUser32.NewProc("SetWindowPos")
	procIsWindow           = modUser32.NewProc("IsWindow")
	procDefWindowProcW     = modUser32.NewProc("DefWindowProcW")
	procPostMessageW       = modUser32.NewProc("PostMessageW")
	procPostThreadMessageW = modUser32.NewProc("PostThreadMessageW")
	procGetMessageW        = modUser32.NewProc("GetMessageW")
	procTranslateMessage   = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW   = modUser32.NewProc("DispatchMessageW")
	procPostQuitMessage    = modUser32.NewProc("PostQuitMessage")

	modKernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandleW   = modKernel32.NewProc("GetModuleHandleW")
	procGetCurrentThreadId = modKernel32.NewProc("GetCurrentThreadId")
	procReadProcessMem     = modKernel32.NewProc("ReadProcessMemory")

	modD3D11              = windows.NewLazySystemDLL("d3d11.dll")
	procD3D11CreateDevice = modD3D11.NewProc("D3D11CreateDevice")

	iidIDXGIDevice       = windows.GUID{Data1: 0x54ec77fa, Data2: 0x1377, Data3: 0x44e6, Data4: [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}
	iidIDXGIFactory2     = windows.GUID{Data1: 0x50c83a1c, Data2: 0xe072, Data3: 0x4c48, Data4: [8]byte{0x87, 0xb0, 0x36, 0x30, 0xfa, 0x36, 0xa6, 0xd0}}
	iidIDXGIFactory5     = windows.GUID{Data1: 0x7632e1f5, Data2: 0xee65, Data3: 0x4dca, Data4: [8]byte{0x87, 0xfd, 0x84, 0xcd, 0x75, 0xf8, 0x83, 0x8d}}
	iidIDXGISwapChain3   = windows.GUID{Data1: 0x94d99bdb, Data2: 0xf1f8, Data3: 0x4ab0, Data4: [8]byte{0xb2, 0x36, 0x7d, 0xa0, 0x17, 0x0e, 0xda, 0xb1}}
	iidID3D11Texture2D   = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
	iidID3D11Multithread = windows.GUID{Data1: 0x9b7e4e00, Data2: 0x342c, Data3: 0x4106, Data4: [8]byte{0xa1, 0x9f, 0x4f, 0x27, 0x04, 0xf6, 0x89, 0xf0}}
	iidID3D11VideoDevice = windows.GUID{Data1: 0x10ec4d5b, Data2: 0x975a, Data3: 0x4689, Data4: [8]byte{0xb9, 0xe4, 0xd0, 0xaa, 0xc3, 0x0f, 0xe3, 0x33}}
	iidID3D11VideoCtx    = windows.GUID{Data1: 0x61f21c45, Data2: 0x3c0e, Data3: 0x4a74, Data4: [8]byte{0x9c, 0xea, 0x67, 0x10, 0x0d, 0x9a, 0xd5, 0xe4}}
)

type comObject struct {
	vtbl *[128]uintptr
}

type dxgiSampleDesc struct {
	Count   uint32
	Quality uint32
}

type dxgiSwapChainDesc1 struct {
	Width       uint32
	Height      uint32
	Format      uint32
	Stereo      int32
	SampleDesc  dxgiSampleDesc
	BufferUsage uint32
	BufferCount uint32
	Scaling     uint32
	SwapEffect  uint32
	AlphaMode   uint32
	Flags       uint32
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
	Left, Top, Right, Bottom int32
}

type d3d11Box struct {
	Left, Top, Front, Right, Bottom, Back uint32
}

type d3d11Rational struct {
	Numerator, Denominator uint32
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

func readCOMSlot(objPtr uintptr, slot int) (uintptr, bool) {
	if objPtr == 0 || slot < 0 || slot >= 128 {
		return 0, false
	}
	const currentProc = ^uintptr(0)
	var vtblPtr uintptr
	ok, _, _ := procReadProcessMem.Call(
		currentProc, objPtr,
		uintptr(unsafe.Pointer(&vtblPtr)), unsafe.Sizeof(vtblPtr), 0,
	)
	if ok == 0 || vtblPtr == 0 {
		return 0, false
	}
	var fnPtr uintptr
	ok, _, _ = procReadProcessMem.Call(
		currentProc, vtblPtr+uintptr(slot)*unsafe.Sizeof(fnPtr),
		uintptr(unsafe.Pointer(&fnPtr)), unsafe.Sizeof(fnPtr), 0,
	)
	if ok == 0 || fnPtr == 0 {
		return 0, false
	}
	return fnPtr, true
}

func createPresenterD3D11Device() (*comObject, *comObject, error) {
	if err := procD3D11CreateDevice.Find(); err != nil {
		return nil, nil, fmt.Errorf("%w: d3d11.dll unavailable: %v", ErrPresenterUnavailable, err)
	}
	var device, devCtx *comObject
	var featLevel uintptr
	hr, _, _ := procD3D11CreateDevice.Call(
		0,
		d3dDriverTypeHardware,
		0,
		d3d11CreateBgraSupport,
		0,
		0,
		d3d11SDKVersion,
		uintptr(unsafe.Pointer(&device)),
		uintptr(unsafe.Pointer(&featLevel)),
		uintptr(unsafe.Pointer(&devCtx)),
	)
	if !hresultOK(hr) || device == nil || devCtx == nil {
		comRelease(device)
		comRelease(devCtx)
		return nil, nil, fmt.Errorf("%w: D3D11CreateDevice failed: 0x%08x", ErrPresenterUnavailable, uint32(hr))
	}
	enableD3D11Multithread(device)
	return device, devCtx, nil
}

func enableD3D11Multithread(device *comObject) {
	if mt, hr := comQueryInterface(device, &iidID3D11Multithread); hresultOK(hr) && mt != nil && mt.vtbl != nil {
		// ID3D11Multithread inherits IUnknown (0..2); SetMultithreadProtected is slot 5.
		_, _, _ = syscall.SyscallN(mt.vtbl[5], uintptr(unsafe.Pointer(mt)), 1)
		comRelease(mt)
	}
}

func queryDXGIFactory2AndTearing(device *comObject) (*comObject, bool, error) {
	dxgiDev, hr := comQueryInterface(device, &iidIDXGIDevice)
	if !hresultOK(hr) || dxgiDev == nil {
		return nil, false, fmt.Errorf("%w: QueryInterface(IDXGIDevice) failed: 0x%08x", ErrPresenterUnavailable, uint32(hr))
	}
	defer comRelease(dxgiDev)

	var adapter *comObject
	// IDXGIDevice::GetAdapter is slot 7.
	hr, _, _ = syscall.SyscallN(dxgiDev.vtbl[7], uintptr(unsafe.Pointer(dxgiDev)), uintptr(unsafe.Pointer(&adapter)))
	if !hresultOK(hr) || adapter == nil {
		return nil, false, fmt.Errorf("%w: IDXGIDevice::GetAdapter failed: 0x%08x", ErrPresenterUnavailable, uint32(hr))
	}
	defer comRelease(adapter)

	var factory2 *comObject
	// IDXGIObject::GetParent is slot 6.
	hr, _, _ = syscall.SyscallN(adapter.vtbl[6], uintptr(unsafe.Pointer(adapter)), uintptr(unsafe.Pointer(&iidIDXGIFactory2)), uintptr(unsafe.Pointer(&factory2)))
	if !hresultOK(hr) || factory2 == nil {
		return nil, false, fmt.Errorf("%w: GetParent(IDXGIFactory2) failed: 0x%08x", ErrPresenterUnavailable, uint32(hr))
	}

	tearingOK := false
	if factory5, hr5 := comQueryInterface(factory2, &iidIDXGIFactory5); hresultOK(hr5) && factory5 != nil && factory5.vtbl != nil {
		var allow uint32
		// IDXGIFactory5::CheckFeatureSupport is slot 28.
		hrF, _, _ := syscall.SyscallN(factory5.vtbl[28], uintptr(unsafe.Pointer(factory5)), dxgiFeaturePresentAllowTearing, uintptr(unsafe.Pointer(&allow)), 4)
		if hresultOK(hrF) && allow != 0 {
			tearingOK = true
		}
		comRelease(factory5)
	}
	return factory2, tearingOK, nil
}

func createSwapChainForChildHWND(device, factory2 *comObject, hwnd uintptr, w, h int, _ bool) (sc3 *comObject, flags uint32, waitable uintptr, tearing bool, err error) {
	if device == nil || factory2 == nil || hwnd == 0 {
		return nil, 0, 0, false, errors.New("nil swapchain dependency")
	}
	// DWM-composed WS_CHILD HWNDs cannot enter independent flip / tearing mode,
	// and an unwaited DXGI_SWAP_CHAIN_FLAG_FRAME_LATENCY_WAITABLE_OBJECT with
	// BufferCount=2/MaxLatency=1 stalls Present. Use Flip-Discard with
	// BufferCount=3 and Flags=0 (Present(0, 0) hands frames cleanly to DWM).
	pol := d3d11ChildSwapChainPolicy()
	attempts := []struct {
		bufCount uint32
		flags    uint32
		tearing  bool
	}{
		{pol.BufferCount, pol.Flags, pol.AllowTearing},
		{2, 0, false},
	}

	var sc1 *comObject
	var usedFlags uint32
	var usedTearing bool
	var lastHR uintptr
	for _, att := range attempts {
		desc := dxgiSwapChainDesc1{
			Width:       uint32(w),
			Height:      uint32(h),
			Format:      dxgiFormatBGRA8UNorm,
			SampleDesc:  dxgiSampleDesc{Count: 1},
			BufferUsage: dxgiUsageRenderTargetOutput,
			BufferCount: att.bufCount,
			Scaling:     dxgiScalingStretch,
			SwapEffect:  dxgiSwapEffectFlipDiscard,
			AlphaMode:   dxgiAlphaModeUnspecified,
			Flags:       att.flags,
		}
		// IDXGIFactory2::CreateSwapChainForHwnd is slot 15.
		hr, _, _ := syscall.SyscallN(
			factory2.vtbl[15],
			uintptr(unsafe.Pointer(factory2)),
			uintptr(unsafe.Pointer(device)),
			hwnd,
			uintptr(unsafe.Pointer(&desc)),
			0,
			0,
			uintptr(unsafe.Pointer(&sc1)),
		)
		lastHR = hr
		if hresultOK(hr) && sc1 != nil {
			usedFlags = att.flags
			usedTearing = att.tearing
			break
		}
		comRelease(sc1)
		sc1 = nil
	}
	if sc1 == nil {
		return nil, 0, 0, false, fmt.Errorf("%w: CreateSwapChainForHwnd failed: 0x%08x", ErrPresenterUnavailable, uint32(lastHR))
	}
	// IDXGIFactory::MakeWindowAssociation is slot 8.
	_, _, _ = syscall.SyscallN(factory2.vtbl[8], uintptr(unsafe.Pointer(factory2)), hwnd, dxgiMWANoAltEnter)

	sc3, hr3 := comQueryInterface(sc1, &iidIDXGISwapChain3)
	comRelease(sc1)
	if !hresultOK(hr3) || sc3 == nil {
		return nil, 0, 0, false, fmt.Errorf("%w: QueryInterface(IDXGISwapChain3) failed: 0x%08x", ErrPresenterUnavailable, uint32(hr3))
	}
	return sc3, usedFlags, 0, usedTearing, nil
}
