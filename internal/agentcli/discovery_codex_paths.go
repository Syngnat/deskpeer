package agentcli

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

func isWindowsLocalDrivePath(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) < 3 || strings.ContainsRune(s, 0) {
		return false
	}
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return false
	}
	return isASCIILetter(s[0]) && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

func isWindowsDriveRoot(s string) bool {
	return len(s) == 3 && isASCIILetter(s[0]) && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

func trimTrailingPathSep(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 3 && isASCIILetter(s[0]) && s[1] == ':' && (s[2] == '\\' || s[2] == '/') {
		trimmed := strings.TrimRight(s, `\/`)
		if len(trimmed) == 2 {
			return trimmed + string(s[2])
		}
		return trimmed
	}
	if trimmed := strings.TrimRight(s, `\/`); trimmed != "" {
		return trimmed
	}
	return s[:1]
}

func joinPathPreservingStyle(base string, elems ...string) string {
	trimmed := trimTrailingPathSep(base)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, `\`) {
		head := strings.TrimRight(trimmed, `\`)
		parts := make([]string, 0, len(elems)+1)
		parts = append(parts, head)
		for _, e := range elems {
			if clean := strings.Trim(e, `\/`); clean != "" {
				parts = append(parts, clean)
			}
		}
		if len(parts) == 1 {
			return trimmed
		}
		return strings.Join(parts, `\`)
	}
	if isWindowsDriveRoot(trimmed) {
		head := strings.TrimRight(trimmed, "/")
		parts := make([]string, 0, len(elems)+1)
		parts = append(parts, head)
		for _, e := range elems {
			if clean := strings.Trim(e, `\/`); clean != "" {
				parts = append(parts, clean)
			}
		}
		if len(parts) == 1 {
			return trimmed
		}
		return strings.Join(parts, "/")
	}
	all := make([]string, 0, len(elems)+1)
	all = append(all, trimmed)
	all = append(all, elems...)
	return filepath.Join(all...)
}

func dirPreservingWindowsStyle(pathStr string) string {
	trimmed := trimTrailingPathSep(pathStr)
	if isWindowsDriveRoot(trimmed) {
		return trimmed
	}
	if idx := strings.LastIndexAny(trimmed, `\/`); idx > 0 {
		parent := trimmed[:idx]
		if len(parent) == 2 && isASCIILetter(parent[0]) && parent[1] == ':' {
			return parent + string(trimmed[idx])
		}
		return parent
	}
	return trimmed
}

func indexASCIIFold(s, needleLower string) int {
	n := len(needleLower)
	if n == 0 || len(s) < n {
		return -1
	}
	for i := 0; i <= len(s)-n; i++ {
		matched := true
		for j := 0; j < n; j++ {
			b := s[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != needleLower[j] {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

func hasSuffixASCIIFold(s, suffixLower string) bool {
	if len(s) < len(suffixLower) {
		return false
	}
	return indexASCIIFold(s[len(s)-len(suffixLower):], suffixLower) == 0
}

func codexDesktopRelativeDirs(root string) []string {
	trimmed := trimTrailingPathSep(root)
	if trimmed == "" {
		return nil
	}
	return []string{
		joinPathPreservingStyle(trimmed, "resources"),
		joinPathPreservingStyle(trimmed, "resources", "bin"),
		joinPathPreservingStyle(trimmed, "app", "resources"),
		joinPathPreservingStyle(trimmed, "app", "resources", "bin"),
		joinPathPreservingStyle(trimmed, "bin"),
		trimmed,
	}
}

// codexDirsFromCommandLine extracts candidate Codex CLI resource directories
// from a Windows shell command line, DisplayIcon value, or InstallLocation.
// UNC paths (\\server\share, //server/share, \\?\UNC\...) and relative paths
// are strictly rejected so LocalSystem never initiates outbound SMB probes.
func codexDirsFromCommandLine(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsRune(s, 0) {
		return nil
	}
	var target string
	if strings.HasPrefix(s, `"`) {
		if end := strings.IndexByte(s[1:], '"'); end > 0 {
			target = strings.TrimSpace(s[1 : 1+end])
		}
	} else {
		target = s
		// Strip trailing DisplayIcon index suffix such as `,0`.
		if comma := strings.LastIndexByte(target, ','); comma > 0 {
			if _, err := strconv.Atoi(strings.TrimSpace(target[comma+1:])); err == nil {
				target = strings.TrimSpace(target[:comma])
			}
		}
		if exeIdx := indexASCIIFold(target, ".exe"); exeIdx > 0 {
			after := exeIdx + len(".exe")
			if after == len(target) || target[after] == ' ' || target[after] == '\t' {
				target = strings.TrimSpace(target[:after])
			}
		}
	}
	target = stripWindowsVerbatimPrefix(strings.TrimSpace(target))
	if !isWindowsLocalDrivePath(target) {
		return nil
	}
	dir := target
	if hasSuffixASCIIFold(target, ".exe") {
		dir = dirPreservingWindowsStyle(target)
	}
	return codexDesktopRelativeDirs(dir)
}

