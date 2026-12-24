//go:build windows

package capture

import (
	"encoding/binary"
	"image"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

const (
	qdcOnlyActivePaths         = 0x00000002
	qdcVirtualModeAware        = 0x00000010
	ccdPathActive              = 0x00000001
	ccdPathModeIdxInvalid      = 0xFFFFFFFF
	ccdModeInfoTypeSource      = 1
	ccdModeInfoTypeTarget      = 2
	ccdDeviceInfoGetSourceName = 1
	errInsufficientBufferWin32 = 122
	enumCurrentSettingsWin32   = ^uint32(0)
)

// winDisplayDevMode matches Win32 DEVMODEW (220 bytes) using the display-device
// union member (POINTL dmPosition at offset 76) so EnumDisplaySettingsExW yields
// both physical pixel bounds (matching screenshot.GetDisplayBounds under DPI
// scaling) and active DmDisplayFrequency.
type winDisplayDevMode struct {
	DmDeviceName         [win.CCHDEVICENAME]uint16
	DmSpecVersion        uint16
	DmDriverVersion      uint16
	DmSize               uint16
	DmDriverExtra        uint16
	DmFields             uint32
	DmPositionX          int32
	DmPositionY          int32
	DmDisplayOrientation uint32
	DmDisplayFixedOutput uint32
	DmColor              int16
	DmDuplex             int16
	DmYResolution        int16
	DmTTOption           int16
	DmCollate            int16
	DmFormName           [win.CCHFORMNAME]uint16
	DmLogPixels          uint16
	DmBitsPerPel         uint32
	DmPelsWidth          uint32
	DmPelsHeight         uint32
	DmDisplayFlags       uint32
	DmDisplayFrequency   uint32
	DmICMMethod          uint32
	DmICMIntent          uint32
	DmMediaType          uint32
	DmDitherType         uint32
	DmReserved1          uint32
	DmReserved2          uint32
	DmPanningWidth       uint32
	DmPanningHeight      uint32
}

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
	if samples := queryCCDRefreshSamplesWithFlags(qdcOnlyActivePaths | qdcVirtualModeAware); len(samples) > 0 {
		return samples
	}
	return queryCCDRefreshSamplesWithFlags(qdcOnlyActivePaths)
}

func queryCCDRefreshSamplesWithFlags(flags uint32) []ccdPathSample {
	for attempt := 0; attempt < 4; attempt++ {
		var pathCount, modeCount uint32
		ret, _, _ := procGetDisplayConfigBufferSizesCp.Call(
			uintptr(flags),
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
			uintptr(flags),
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

func enumDisplaySettingsInfo(deviceName *uint16) (hz int, physBounds image.Rectangle, hasPhysBounds bool) {
	if deviceName == nil {
		return 0, image.Rectangle{}, false
	}
	var dm winDisplayDevMode
	dm.DmSize = uint16(unsafe.Sizeof(dm))
	ok, _, _ := procEnumDisplaySettingsExWCap.Call(
		uintptr(unsafe.Pointer(deviceName)),
		uintptr(enumCurrentSettingsWin32),
		uintptr(unsafe.Pointer(&dm)),
		0,
	)
	if ok == 0 {
		return 0, image.Rectangle{}, false
	}
	if dm.DmPelsWidth > 0 && dm.DmPelsHeight > 0 {
		x := int(dm.DmPositionX)
		y := int(dm.DmPositionY)
		physBounds = image.Rect(x, y, x+int(dm.DmPelsWidth), y+int(dm.DmPelsHeight))
		hasPhysBounds = true
	}
	return snapWindowsRefreshRate(int(dm.DmDisplayFrequency)), physBounds, hasPhysBounds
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
		logicalBounds := image.Rect(
			int(mi.rcMonitor.Left),
			int(mi.rcMonitor.Top),
			int(mi.rcMonitor.Right),
			int(mi.rcMonitor.Bottom),
		)
		enumHz, physBounds, hasPhys := enumDisplaySettingsInfo(&mi.szDevice[0])
		bounds := logicalBounds
		if hasPhys {
			bounds = physBounds
		}
		devName := strings.ToUpper(strings.TrimSpace(syscall.UTF16ToString(mi.szDevice[:])))
		ccdHz := enumCCDByName[devName]
		if ccdHz == 0 && hasPhys {
			ccdHz = enumCCDByBounds[physBounds]
		}
		if ccdHz == 0 {
			ccdHz = enumCCDByBounds[logicalBounds]
		}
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

func enumerateMonitorRefreshRatesDirect() []enumeratedMonitor {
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

func maxEnumeratedRefreshHz(items []enumeratedMonitor) int {
	best := 0
	for _, it := range items {
		if it.refreshRate > best {
			best = it.refreshRate
		}
	}
	return best
}

const inputDesktopRefreshProbeTimeout = 250 * time.Millisecond

func enumerateMonitorRefreshRates() []enumeratedMonitor {
	items := enumerateMonitorRefreshRatesDirect()
	if len(items) > 0 && maxEnumeratedRefreshHz(items) > 60 {
		return items
	}
	if alt := enumerateMonitorRefreshRatesOnInputDesktop(len(items) > 0); len(alt) > 0 && (len(items) == 0 || maxEnumeratedRefreshHz(alt) > maxEnumeratedRefreshHz(items)) {
		return alt
	}
	return items
}

// enumerateMonitorRefreshRatesOnInputDesktop attaches a short-lived worker
// thread to the active WinSta0 input desktop when the caller (e.g. a LocalSystem
// host service thread) is bound to a different desktop where QueryDisplayConfig
// or EnumDisplayMonitors returns empty or 60 Hz fallback topologies.
func enumerateMonitorRefreshRatesOnInputDesktop(hadItems bool) []enumeratedMonitor {
	if procDXGIOpenInputDesktop.Find() != nil || procDXGISetThreadDesktop.Find() != nil {
		return nil
	}
	origDesk, _, _ := procDXGIGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	hDesk, _, _ := procDXGIOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
	if hDesk == 0 {
		return nil
	}
	if origDesk != 0 && shouldSkipInputDesktopRefreshProbe(hadItems, dxgiDesktopName(origDesk), dxgiDesktopName(hDesk)) {
		_, _, _ = procDXGICloseDesktop.Call(hDesk)
		return nil
	}
	done := make(chan []enumeratedMonitor, 1)
	go func(desk uintptr) {
		runtime.LockOSThread()
		desktopAttached := false
		defer func() {
			if !desktopAttached {
				runtime.UnlockOSThread()
			}
		}()
		workerOrigDesk, _, _ := procDXGIGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
		if ok, _, _ := procDXGISetThreadDesktop.Call(desk); ok == 0 {
			_, _, _ = procDXGICloseDesktop.Call(desk)
			done <- nil
			return
		}
		desktopAttached = true
		res := enumerateMonitorRefreshRatesDirect()
		if workerOrigDesk != 0 && workerOrigDesk != desk {
			if ok, _, _ := procDXGISetThreadDesktop.Call(workerOrigDesk); ok != 0 {
				desktopAttached = false
			}
		}
		if ok, _, _ := procDXGICloseDesktop.Call(desk); ok == 0 {
			go closeDeferredDXGIDesktop(desk)
		}
		done <- res
	}(hDesk)
	select {
	case res := <-done:
		return res
	case <-time.After(inputDesktopRefreshProbeTimeout):
		return nil
	}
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
