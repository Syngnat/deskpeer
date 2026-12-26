package agentcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/winlock"
)

const (
	maxProbeReasonRunes  = 120
	maxStatusReasonRunes = 140
)

func candidateSearchDirs() []string {
	home, _ := os.UserHomeDir()
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")
	pathEnv := os.Getenv("PATH")
	pathEnv, home, localAppData, appData = resolveSystemCandidateInputs(
		runtime.GOOS,
		winlock.IsRunningAsSystem(),
		pathEnv,
		home,
		localAppData,
		appData,
		winlock.ActiveConsoleUserHomeDir,
		winlock.ActiveConsoleUserPath,
	)
	return candidateSearchDirsFor(runtime.GOOS, pathEnv, home, localAppData, appData)
}

func resolveSystemCandidateInputs(
	goos string,
	isSystem bool,
	pathEnv, home, localAppData, appData string,
	activeHomeFn func() (string, error),
	activePathFn func() (string, error),
) (outPath, outHome, outLocalAppData, outAppData string) {
	outPath = pathEnv
	outHome = home
	outLocalAppData = localAppData
	outAppData = appData
	if goos != "windows" || (!isSystem && !winlock.IsSystemProfileDir(home)) {
		return outPath, outHome, outLocalAppData, outAppData
	}
	if activeHomeFn != nil {
		if activeHome, err := activeHomeFn(); err == nil && strings.TrimSpace(activeHome) != "" {
			cleanHome := strings.TrimRight(strings.TrimSpace(activeHome), `\/`)
			sep := `\`
			if !strings.Contains(cleanHome, `\`) && strings.Contains(cleanHome, "/") {
				sep = "/"
			}
			outHome = cleanHome
			outLocalAppData = cleanHome + sep + "AppData" + sep + "Local"
			outAppData = cleanHome + sep + "AppData" + sep + "Roaming"
			if activePathFn != nil {
				if userPath, pErr := activePathFn(); pErr == nil && strings.TrimSpace(userPath) != "" {
					listSep := ";"
					if outPath != "" {
						outPath = strings.TrimSpace(userPath) + listSep + outPath
					} else {
						outPath = strings.TrimSpace(userPath)
					}
				}
			}
			return outPath, outHome, outLocalAppData, outAppData
		}
	}
	// Fail closed: never scan LocalSystem's systemprofile directories when no
	// verified console user home is available.
	return outPath, "", "", ""
}

func candidateSearchDirsFor(goos, pathEnv, homeDir, localAppData, appData string) []string {
	var raw []string
	if strings.TrimSpace(pathEnv) != "" {
		if goos == "windows" {
			raw = append(raw, strings.Split(pathEnv, ";")...)
		} else {
			raw = append(raw, strings.Split(pathEnv, ":")...)
		}
	}
	raw = append(raw, extraSearchDirsFor(goos, homeDir, localAppData, appData)...)
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		trimmed := strings.TrimSpace(d)
		if goos == "windows" {
			trimmed = strings.TrimSpace(strings.Trim(trimmed, `"`))
		}
		if trimmed == "" {
			continue
		}
		cleaned := filepath.Clean(trimmed)
		key := cleaned
		if goos == "windows" {
			key = strings.ToLower(cleaned)
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

func extraSearchDirsFor(goos, homeDir, localAppData, appData string) []string {
	return extraSearchDirsForWithWindows(
		goos,
		homeDir,
		localAppData,
		appData,
		os.Getenv("ProgramFiles"),
		windowsCodexAppxResourceDirs,
	)
}

func extraSearchDirsForWithWindows(
	goos, homeDir, localAppData, appData, programFiles string,
	appxDirsFn func(string) []string,
) []string {
	home := strings.TrimSpace(homeDir)
	if goos == "windows" {
		var dirs []string
		if la := strings.TrimSpace(localAppData); la != "" {
			programs := filepath.Join(la, "Programs")
			dirs = append(dirs, programs)
			if entries, err := os.ReadDir(programs); err == nil {
				for _, entry := range entries {
					if !entry.IsDir() {
						continue
					}
					sub := filepath.Join(programs, entry.Name())
					dirs = append(dirs, sub, filepath.Join(sub, "bin"))
				}
			}
			dirs = append(dirs,
				filepath.Join(la, "pnpm"),
				filepath.Join(la, "fnm", "aliases", "default"),
				filepath.Join(la, "Antigravity", "bin"),
				filepath.Join(la, "Volta", "bin"),
				filepath.Join(la, "mise", "shims"),
			)
			dirs = append(dirs, latestVersionedSubdirs(filepath.Join(la, "fnm", "node-versions"), "installation")...)
		}
		if ad := strings.TrimSpace(appData); ad != "" {
			dirs = append(dirs,
				filepath.Join(ad, "npm"),
				filepath.Join(ad, "fnm", "aliases", "default"),
				filepath.Join(ad, "Yarn", "bin"),
			)
			dirs = append(dirs, latestVersionedSubdirs(filepath.Join(ad, "fnm", "node-versions"), "installation")...)
		}
		pf := strings.TrimSpace(programFiles)
		if pf != "" {
			dirs = append(dirs, filepath.Join(pf, "nodejs"))
		}
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, "scoop", "shims"),
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, "bin"),
				filepath.Join(home, "go", "bin"),
				filepath.Join(home, ".antigravity", "bin"),
				filepath.Join(home, ".antigravity", "antigravity", "bin"),
				filepath.Join(home, ".gemini", "antigravity", "bin"),
				filepath.Join(home, ".grok", "bin"),
				filepath.Join(home, ".dsh", "bin"),
				filepath.Join(home, ".fnm", "aliases", "default"),
				filepath.Join(home, ".pnpm"),
				filepath.Join(home, ".cargo", "bin"),
				filepath.Join(home, ".bun", "bin"),
				filepath.Join(home, ".volta", "bin"),
				filepath.Join(home, ".yarn", "bin"),
			)
		}
		// Codex Desktop bundled CLI discovery order:
		// 1) Newest MSIX package (HKCU / LocalSystem HKU\<SID>_Classes / WindowsApps)
		// 2) Standalone Desktop installs (Programs\OpenAI\Codex, Squirrel app-*, Program Files)
		// 3) User-profile relocated/unpacked binaries (%LOCALAPPDATA%\OpenAI\Codex\bin\<hash>, LocalCache)
		if appxDirsFn != nil {
			dirs = append(dirs, appxDirsFn(pf)...)
		}
		dirs = append(dirs, windowsCodexStandaloneDirs(localAppData, pf)...)
		dirs = append(dirs, windowsCodexUserRelocatedDirs(localAppData)...)
		return dirs
	}

	dirs := []string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
	}
	if goos == "darwin" {
		dirs = append(dirs,
			"/Applications/Codex.app/Contents/Resources",
			"/Applications/Codex.app/Contents/Resources/bin",
			"/Applications/ChatGPT.app/Contents/Resources",
			"/Applications/ChatGPT.app/Contents/Resources/bin",
			"/Applications/Antigravity.app/Contents/Resources/app/bin",
		)
	} else if goos == "linux" {
		dirs = append(dirs,
			"/opt/Codex/resources",
			"/opt/Codex/resources/bin",
			"/usr/lib/codex/resources",
			"/usr/lib/codex/resources/bin",
		)
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, "bin"),
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".antigravity", "bin"),
			filepath.Join(home, ".antigravity", "antigravity", "bin"),
			filepath.Join(home, ".gemini", "antigravity", "bin"),
			filepath.Join(home, ".grok", "bin"),
			filepath.Join(home, ".dsh", "bin"),
		)
		if goos == "darwin" {
			dirs = append(dirs,
				filepath.Join(home, "Library", "Application Support", "Antigravity", "bin"),
				filepath.Join(home, "Library", "pnpm"),
				filepath.Join(home, "Library", "Application Support", "fnm", "aliases", "default", "bin"),
				filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources"),
				filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources", "bin"),
				filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources"),
				filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources", "bin"),
			)
			dirs = append(dirs, latestVersionedSubdirs(
				filepath.Join(home, "Library", "Application Support", "fnm", "node-versions"),
				filepath.Join("installation", "bin"),
			)...)
		} else if goos == "linux" {
			dirs = append(dirs,
				filepath.Join(home, ".local", "share", "codex", "bin"),
				filepath.Join(home, ".local", "share", "openai", "codex", "bin"),
			)
		}
		dirs = append(dirs,
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".local", "share", "pnpm"),
			filepath.Join(home, ".pnpm-global", "bin"),
			filepath.Join(home, ".yarn", "bin"),
			filepath.Join(home, ".config", "yarn", "global", "node_modules", ".bin"),
			filepath.Join(home, ".local", "share", "mise", "shims"),
			filepath.Join(home, ".asdf", "shims"),
			filepath.Join(home, ".nodenv", "shims"),
			filepath.Join(home, ".local", "share", "fnm", "aliases", "default", "bin"),
			filepath.Join(home, ".fnm", "aliases", "default", "bin"),
		)
		dirs = append(dirs, latestVersionedSubdirs(
			filepath.Join(home, ".local", "share", "fnm", "node-versions"),
			filepath.Join("installation", "bin"),
		)...)
		dirs = append(dirs, latestVersionedSubdirs(
			filepath.Join(home, ".fnm", "node-versions"),
			filepath.Join("installation", "bin"),
		)...)
		dirs = append(dirs, latestNVMNodeBinDirs(home)...)
	}
	return dirs
}

