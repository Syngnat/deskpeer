//go:build windows

package media

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	mfVersion     uintptr = 0x00020070
	mfStartupLite uintptr = 1

	coinitMultithreaded uintptr = 0x0

	mftMsgCommandFlush      uintptr = 0x00000000
	mftMsgCommandDrain      uintptr = 0x00000001
	mftMsgSetD3DManager     uintptr = 0x00000002
	mftMsgNotifyBeginStream uintptr = 0x10000000
	mftMsgNotifyStartOfStrm uintptr = 0x10000003
	mfErrTransformNeedMore  uint32  = 0xc00d6d72
	mfErrTransformStreamChg uint32  = 0xc00d6d61
	mfErrNoEventsAvailable  uint32  = 0xc00d3e80
	mfErrUnexpected         uint32  = 0x8000ffff

	mfEventFlagNoWait            uintptr = 1
	meStreamFormatChanged        uint32  = 212
	meTransformNeedInput         uint32  = 601
	meTransformHaveOutput        uint32  = 602
	meTransformDrainComplete     uint32  = 603
	meTransformInputStreamChange uint32  = 605

	vtBool uint16 = 11
	vtUI4  uint16 = 19
)

var (
	modOle32                   = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx         = modOle32.NewProc("CoInitializeEx")
	procCoTaskMemFree          = modOle32.NewProc("CoTaskMemFree")
	modMFPlat                  = windows.NewLazySystemDLL("mfplat.dll")
	procMFStartup              = modMFPlat.NewProc("MFStartup")
	procMFTEnumEx              = modMFPlat.NewProc("MFTEnumEx")
	procMFCreateDXGIDevMgr     = modMFPlat.NewProc("MFCreateDXGIDeviceManager")
	procMFCreateMediaType      = modMFPlat.NewProc("MFCreateMediaType")
	procMFCreateSample         = modMFPlat.NewProc("MFCreateSample")
	procMFCreateDXGISurfBuffer = modMFPlat.NewProc("MFCreateDXGISurfaceBuffer")
	procMFCreateMemoryBuffer   = modMFPlat.NewProc("MFCreateMemoryBuffer")

	mfStartupOnce sync.Once
	mfStartupErr  error

	iidIMFTransform           = windows.GUID{Data1: 0xbf94c121, Data2: 0x5b05, Data3: 0x4e6f, Data4: [8]byte{0x80, 0x00, 0xba, 0x59, 0x89, 0x61, 0x41, 0x4d}}
	iidIMFMediaEventGenerator = windows.GUID{Data1: 0x2cd0bd52, Data2: 0xbcd5, Data3: 0x4b89, Data4: [8]byte{0xb6, 0x2c, 0xea, 0xdc, 0x0c, 0x03, 0x1e, 0x7d}}
	iidICodecAPI              = windows.GUID{Data1: 0x901db4c7, Data2: 0x31ce, Data3: 0x41a2, Data4: [8]byte{0x85, 0xdc, 0x8f, 0xa0, 0xbf, 0x41, 0xb8, 0xda}}
	iidIMFDXGIBuffer          = windows.GUID{Data1: 0xe7174cfa, Data2: 0x1c9e, Data3: 0x48b1, Data4: [8]byte{0x88, 0x66, 0x62, 0x62, 0x26, 0xbf, 0xc2, 0x58}}
	iidIMF2DBuffer            = windows.GUID{Data1: 0x7dc9d5f9, Data2: 0x9ed9, Data3: 0x44ec, Data4: [8]byte{0x9b, 0xbf, 0x06, 0x00, 0xbb, 0x58, 0x9f, 0xbb}}
	mftCatVideoEncoder        = mftCategoryVideoEncoderSpec.windowsGUID()
	mftCatVideoDecoder        = mftCategoryVideoDecoderSpec.windowsGUID()
	mftTransformCLSIDAttr     = mftTransformCLSIDAttrSpec.windowsGUID()
	mfMediaTypeVideo          = windows.GUID{Data1: 0x73646976, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	mfVideoFormatNV12         = windows.GUID{Data1: 0x3231564e, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	mfVideoFormatAYUV         = windows.GUID{Data1: 0x56555941, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	mfVideoFormatH264         = windows.GUID{Data1: 0x34363248, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	mfVideoFormatHEVC         = windows.GUID{Data1: 0x43564548, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	mfVideoFormatAV1          = windows.GUID{Data1: 0x31305641, Data2: 0x0000, Data3: 0x0010, Data4: [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}

	mfTransformAsync       = windows.GUID{Data1: 0xf81a699a, Data2: 0x649a, Data3: 0x497d, Data4: [8]byte{0x8c, 0x73, 0x29, 0xf8, 0xfe, 0xd6, 0xad, 0x7a}}
	mfTransformAsyncUnlock = windows.GUID{Data1: 0xe5666d6b, Data2: 0x3422, Data3: 0x4eb6, Data4: [8]byte{0xa4, 0x21, 0xda, 0x7d, 0xb1, 0xf8, 0xe2, 0x07}}
	mfSAD3D11Aware         = windows.GUID{Data1: 0x206b4fc8, Data2: 0xfcf9, Data3: 0x4c51, Data4: [8]byte{0xaf, 0xe3, 0x97, 0x64, 0x36, 0x9e, 0x33, 0xa0}}

	mfMTMajorType              = windows.GUID{Data1: 0x48eba18e, Data2: 0xf8c9, Data3: 0x4687, Data4: [8]byte{0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}}
	mfMTSubtype                = windows.GUID{Data1: 0xf7e34c9a, Data2: 0x42e8, Data3: 0x4714, Data4: [8]byte{0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}}
	mfMTFrameSize              = windows.GUID{Data1: 0x1652c33d, Data2: 0xd6b2, Data3: 0x4012, Data4: [8]byte{0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}}
	mfMTFrameRate              = windows.GUID{Data1: 0xc459a2e8, Data2: 0x3d2c, Data3: 0x4e44, Data4: [8]byte{0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0}}
	mfMTInterlaceMode          = windows.GUID{Data1: 0xe2724bb8, Data2: 0xe676, Data3: 0x4806, Data4: [8]byte{0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd}}
	mfMTAvgBitrate             = windows.GUID{Data1: 0x20332624, Data2: 0xfb0d, Data3: 0x4d9e, Data4: [8]byte{0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e}}
	mfLowLatencyAttr           = windows.GUID{Data1: 0x9c27891a, Data2: 0xed7a, Data3: 0x40e1, Data4: [8]byte{0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee}}
	mfMTYUVMatrix              = mfMTYUVMatrixSpec.windowsGUID()
	mfMTVideoPrimaries         = mfMTVideoPrimariesSpec.windowsGUID()
	mfMTTransferFunction       = mfMTTransferFunctionSpec.windowsGUID()
	mfMTVideoNominalRange      = mfMTVideoNominalRangeSpec.windowsGUID()
	mfMTMinimumDisplayAperture = mfMTMinimumDisplayApertureSpec.windowsGUID()
	mfMTGeometricAperture      = mfMTGeometricApertureSpec.windowsGUID()
	iidID3D11Device            = iidID3D11DeviceSpec.windowsGUID()

	codecAPIRateControlMode      = windows.GUID{Data1: 0x1c0608e9, Data2: 0x370c, Data3: 0x4710, Data4: [8]byte{0x8a, 0x58, 0xcb, 0x61, 0x81, 0xc4, 0x24, 0x23}}
	codecAPIMeanBitRate          = windows.GUID{Data1: 0xf7222374, Data2: 0x2144, Data3: 0x4815, Data4: [8]byte{0xb5, 0x50, 0xa3, 0x7f, 0x8e, 0x12, 0xee, 0x52}}
	codecAPIMaxBitRate           = codecAPIMaxBitRateSpec.windowsGUID()
	codecAPIForceKeyFrame        = windows.GUID{Data1: 0x398c1b98, Data2: 0x8353, Data3: 0x475a, Data4: [8]byte{0x9e, 0xf2, 0x8f, 0x26, 0x5d, 0x26, 0x03, 0x45}}
	codecAPIGOPSize              = windows.GUID{Data1: 0x95f31b26, Data2: 0x95a4, Data3: 0x41aa, Data4: [8]byte{0x93, 0x03, 0x24, 0x6a, 0x7f, 0xc6, 0xee, 0xf1}}
	codecAPILowLatencyMode       = codecAPILowLatencyModeSpec.windowsGUID()
	codecAPIDefaultBPictureCount = codecAPIDefaultBPictureCountSpec.windowsGUID()
	codecAPIQualityVsSpeed       = codecAPIQualityVsSpeedSpec.windowsGUID()
)

func (g mfGUIDSpec) windowsGUID() windows.GUID {
	return windows.GUID{Data1: g.Data1, Data2: g.Data2, Data3: g.Data3, Data4: g.Data4}
}

type mftRegisterTypeInfo struct {
	MajorType windows.GUID
	Subtype   windows.GUID
}

type mftOutputStreamInfo struct {
	Flags     uint32
	Size      uint32
	Alignment uint32
}

type mftOutputDataBuffer struct {
	StreamID uint32
	_        uint32
	Sample   *comObject
	Status   uint32
	_        uint32
	Events   *comObject
}

type propVariant struct {
	vt         uint16
	wReserved1 uint16
	wReserved2 uint16
	wReserved3 uint16
	val        uint64
	extra      uint64
}

// ensureCOMOnCurrentThread initializes COM in MTA mode on the calling OS thread.
// Go goroutines migrate freely across OS threads, so a process-wide sync.Once is
// insufficient for Store-packaged MFT activation (which returns CO_E_NOTINITIALIZED
// when CoInitializeEx was never called on the current thread).
// S_OK (0), S_FALSE (1), and RPC_E_CHANGED_MODE (0x80010106) all indicate COM is
// already usable on this thread.
func ensureCOMOnCurrentThread() {
	if procCoInitializeEx.Find() != nil {
		return
	}
	_, _, _ = procCoInitializeEx.Call(0, coinitMultithreaded)
}

func ensureMFStarted() error {
	ensureCOMOnCurrentThread()
	mfStartupOnce.Do(func() {
		if err := procMFStartup.Find(); err != nil {
			mfStartupErr = fmt.Errorf("%w: mfplat.dll unavailable: %v", ErrNativeUnavailable, err)
			return
		}
		hr, _, _ := procMFStartup.Call(mfVersion, mfStartupLite)
		if !hresultOK(hr) {
			mfStartupErr = fmt.Errorf("%w: MFStartup failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
		}
	})
	return mfStartupErr
}

func mfCodecSubtype(c Codec) (windows.GUID, bool) {
	switch c {
	case CodecH264:
		return mfVideoFormatH264, true
	case CodecHEVC:
		return mfVideoFormatHEVC, true
	case CodecAV1:
		return mfVideoFormatAV1, true
	default:
		return windows.GUID{}, false
	}
}

func mfPackUint64(hi, lo uint32) uintptr {
	return uintptr((uint64(hi) << 32) | uint64(lo))
}

func mfGetAttributeUINT32(attr *comObject, key *windows.GUID) (uint32, bool) {
	if attr == nil || attr.vtbl == nil {
		return 0, false
	}
	var val uint32
	// IMFAttributes::GetUINT32 is slot 7.
	hr, _, _ := syscall.SyscallN(attr.vtbl[7], uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&val)))
	if !hresultOK(hr) {
		return 0, false
	}
	return val, true
}

func mfGetAttributeGUID(attr *comObject, key *windows.GUID) (windows.GUID, bool) {
	if attr == nil || attr.vtbl == nil || attr.vtbl[10] == 0 {
		return windows.GUID{}, false
	}
	var val windows.GUID
	// IMFAttributes::GetGUID is slot 10.
	hr, _, _ := syscall.SyscallN(attr.vtbl[10], uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&val)))
	if !hresultOK(hr) {
		return windows.GUID{}, false
	}
	return val, true
}

func mfGetAttributeUINT64(attr *comObject, key *windows.GUID) (hi, lo uint32, ok bool) {
	if attr == nil || attr.vtbl == nil || attr.vtbl[8] == 0 {
		return 0, 0, false
	}
	var val uint64
	// IMFAttributes::GetUINT64 is slot 8.
	hr, _, _ := syscall.SyscallN(attr.vtbl[8], uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&val)))
	if !hresultOK(hr) {
		return 0, 0, false
	}
	return uint32(val >> 32), uint32(val), true
}

func mfGetAttributeVideoArea(attr *comObject, key *windows.GUID) (*mfVideoArea, bool) {
	if attr == nil || attr.vtbl == nil || attr.vtbl[15] == 0 {
		return nil, false
	}
	var area mfVideoArea
	var cb uint32
	// IMFAttributes::GetBlob is slot 15: GetBlob(REFGUID, UINT8*, UINT32, UINT32*).
	hr, _, _ := syscall.SyscallN(
		attr.vtbl[15],
		uintptr(unsafe.Pointer(attr)),
		uintptr(unsafe.Pointer(key)),
		uintptr(unsafe.Pointer(&area)),
		unsafe.Sizeof(area),
		uintptr(unsafe.Pointer(&cb)),
	)
	if !hresultOK(hr) || uintptr(cb) < unsafe.Sizeof(area) {
		return nil, false
	}
	return &area, true
}

// mfDXGIDeviceGuard synchronizes access to a D3D11 device registered with
// IMFDXGIDeviceManager via OpenDeviceHandle/LockDevice/UnlockDevice/CloseDeviceHandle.
// Ref-counted so live d3d11DecodedSurfaces and zero-copy presenters sharing the
// MF D3D11 device can safely lock it even if the parent decoder closes first.
//
// CRITICAL Go/Win32 invariant: IMFDXGIDeviceManager::LockDevice internally
// enters an OS-thread-affine CRITICAL_SECTION. lockMu serializes DeskPeer
// goroutines so two goroutines never share hDevice concurrently (preventing
// same-OS-thread CRITICAL_SECTION re-entrancy), and runtime.LockOSThread pins
// the caller to a single OS thread across LockDevice..UnlockDevice so Go
// scheduler migration can never call UnlockDevice on the wrong OS thread.
type mfDXGIDeviceGuard struct {
	lockMu  sync.Mutex
	mu      sync.Mutex
	refs    int32
	devMgr  *comObject
	hDevice uintptr
}

// mfDXGIDeviceLockerRef is a lightweight ref-counted DXGIDeviceLocker handle
// that keeps mfDXGIDeviceGuard alive without holding onto any frame texture.
type mfDXGIDeviceLockerRef struct {
	mu    sync.Mutex
	guard *mfDXGIDeviceGuard
}

func (r *mfDXGIDeviceLockerRef) LockDXGIDevice() (func(), bool) {
	if r == nil {
		return nil, false
	}
	r.mu.Lock()
	guard := r.guard
	if guard != nil {
		guard.addRef()
	}
	r.mu.Unlock()
	if guard == nil {
		return nil, false
	}
	unlock, ok := guard.lock()
	guard.release()
	return unlock, ok
}

func (r *mfDXGIDeviceLockerRef) release() {
	if r == nil {
		return
	}
	r.mu.Lock()
	guard := r.guard
	r.guard = nil
	r.mu.Unlock()
	guard.release()
}

func newMFDXGIDeviceGuard(devMgr *comObject) *mfDXGIDeviceGuard {
	if devMgr == nil || devMgr.vtbl == nil {
		return nil
	}
	comAddRef(devMgr)
	return &mfDXGIDeviceGuard{
		refs:   1,
		devMgr: devMgr,
	}
}

func (g *mfDXGIDeviceGuard) retainLocker() (DXGIDeviceLocker, func()) {
	if g == nil {
		return nil, nil
	}
	g.mu.Lock()
	if g.refs <= 0 {
		g.mu.Unlock()
		return nil, nil
	}
	g.refs++
	g.mu.Unlock()
	ref := &mfDXGIDeviceLockerRef{guard: g}
	var once sync.Once
	return ref, func() {
		once.Do(ref.release)
	}
}

func (g *mfDXGIDeviceGuard) addRef() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.refs > 0 {
		g.refs++
	}
	g.mu.Unlock()
}

