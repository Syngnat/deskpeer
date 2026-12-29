//go:build windows

package vdd

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// HeadlessSession owns a DeskPeerIddDriver virtual monitor plugged in to keep
// headless or lid-closed Windows hosts capturable via DXGI Desktop Duplication.
// Unlike PrivacySession, it works when zero physical displays are active as
// well as when a closed laptop panel remains enumerated but cannot produce
// frames. Stopping the session restores any snapshotted physical topology and
// unplugs the virtual monitor; process crashes tear down the software device
// automatically via SWDeviceLifetimeHandle.
type HeadlessSession struct {
	mu       sync.Mutex
	adapter  *Adapter
	snapshot *TopologySnapshot
	active   bool
}

// StartHeadlessSession attaches a DeskPeerIddDriver virtual display using
// preferred (or the host's prior primary mode / 1920x1080@60Hz) without saving
// to Windows's persistent display database.
func StartHeadlessSession(preferred Mode) (*HeadlessSession, error) {
	if !SupportsHostOS() {
		return nil, ErrUnsupported
	}
	if !IsDriverInstalled() {
		return nil, ErrDriverNotInstalled
	}

	var snap *TopologySnapshot
	if existing, err := CaptureActiveTopology(); err == nil && existing != nil && len(existing.paths) > 0 {
		onlyVirtual := true
		for _, p := range existing.paths {
			if !IsVirtualAdapterDevicePath(queryAdapterDevicePath(p.SourceInfo.AdapterId)) {
				onlyVirtual = false
				break
			}
		}
		if onlyVirtual {
			return nil, ErrAlreadyVirtual
		}
		snap = existing
	}

	var primarySnap Mode
	if snap != nil {
		primarySnap = snap.PrimaryMode
	}
	mode := SelectHeadlessMode(preferred, primarySnap)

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
		// IddCxMonitorUpdateModes can race monitor arrival right after PlugIn;
		// retry once Windows Display Config reports the virtual target available.
		_ = updateMonitorModesWithRetry(adapter, 0, desiredModes, 3)
	}

	if err := switchToVirtualOnly(vddPath, mode); err != nil {
		return nil, err
	}

	cleanupAdapter = false
	return &HeadlessSession{
		adapter:  adapter,
		snapshot: snap,
		active:   true,
	}, nil
}

// Stop restores any previously active physical display topology and unplugs the
// headless virtual monitor. Safe to call multiple times.
func (s *HeadlessSession) Stop() {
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

	if snap != nil {
		restoreErr := RestoreTopology(snap)
		if adapter != nil {
			adapter.Close()
		}
		if restoreErr != nil {
			_ = RestoreTopology(snap)
		}
		return
	}

	if adapter != nil {
		adapter.Close()
	}
	// If the laptop lid was reopened or a monitor was plugged in while headless,
	// nudge Windows to re-apply the persisted physical display database.
	_, _, _ = procSetDisplayConfig.Call(0, 0, 0, 0, uintptr(sdcApply|sdcUseDatabaseCurrent))
}
