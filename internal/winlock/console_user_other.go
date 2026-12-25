//go:build !windows

package winlock

// ServiceOwnerSID returns the SCM-registered service owner SID on Windows, or
// empty string on non-Windows platforms.
func ServiceOwnerSID() string {
	return ""
}

// VerifyActiveConsoleUserSID is a no-op on non-Windows platforms.
func VerifyActiveConsoleUserSID(_ string) error {
	return nil
}

// ActiveConsoleUserSID is Windows-only and returns ErrUnsupported elsewhere.
func ActiveConsoleUserSID() (string, error) {
	return "", ErrUnsupported
}

// ActiveConsoleUserEnvVar is Windows-only and returns ErrUnsupported elsewhere.
func ActiveConsoleUserEnvVar(_ string) (string, error) {
	return "", ErrUnsupported
}

// ActiveConsoleUserPath is Windows-only and returns ErrUnsupported elsewhere.
func ActiveConsoleUserPath() (string, error) {
	return "", ErrUnsupported
}

// IsReparsePoint returns false on non-Windows platforms.
func IsReparsePoint(_ string) bool {
	return false
}

// RejectReparsePointPath is a no-op on non-Windows platforms.
func RejectReparsePointPath(_ string) error {
	return nil
}

// WithActiveConsoleUserFS invokes fn directly on non-Windows platforms.
func WithActiveConsoleUserFS(fn func() error) error {
	if fn == nil {
		return nil
	}
	return fn()
}