func filterSafeCodexDirs(dirs []string) []string {
	if len(dirs) == 0 {
		return nil
	}
	var out []string
	_ = withConsoleUserImpersonation(func() error {
		for _, dir := range dirs {
			trimmed := strings.TrimSpace(dir)
			if trimmed == "" {
				continue
			}
			if err := winlock.RejectReparsePointPath(trimmed); err != nil {
				continue
			}
			out = append(out, trimmed)
		}
		return nil
	})
	return out
}

func latestSquirrelAppResourceDirs(baseDir string) []string {
	var out []string
	_ = withConsoleUserImpersonation(func() error {
		if err := winlock.RejectReparsePointPath(baseDir); err != nil {
			return nil
		}
		entries, err := os.ReadDir(baseDir)
		if err != nil {
			return nil
		}
		type appVerDir struct {
			name string
			ver  [3]int
		}
		var list []appVerDir
		for _, entry := range entries {
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			lower := strings.ToLower(entry.Name())
			if !strings.HasPrefix(lower, "app-") {
				continue
			}
			subPath := filepath.Join(baseDir, entry.Name())
			if err := winlock.RejectReparsePointPath(subPath); err != nil {
				continue
			}
			list = append(list, appVerDir{
				name: entry.Name(),
				ver:  parseSemverTriple(entry.Name()[4:]),
			})
		}
		sort.Slice(list, func(i, j int) bool {
			for k := 0; k < 3; k++ {
				if list[i].ver[k] != list[j].ver[k] {
					return list[i].ver[k] > list[j].ver[k]
				}
			}
			return list[i].name > list[j].name
		})
		out = make([]string, 0, len(list)*2)
		for _, item := range list {
			out = append(out,
				filepath.Join(baseDir, item.name, "resources"),
				filepath.Join(baseDir, item.name, "resources", "bin"),
			)
		}
		return nil
	})
	return out
}

// windowsCodexStandaloneDirs returns candidate directories for standalone
// (non-MSIX) Windows Codex Desktop installations.
func windowsCodexStandaloneDirs(localAppData, programFiles string) []string {
	var dirs []string
	if la := strings.TrimSpace(localAppData); la != "" {
		dirs = append(dirs,
			filepath.Join(la, "Programs", "OpenAI", "Codex", "bin"),
			filepath.Join(la, "Programs", "OpenAI", "Codex", "resources"),
			filepath.Join(la, "Programs", "OpenAI", "Codex", "resources", "bin"),
			filepath.Join(la, "Programs", "OpenAI", "Codex", "app", "resources"),
			filepath.Join(la, "Programs", "OpenAI", "Codex", "app", "resources", "bin"),
			filepath.Join(la, "Programs", "Codex", "resources"),
			filepath.Join(la, "Programs", "Codex", "resources", "bin"),
			filepath.Join(la, "Programs", "Codex", "app", "resources"),
			filepath.Join(la, "Programs", "Codex", "app", "resources", "bin"),
		)
		dirs = append(dirs, latestSquirrelAppResourceDirs(filepath.Join(la, "Codex"))...)
		dirs = append(dirs,
			filepath.Join(la, "Codex", "bin"),
			filepath.Join(la, "Codex", "resources"),
			filepath.Join(la, "Codex", "resources", "bin"),
			filepath.Join(la, "Codex", "app", "resources"),
			filepath.Join(la, "Codex", "app", "resources", "bin"),
		)
	}
	if pf := strings.TrimSpace(programFiles); pf != "" {
		dirs = append(dirs,
			filepath.Join(pf, "OpenAI", "Codex", "bin"),
			filepath.Join(pf, "OpenAI", "Codex", "resources"),
			filepath.Join(pf, "OpenAI", "Codex", "resources", "bin"),
			filepath.Join(pf, "OpenAI", "Codex", "app", "resources"),
			filepath.Join(pf, "OpenAI", "Codex", "app", "resources", "bin"),
			filepath.Join(pf, "Codex", "bin"),
			filepath.Join(pf, "Codex", "resources"),
			filepath.Join(pf, "Codex", "resources", "bin"),
			filepath.Join(pf, "Codex", "app", "resources"),
			filepath.Join(pf, "Codex", "app", "resources", "bin"),
		)
	}
	return filterSafeCodexDirs(dirs)
}

func newestCodexSubdirsByMtimeLocked(binDir string) []string {
	if err := winlock.RejectReparsePointPath(binDir); err != nil {
		return nil
	}
	entries, err := os.ReadDir(binDir)
	if err != nil {
		return nil
	}
	type hashedBin struct {
		dir     string
		modTime time.Time
		name    string
	}
	var list []hashedBin
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		subDir := filepath.Join(binDir, entry.Name())
		exePath := filepath.Join(subDir, "codex.exe")
		if err := winlock.RejectReparsePointPath(exePath); err != nil {
			continue
		}
		info, sErr := os.Stat(exePath)
		if sErr != nil || info.IsDir() {
			continue
		}
		list = append(list, hashedBin{dir: subDir, modTime: info.ModTime(), name: entry.Name()})
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].modTime.Equal(list[j].modTime) {
			return list[i].modTime.After(list[j].modTime)
		}
		return list[i].name > list[j].name
	})
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, item.dir)
	}
	return out
}

