//go:build windows

package winhello

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	roInitMultithreaded = 1
	gaRoot              = 2
	rpcEChangedMode     = int32(-2147417850) // 0x80010106

	asyncStatusStarted   uint32 = 0
	asyncStatusCompleted uint32 = 1
	asyncStatusCanceled  uint32 = 2
	asyncStatusError     uint32 = 3

	winbioTypeFacialFeatures uint32 = 0x00000002
	userConsentVerifierClass        = "Windows.Security.Credentials.UI.UserConsentVerifier"
)

var (
	combase = windows.NewLazySystemDLL("combase.dll")
	user32  = windows.NewLazySystemDLL("user32.dll")
	winbio  = windows.NewLazySystemDLL("winbio.dll")

	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoUninitialize         = combase.NewProc("RoUninitialize")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")

	procIsWindow            = user32.NewProc("IsWindow")
	procGetAncestor         = user32.NewProc("GetAncestor")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")

	procWinBioEnumBiometricUnits = winbio.NewProc("WinBioEnumBiometricUnits")
	procWinBioFree               = winbio.NewProc("WinBioFree")

	iidIUserConsentVerifierStatics = windows.GUID{
		Data1: 0xAF4F3F91, Data2: 0x564C, Data3: 0x4DDC,
		Data4: [8]byte{0xB8, 0xB5, 0x97, 0x34, 0x47, 0x62, 0x7C, 0x65},
	}
	iidIUserConsentVerifierInterop = windows.GUID{
		Data1: 0x39E050C3, Data2: 0x4E74, Data3: 0x441A,
		Data4: [8]byte{0x8D, 0xC0, 0xB8, 0x11, 0x04, 0xDF, 0x94, 0x9C},
	}
	iidIAsyncInfo = windows.GUID{
		Data1: 0x00000036, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIAsyncOperationAvailability = windows.GUID{
		Data1: 0xDDD384F3, Data2: 0xD818, Data3: 0x5D83,
		Data4: [8]byte{0xAB, 0x4B, 0x32, 0x11, 0x9C, 0x28, 0x58, 0x7C},
	}
	iidIAsyncOperationVerificationResult = windows.GUID{
		Data1: 0xFD596FFD, Data2: 0x2318, Data3: 0x558F,
		Data4: [8]byte{0x9D, 0xBE, 0xD2, 0x1D, 0xF4, 0x37, 0x64, 0xA5},
	}
)

type comObject struct {
	vtbl *[16]uintptr
}

func (o *comObject) queryInterface(iid *windows.GUID) (*comObject, int32) {
	if o == nil || o.vtbl == nil {
		return nil, -1
	}
	var out *comObject
	r1, _, _ := syscall.SyscallN(o.vtbl[0], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	hr := int32(r1)
	if hr < 0 {
		return nil, hr
	}
	return out, hr
}

func (o *comObject) release() {
	if o == nil || o.vtbl == nil {
		return
	}
	_, _, _ = syscall.SyscallN(o.vtbl[2], uintptr(unsafe.Pointer(o)))
}

func newHString(s string) (uintptr, error) {
	u16, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var length uint32
	if len(u16) > 0 {
		length = uint32(len(u16) - 1)
	}
	var hs uintptr
	r1, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u16[0])), uintptr(length), uintptr(unsafe.Pointer(&hs)))
	if hr := int32(r1); hr < 0 {
		return 0, fmt.Errorf("WindowsCreateString failed: 0x%08X", uint32(hr))
	}
	return hs, nil
}

func deleteHString(hs uintptr) {
	if hs != 0 {
		_, _, _ = procWindowsDeleteString.Call(hs)
	}
}

func hasWindowsHelloFaceSensor() bool {
	if procWinBioEnumBiometricUnits.Find() != nil || procWinBioFree.Find() != nil {
		return false
	}
	var schemaPtr uintptr
	var unitCount uintptr
	r1, _, _ := procWinBioEnumBiometricUnits.Call(
		uintptr(winbioTypeFacialFeatures),
		uintptr(unsafe.Pointer(&schemaPtr)),
		uintptr(unsafe.Pointer(&unitCount)),
	)
	if schemaPtr != 0 {
		defer procWinBioFree.Call(schemaPtr)
	}
	return int32(r1) >= 0 && unitCount > 0
}

