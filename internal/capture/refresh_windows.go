//go:build windows

package capture

import (
	"encoding/binary"
	"image"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/lxn/win"
)

const (
	qdcOnlyActivePaths          = 0x00000002
	ccdPathActive               = 0x00000001
	ccdPathModeIdxInvalid       = 0xFFFFFFFF
	ccdModeInfoTypeSource       = 1
	ccdModeInfoTypeTarget       = 2
	ccdDeviceInfoGetSourceName  = 1
	errInsufficientBufferWin32  = 122
	enumCurrentSettingsWin32    = ^uint32(0)
)

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor win.RECT
	rcWork    win.RECT
	dwFlags   uint32
	szDevice  [win.CCHDEVICENAME]uint16
}

type ccdLUID struct {
	LowPart  uint32
	HighPart int32
}

type ccdRational struct {
	Numerator   uint32
	Denominator uint32
}

type ccdPathSourceInfo struct {
	AdapterId   ccdLUID
	Id          uint32
	ModeInfoIdx uint32
	StatusFlags uint32
}

type ccdPathTargetInfo struct {
	AdapterId        ccdLUID
	Id               uint32
	ModeInfoIdx      uint32
	OutputTechnology uint32
	Rotation         uint32
	Scaling          uint32
	RefreshRate      ccdRational
	ScanLineOrdering uint32
	TargetAvailable  int32
	StatusFlags      uint32
}

// ccdPathInfo matches Win32 DISPLAYCONFIG_PATH_INFO (72 bytes).
type ccdPathInfo struct {
	SourceInfo ccdPathSourceInfo
	TargetInfo ccdPathTargetInfo
	Flags      uint32
}

// ccdModeInfo matches Win32 DISPLAYCONFIG_MODE_INFO (64 bytes).
type ccdModeInfo struct {
	InfoType  uint32
	Id        uint32
	AdapterId ccdLUID
	Data      [48]byte
}

type ccdDeviceInfoHeader struct {
	Type      uint32
	Size      uint32
	AdapterId ccdLUID
	Id        uint32
}

// ccdSourceDeviceName matches Win32 DISPLAYCONFIG_SOURCE_DEVICE_NAME (84 bytes).
type ccdSourceDeviceName struct {
	Header            ccdDeviceInfoHeader
	ViewGdiDeviceName [win.CCHDEVICENAME]uint16
}

var (
	user32CaptureDLL                  = syscall.NewLazyDLL("user32.dll")
	procEnumDisplayMon                = user32CaptureDLL.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoWCap            = user32CaptureDLL.NewProc("GetMonitorInfoW")
	procEnumDisplaySettingsExWCap     = user32CaptureDLL.NewProc("EnumDisplaySettingsExW")
	procGetDisplayConfigBufferSizesCp = user32CaptureDLL.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfigCap         = user32CaptureDLL.NewProc("QueryDisplayConfig")
	procDisplayConfigGetDeviceInfoCap = user32CaptureDLL.NewProc("DisplayConfigGetDeviceInfo")

	enumMonitorsMu    sync.Mutex
	enumDisplayDriver *uint16
	enumCCDByName     map[string]int
	enumCCDByBounds   map[image.Rectangle]int
	enumMonitorItems  []enumeratedMonitor
	enumMonitorCBOnce sync.Once
	enumMonitorCB     uintptr
)

func queryCCDSourceDeviceName(adapterID ccdLUID, sourceID uint32) string {
	var info ccdSourceDeviceName
	info.Header.Type = ccdDeviceInfoGetSourceName
	info.Header.Size = uint32(unsafe.Sizeof(info))
	info.Header.AdapterId = adapterID
	info.Header.Id = sourceID
	ret, _, _ := procDisplayConfigGetDeviceInfoCap.Call(uintptr(unsafe.Pointer(&info)))
	if ret != 0 {
		return ""
	}
	return syscall.UTF16ToString(info.ViewGdiDeviceName[:])
}

