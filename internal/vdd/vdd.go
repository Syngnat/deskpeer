package vdd

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	// MinWindowsBuildForIDD is Windows 10 1803 (Build 17134), the minimum OS build
	// shipping both UMDF 2.25 and IddCx 1.2 (which includes Windows 10 1809 /
	// Enterprise LTSC 2019 Build 17763).
	MinWindowsBuildForIDD uint32 = 17134

	HardwareID       = "DeskPeerIddDriver"
	EnumeratorName   = "DeskPeerIdd"
	InstanceID       = "DeskPeerIddDriver"
	INFFileName      = "DeskPeerIddDriver.inf"
	DLLFileName      = "DeskPeerIddDriver.dll"
	CatFileName      = "DeskPeerIddDriver.cat"
	CertFileName     = "DeskPeerIddDriver.cer"
	CertSubjectMatch = "DeskPeer Virtual Display Driver"

	DriverPackagePrefix = "deskpeeridddriver.inf_"

	MaxMonitors = 4
	MaxModes    = 32

	EDIDStandardFHD uint32 = 0
	EDIDStandardQHD uint32 = 1
	EDIDNone        uint32 = 0xFFFFFFFF

	// CTL_CODE(IOCTL_CHANGER_BASE=0x30, fn, METHOD_BUFFERED=0, FILE_READ|FILE_WRITE=3)
	// Must stay byte-for-byte in sync with drivers/windows/deskpeer-idd/Public.h.
	IOCTLPlugIn      uint32 = (0x30 << 16) | (3 << 14) | (0x801 << 2) | 0
	IOCTLPlugOut     uint32 = (0x30 << 16) | (3 << 14) | (0x802 << 2) | 0
	IOCTLUpdateModes uint32 = (0x30 << 16) | (3 << 14) | (0x803 << 2) | 0
)

var (
	// ErrUnsupported indicates the host OS/architecture does not support DeskPeer's
	// Windows Virtual Display Driver (IddCx 1.2).
	ErrUnsupported = errors.New("virtual display driver requires 64-bit Windows 10 1803+ (Build 17134+)")

	// ErrDriverNotInstalled indicates DeskPeerIddDriver has not been staged in the
	// Windows Driver Store yet.
	ErrDriverNotInstalled = errors.New("DeskPeer Virtual Display Driver is not installed")

	// ErrPrivilegeRequired indicates creating/controlling the virtual display
	// adapter requires Administrator or LocalSystem (DeskPeer System Service).
	ErrPrivilegeRequired = errors.New("DeskPeer System Service (LocalSystem) or Administrator privileges are required for virtual display mode")

	// ErrAlreadyVirtual indicates DeskPeer's virtual display is already the only
	// active monitor (for example, privacy curtain or an earlier headless session).
	ErrAlreadyVirtual = errors.New("DeskPeer virtual display is already active")
)

// Mode describes one virtual monitor resolution and refresh rate.
type Mode struct {
	Width  uint32
	Height uint32
	Sync   uint32
}

// Status summarizes the local host's virtual display driver readiness.
type Status struct {
	SupportedOS bool
	Installed   bool
	Bundled     bool
	BundleDir   string
}

// SupportsOS reports whether the Windows major/build version supports IddCx 1.2
// and UMDF 2.25.
func SupportsOS(major, build uint32) bool {
	if major > 10 {
		return true
	}
	return major == 10 && build >= MinWindowsBuildForIDD
}

// SupportsArch reports whether DeskPeer ships DeskPeerIddDriver for goarch.
// Currently DeskPeer bundles the x64 (amd64) driver; Windows ARM64 systems run
// Windows 10 2004+ / Windows 11 with native WDA_EXCLUDEFROMCAPTURE.
func SupportsArch(goarch string) bool {
	return strings.EqualFold(strings.TrimSpace(goarch), "amd64")
}

// IsDriverPackageKey reports whether a HKLM\SYSTEM\DriverDatabase\DriverPackages
// subkey name belongs to DeskPeerIddDriver.
func IsDriverPackageKey(subkeyName string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(subkeyName)), DriverPackagePrefix)
}

// IsVirtualAdapterDevicePath reports whether a Windows CCD
// DISPLAYCONFIG_ADAPTER_NAME device path belongs to DeskPeerIddDriver.
func IsVirtualAdapterDevicePath(devicePath string) bool {
	lower := strings.ToLower(strings.TrimSpace(devicePath))
	if lower == "" {
		return false
	}
	return strings.Contains(lower, "deskpeeridd")
}