func (g *mfDXGIDeviceGuard) release() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.refs <= 0 {
		g.mu.Unlock()
		return
	}
	g.refs--
	if g.refs > 0 {
		g.mu.Unlock()
		return
	}
	devMgr := g.devMgr
	hDev := g.hDevice
	g.devMgr = nil
	g.hDevice = 0
	g.mu.Unlock()
	if devMgr != nil && devMgr.vtbl != nil {
		if hDev != 0 && devMgr.vtbl[3] != 0 {
			// IMFDXGIDeviceManager::CloseDeviceHandle is slot 3.
			_, _, _ = syscall.SyscallN(devMgr.vtbl[3], uintptr(unsafe.Pointer(devMgr)), hDev)
		}
		comRelease(devMgr)
	}
}

// lock acquires the IMFDXGIDeviceManager device lock (blocking until MF's
// D3D11VA decode engine finishes its current device section) on a thread-locked
// goroutine and returns an unlock callback that releases the lock, OS thread
// pin, DeskPeer mutex, COM device ref, and guard ref.
func (g *mfDXGIDeviceGuard) lock() (func(), bool) {
	if g == nil {
		return nil, false
	}
	g.lockMu.Lock()
	g.mu.Lock()
	if g.refs <= 0 || g.devMgr == nil || g.devMgr.vtbl == nil || g.devMgr.vtbl[5] == 0 || g.devMgr.vtbl[6] == 0 || g.devMgr.vtbl[9] == 0 {
		g.mu.Unlock()
		g.lockMu.Unlock()
		return nil, false
	}
	devMgr := g.devMgr
	if g.hDevice == 0 {
		// IMFDXGIDeviceManager::OpenDeviceHandle is slot 6.
		var h uintptr
		hr, _, _ := syscall.SyscallN(devMgr.vtbl[6], uintptr(unsafe.Pointer(devMgr)), uintptr(unsafe.Pointer(&h)))
		if !hresultOK(hr) || h == 0 {
			g.mu.Unlock()
			g.lockMu.Unlock()
			return nil, false
		}
		g.hDevice = h
	}
	hDev := g.hDevice
	// Keep one extra guard ref across LockDevice..UnlockDevice so Close cannot
	// tear down devMgr or hDevice while a caller holds the lock.
	g.refs++
	g.mu.Unlock()

	// Pin this goroutine to its OS thread before entering MF's CRITICAL_SECTION
	// so UnlockDevice always executes on the exact same OS thread.
	runtime.LockOSThread()

	var lockedDev *comObject
	// IMFDXGIDeviceManager::LockDevice is slot 5:
	//   LockDevice(HANDLE hDevice, REFIID riid, void **ppUnkDevice, BOOL fBlock)
	hr, _, _ := syscall.SyscallN(
		devMgr.vtbl[5],
		uintptr(unsafe.Pointer(devMgr)),
		hDev,
		uintptr(unsafe.Pointer(&iidID3D11Device)),
		uintptr(unsafe.Pointer(&lockedDev)),
		1,
	)
	if uint32(hr) == mfErrDXGINewVideoDevice {
		// Handle invalidated by a device reset: reopen once and retry.
		g.mu.Lock()
		if g.hDevice == hDev && g.devMgr == devMgr && devMgr.vtbl[3] != 0 {
			_, _, _ = syscall.SyscallN(devMgr.vtbl[3], uintptr(unsafe.Pointer(devMgr)), hDev)
			g.hDevice = 0
			hDev = 0
			var newH uintptr
			hrOpen, _, _ := syscall.SyscallN(devMgr.vtbl[6], uintptr(unsafe.Pointer(devMgr)), uintptr(unsafe.Pointer(&newH)))
			if hresultOK(hrOpen) && newH != 0 {
				g.hDevice = newH
				hDev = newH
			}
		} else if g.hDevice != hDev {
			hDev = g.hDevice
		} else {
			hDev = 0
		}
		g.mu.Unlock()
		if hDev != 0 {
			hr, _, _ = syscall.SyscallN(
				devMgr.vtbl[5],
				uintptr(unsafe.Pointer(devMgr)),
				hDev,
				uintptr(unsafe.Pointer(&iidID3D11Device)),
				uintptr(unsafe.Pointer(&lockedDev)),
				1,
			)
		}
	}
	if !hresultOK(hr) {
		comRelease(lockedDev)
		runtime.UnlockOSThread()
		g.lockMu.Unlock()
		g.release()
		return nil, false
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			// IMFDXGIDeviceManager::UnlockDevice is slot 9: UnlockDevice(hDevice, fSaveState=FALSE).
			_, _, _ = syscall.SyscallN(devMgr.vtbl[9], uintptr(unsafe.Pointer(devMgr)), hDev, 0)
			comRelease(lockedDev)
			runtime.UnlockOSThread()
			g.lockMu.Unlock()
			g.release()
		})
	}, true
}

