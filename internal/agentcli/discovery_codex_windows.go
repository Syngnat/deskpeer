//go:build windows

package agentcli

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const codexAppxPackagesRegistryPath = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`

// windowsCodexAppxResourceDirs locates the Codex desktop client's bundled
// codex.exe. Standard user tokens cannot enumerate Program Files\WindowsApps,
// so the per-user AppModel repository provides PackageRootFolder; elevated and
// LocalSystem agents fall back to enumerating WindowsApps when HKCU has no
// package registration.
func windowsCodexAppxResourceDirs(programFiles string) []string {
	var pkgs []codexAppxPackageEntry
	if key, err := registry.OpenKey(registry.CURRENT_USER, codexAppxPackagesRegistryPath, registry.READ); err == nil {
		names, _ := key.ReadSubKeyNames(-1)
		for _, name := range names {
			if !isCodexAppxPackageName(name) {
				continue
			}
			sub, subErr := registry.OpenKey(key, name, registry.READ)
			if subErr != nil {
				continue
			}
			root, _, valErr := sub.GetStringValue("PackageRootFolder")
			_ = sub.Close()
			if valErr == nil && strings.TrimSpace(root) != "" {
				pkgs = append(pkgs, codexAppxPackageEntry{name: name, root: strings.TrimSpace(root)})
			}
		}
		_ = key.Close()
	}

	if pf := strings.TrimSpace(programFiles); pf != "" {
		wa := filepath.Join(pf, "WindowsApps")
		if entries, err := os.ReadDir(wa); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() || !isCodexAppxPackageName(entry.Name()) {
					continue
				}
				pkgs = append(pkgs, codexAppxPackageEntry{name: entry.Name(), root: filepath.Join(wa, entry.Name())})
			}
		}
	}
	return codexAppxResourceDirs(pkgs)
}
