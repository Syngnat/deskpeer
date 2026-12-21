//go:build windows

package winlock

import (
	"errors"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

const (
	logonUIRegPath      = `SOFTWARE\Microsoft\Windows\CurrentVersion\Authentication\LogonUI`
	logonUIUserTilePath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Authentication\LogonUI\UserTile`
	ngcPinCredsRegPath  = `SOFTWARE\Microsoft\Windows\CurrentVersion\Authentication\LogonUI\NgcPin\Credentials`
	credProvidersPath   = `SOFTWARE\Microsoft\Windows\CurrentVersion\Authentication\Credential Providers`

	manualRevealPollInterval = time.Second
	manualRevealMaxWait      = 3 * time.Minute
	manualRevealPostUnlock   = 400 * time.Millisecond
)

var manualRevealCoord manualRevealCoordinator

// ActiveConsoleUserSID resolves the active interactive console user's SID string,
// enforcing SCM --owner-sid verification when running as LocalSystem.
func ActiveConsoleUserSID() (string, error) {
	userToken, err := openVerifiedThreadOrConsoleUserToken()
	if err != nil {
		return "", err
	}
	defer userToken.Close()

	tu, err := userToken.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return "", errors.New("failed to query active console user SID")
	}
	return tu.User.Sid.String(), nil
}

func readRegistryStringValue(path, valueName string) string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	val, _, err := key.GetStringValue(valueName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(val)
}

func isProviderEnabled(providerGUID string) bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, credProvidersPath+`\`+providerGUID, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	disabled, _, err := key.GetIntegerValue("Disabled")
	if err != nil {
		return true
	}
	return disabled != 1
}

func userHasNGCPinCredential(userSID string) bool {
	if strings.TrimSpace(userSID) == "" {
		return false
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, ngcPinCredsRegPath+`\`+userSID, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	_ = key.Close()
	return true
}

func queryLogonProvider() unlockProviderState {
	var st unlockProviderState
	sid, err := ActiveConsoleUserSID()
	if err != nil || strings.TrimSpace(sid) == "" {
		return st
	}
	st.UserSID = strings.TrimSpace(sid)
	userTile := NormalizeProviderGUID(readRegistryStringValue(logonUIUserTilePath, st.UserSID))
	lastSID := strings.TrimSpace(readRegistryStringValue(logonUIRegPath, "LastLoggedOnUserSID"))
	lastProv := NormalizeProviderGUID(readRegistryStringValue(logonUIRegPath, "LastLoggedOnProvider"))
	if strings.EqualFold(lastSID, st.UserSID) {
		st.LastLoggedOnProvider = lastProv
	}
	if userTile != "" {
		st.CurrentProvider = userTile
	} else {
		st.CurrentProvider = st.LastLoggedOnProvider
	}
	if userHasNGCPinCredential(st.UserSID) {
		st.HasPINProvider = true
	} else if isProviderEnabled(ProviderGUIDPIN) && IsBiometricProviderGUID(st.CurrentProvider) {
		// Windows requires an enrolled PIN whenever Face/Fingerprint is enabled.
		st.HasPINProvider = true
	}
	return st
}

func setLogonProvider(userSID, providerGUID string) error {
	sid := strings.TrimSpace(userSID)
	guid := NormalizeProviderGUID(providerGUID)
	if sid == "" || guid == "" {
		return errors.New("user SID and provider GUID are required")
	}
	tileKey, _, err := registry.CreateKey(registry.LOCAL_MACHINE, logonUIUserTilePath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer tileKey.Close()
	if err := tileKey.SetStringValue(sid, guid); err != nil {
		return err
	}

	lastSID := strings.TrimSpace(readRegistryStringValue(logonUIRegPath, "LastLoggedOnUserSID"))
	lastProv := NormalizeProviderGUID(readRegistryStringValue(logonUIRegPath, "LastLoggedOnProvider"))
	if strings.EqualFold(lastSID, sid) && (IsBiometricProviderGUID(lastProv) || IsTextInputProviderGUID(lastProv)) {
		logonKey, err := registry.OpenKey(registry.LOCAL_MACHINE, logonUIRegPath, registry.SET_VALUE)
		if err == nil {
			_ = logonKey.SetStringValue("LastLoggedOnProvider", guid)
			_ = logonKey.Close()
		}
	}
	return nil
}

func restoreLogonProvider(userSID, originalUserTile, originalLastLoggedOn string) error {
	sid := strings.TrimSpace(userSID)
	if sid == "" {
		return nil
	}
	origTile := NormalizeProviderGUID(originalUserTile)
	origLast := NormalizeProviderGUID(originalLastLoggedOn)
	if origTile != "" {
		if tileKey, _, err := registry.CreateKey(registry.LOCAL_MACHINE, logonUIUserTilePath, registry.SET_VALUE); err == nil {
			_ = tileKey.SetStringValue(sid, origTile)
			_ = tileKey.Close()
		}
	}
	if origLast != "" {
		lastSID := strings.TrimSpace(readRegistryStringValue(logonUIRegPath, "LastLoggedOnUserSID"))
		if strings.EqualFold(lastSID, sid) {
			if logonKey, err := registry.OpenKey(registry.LOCAL_MACHINE, logonUIRegPath, registry.SET_VALUE); err == nil {
				_ = logonKey.SetStringValue("LastLoggedOnProvider", origLast)
				_ = logonKey.Close()
			}
		}
	}
	return nil
}

// PrepareTextInputTileForManualUnlock temporarily switches LogonUI from a
// biometric tile (Windows Hello Face / Fingerprint) to PIN or Password so a
// remote user clicking "Show password box" lands directly on a text input box,
// then restores the original biometric tile after unlock or timeout.
func PrepareTextInputTileForManualUnlock() (switched bool, refreshedViaSAS bool) {
	if !IsRunningAsSystem() || !IsSessionLocked() {
		return false, false
	}
	return manualRevealCoord.prepare(
		queryLogonProvider,
		setLogonProvider,
		ActiveInputDesktopName,
		SendSASViaService,
		func() { go watchAndRestoreManualRevealProvider() },
	)
}

func watchAndRestoreManualRevealProvider() {
	deadline := time.Now().Add(manualRevealMaxWait)
	unlocked := false
	for time.Now().Before(deadline) {
		time.Sleep(manualRevealPollInterval)
		if !IsSessionLocked() {
			unlocked = true
			break
		}
	}
	if unlocked {
		time.Sleep(manualRevealPostUnlock)
	}
	if pending := manualRevealCoord.takePending(); pending != nil {
		_ = restoreLogonProvider(pending.userSID, pending.originalUserTile, pending.originalLastLoggedOn)
	}
}
