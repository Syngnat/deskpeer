package agentcli

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const codexAppxPackagePrefix = "openai.codex"

type codexAppxPackageEntry struct {
	name string
	root string
}

func isCodexAppxPackageName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if !strings.HasPrefix(lower, codexAppxPackagePrefix) {
		return false
	}
	rest := lower[len(codexAppxPackagePrefix):]
	if rest == "" || strings.HasPrefix(rest, "_") {
		return true
	}
	// Reject companion runtime dependency packages such as OpenAI.CodexPrimaryRuntime.*.
	if strings.Contains(rest, "runtime") {
		return false
	}
	for _, channelPrefix := range []string{
		"beta_", "preview_", "dev_", "canary_", "nightly_", "desktop_", "insider_",
		".beta_", ".preview_", ".dev_", ".canary_", ".nightly_", ".desktop_", ".insider_",
	} {
		if strings.HasPrefix(rest, channelPrefix) {
			return true
		}
	}
	return false
}

func codexAppxVersion(name string) []int {
	trimmed := strings.TrimSpace(name)
	if !isCodexAppxPackageName(trimmed) {
		return nil
	}
	firstSep := strings.IndexByte(trimmed, '_')
	if firstSep < 0 || firstSep+1 >= len(trimmed) {
		return nil
	}
	rest := trimmed[firstSep+1:]
	if i := strings.IndexByte(rest, '_'); i >= 0 {
		rest = rest[:i]
	}
	if rest == "" {
		return nil
	}
	parts := strings.Split(rest, ".")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func compareCodexAppxVersions(a, b []int) int {
	n := max(len(a), len(b))
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}

func dedupCaseInsensitive(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToUpper(trimmed)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func sortAndDedupCodexAppxPackages(pkgs []codexAppxPackageEntry) []codexAppxPackageEntry {
	copied := append([]codexAppxPackageEntry(nil), pkgs...)
	sort.SliceStable(copied, func(i, j int) bool {
		vi, vj := codexAppxVersion(copied[i].name), codexAppxVersion(copied[j].name)
		if vi != nil && vj != nil {
			if cmp := compareCodexAppxVersions(vi, vj); cmp != 0 {
				return cmp > 0
			}
		}
		return strings.ToLower(strings.TrimSpace(copied[i].name)) > strings.ToLower(strings.TrimSpace(copied[j].name))
	})
	seen := make(map[string]struct{}, len(copied))
	out := make([]codexAppxPackageEntry, 0, len(copied))
	for _, pkg := range copied {
		if !isCodexAppxPackageName(pkg.name) {
			continue
		}
		root := stripWindowsVerbatimPrefix(strings.TrimSpace(pkg.root))
		if root == "" || !isWindowsLocalDrivePath(root) {
			continue
		}
		key := strings.ToLower(strings.ReplaceAll(strings.TrimRight(root, `\/`), "/", `\`))
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, codexAppxPackageEntry{name: pkg.name, root: root})
	}
	return out
}

// codexAppxResourceDirs maps installed Codex MSIX packages to the primary
// app\resources directory containing the desktop client's bundled codex
// executable, newest version first.
func codexAppxResourceDirs(pkgs []codexAppxPackageEntry) []string {
	ordered := sortAndDedupCodexAppxPackages(pkgs)
	out := make([]string, 0, len(ordered))
	for _, pkg := range ordered {
		out = append(out, filepath.Join(pkg.root, "app", "resources"))
	}
	return out
}

// codexAppxCandidateDirs maps installed Codex MSIX packages to all plausible
// bundled CLI resource subdirectories, newest package version first.
func codexAppxCandidateDirs(pkgs []codexAppxPackageEntry) []string {
	ordered := sortAndDedupCodexAppxPackages(pkgs)
	out := make([]string, 0, len(ordered)*5)
	for _, pkg := range ordered {
		out = append(out,
			joinPathPreservingStyle(pkg.root, "app", "resources"),
			joinPathPreservingStyle(pkg.root, "app", "resources", "bin"),
			joinPathPreservingStyle(pkg.root, "resources"),
			joinPathPreservingStyle(pkg.root, "resources", "bin"),
			joinPathPreservingStyle(pkg.root, "bin"),
		)
	}
	return out
}

// collectWindowsCodexAppxPackages merges Codex MSIX package registrations from
// HKCU (interactive user), HKEY_USERS\<SID>_Classes (LocalSystem service), and
// WindowsApps directory enumeration fallback.
func collectWindowsCodexAppxPackages(
	isSystem bool,
	userSIDs []string,
	readHKCU func() []codexAppxPackageEntry,
	readHKU func(sid string) []codexAppxPackageEntry,
	readWindowsApps func() []codexAppxPackageEntry,
) []codexAppxPackageEntry {
	var pkgs []codexAppxPackageEntry
	if !isSystem && readHKCU != nil {
		pkgs = append(pkgs, readHKCU()...)
	}
	if readHKU != nil {
		for _, sid := range dedupCaseInsensitive(userSIDs) {
			pkgs = append(pkgs, readHKU(sid)...)
		}
	}
	if readWindowsApps != nil {
		pkgs = append(pkgs, readWindowsApps()...)
	}
	return pkgs
}

// isStaleWindowsCodexAppxPath reports whether raw points inside a versioned
// WindowsApps\OpenAI.Codex_* MSIX package folder whose directory name changes
// whenever Microsoft Store auto-updates Codex Desktop.
func isStaleWindowsCodexAppxPath(raw string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/"))
	const marker = "/windowsapps/"
	idx := strings.Index(norm, marker)
	if idx < 0 {
		return false
	}
	rest := norm[idx+len(marker):]
	if slash := strings.IndexByte(rest, '/'); slash > 0 {
		rest = rest[:slash]
	}
	return isCodexAppxPackageName(rest)
}