// windowsCodexUserRelocatedDirs returns user-writable fallback directories
// where Windows Codex Desktop unpacks or caches codex.exe (such as
// %LOCALAPPDATA%\OpenAI\Codex\bin\<hash> and MSIX LocalCache). Reads execute
// under console-user impersonation with reparse-point rejection when running
// as LocalSystem.
func windowsCodexUserRelocatedDirs(localAppData string) []string {
	la := strings.TrimSpace(localAppData)
	if la == "" {
		return nil
	}
	var dirs []string
	_ = withConsoleUserImpersonation(func() error {
		appendIfSafe := func(cand string) {
			if err := winlock.RejectReparsePointPath(cand); err == nil {
				dirs = append(dirs, cand)
			}
		}
		openAICodexBin := filepath.Join(la, "OpenAI", "Codex", "bin")
		dirs = append(dirs, newestCodexSubdirsByMtimeLocked(openAICodexBin)...)
		appendIfSafe(openAICodexBin)
		appendIfSafe(filepath.Join(la, "OpenAI", "Codex", "resources"))
		appendIfSafe(filepath.Join(la, "OpenAI", "Codex", "resources", "bin"))
		appendIfSafe(filepath.Join(la, "OpenAI", "Codex", "app", "resources"))
		appendIfSafe(filepath.Join(la, "OpenAI", "Codex", "app", "resources", "bin"))

		packagesDir := filepath.Join(la, "Packages")
		if err := winlock.RejectReparsePointPath(packagesDir); err != nil {
			return nil
		}
		if entries, err := os.ReadDir(packagesDir); err == nil {
			var pkgDirs []string
			for _, entry := range entries {
				if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !isCodexAppxPackageName(entry.Name()) {
					continue
				}
				pkgDir := filepath.Join(packagesDir, entry.Name())
				if err := winlock.RejectReparsePointPath(pkgDir); err != nil {
					continue
				}
				pkgDirs = append(pkgDirs, pkgDir)
			}
			sort.Strings(pkgDirs)
			for _, pkgDir := range pkgDirs {
				cacheBin := filepath.Join(pkgDir, "LocalCache", "Local", "OpenAI", "Codex", "bin")
				dirs = append(dirs, newestCodexSubdirsByMtimeLocked(cacheBin)...)
				appendIfSafe(cacheBin)
				appendIfSafe(filepath.Join(pkgDir, "LocalCache", "Local", "Codex", "resources"))
				appendIfSafe(filepath.Join(pkgDir, "LocalCache", "Local", "Codex", "resources", "bin"))
			}
		}
		return nil
	})
	return dirs
}

func codexExplicitEnvCandidates(rawEnv, goos string) []string {
	cleaned := strings.TrimSpace(strings.Trim(strings.TrimSpace(rawEnv), `"`))
	if cleaned == "" || strings.ContainsRune(cleaned, 0) {
		return nil
	}
	if goos == "windows" {
		cleaned = stripWindowsVerbatimPrefix(cleaned)
		// Reject UNC (\\server\share, //server/share, \\?\UNC\...) and relative paths.
		if strings.HasPrefix(cleaned, `\\`) || strings.HasPrefix(cleaned, "//") {
			return nil
		}
		if !isWindowsLocalDrivePath(cleaned) && !filepath.IsAbs(cleaned) {
			return nil
		}
	} else {
		if strings.HasPrefix(cleaned, `\\`) || strings.HasPrefix(cleaned, "//") || !filepath.IsAbs(cleaned) {
			return nil
		}
	}
	var out []string
	_ = withConsoleUserImpersonation(func() error {
		if goos == "windows" {
			if err := winlock.RejectReparsePointPath(cleaned); err != nil {
				return nil
			}
		}
		info, err := os.Stat(cleaned)
		if err != nil {
			return nil
		}
		if info.IsDir() {
			for _, cand := range findBinaryCandidates("codex", []string{cleaned}, goos) {
				if goos == "windows" {
					if err := winlock.RejectReparsePointPath(cand); err != nil {
						continue
					}
				}
				out = append(out, cand)
			}
			return nil
		}
		if isExecutableFile(cleaned, goos) {
			out = []string{filepath.Clean(cleaned)}
		}
		return nil
	})
	return out
}

func mergeUniqueCandidates(primary, secondary []string, goos string) []string {
	if len(primary) == 0 {
		return secondary
	}
	if len(secondary) == 0 {
		return primary
	}
	seen := make(map[string]struct{}, len(primary)+len(secondary))
	out := make([]string, 0, len(primary)+len(secondary))
	add := func(items []string) {
		for _, item := range items {
			if strings.TrimSpace(item) == "" {
				continue
			}
			key := item
			if goos == "windows" {
				key = strings.ToLower(item)
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, item)
		}
	}
	add(primary)
	add(secondary)
	return out
}