// NormalizeDesiredModes constructs a deduplicated, bounded mode list with the
// host's primary physical mode first, followed by safe standard fallbacks.
func NormalizeDesiredModes(preferred Mode) []Mode {
	candidates := []Mode{
		clampMode(preferred),
		{Width: 1920, Height: 1080, Sync: 60},
		{Width: 1600, Height: 900, Sync: 60},
		{Width: 1366, Height: 768, Sync: 60},
		{Width: 1280, Height: 720, Sync: 60},
	}
	seen := make(map[Mode]struct{}, len(candidates))
	out := make([]Mode, 0, len(candidates))
	for _, m := range candidates {
		if m.Width == 0 || m.Height == 0 || m.Sync == 0 {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
		if len(out) >= MaxModes {
			break
		}
	}
	return out
}

// IsLowResFallbackMode reports whether m looks like a Windows simulated or
// Microsoft Basic Display Adapter fallback resolution (for example 1024x768,
// 800x600, or 640x480) that should not be cloned onto a headless virtual
// display. Standard HD and laptop panels (>= 1280x720, including 1366x768) are
// preserved.
func IsLowResFallbackMode(m Mode) bool {
	return m.Width < 1280 || m.Height < 720
}

// SelectHeadlessMode chooses the virtual display mode for a headless /
// lid-closed Windows session. It prefers preferred, then primarySnapshot, while
// rejecting invalid or low-resolution simulated-display fallback modes
// (<= 1024x768) in favor of 1920x1080 (preserving any valid >= 60 Hz refresh
// preference).
func SelectHeadlessMode(preferred, primarySnapshot Mode) Mode {
	syncHz := uint32(60)
	if preferred.Sync >= 60 {
		syncHz = preferred.Sync
	} else if primarySnapshot.Sync >= 60 {
		syncHz = primarySnapshot.Sync
	}
	if !IsLowResFallbackMode(preferred) {
		m := preferred
		if m.Sync < 60 {
			m.Sync = syncHz
		}
		return clampMode(m)
	}
	if !IsLowResFallbackMode(primarySnapshot) {
		m := primarySnapshot
		if m.Sync < 60 {
			m.Sync = syncHz
		}
		return clampMode(m)
	}
	return clampMode(Mode{Width: 1920, Height: 1080, Sync: syncHz})
}

func clampMode(m Mode) Mode {
	if m.Width < 640 || m.Height < 480 {
		return Mode{Width: 1920, Height: 1080, Sync: 60}
	}
	if m.Width > 3840 {
		m.Width = 3840
	}
	if m.Height > 2160 {
		m.Height = 2160
	}
	// Ensure even dimensions for YUV 4:2:0 encoders.
	m.Width &^= 1
	m.Height &^= 1
	if m.Sync < 60 {
		m.Sync = 60
	} else if m.Sync > 144 {
		m.Sync = 144
	}
	return m
}

// EncodePlugIn serializes DeskPeerCtlPlugIn (24 bytes) for IOCTL_DESKPEER_IDD_PLUG_IN.
func EncodePlugIn(connectorIndex, edid uint32, containerID [16]byte) []byte {
	buf := make([]byte, 24)
	binary.LittleEndian.PutUint32(buf[0:4], connectorIndex)
	binary.LittleEndian.PutUint32(buf[4:8], edid)
	copy(buf[8:24], containerID[:])
	return buf
}

// EncodePlugOut serializes DeskPeerCtlPlugOut (4 bytes) for IOCTL_DESKPEER_IDD_PLUG_OUT.
func EncodePlugOut(connectorIndex uint32) []byte {
	buf := make([]byte, 4)
	binary.LittleEndian.PutUint32(buf[0:4], connectorIndex)
	return buf
}

// EncodeUpdateModes serializes DeskPeerCtlMonitorModes (8 + 12*N bytes) for
// IOCTL_DESKPEER_IDD_UPDATE_MONITOR_MODE.
func EncodeUpdateModes(connectorIndex uint32, modes []Mode) ([]byte, error) {
	if len(modes) == 0 || len(modes) > MaxModes {
		return nil, fmt.Errorf("invalid virtual monitor mode count %d", len(modes))
	}
	buf := make([]byte, 8+12*len(modes))
	binary.LittleEndian.PutUint32(buf[0:4], connectorIndex)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(modes)))
	for i, m := range modes {
		off := 8 + i*12
		binary.LittleEndian.PutUint32(buf[off:off+4], m.Width)
		binary.LittleEndian.PutUint32(buf[off+4:off+8], m.Height)
		binary.LittleEndian.PutUint32(buf[off+8:off+12], m.Sync)
	}
	return buf, nil
}