func mfActivateCLSID(act *comObject) string {
	g, ok := mfGetAttributeGUID(act, &mftTransformCLSIDAttr)
	if !ok || g == (windows.GUID{}) {
		return ""
	}
	return mfGUIDSpec{Data1: g.Data1, Data2: g.Data2, Data3: g.Data3, Data4: g.Data4}.String()
}

func mfSetAttributeGUID(attr *comObject, key *windows.GUID, val *windows.GUID) error {
	hr, _, _ := syscall.SyscallN(attr.vtbl[24], uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(val)))
	if !hresultOK(hr) {
		return fmt.Errorf("IMFAttributes.SetGUID failed: 0x%08x", uint32(hr))
	}
	return nil
}

func mfSetAttributeUINT32(attr *comObject, key *windows.GUID, val uint32) error {
	hr, _, _ := syscall.SyscallN(attr.vtbl[21], uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(key)), uintptr(val))
	if !hresultOK(hr) {
		return fmt.Errorf("IMFAttributes.SetUINT32 failed: 0x%08x", uint32(hr))
	}
	return nil
}

func mfSetAttributeUINT64(attr *comObject, key *windows.GUID, hi, lo uint32) error {
	hr, _, _ := syscall.SyscallN(attr.vtbl[22], uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(key)), mfPackUint64(hi, lo))
	if !hresultOK(hr) {
		return fmt.Errorf("IMFAttributes.SetUINT64 failed: 0x%08x", uint32(hr))
	}
	return nil
}

