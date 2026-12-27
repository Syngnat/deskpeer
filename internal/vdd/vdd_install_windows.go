//go:build windows

package vdd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const fileAttrReparsePoint = 0x0400

// SupportsHostOS reports whether this Windows machine supports DeskPeer's
// bundled IddCx 1.2 / UMDF 2.25 driver (64-bit x64 Windows 10 1803+).
func SupportsHostOS() bool {
	if !SupportsArch(runtime.GOARCH) {
		return false
	}
	major, _, build := windows.RtlGetNtVersionNumbers()
	return SupportsOS(major, build)
}

// QueryStatus inspects OS support, bundled driver presence, and Driver Store installation.
func QueryStatus() Status {
	bundleDir := FindBundledDriverDir()
	return Status{
		SupportedOS: SupportsHostOS(),
		Installed:   IsDriverInstalled(),
		Bundled:     bundleDir != "",
		BundleDir:   bundleDir,
	}
}

// FindBundledDriverDir locates the DeskPeerIddDriver bundle directory shipped
// strictly beside the current executable. Never consults os.Getwd() so elevated
// installs cannot be hijacked via a user-writable working directory.
func FindBundledDriverDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exeReal, err := filepath.EvalSymlinks(exe)
	if err == nil && exeReal != "" {
		exe = exeReal
	}
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "vdd"),
		filepath.Join(dir, "..", "vdd"),
	}
	seen := make(map[string]struct{}, len(candidates))
	for _, cand := range candidates {
		clean := filepath.Clean(cand)
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		if HasCompleteDriverBundle(clean) {
			return clean
		}
	}
	return ""
}

// HasCompleteDriverBundle reports whether dir contains a complete, non-reparse
// DeskPeerIddDriver package (INF, DLL, CAT, CER).
func HasCompleteDriverBundle(dir string) bool {
	if dir == "" || IsReparsePath(dir) {
		return false
	}
	for _, name := range []string{INFFileName, DLLFileName, CatFileName, CertFileName} {
		p := filepath.Join(dir, name)
		if IsReparsePath(p) {
			return false
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			return false
		}
	}
	return true
}

// IsReparsePath reports whether path is an NTFS junction or symlink reparse point.
func IsReparsePath(path string) bool {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return true
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return false
	}
	return attrs&fileAttrReparsePoint != 0
}

// IsDriverInstalled checks whether DeskPeerIddDriver is staged in the Windows Driver Store.
// Uses read-only DriverDatabase registry lookup (works for non-elevated UI processes).
func IsDriverInstalled() bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\DriverDatabase\DriverPackages`, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err == nil {
		names, readErr := key.ReadSubKeyNames(0)
		_ = key.Close()
		if readErr == nil {
			for _, name := range names {
				if IsDriverPackageKey(name) {
					return true
				}
			}
		}
	}

	// Fallback: check %SystemRoot%\System32\DriverStore\FileRepository directly.
	sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	repoDir := filepath.Join(sysRoot, "System32", "DriverStore", "FileRepository")
	entries, err := os.ReadDir(repoDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() && IsDriverPackageKey(entry.Name()) {
			return true
		}
	}
	return false
}
