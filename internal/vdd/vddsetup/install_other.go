//go:build !windows

package vddsetup

import "syngnat.top/deskpeer/internal/vdd"

// ValidateTrustedDriverDir returns ErrUnsupported on non-Windows platforms.
func ValidateTrustedDriverDir(string) (string, error) {
	return "", vdd.ErrUnsupported
}

// InstallDriver returns ErrUnsupported on non-Windows platforms.
func InstallDriver(string) error {
	return vdd.ErrUnsupported
}

// UninstallDriver returns ErrUnsupported on non-Windows platforms.
func UninstallDriver() error {
	return vdd.ErrUnsupported
}
