package input

// Cursor shape tokens synchronized between host OS and controller UI.
const (
	CursorDefault    = "default"
	CursorPointer    = "pointer"
	CursorText       = "text"
	CursorMove       = "move"
	CursorResizeEW   = "resize-ew"
	CursorResizeNS   = "resize-ns"
	CursorResizeNWSE = "resize-nwse"
	CursorResizeNESW = "resize-nesw"
	CursorNotAllowed = "not-allowed"
	CursorCrosshair  = "crosshair"
	CursorProgress   = "progress"
	CursorWait       = "wait"
	CursorHelp       = "help"
	CursorNone       = "none"
)

// mapCursorHandle resolves a native cursor visibility flag and handle into a
// platform-neutral DeskPeer cursor shape token.
func mapCursorHandle(showing bool, handle uintptr, known map[uintptr]string) string {
	return resolveCursorShape(showing, handle, known, nil, nil)
}

// resolveCursorShape resolves a native cursor visibility flag and handle into a
// DeskPeer cursor shape token, falling back to bitmap/hotspot fingerprint
// matching when an application supplies a non-shared or DPI-scaled copy of a
// standard OS cursor (common in Chromium, Electron, and custom Win32 toolkits).
func resolveCursorShape(
	showing bool,
	handle uintptr,
	knownHandles map[uintptr]string,
	fingerprintFn func(uintptr) (uint64, bool),
	knownFingerprints map[uint64]string,
) string {
	if !showing {
		return CursorNone
	}
	if shape, ok := knownHandles[handle]; ok && shape != "" {
		return shape
	}
	if handle != 0 && fingerprintFn != nil && len(knownFingerprints) > 0 {
		if fp, ok := fingerprintFn(handle); ok && fp != 0 {
			if shape, matched := knownFingerprints[fp]; matched && shape != "" {
				return shape
			}
		}
	}
	return CursorDefault
}