func applyMFBT709LimitedColorAttrs(mt *comObject) {
	if mt == nil {
		return
	}
	_ = mfSetAttributeUINT32(mt, &mfMTYUVMatrix, mfVideoTransferMatrixBT709)
	_ = mfSetAttributeUINT32(mt, &mfMTVideoPrimaries, mfVideoPrimariesBT709)
	_ = mfSetAttributeUINT32(mt, &mfMTTransferFunction, mfVideoTransFunc709)
	_ = mfSetAttributeUINT32(mt, &mfMTVideoNominalRange, mfNominalRange16_235)
}

func codecAPISetUI4(api *comObject, key *windows.GUID, v uint32) error {
	if api == nil || api.vtbl == nil {
		return fmt.Errorf("nil ICodecAPI")
	}
	pv := propVariant{vt: vtUI4, val: uint64(v)}
	hr, _, _ := syscall.SyscallN(api.vtbl[9], uintptr(unsafe.Pointer(api)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&pv)))
	if !hresultOK(hr) {
		return fmt.Errorf("ICodecAPI.SetValue failed: 0x%08x", uint32(hr))
	}
	return nil
}

func codecAPISetBool(api *comObject, key *windows.GUID, b bool) error {
	if api == nil || api.vtbl == nil {
		return fmt.Errorf("nil ICodecAPI")
	}
	var raw uint64
	if b {
		raw = 0xffff
	}
	pv := propVariant{vt: vtBool, val: raw}
	hr, _, _ := syscall.SyscallN(api.vtbl[9], uintptr(unsafe.Pointer(api)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&pv)))
	if !hresultOK(hr) {
		return fmt.Errorf("ICodecAPI.SetValue(bool) failed: 0x%08x", uint32(hr))
	}
	return nil
}

