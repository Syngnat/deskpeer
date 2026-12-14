//go:build !windows

package vdd

// QueryStatus reports unsupported on non-Windows platforms.
func QueryStatus() Status {
	return Status{}
}

// IsDriverInstalled reports false on non-Windows platforms.
func IsDriverInstalled() bool {
	return false
}

// SupportsHostOS reports false on non-Windows platforms.
func SupportsHostOS() bool {
	return false
}

// FindBundledDriverDir returns empty string on non-Windows platforms.
func FindBundledDriverDir() string {
	return ""
}

// InstallDriver returns ErrUnsupported on non-Windows platforms.
func InstallDriver(string) error {
	return ErrUnsupported
}

// UninstallDriver returns ErrUnsupported on non-Windows platforms.
func UninstallDriver() error {
	return ErrUnsupported
}

// HeadlessSession is a no-op stub on non-Windows platforms.
type HeadlessSession struct{}

// StartHeadlessSession returns ErrUnsupported on non-Windows platforms.
func StartHeadlessSession(Mode) (*HeadlessSession, error) {
	return nil, ErrUnsupported
}

// Stop is a no-op on non-Windows platforms.
func (*HeadlessSession) Stop() {}
