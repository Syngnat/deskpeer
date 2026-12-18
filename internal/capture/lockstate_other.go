//go:build !darwin

package capture

// ScreenLocked reports whether a macOS GUI lock screen is active; on non-darwin
// targets platform lock detection is provided by winlock / media.IsScreenLocked.
func ScreenLocked() bool {
	return false
}
