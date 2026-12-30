//go:build !windows

package winlock

func Supported() bool { return false }

func SaveCredential(path, secret string) error {
	return ErrUnsupported
}

func LoadCredential(path string) (string, error) {
	return "", ErrUnsupported
}

func DeleteCredential(path string) error {
	return ErrUnsupported
}

func HasCredential(path string) bool {
	return false
}

func ActiveInputDesktopName() (string, error) {
	return "", ErrUnsupported
}

func IsRunningAsSystem() bool {
	return false
}

func CurrentUserSIDString() string {
	return ""
}

func ActiveConsoleUserHomeDir() (string, error) {
	return "", ErrUnsupported
}

func IsConsoleSessionLocked(_ uint32) (bool, bool) {
	return false, false
}

func DisconnectConsoleSession(_ uint32) error {
	return ErrUnsupported
}

func IsActiveConsoleLocked() bool {
	return false
}

func IsSessionLocked() bool {
	return false
}

func IsCADRequired() bool {
	return false
}

func UnlockLockScreen(secret string) error {
	return ErrUnsupported
}

func UnlockLockScreenWithLog(secret string, _ func(msg string, args ...any)) error {
	return ErrUnsupported
}

func QueryServiceStatus() ServiceStatus {
	return ServiceNotInstalled
}

func IsServiceRunning() bool {
	return false
}

func QueryServiceBinaryConfig() (ServiceBinaryConfig, error) {
	return ServiceBinaryConfig{}, ErrUnsupported
}

func InstallServiceElevated(serviceExe, agentExe, configPath, ownerSID string) error {
	return ErrUnsupported
}

func UninstallServiceElevated(serviceExe string) error {
	return ErrUnsupported
}

func StopService() error {
	return ErrUnsupported
}

func StopServiceElevated(serviceExe string) error {
	return ErrUnsupported
}

func InstallVDDElevated(serviceExe, vddDir string) error {
	return ErrUnsupported
}

func UninstallVDDElevated(serviceExe string) error {
	return ErrUnsupported
}
