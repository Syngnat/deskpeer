//go:build windows

package vdd

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	qdcAllPaths        = 0x00000001
	qdcOnlyActivePaths = 0x00000002

	sdcTopologyInternal        = 0x00000001
	sdcTopologyExtend          = 0x00000004
	sdcUseSuppliedDisplayCfg   = 0x00000020
	sdcUseDatabaseCurrent      = 0x0000000F
	sdcValidate                = 0x00000040
	sdcApply                   = 0x00000080
	sdcNoOptimization          = 0x00000100
	sdcAllowChanges            = 0x00000400

	displayConfigPathActive         = 0x00000001
	displayConfigPathModeIdxInvalid = 0xFFFFFFFF

	displayConfigModeInfoTypeSource = 1
	displayConfigModeInfoTypeTarget = 2

	displayConfigPixelFormat32BPP = 4

	displayConfigDeviceInfoGetAdapterName = 4
)

var (
	modUser32CCD                    = windows.NewLazySystemDLL("user32.dll")
	procGetDisplayConfigBufferSizes = modUser32CCD.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfig          = modUser32CCD.NewProc("QueryDisplayConfig")
	procSetDisplayConfig            = modUser32CCD.NewProc("SetDisplayConfig")
	procDisplayConfigGetDeviceInfo  = modUser32CCD.NewProc("DisplayConfigGetDeviceInfo")
)

type luid struct {
	LowPart  uint32
	HighPart int32
}

type displayConfigRational struct {
	Numerator   uint32
	Denominator uint32
}

type displayConfigPathSourceInfo struct {
	AdapterId   luid
	Id          uint32
	ModeInfoIdx uint32
	StatusFlags uint32
}

type displayConfigPathTargetInfo struct {
	AdapterId        luid
	Id               uint32
	ModeInfoIdx      uint32
	OutputTechnology uint32
	Rotation         uint32
	Scaling          uint32
	RefreshRate      displayConfigRational
	ScanLineOrdering uint32
	TargetAvailable  int32
	StatusFlags      uint32
}

// displayConfigPathInfo matches Win32 DISPLAYCONFIG_PATH_INFO (72 bytes).
type displayConfigPathInfo struct {
	SourceInfo displayConfigPathSourceInfo
	TargetInfo displayConfigPathTargetInfo
	Flags      uint32
}

// displayConfigModeInfo matches Win32 DISPLAYCONFIG_MODE_INFO (64 bytes).
type displayConfigModeInfo struct {
	InfoType  uint32
	Id        uint32
	AdapterId luid
	Data      [48]byte
}

type displayConfigDeviceInfoHeader struct {
	Type      uint32
	Size      uint32
	AdapterId luid
	Id        uint32
}

// displayConfigAdapterName matches Win32 DISPLAYCONFIG_ADAPTER_NAME (276 bytes).
type displayConfigAdapterName struct {
	Header            displayConfigDeviceInfoHeader
	AdapterDevicePath [128]uint16
}

// TopologySnapshot stores the exact active Windows display topology before
// entering virtual-display privacy blackout so Disable can restore it cleanly.
type TopologySnapshot struct {
	paths       []displayConfigPathInfo
	modes       []displayConfigModeInfo
	PrimaryMode Mode
}

func queryDisplayConfig(flags uint32) ([]displayConfigPathInfo, []displayConfigModeInfo, error) {
	for attempt := 0; attempt < 4; attempt++ {
		var pathCount, modeCount uint32
		ret, _, _ := procGetDisplayConfigBufferSizes.Call(
			uintptr(flags),
			uintptr(unsafe.Pointer(&pathCount)),
			uintptr(unsafe.Pointer(&modeCount)),
		)
		if ret != 0 {
			return nil, nil, fmt.Errorf("GetDisplayConfigBufferSizes(0x%x): error %d", flags, ret)
		}
		if pathCount == 0 {
			return nil, nil, nil
		}
		paths := make([]displayConfigPathInfo, pathCount)
		var modes []displayConfigModeInfo
		var modesPtr uintptr
		if modeCount > 0 {
			modes = make([]displayConfigModeInfo, modeCount)
			modesPtr = uintptr(unsafe.Pointer(&modes[0]))
		}
		ret, _, _ = procQueryDisplayConfig.Call(
			uintptr(flags),
			uintptr(unsafe.Pointer(&pathCount)),
			uintptr(unsafe.Pointer(&paths[0])),
			uintptr(unsafe.Pointer(&modeCount)),
			modesPtr,
			0,
		)
		if ret == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if ret != 0 {
			return nil, nil, fmt.Errorf("QueryDisplayConfig(0x%x): error %d", flags, ret)
		}
		return paths[:pathCount], modes[:modeCount], nil
	}
	return nil, nil, errors.New("QueryDisplayConfig repeatedly returned ERROR_INSUFFICIENT_BUFFER")
}