func latestNVMNodeBinDirs(home string) []string {
	return latestVersionedSubdirs(filepath.Join(home, ".nvm", "versions", "node"), "bin")
}

func latestVersionedSubdirs(rootDir, suffixRel string) []string {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return nil
	}
	type verDir struct {
		name string
		ver  [3]int
	}
	var list []verDir
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		list = append(list, verDir{name: entry.Name(), ver: parseSemverTriple(entry.Name())})
	}
	sort.Slice(list, func(i, j int) bool {
		for k := 0; k < 3; k++ {
			if list[i].ver[k] != list[j].ver[k] {
				return list[i].ver[k] > list[j].ver[k]
			}
		}
		return list[i].name > list[j].name
	})
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, filepath.Join(rootDir, item.name, suffixRel))
	}
	return out
}

func parseSemverTriple(name string) [3]int {
	trimmed := strings.TrimPrefix(strings.TrimSpace(name), "v")
	if idx := strings.IndexAny(trimmed, "-+"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	parts := strings.Split(trimmed, ".")
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil && n >= 0 {
			out[i] = n
		}
	}
	return out
}

func sanitizeProbeFailure(stderr, stdout string, ctxErr, runErr error) string {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return "version check timed out"
	}
	if errors.Is(ctxErr, context.Canceled) {
		return "version check cancelled"
	}
	combined := stderr
	if strings.TrimSpace(stdout) != "" {
		if combined != "" {
			combined += "\n"
		}
		combined += stdout
	}
	var fallbackLine string
	for _, rawLine := range strings.Split(combined, "\n") {
		line := cleanSingleLine(rawLine, maxProbeReasonRunes)
		if isNoisyProbeLine(line) {
			continue
		}
		if fallbackLine == "" {
			fallbackLine = line
		}
		if isPrimaryErrorLine(line) {
			return line
		}
	}
	if fallbackLine != "" {
		return fallbackLine
	}
	if runErr != nil {
		return cleanSingleLine(runErr.Error(), maxProbeReasonRunes)
	}
	return ""
}