func shutdownMFActivate(act *comObject) {
	if act != nil && act.vtbl != nil {
		// IMFActivate::ShutdownObject is slot 34 (inherits IMFAttributes 0..32, ActivateObject=33).
		_, _, _ = syscall.SyscallN(act.vtbl[34], uintptr(unsafe.Pointer(act)))
	}
}

// tryEnumeratedMFTs enumerates MFTs using arch-safe GUID ABI on a COM-initialized
// OS thread and tries every enumerated candidate via attempt. When attempt returns
// nil error, the caller owns the passed *comObject; otherwise tryEnumeratedMFTs
// releases and shuts down the activation and continues to the next candidate.
func tryEnumeratedMFTs[T any](category windows.GUID, flags uint32, inType, outType *mftRegisterTypeInfo, attempt func(mft *comObject) (T, error)) (T, error) {
	return tryEnumeratedMFTsPreferred(category, flags, inType, outType, nil, attempt)
}

// tryEnumeratedMFTsPreferred enumerates MFTs using arch-safe GUID ABI on a
// COM-initialized OS thread and lazily activates at most one MFT at a time:
// candidates accepted by prefer are attempted immediately (short-circuiting on
// the first winner without waking other GPU MFTs), while non-preferred
// candidates are shut down and only re-activated if every preferred candidate
// fails.
func tryEnumeratedMFTsPreferred[T any](
	category windows.GUID,
	flags uint32,
	inType, outType *mftRegisterTypeInfo,
	prefer func(mft *comObject) bool,
	attempt func(mft *comObject) (T, error),
) (T, error) {
	var zero T
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ensureMFStarted(); err != nil {
		return zero, err
	}
	var activatesPtr unsafe.Pointer
	var count uint32
	hr := callMFTEnumEx(category, flags, inType, outType, &activatesPtr, &count)
	if !hresultOK(hr) || count == 0 || activatesPtr == nil {
		if activatesPtr != nil {
			_, _, _ = procCoTaskMemFree.Call(uintptr(activatesPtr))
		}
		return zero, fmt.Errorf("%w: MFTEnumEx returned 0 candidates (flags=0x%x hr=0x%08x)", ErrNativeUnavailable, flags, uint32(hr))
	}
	activates := unsafe.Slice((**comObject)(activatesPtr), count)
	defer func() {
		for _, act := range activates {
			comRelease(act)
		}
		_, _, _ = procCoTaskMemFree.Call(uintptr(activatesPtr))
	}()

	return tryMFTCandidatesLazyPreferred(
		len(activates),
		func(i int) (*comObject, bool, error) {
			act := activates[i]
			if act == nil || act.vtbl == nil {
				return nil, false, fmt.Errorf("nil IMFActivate")
			}
			var mft *comObject
			actHR, _, _ := syscall.SyscallN(act.vtbl[33], uintptr(unsafe.Pointer(act)), uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&mft)))
			if !hresultOK(actHR) || mft == nil {
				return nil, false, fmt.Errorf("ActivateObject failed: 0x%08x", uint32(actHR))
			}
			return mft, prefer == nil || prefer(mft), nil
		},
		func(_ int, mft *comObject) (T, error) {
			return attempt(mft)
		},
		func(i int, mft *comObject) {
			comRelease(mft)
			shutdownMFActivate(activates[i])
		},
	)
}

