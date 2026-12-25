//go:build windows

package agentcli

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	codexAppxPackagesRegistryPath   = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	codexAppxPackagesClassesSubPath = `Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	codexProtocolCommandHKCUSubPath = `Software\Classes\codex\shell\open\command`
	codexProtocolCommandClassPath   = `codex\shell\open\command`
	windowsUninstallRegistryPath    = `Software\Microsoft\Windows\CurrentVersion\Uninstall`
	windowsUninstallWOW64Path       = `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`
)

func activeWindowsCodexUserSIDs() []string {
	if !winlock.IsRunningAsSystem() {
		return nil
	}
	var sids []string
	if sid, err := winlock.ActiveConsoleUserSID(); err == nil && strings.TrimSpace(sid) != "" {
		sids = append(sids, strings.TrimSpace(sid))
	}
	if ownerSID := strings.TrimSpace(winlock.ServiceOwnerSID()); ownerSID != "" {
		sids = append(sids, ownerSID)
	}
	return dedupCaseInsensitive(sids)
}

func readCodexAppxPackagesFromKey(root registry.Key, subPath string) []codexAppxPackageEntry {
	key, err := registry.OpenKey(root, subPath, registry.READ)
	if err != nil {
		return nil
	}
	defer key.Close()

	names, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	var pkgs []codexAppxPackageEntry
	for _, name := range names {
		if !isCodexAppxPackageName(name) {
			continue
		}
		sub, subErr := registry.OpenKey(key, name, registry.READ)
		if subErr != nil {
			continue
		}
		rootDir, _, valErr := sub.GetStringValue("PackageRootFolder")
		_ = sub.Close()
		if valErr == nil && strings.TrimSpace(rootDir) != "" {
			pkgs = append(pkgs, codexAppxPackageEntry{name: name, root: strings.TrimSpace(rootDir)})
		}
	}
	return pkgs
}

func readCodexAppxPackagesFromWindowsApps(programFiles string) []codexAppxPackageEntry {
	roots := []string{strings.TrimSpace(programFiles)}
	if pf64 := strings.TrimSpace(os.Getenv("ProgramW6432")); pf64 != "" {
		roots = append(roots, pf64)
	}
	seen := make(map[string]struct{}, len(roots))
	var pkgs []codexAppxPackageEntry
	for _, pf := range roots {
		if pf == "" {
			continue
		}
		wa := filepath.Join(pf, "WindowsApps")
		key := strings.ToLower(filepath.Clean(wa))
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		entries, err := os.ReadDir(wa)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || !isCodexAppxPackageName(entry.Name()) {
				continue
			}
			pkgs = append(pkgs, codexAppxPackageEntry{name: entry.Name(), root: filepath.Join(wa, entry.Name())})
		}
	}
	return pkgs
}

func readCodexProtocolCommandDirs(root registry.Key, subPath string) []string {
	key, err := registry.OpenKey(root, subPath, registry.READ)
	if err != nil {
		return nil
	}
	defer key.Close()
	cmd, _, err := key.GetStringValue("")
	if err != nil {
		return nil
	}
	return codexDirsFromCommandLine(cmd)
}

func readCodexUninstallDirs(root registry.Key, subPath string) []string {
	key, err := registry.OpenKey(root, subPath, registry.READ)
	if err != nil {
		return nil
	}
	defer key.Close()
	names, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, name := range names {
		sub, subErr := registry.OpenKey(key, name, registry.READ)
		if subErr != nil {
			continue
		}
		displayName, _, _ := sub.GetStringValue("DisplayName")
		lowerName := strings.ToLower(displayName)
		if !strings.Contains(lowerName, "codex") || strings.Contains(lowerName, "runtime") {
			_ = sub.Close()
			continue
		}
		installLoc, _, _ := sub.GetStringValue("InstallLocation")
		displayIcon, _, _ := sub.GetStringValue("DisplayIcon")
		_ = sub.Close()
		dirs = append(dirs, codexDirsFromCommandLine(installLoc)...)
		dirs = append(dirs, codexDirsFromCommandLine(displayIcon)...)
	}
	return dirs
}

func windowsCodexRegistryInstallDirs(isSystem bool, userSIDs []string) []string {
	var dirs []string
	if !isSystem {
		dirs = append(dirs, readCodexProtocolCommandDirs(registry.CURRENT_USER, codexProtocolCommandHKCUSubPath)...)
		dirs = append(dirs, readCodexUninstallDirs(registry.CURRENT_USER, windowsUninstallRegistryPath)...)
	}
	for _, sid := range userSIDs {
		sid = strings.TrimSpace(sid)
		if sid == "" {
			continue
		}
		dirs = append(dirs, readCodexProtocolCommandDirs(registry.USERS, sid+`_Classes\`+codexProtocolCommandClassPath)...)
		dirs = append(dirs, readCodexUninstallDirs(registry.USERS, sid+`\`+windowsUninstallRegistryPath)...)
	}
	dirs = append(dirs, readCodexProtocolCommandDirs(registry.LOCAL_MACHINE, `SOFTWARE\Classes\`+codexProtocolCommandClassPath)...)
	dirs = append(dirs, readCodexUninstallDirs(registry.LOCAL_MACHINE, windowsUninstallRegistryPath)...)
	dirs = append(dirs, readCodexUninstallDirs(registry.LOCAL_MACHINE, windowsUninstallWOW64Path)...)
	return filterSafeCodexDirs(dirs)
}

// windowsCodexAppxResourceDirs locates the Codex desktop client's bundled
// codex.exe. Standard user tokens query HKCU AppModel Packages; LocalSystem
// services query HKEY_USERS\<SID>_Classes (so non-C: WindowsApps installs are
// discovered without directory enumeration) and fall back to ProgramFiles\WindowsApps,
// plus codex:// protocol and Uninstall registry entries for custom installs.
func windowsCodexAppxResourceDirs(programFiles string) []string {
	isSystem := winlock.IsRunningAsSystem()
	userSIDs := activeWindowsCodexUserSIDs()
	pkgs := collectWindowsCodexAppxPackages(
		isSystem,
		userSIDs,
		func() []codexAppxPackageEntry {
			return readCodexAppxPackagesFromKey(registry.CURRENT_USER, codexAppxPackagesRegistryPath)
		},
		func(sid string) []codexAppxPackageEntry {
			if found := readCodexAppxPackagesFromKey(registry.USERS, sid+`_Classes\`+codexAppxPackagesClassesSubPath); len(found) > 0 {
				return found
			}
			return readCodexAppxPackagesFromKey(registry.USERS, sid+`\`+codexAppxPackagesRegistryPath)
		},
		func() []codexAppxPackageEntry {
			return readCodexAppxPackagesFromWindowsApps(programFiles)
		},
	)
	dirs := codexAppxCandidateDirs(pkgs)
	dirs = append(dirs, windowsCodexRegistryInstallDirs(isSystem, userSIDs)...)
	return dirs
}

func codexCLIPathEnv() string {
	if winlock.IsRunningAsSystem() {
		if val, err := winlock.ActiveConsoleUserEnvVar("CODEX_CLI_PATH"); err == nil && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val)
		}
	}
	return strings.TrimSpace(os.Getenv("CODEX_CLI_PATH"))
}
