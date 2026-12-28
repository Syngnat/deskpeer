package mcpsrv

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

var (
	// configWriteMu serializes all MCP client config mutations (InstallClient,
	// UninstallClient, SelfHealInstalledClients, SetClientReadOnly).
	// Lock order (never inverted): configWriteMu -> pathCLIMu.
	configWriteMu sync.Mutex
	// pathCLIMu serializes PATH symlink / Windows User PATH mutations.
	pathCLIMu sync.Mutex
)

// PortableCommandName is the cross-platform CLI command registered on PATH so
// synced MCP configs (Magpie WebDAV/S3/GitHub/Drive, dotfiles, multi-PC sync)
// use `"command": "deskpeer", "args": ["--mcp"]` identically across Windows,
// macOS, and Linux without drive letters or `.app` bundle paths.
const PortableCommandName = "deskpeer"

// PathCLIOptions controls cross-platform PATH CLI registration and inspection.
type PathCLIOptions struct {
	HomeDir          string
	ConfigDir        string
	GOOS             string
	Executable       string
	CandidateDirs    []string
	PathEnv          string
	MatchAnyDeskPeer bool
}

// PathCLIStatus describes whether the portable `deskpeer` command is available
// on PATH and which executable it targets.
type PathCLIStatus struct {
	Command       string   `json:"command"`
	Available     bool     `json:"available"`
	TargetExe     string   `json:"target_exe,omitempty"`
	InstalledPath string   `json:"installed_path,omitempty"`
	LinkedPaths   []string `json:"linked_paths,omitempty"`
	Changed       bool     `json:"changed,omitempty"`
}

// ResolvedActualExecutable returns the canonical absolute path to the currently
// running DeskPeer executable (following symlinks when possible).
func ResolvedActualExecutable() string {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return ""
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && strings.TrimSpace(resolved) != "" {
		return resolved
	}
	return exe
}

func isEphemeralOrDevExecutable(exe string) bool {
	trimmed := strings.TrimSpace(exe)
	if trimmed == "" {
		return true
	}
	if isTestBinaryExecutable(trimmed) {
		return true
	}
	slashed := strings.ToLower(filepath.ToSlash(trimmed))
	if strings.Contains(slashed, "/deskpeer dev.app/") ||
		strings.Contains(slashed, "/go-build") {
		return true
	}
	return false
}