// tryEnumeratedMFTsWithCLSIDPolicy enumerates MFTs, reads each IMFActivate's
// MFT_TRANSFORM_CLSID_Attribute before activation, skips smoke-rejected CLSIDs,
// prioritizes any smoke-verified preferred CLSID, and lazily activates at most
// one candidate at a time. When attempt returns an error, the activated MFT is
// released and shut down before advancing to the next candidate.
func tryEnumeratedMFTsWithCLSIDPolicy[T any](
	category windows.GUID,
	flags uint32,
	inType, outType *mftRegisterTypeInfo,
	policy *mfDecoderCLSIDPolicy,
	codec Codec,
	chroma444 bool,
	attempt func(clsid string, mft *comObject) (T, error),
) (T, error) {
	var zero T
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ensureMFStarted(); err != nil {
		return zero, err
	}
	var activatesPtr unsafe.Pointer
	var count uint32
	hr := callMFTEnumEx(category, flags, inType, outType, &activatesPtr, &count)
	if !hresultOK(hr) || count == 0 || activatesPtr == nil {
		if activatesPtr != nil {
			_, _, _ = procCoTaskMemFree.Call(uintptr(activatesPtr))
		}
		return zero, fmt.Errorf("%w: MFTEnumEx returned 0 candidates (flags=0x%x hr=0x%08x)", ErrNativeUnavailable, flags, uint32(hr))
	}
	activates := unsafe.Slice((**comObject)(activatesPtr), count)
	defer func() {
		for _, act := range activates {
			comRelease(act)
		}
		_, _, _ = procCoTaskMemFree.Call(uintptr(activatesPtr))
	}()

	clsids := make([]string, len(activates))
	for i, act := range activates {
		clsids[i] = mfActivateCLSID(act)
	}

	return tryMFTCandidatesWithCLSIDPolicy(
		policy,
		codec,
		chroma444,
		clsids,
		func(i int) (*comObject, error) {
			act := activates[i]
			if act == nil || act.vtbl == nil {
				return nil, fmt.Errorf("nil IMFActivate")
			}
			var mft *comObject
			actHR, _, _ := syscall.SyscallN(act.vtbl[33], uintptr(unsafe.Pointer(act)), uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&mft)))
			if !hresultOK(actHR) || mft == nil {
				return nil, fmt.Errorf("ActivateObject failed: 0x%08x", uint32(actHR))
			}
			return mft, nil
		},
		func(_ int, clsid string, mft *comObject) (T, error) {
			return attempt(clsid, mft)
		},
		func(i int, mft *comObject) {
			comRelease(mft)
			shutdownMFActivate(activates[i])
		},
	)
}