func runInWinRTThread(fn func() error) error {
	errCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		if err := procRoInitialize.Find(); err != nil {
			errCh <- ErrUnsupported
			return
		}
		r1, _, _ := procRoInitialize.Call(roInitMultithreaded)
		hr := int32(r1)
		shouldUninit := hr >= 0
		if hr < 0 && hr != rpcEChangedMode {
			errCh <- fmt.Errorf("RoInitialize failed: 0x%08X", uint32(hr))
			return
		}
		if shouldUninit {
			defer func() { _, _, _ = procRoUninitialize.Call() }()
		}
		errCh <- fn()
	}()
	return <-errCh
}

func getActivationFactory(className string, iid *windows.GUID) (*comObject, int32, error) {
	hs, err := newHString(className)
	if err != nil {
		return nil, -1, err
	}
	defer deleteHString(hs)

	var factory *comObject
	r1, _, _ := procRoGetActivationFactory.Call(hs, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&factory)))
	hr := int32(r1)
	if hr < 0 || factory == nil {
		return nil, hr, fmt.Errorf("RoGetActivationFactory failed: 0x%08X", uint32(hr))
	}
	return factory, hr, nil
}

func awaitAsyncOperation(ctx context.Context, asyncOp *comObject) (int32, error) {
	info, hr := asyncOp.queryInterface(&iidIAsyncInfo)
	if hr < 0 || info == nil {
		return 0, fmt.Errorf("QueryInterface(IAsyncInfo) failed: 0x%08X", uint32(hr))
	}
	lastStatus := asyncStatusStarted
	defer func() {
		if lastStatus != asyncStatusStarted {
			_, _, _ = syscall.SyscallN(info.vtbl[10], uintptr(unsafe.Pointer(info))) // Close
		}
		info.release()
	}()

	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	for {
		var status uint32
		r1, _, _ := syscall.SyscallN(info.vtbl[7], uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&status)))
		if shr := int32(r1); shr < 0 {
			return 0, fmt.Errorf("IAsyncInfo::get_Status failed: 0x%08X", uint32(shr))
		}
		lastStatus = status
		switch status {
		case asyncStatusCompleted:
			var code int32
			gr1, _, _ := syscall.SyscallN(asyncOp.vtbl[8], uintptr(unsafe.Pointer(asyncOp)), uintptr(unsafe.Pointer(&code)))
			if ghr := int32(gr1); ghr < 0 {
				return 0, fmt.Errorf("IAsyncOperation::GetResults failed: 0x%08X", uint32(ghr))
			}
			return code, nil
		case asyncStatusCanceled:
			return 0, ErrCanceled
		case asyncStatusError:
			var errCode int32
			_, _, _ = syscall.SyscallN(info.vtbl[8], uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&errCode)))
			return 0, fmt.Errorf("Windows Hello async operation failed: 0x%08X", uint32(errCode))
		case asyncStatusStarted:
		default:
			return 0, fmt.Errorf("unexpected async status %d", status)
		}

		select {
		case <-ctx.Done():
			_, _, _ = syscall.SyscallN(info.vtbl[9], uintptr(unsafe.Pointer(info))) // Cancel
			for i := 0; i < 8; i++ {
				<-ticker.C
				var st uint32
				sr1, _, _ := syscall.SyscallN(info.vtbl[7], uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&st)))
				if int32(sr1) < 0 {
					break
				}
				lastStatus = st
				if st != asyncStatusStarted {
					break
				}
			}
			return 0, ErrCanceled
		case <-ticker.C:
		}
	}
}