// IsDeskPeerBinaryPath reports whether p looks like a DeskPeer executable path
// (used to guard PATH symlinks and stale PATH cleanup so unrelated third-party
// binaries are never overwritten or deleted).
func IsDeskPeerBinaryPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	slashed := strings.ToLower(filepath.ToSlash(trimmed))
	if strings.Contains(slashed, "/deskpeer.app/") || strings.Contains(slashed, "/deskpeer dev.app/") {
		return true
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(trimmed, `\`, "/")))
	switch base {
	case "deskpeer", "deskpeer.exe", "deskpeer-agent", "deskpeer-agent.exe":
		return true
	default:
		return false
	}
}

// IsPortableCommand reports whether cmd is the canonical lowercase
// OS-independent portable command name (`deskpeer`). Exact lowercase matching
// ensures case-sensitive Linux filesystems never drift to `"DeskPeer"`.
func IsPortableCommand(cmd string) bool {
	return strings.TrimSpace(cmd) == PortableCommandName
}

// PreferredExecutableAndArgs resolves the MCP command & args to write into
// client configs and copyable snippets. When the portable `deskpeer` command
// is available on PATH and points at the current DeskPeer binary, it returns
// ("deskpeer", ["--mcp"...], true); otherwise it falls back to the resolved
// absolute executable path so MCP stays functional on locked-down hosts.
func PreferredExecutableAndArgs(readOnly bool) (string, []string, bool) {
	actual := ResolvedActualExecutable()
	if actual == "" {
		exe, args := ExecutableAndArgsForPath("DeskPeer", readOnly)
		return exe, args, false
	}
	if !isEphemeralOrDevExecutable(actual) {
		st := InspectCLIOnPath(PathCLIOptions{Executable: actual})
		if st.Available {
			exe, args := ExecutableAndArgsForPath(PortableCommandName, readOnly)
			return exe, args, true
		}
	}
	exe, args := ExecutableAndArgsForPath(actual, readOnly)
	return exe, args, false
}

func resolvePathCLIOptions(opts PathCLIOptions) (PathCLIOptions, bool) {
	explicitExe := strings.TrimSpace(opts.Executable) != ""
	if strings.TrimSpace(opts.HomeDir) == "" {
		if h, err := os.UserHomeDir(); err == nil {
			opts.HomeDir = h
		}
	}
	if strings.TrimSpace(opts.GOOS) == "" {
		opts.GOOS = runtime.GOOS
	} else {
		opts.GOOS = strings.ToLower(strings.TrimSpace(opts.GOOS))
	}
	if strings.TrimSpace(opts.ConfigDir) == "" {
		opts.ConfigDir = configDir()
	}
	if !explicitExe {
		if !opts.MatchAnyDeskPeer {
			opts.Executable = ResolvedActualExecutable()
		}
	} else if resolved, err := filepath.EvalSymlinks(opts.Executable); err == nil && strings.TrimSpace(resolved) != "" {
		opts.Executable = resolved
	}
	return opts, explicitExe
}

func defaultUnixCandidateDirs(goos, home string) []string {
	var raw []string
	switch goos {
	case "darwin":
		raw = []string{"/opt/homebrew/bin", "/usr/local/bin"}
		if strings.TrimSpace(home) != "" {
			raw = append(raw, filepath.Join(home, ".local", "bin"))
		}
	default:
		if strings.TrimSpace(home) != "" {
			raw = append(raw, filepath.Join(home, ".local", "bin"))
		}
		raw = append(raw, "/usr/local/bin")
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		clean := filepath.Clean(d)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

func normalizeWindowsPathEntry(p string) string {
	s := strings.TrimSpace(p)
	s = strings.Trim(s, `"`)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Trim trailing backslashes except bare drive root such as "C:\".
	for len(s) > 3 && (strings.HasSuffix(s, `\`) || strings.HasSuffix(s, "/")) {
		s = s[:len(s)-1]
	}
	return strings.ToLower(strings.ReplaceAll(s, "/", `\`))
}

// mergeWindowsUserPath appends targetDir at the end of a semicolon-delimited
// Windows User PATH string while preserving all unrelated entries verbatim
// (including %VAR% placeholders) and removing a previously recorded stale
// DeskPeer install directory when the app moved.
func mergeWindowsUserPath(existing, targetDir, prevRecordedDir string) (string, bool) {
	targetTrim := strings.TrimSpace(strings.Trim(targetDir, `"`))
	targetNorm := normalizeWindowsPathEntry(targetTrim)
	if targetNorm == "" {
		return existing, false
	}
	prevNorm := normalizeWindowsPathEntry(prevRecordedDir)

	parts := strings.Split(existing, ";")
	out := make([]string, 0, len(parts)+1)
	seenTarget := false
	changed := false

	for _, raw := range parts {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		norm := normalizeWindowsPathEntry(entry)
		if prevNorm != "" && prevNorm != targetNorm && norm == prevNorm {
			changed = true
			continue
		}
		if norm == targetNorm {
			if seenTarget {
				changed = true
				continue
			}
			seenTarget = true
		}
		out = append(out, entry)
	}
	if !seenTarget {
		out = append(out, targetTrim)
		changed = true
	}
	if !changed {
		return existing, false
	}
	return strings.Join(out, ";"), true
}

// removeWindowsUserPath removes targetDir and prevRecordedDir from a Windows
// User PATH string while keeping every other entry intact.
func removeWindowsUserPath(existing, targetDir, prevRecordedDir string) (string, bool) {
	targetNorm := normalizeWindowsPathEntry(targetDir)
	prevNorm := normalizeWindowsPathEntry(prevRecordedDir)
	if targetNorm == "" && prevNorm == "" {
		return existing, false
	}
	parts := strings.Split(existing, ";")
	out := make([]string, 0, len(parts))
	changed := false
	for _, raw := range parts {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		norm := normalizeWindowsPathEntry(entry)
		if (targetNorm != "" && norm == targetNorm) || (prevNorm != "" && norm == prevNorm) {
			changed = true
			continue
		}
		out = append(out, entry)
	}
	if !changed {
		return existing, false
	}
	return strings.Join(out, ";"), true
}

func windowsPathContainsDir(pathEnv, dir string) bool {
	targetNorm := normalizeWindowsPathEntry(dir)
	if targetNorm == "" {
		return false
	}
	for _, raw := range strings.Split(pathEnv, ";") {
		if normalizeWindowsPathEntry(raw) == targetNorm {
			return true
		}
	}
	return false
}

func cliPathMarkerFile(configDir string) string {
	if strings.TrimSpace(configDir) == "" {
		return ""
	}
	return filepath.Join(configDir, "cli-path-dir.txt")
}

// findDeskPeerExeInPathList scans semicolon-delimited Windows PATH strings,
// optionally expanding %ENVVAR% references via expandFn, and returns the first
// directory containing an existing DeskPeer.exe.
func findDeskPeerExeInPathList(expandFn func(string) string, existsFn func(string) bool, pathEnvs ...string) (string, string, bool) {
	seen := make(map[string]bool)
	for _, envVal := range pathEnvs {
		for _, raw := range strings.Split(envVal, ";") {
			dir := strings.TrimSpace(strings.Trim(raw, `"`))
			if dir == "" {
				continue
			}
			if expandFn != nil && strings.Contains(dir, "%") {
				dir = strings.TrimSpace(expandFn(dir))
				if dir == "" {
					continue
				}
			}
			norm := normalizeWindowsPathEntry(dir)
			if seen[norm] {
				continue
			}
			seen[norm] = true
			candidate := filepath.Join(dir, "DeskPeer.exe")
			if existsFn(candidate) {
				return dir, candidate, true
			}
		}
	}
	return "", "", false
}