// setDXGISurfaceBufferLength queries IMF2DBuffer::GetContiguousLength (with
// format-based fallback) and sets IMFMediaBuffer::SetCurrentLength so hardware
// MFT encoders never see CurrentLength == 0 and emit empty/black frames.
func setDXGISurfaceBufferLength(buf *comObject, w, h int, format PixelFormat, chroma444 bool) {
	if buf == nil || buf.vtbl == nil {
		return
	}
	var curLen uint32
	if buf2D, qhr := comQueryInterface(buf, &iidIMF2DBuffer); hresultOK(qhr) && buf2D != nil {
		// IMF2DBuffer::GetContiguousLength is slot 7.
		var contigLen uint32
		if hr, _, _ := syscall.SyscallN(buf2D.vtbl[7], uintptr(unsafe.Pointer(buf2D)), uintptr(unsafe.Pointer(&contigLen))); hresultOK(hr) && contigLen > 0 {
			curLen = contigLen
		}
		comRelease(buf2D)
	}
	if curLen == 0 {
		curLen = mfDXGISurfaceBufferLength(w, h, format, chroma444)
	}
	if curLen > 0 {
		// IMFMediaBuffer::SetCurrentLength is slot 6.
		_, _, _ = syscall.SyscallN(buf.vtbl[6], uintptr(unsafe.Pointer(buf)), uintptr(curLen))
	}
}

