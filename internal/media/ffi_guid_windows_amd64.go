//go:build windows && amd64

package media

import (
	"math"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows x64, 16-byte structs (GUID) passed by value are passed by hidden pointer.
func callMFTEnumEx(category windows.GUID, flags uint32, inType, outType *mftRegisterTypeInfo, activatesPtr *unsafe.Pointer, count *uint32) uintptr {
	hr, _, _ := procMFTEnumEx.Call(
		uintptr(unsafe.Pointer(&category)),
		uintptr(flags),
		uintptr(unsafe.Pointer(inType)),
		uintptr(unsafe.Pointer(outType)),
		uintptr(unsafe.Pointer(activatesPtr)),
		uintptr(unsafe.Pointer(count)),
	)
	return hr
}

func callNVEncGetEncodePresetConfigEx(fn uintptr, encoder uintptr, codecGUID, presetGUID windows.GUID, tuningInfo uint32, presetCfg *nvEncPresetConfig) uintptr {
	st, _, _ := syscall.SyscallN(
		fn,
		encoder,
		uintptr(unsafe.Pointer(&codecGUID)),
		uintptr(unsafe.Pointer(&presetGUID)),
		uintptr(tuningInfo),
		uintptr(unsafe.Pointer(presetCfg)),
	)
	return st
}

// videoProcessorEnableStreamAlpha enables per-pixel alpha blending on cursor
// overlay streamIndex (ID3D11VideoContext::VideoProcessorSetStreamAlpha, slot 32).
// Per D3D11 spec, Enable defaults to FALSE (which blits transparent cursor
// pixels as opaque black). On Windows x64 ABI, the 5th argument (FLOAT Alpha)
// is passed on the stack at [RSP+0x20] as IEEE-754 float32 bits (0x3f800000).
func videoProcessorEnableStreamAlpha(videoCtx, vp *comObject, streamIndex uintptr) bool {
	if videoCtx == nil || videoCtx.vtbl == nil || videoCtx.vtbl[32] == 0 || vp == nil {
		return false
	}
	_, _, _ = syscall.SyscallN(
		videoCtx.vtbl[32],
		uintptr(unsafe.Pointer(videoCtx)),
		uintptr(unsafe.Pointer(vp)),
		streamIndex,
		1,
		uintptr(math.Float32bits(1.0)),
	)
	return true
}