func queryAdapterDevicePath(adapterID luid) string {
	var info displayConfigAdapterName
	info.Header.Type = displayConfigDeviceInfoGetAdapterName
	info.Header.Size = uint32(unsafe.Sizeof(info))
	info.Header.AdapterId = adapterID
	ret, _, _ := procDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&info)))
	if ret != 0 {
		return ""
	}
	return windows.UTF16ToString(info.AdapterDevicePath[:])
}

func extractPrimaryMode(paths []displayConfigPathInfo, modes []displayConfigModeInfo) Mode {
	fallback := Mode{Width: 1920, Height: 1080, Sync: 60}
	var best Mode
	for _, p := range paths {
		if p.Flags&displayConfigPathActive == 0 {
			continue
		}
		if p.SourceInfo.ModeInfoIdx == displayConfigPathModeIdxInvalid || int(p.SourceInfo.ModeInfoIdx) >= len(modes) {
			continue
		}
		sm := modes[p.SourceInfo.ModeInfoIdx]
		if sm.InfoType != displayConfigModeInfoTypeSource {
			continue
		}
		w := binary.LittleEndian.Uint32(sm.Data[0:4])
		h := binary.LittleEndian.Uint32(sm.Data[4:8])
		posX := int32(binary.LittleEndian.Uint32(sm.Data[12:16]))
		posY := int32(binary.LittleEndian.Uint32(sm.Data[16:20]))
		hz := uint32(60)
		if p.TargetInfo.RefreshRate.Denominator > 0 && p.TargetInfo.RefreshRate.Numerator > 0 {
			hz = (p.TargetInfo.RefreshRate.Numerator + p.TargetInfo.RefreshRate.Denominator/2) / p.TargetInfo.RefreshRate.Denominator
		}
		m := Mode{Width: w, Height: h, Sync: hz}
		if posX == 0 && posY == 0 {
			return clampMode(m)
		}
		if best.Width == 0 {
			best = clampMode(m)
		}
	}
	if best.Width > 0 {
		return best
	}
	return fallback
}

// CaptureActiveTopology snapshots all currently active Windows display paths and modes.
func CaptureActiveTopology() (*TopologySnapshot, error) {
	paths, modes, err := queryDisplayConfig(qdcOnlyActivePaths)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, errors.New("no active physical displays detected")
	}
	return &TopologySnapshot{
		paths:       append([]displayConfigPathInfo(nil), paths...),
		modes:       append([]displayConfigModeInfo(nil), modes...),
		PrimaryMode: extractPrimaryMode(paths, modes),
	}, nil
}