func isNoisyProbeLine(line string) bool {
	if line == "" {
		return true
	}
	lower := strings.ToLower(line)
	if strings.HasPrefix(lower, "at ") ||
		strings.HasPrefix(lower, "file://") ||
		strings.HasPrefix(lower, "throw new ") ||
		strings.HasPrefix(lower, "node.js v") ||
		strings.HasPrefix(lower, "traceback (") {
		return true
	}
	allPunct := true
	for _, r := range line {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			allPunct = false
			break
		}
	}
	return allPunct
}

func isPrimaryErrorLine(line string) bool {
	lower := strings.ToLower(line)
	for _, marker := range []string{
		"error:",
		"typeerror:",
		"syntaxerror:",
		"referenceerror:",
		"modulenotfounderror:",
		"missing ",
		"enoent",
		"env:",
		"dyld:",
		"cannot find",
		"not found",
		"permission denied",
		"exec format error",
		"failed",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func formatProbeStatusReason(reason string) string {
	cleaned := cleanSingleLine(reason, maxProbeReasonRunes)
	if cleaned == "" {
		return "Binary check failed"
	}
	if strings.HasPrefix(cleaned, "Binary check failed") {
		return truncateRunes(cleaned, maxStatusReasonRunes)
	}
	return truncateRunes("Binary check failed: "+cleaned, maxStatusReasonRunes)
}

func cleanSingleLine(raw string, maxRunes int) string {
	var b strings.Builder
	for _, r := range raw {
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsPrint(r) && !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	fields := strings.Fields(b.String())
	if len(fields) == 0 {
		return ""
	}
	return truncateRunes(strings.Join(fields, " "), maxRunes)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}