// activateFirstMatchingMFT enumerates MFTs using arch-safe GUID ABI and returns
// the first activated MFT accepted by accept (or the first valid MFT if accept is nil).
func activateFirstMatchingMFT(category windows.GUID, flags uint32, inType, outType *mftRegisterTypeInfo, accept func(*comObject) bool) (*comObject, error) {
	return tryEnumeratedMFTs(category, flags, inType, outType, func(mft *comObject) (*comObject, error) {
		if accept != nil && !accept(mft) {
			return nil, fmt.Errorf("rejected by filter")
		}
		return mft, nil
	})
}

func activateFirstHardwareMFT(category windows.GUID, inType, outType *mftRegisterTypeInfo) (*comObject, error) {
	return activateFirstMatchingMFT(category, mftEnumFlagHardware|mftEnumFlagSort, inType, outType, nil)
}

func mftIsD3D11Aware(mft *comObject) bool {
	if mft == nil || mft.vtbl == nil {
		return false
	}
	var attrs *comObject
	// IMFTransform::GetAttributes is slot 8.
	hr, _, _ := syscall.SyscallN(mft.vtbl[8], uintptr(unsafe.Pointer(mft)), uintptr(unsafe.Pointer(&attrs)))
	if !hresultOK(hr) || attrs == nil {
		return false
	}
	defer comRelease(attrs)
	v, ok := mfGetAttributeUINT32(attrs, &mfSAD3D11Aware)
	return ok && v != 0
}