func findVirtualDisplayPath(timeout time.Duration) (displayConfigPathInfo, bool, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		paths, _, err := queryDisplayConfig(qdcAllPaths)
		if err != nil {
			return displayConfigPathInfo{}, false, err
		}
		for _, p := range paths {
			if p.TargetInfo.TargetAvailable == 0 {
				continue
			}
			devPath := queryAdapterDevicePath(p.TargetInfo.AdapterId)
			if devPath == "" {
				devPath = queryAdapterDevicePath(p.SourceInfo.AdapterId)
			}
			if IsVirtualAdapterDevicePath(devPath) {
				return p, true, nil
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return displayConfigPathInfo{}, false, nil
}

func updateMonitorModesWithRetry(adapter *Adapter, connectorIndex uint32, modes []Mode, attempts int) error {
	if adapter == nil || len(modes) == 0 {
		return nil
	}
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := adapter.UpdateModes(connectorIndex, modes); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i+1 < attempts {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return lastErr
}

func trySwitchVirtualExplicitMode(vddPath displayConfigPathInfo, mode Mode, validateFlags, applyFlags uint32) bool {
	if mode.Width < 640 || mode.Height < 480 {
		return false
	}
	target := vddPath
	target.Flags = displayConfigPathActive
	target.SourceInfo.ModeInfoIdx = 0
	target.TargetInfo.ModeInfoIdx = displayConfigPathModeIdxInvalid

	var srcMode displayConfigModeInfo
	srcMode.InfoType = displayConfigModeInfoTypeSource
	srcMode.Id = vddPath.SourceInfo.Id
	srcMode.AdapterId = vddPath.SourceInfo.AdapterId
	binary.LittleEndian.PutUint32(srcMode.Data[0:4], mode.Width)
	binary.LittleEndian.PutUint32(srcMode.Data[4:8], mode.Height)
	binary.LittleEndian.PutUint32(srcMode.Data[8:12], displayConfigPixelFormat32BPP)
	// Position (0, 0) leaves bytes [12:20] zeroed.

	single := []displayConfigPathInfo{target}
	modes := []displayConfigModeInfo{srcMode}
	ret, _, _ := procSetDisplayConfig.Call(
		uintptr(len(single)),
		uintptr(unsafe.Pointer(&single[0])),
		uintptr(len(modes)),
		uintptr(unsafe.Pointer(&modes[0])),
		uintptr(validateFlags),
	)
	if ret != 0 {
		return false
	}
	ret, _, _ = procSetDisplayConfig.Call(
		uintptr(len(single)),
		uintptr(unsafe.Pointer(&single[0])),
		uintptr(len(modes)),
		uintptr(unsafe.Pointer(&modes[0])),
		uintptr(applyFlags),
	)
	return ret == 0
}

// switchToVirtualOnly activates ONLY vddPath and deactivates all physical displays
// without saving to Windows's persistent display database (no SDC_SAVE_TO_DATABASE),
// so crashes/reboots automatically fall back to the physical monitors.
// It first attempts an explicit source mode matching preferred (and then
// 1920x1080 as a high-res fallback) so Windows CCD never drops a virtual
// monitor down to a 1024x768 fallback mode when validation declines an exotic
// preferred mode.
func switchToVirtualOnly(vddPath displayConfigPathInfo, preferred Mode) error {
	validateFlags := uint32(sdcValidate | sdcUseSuppliedDisplayCfg | sdcAllowChanges)
	applyFlags := uint32(sdcApply | sdcUseSuppliedDisplayCfg | sdcAllowChanges | sdcNoOptimization)

	if trySwitchVirtualExplicitMode(vddPath, preferred, validateFlags, applyFlags) {
		return nil
	}
	if preferred.Width != 1920 || preferred.Height != 1080 {
		if trySwitchVirtualExplicitMode(vddPath, Mode{Width: 1920, Height: 1080, Sync: 60}, validateFlags, applyFlags) {
			return nil
		}
	}

	target := vddPath
	target.Flags = displayConfigPathActive
	target.SourceInfo.ModeInfoIdx = displayConfigPathModeIdxInvalid
	target.TargetInfo.ModeInfoIdx = displayConfigPathModeIdxInvalid

	single := []displayConfigPathInfo{target}
	ret, _, _ := procSetDisplayConfig.Call(
		uintptr(len(single)),
		uintptr(unsafe.Pointer(&single[0])),
		0,
		0,
		uintptr(validateFlags),
	)
	if ret != 0 {
		return fmt.Errorf("SetDisplayConfig(SDC_VALIDATE virtual-only) failed: error %d", ret)
	}

	ret, _, _ = procSetDisplayConfig.Call(
		uintptr(len(single)),
		uintptr(unsafe.Pointer(&single[0])),
		0,
		0,
		uintptr(applyFlags),
	)
	if ret != 0 {
		return fmt.Errorf("SetDisplayConfig(SDC_APPLY virtual-only) failed: error %d", ret)
	}
	return nil
}

// RestoreTopology restores a previously captured physical display topology,
// falling back to Windows database / extend / internal topologies if needed.
func RestoreTopology(snap *TopologySnapshot) error {
	if snap != nil && len(snap.paths) > 0 {
		paths := append([]displayConfigPathInfo(nil), snap.paths...)
		modes := append([]displayConfigModeInfo(nil), snap.modes...)
		var modesPtr uintptr
		if len(modes) > 0 {
			modesPtr = uintptr(unsafe.Pointer(&modes[0]))
		}
		ret, _, _ := procSetDisplayConfig.Call(
			uintptr(len(paths)),
			uintptr(unsafe.Pointer(&paths[0])),
			uintptr(len(modes)),
			modesPtr,
			uintptr(sdcApply|sdcUseSuppliedDisplayCfg|sdcAllowChanges),
		)
		if ret == 0 {
			return nil
		}
	}

	// Fallback chain if exact saved modes were invalidated (e.g. physical monitor hot-swapped).
	for _, fallbackFlags := range []uint32{
		sdcApply | sdcUseDatabaseCurrent,
		sdcApply | sdcTopologyExtend,
		sdcApply | sdcTopologyInternal,
	} {
		ret, _, _ := procSetDisplayConfig.Call(0, 0, 0, 0, uintptr(fallbackFlags))
		if ret == 0 {
			return nil
		}
	}
	return errors.New("SetDisplayConfig failed to restore physical display topology")
}

// PrivacySession manages one complete virtual-display privacy blackout lifecycle:
// snapshot physical displays -> plug in DeskPeer virtual monitor matching primary
// resolution -> switch CCD to virtual-only (turning off physical outputs) ->
// restore physical displays before unplugging virtual monitor on Stop.
type PrivacySession struct {
	mu       sync.Mutex
	adapter  *Adapter
	snapshot *TopologySnapshot
	active   bool
}

// StartPrivacySession activates hardware-level privacy blackout via DeskPeerIddDriver.
func StartPrivacySession() (*PrivacySession, error) {
	snap, err := CaptureActiveTopology()
	if err != nil {
		return nil, fmt.Errorf("snapshot physical displays: %w", err)
	}
	// Refuse if the only active display is already our own virtual display.
	onlyVirtual := true
	for _, p := range snap.paths {
		if !IsVirtualAdapterDevicePath(queryAdapterDevicePath(p.SourceInfo.AdapterId)) {
			onlyVirtual = false
			break
		}
	}
	if onlyVirtual {
		return nil, errors.New("no physical display found to blank")
	}

	adapter, err := OpenAdapter(10 * time.Second)
	if err != nil {
		return nil, err
	}
	cleanupAdapter := true
	defer func() {
		if cleanupAdapter {
			adapter.Close()
		}
	}()

	mode := SelectHeadlessMode(Mode{}, snap.PrimaryMode)
	edid := EDIDStandardFHD
	if mode.Width >= 2560 || mode.Height >= 1440 {
		edid = EDIDStandardQHD
	}
	if err := adapter.PlugIn(0, edid); err != nil {
		return nil, err
	}
	desiredModes := NormalizeDesiredModes(mode)
	updateErr := updateMonitorModesWithRetry(adapter, 0, desiredModes, 3)

	vddPath, found, err := findVirtualDisplayPath(6 * time.Second)
	if err != nil {
		return nil, fmt.Errorf("locate virtual display path: %w", err)
	}
	if !found {
		return nil, errors.New("DeskPeer virtual display did not enumerate in Windows Display Config")
	}
	if updateErr != nil {
		_ = updateMonitorModesWithRetry(adapter, 0, desiredModes, 3)
	}

	if err := switchToVirtualOnly(vddPath, mode); err != nil {
		return nil, err
	}

	cleanupAdapter = false
	return &PrivacySession{
		adapter:  adapter,
		snapshot: snap,
		active:   true,
	}, nil
}

// Stop restores the original physical display topology first and then unplugs
// and closes the virtual display adapter. Safe to call multiple times.
func (s *PrivacySession) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.active = false
	snap := s.snapshot
	adapter := s.adapter
	s.snapshot = nil
	s.adapter = nil
	s.mu.Unlock()

	restoreErr := RestoreTopology(snap)
	if adapter != nil {
		adapter.Close()
	}
	if restoreErr != nil {
		// Retry once after unplugging the virtual adapter so Windows fallback
		// topologies can only activate physical displays.
		_ = RestoreTopology(snap)
	}
}