func queryCCDRefreshSamples() []ccdPathSample {
	for attempt := 0; attempt < 4; attempt++ {
		var pathCount, modeCount uint32
		ret, _, _ := procGetDisplayConfigBufferSizesCp.Call(
			uintptr(qdcOnlyActivePaths),
			uintptr(unsafe.Pointer(&pathCount)),
			uintptr(unsafe.Pointer(&modeCount)),
		)
		if ret != 0 || pathCount == 0 {
			return nil
		}
		paths := make([]ccdPathInfo, pathCount)
		var modes []ccdModeInfo
		var modesPtr uintptr
		if modeCount > 0 {
			modes = make([]ccdModeInfo, modeCount)
			modesPtr = uintptr(unsafe.Pointer(&modes[0]))
		}
		ret, _, _ = procQueryDisplayConfigCap.Call(
			uintptr(qdcOnlyActivePaths),
			uintptr(unsafe.Pointer(&pathCount)),
			uintptr(unsafe.Pointer(&paths[0])),
			uintptr(unsafe.Pointer(&modeCount)),
			modesPtr,
			0,
		)
		if ret == errInsufficientBufferWin32 {
			continue
		}
		if ret != 0 {
			return nil
		}
		paths = paths[:pathCount]
		if int(modeCount) <= len(modes) {
			modes = modes[:modeCount]
		}
		samples := make([]ccdPathSample, 0, len(paths))
		for _, p := range paths {
			if p.Flags&ccdPathActive == 0 {
				continue
			}
			sample := ccdPathSample{
				gdiDeviceName: queryCCDSourceDeviceName(p.SourceInfo.AdapterId, p.SourceInfo.Id),
				targetRateNum: p.TargetInfo.RefreshRate.Numerator,
				targetRateDen: p.TargetInfo.RefreshRate.Denominator,
			}
			if p.SourceInfo.ModeInfoIdx != ccdPathModeIdxInvalid && int(p.SourceInfo.ModeInfoIdx) < len(modes) {
				sm := modes[p.SourceInfo.ModeInfoIdx]
				if sm.InfoType == ccdModeInfoTypeSource {
					w := int(binary.LittleEndian.Uint32(sm.Data[0:4]))
					h := int(binary.LittleEndian.Uint32(sm.Data[4:8]))
					x := int(int32(binary.LittleEndian.Uint32(sm.Data[12:16])))
					y := int(int32(binary.LittleEndian.Uint32(sm.Data[16:20])))
					if w > 0 && h > 0 {
						sample.sourceBounds = image.Rect(x, y, x+w, y+h)
						sample.hasBounds = true
					}
				}
			}
			if p.TargetInfo.ModeInfoIdx != ccdPathModeIdxInvalid && int(p.TargetInfo.ModeInfoIdx) < len(modes) {
				tm := modes[p.TargetInfo.ModeInfoIdx]
				if tm.InfoType == ccdModeInfoTypeTarget {
					// DISPLAYCONFIG_TARGET_MODE.targetVideoSignalInfo.vSyncFreq sits at Data[16:24].
					sample.vSyncNum = binary.LittleEndian.Uint32(tm.Data[16:20])
					sample.vSyncDen = binary.LittleEndian.Uint32(tm.Data[20:24])
				}
			}
			samples = append(samples, sample)
		}
		return samples
	}
	return nil
}

func enumDisplaySettingsRefreshHz(deviceName *uint16) int {
	if deviceName == nil {
		return 0
	}
	var dm win.DEVMODE
	dm.DmSize = uint16(unsafe.Sizeof(dm))
	ok, _, _ := procEnumDisplaySettingsExWCap.Call(
		uintptr(unsafe.Pointer(deviceName)),
		uintptr(enumCurrentSettingsWin32),
		uintptr(unsafe.Pointer(&dm)),
		0,
	)
	if ok == 0 {
		return 0
	}
	return snapWindowsRefreshRate(int(dm.DmDisplayFrequency))
}

func gdiDeviceCapsRefreshHz(deviceName *uint16) int {
	if deviceName == nil {
		return 0
	}
	hdc := win.CreateDC(enumDisplayDriver, deviceName, nil, nil)
	if hdc == 0 {
		return 0
	}
	rate := int(win.GetDeviceCaps(hdc, int32(win.VREFRESH)))
	win.DeleteDC(hdc)
	return snapWindowsRefreshRate(rate)
}

func initEnumMonitorCallback() {
	enumDisplayDriver, _ = syscall.UTF16PtrFromString("DISPLAY")
	enumMonitorCB = syscall.NewCallback(func(hMonitor, _ uintptr, _ *win.RECT, _ uintptr) uintptr {
		var mi monitorInfoExW
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		ok, _, _ := procGetMonitorInfoWCap.Call(hMonitor, uintptr(unsafe.Pointer(&mi)))
		if ok == 0 {
			return 1
		}
		bounds := image.Rect(
			int(mi.rcMonitor.Left),
			int(mi.rcMonitor.Top),
			int(mi.rcMonitor.Right),
			int(mi.rcMonitor.Bottom),
		)
		devName := strings.ToUpper(strings.TrimSpace(syscall.UTF16ToString(mi.szDevice[:])))
		ccdHz := enumCCDByName[devName]
		if ccdHz == 0 {
			ccdHz = enumCCDByBounds[bounds]
		}
		enumHz := enumDisplaySettingsRefreshHz(&mi.szDevice[0])
		gdiHz := 0
		if ccdHz == 0 && enumHz == 0 {
			gdiHz = gdiDeviceCapsRefreshHz(&mi.szDevice[0])
		}
		enumMonitorItems = append(enumMonitorItems, enumeratedMonitor{
			bounds:      bounds,
			refreshRate: resolveWindowsMonitorRefreshHz(ccdHz, enumHz, gdiHz),
		})
		return 1
	})
}

func enumerateMonitorRefreshRates() []enumeratedMonitor {
	enumMonitorCBOnce.Do(initEnumMonitorCallback)
	enumMonitorsMu.Lock()
	defer enumMonitorsMu.Unlock()
	enumCCDByName, enumCCDByBounds = buildCCDRefreshLookup(queryCCDRefreshSamples())
	enumMonitorItems = nil
	_, _, _ = procEnumDisplayMon.Call(0, 0, enumMonitorCB, 0)
	out := make([]enumeratedMonitor, len(enumMonitorItems))
	copy(out, enumMonitorItems)
	enumMonitorItems = nil
	enumCCDByName = nil
	enumCCDByBounds = nil
	return out
}

func displayRefreshRates(count int) []int {
	rates := make([]int, count)
	items := enumerateMonitorRefreshRates()
	for i := 0; i < count && i < len(items); i++ {
		if items[i].refreshRate > 0 {
			rates[i] = items[i].refreshRate
		}
	}
	return rates
}

func displayRefreshRatesForMonitors(monitors []Monitor) []int {
	return matchMonitorRefreshRates(monitors, enumerateMonitorRefreshRates())
}