func resolveRootHWND(hwnd uintptr) uintptr {
	if hwnd != 0 {
		if ok, _, _ := procIsWindow.Call(hwnd); ok != 0 {
			if root, _, _ := procGetAncestor.Call(hwnd, gaRoot); root != 0 {
				return root
			}
			return hwnd
		}
	}
	fg, _, _ := procGetForegroundWindow.Call()
	return fg
}

func checkStatusPlatform(ctx context.Context) Status {
	hasFace := hasWindowsHelloFaceSensor()
	var out Status
	err := runInWinRTThread(func() error {
		statics, _, err := getActivationFactory(userConsentVerifierClass, &iidIUserConsentVerifierStatics)
		if err != nil {
			return err
		}
		defer statics.release()

		var asyncOp *comObject
		r1, _, _ := syscall.SyscallN(statics.vtbl[6], uintptr(unsafe.Pointer(statics)), uintptr(unsafe.Pointer(&asyncOp)))
		if hr := int32(r1); hr < 0 || asyncOp == nil {
			return fmt.Errorf("CheckAvailabilityAsync failed: 0x%08X", uint32(hr))
		}
		defer asyncOp.release()

		code, err := awaitAsyncOperation(ctx, asyncOp)
		if err != nil {
			return err
		}
		out = Status{
			Supported:    true,
			Availability: mapAvailability(code),
			HasFace:      hasFace,
		}
		return nil
	})
	if err != nil {
		return Status{
			Supported:    false,
			Availability: AvailabilityUnsupported,
			HasFace:      hasFace,
			Error:        err.Error(),
		}
	}
	_ = iidIAsyncOperationAvailability // reference documented IID for completeness
	return out
}

func verifyPlatform(ctx context.Context, hwnd uintptr, message string) (VerificationResult, error) {
	var result VerificationResult = ResultError
	err := runInWinRTThread(func() error {
		hsMsg, err := newHString(message)
		if err != nil {
			return err
		}
		defer deleteHString(hsMsg)

		rootHWND := resolveRootHWND(hwnd)
		var asyncOp *comObject
		var interopHR int32

		if rootHWND != 0 {
			if interop, _, iErr := getActivationFactory(userConsentVerifierClass, &iidIUserConsentVerifierInterop); iErr == nil && interop != nil {
				r1, _, _ := syscall.SyscallN(
					interop.vtbl[6],
					uintptr(unsafe.Pointer(interop)),
					rootHWND,
					hsMsg,
					uintptr(unsafe.Pointer(&iidIAsyncOperationVerificationResult)),
					uintptr(unsafe.Pointer(&asyncOp)),
				)
				interop.release()
				if hr := int32(r1); hr < 0 {
					interopHR = hr
					asyncOp = nil
				}
			}
		}

		if asyncOp == nil {
			statics, _, sErr := getActivationFactory(userConsentVerifierClass, &iidIUserConsentVerifierStatics)
			if sErr != nil {
				if interopHR < 0 {
					return fmt.Errorf("RequestVerificationForWindowAsync failed (0x%08X); fallback factory failed: %w", uint32(interopHR), sErr)
				}
				return sErr
			}
			defer statics.release()

			r1, _, _ := syscall.SyscallN(
				statics.vtbl[7],
				uintptr(unsafe.Pointer(statics)),
				hsMsg,
				uintptr(unsafe.Pointer(&asyncOp)),
			)
			if hr := int32(r1); hr < 0 || asyncOp == nil {
				if interopHR < 0 {
					return fmt.Errorf("RequestVerificationForWindowAsync failed (0x%08X); fallback RequestVerificationAsync failed: 0x%08X", uint32(interopHR), uint32(hr))
				}
				return fmt.Errorf("RequestVerificationAsync failed: 0x%08X", uint32(hr))
			}
		}
		defer asyncOp.release()

		code, awaitErr := awaitAsyncOperation(ctx, asyncOp)
		if awaitErr != nil {
			if awaitErr == ErrCanceled {
				result = ResultCanceled
				return ErrCanceled
			}
			return awaitErr
		}
		result = mapVerificationResult(code)
		if result == ResultCanceled {
			return ErrCanceled
		}
		return nil
	})
	return result, err
}
