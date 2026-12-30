package agentcli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const maxWindowsShimBytes = 16 * 1024

var (
	// ErrUnsupportedWindowsShim is returned when a .cmd/.bat file is not a
	// recognizable standard npm node.exe shim and therefore cannot be executed
	// safely without cmd.exe.
	ErrUnsupportedWindowsShim = errors.New("unsupported Windows .cmd/.bat shim (cmd /c is forbidden)")

	npmShimLineRe = regexp.MustCompile(`(?i)(?:"%_prog%"|"%~dp0\\?node\.exe"|"%dp0%\\node\.exe"|\bnode(?:\.exe)?\b)((?:\s+--?[A-Za-z0-9_-]+)*)\s+"((?:%dp0%[\\/]|%~dp0[\\/]?)+[^"]+)"\s+%\*\s*$`)

	npmDirectExeShimLineRe = regexp.MustCompile(`(?i)"((?:%dp0%[\\/]|%~dp0[\\/]?)+[^"]+\.exe)"\s+%\*\s*$`)

	allowedShimNodeFlags = map[string]struct{}{
		"--no-warnings":    {},
		"--no-deprecation": {},
	}
)

func isWindowsBatchExt(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	return ext == ".cmd" || ext == ".bat"
}

// resolveLaunchTarget prepares the exact executable and argv for direct OS
// process creation (never using sh -c or cmd /c). On Windows, standard npm
// .cmd/.bat shims are unwrapped to (node.exe, [<realScript>, args...]);
// non-npm or unsafe batch files, UNC paths, and Windows GUI PE executables
// (IMAGE_SUBSYSTEM_WINDOWS_GUI) are rejected uniformly.
func resolveLaunchTarget(goos, absBin string, args []string, searchDirs []string) (string, []string, error) {
	if goos == "windows" {
		if isWindowsUNCPath(absBin) {
			return "", nil, ErrWindowsUNCExecutable
		}
		if isWindowsBatchExt(absBin) {
			targetExe, prefixArgs, err := ResolveWindowsNpmShim(absBin, searchDirs)
			if err != nil {
				return "", nil, err
			}
			if err := validateWindowsLaunchExecutable(targetExe); err != nil {
				return "", nil, err
			}
			combined := make([]string, 0, len(prefixArgs)+len(args))
			combined = append(combined, prefixArgs...)
			combined = append(combined, args...)
			return targetExe, combined, nil
		}
		if err := validateWindowsLaunchExecutable(absBin); err != nil {
			return "", nil, err
		}
	}
	return absBin, args, nil
}

// ResolveWindowsNpmShim safely unwraps a standard npm-generated .cmd/.bat shim
// into a direct PE executable (node.exe) plus the verified JavaScript entrypoint
// inside the shim's own directory tree. It NEVER invokes cmd.exe.
func ResolveWindowsNpmShim(shimPath string, searchDirs []string) (string, []string, error) {
	trimmed := strings.TrimSpace(shimPath)
	if trimmed == "" || !isWindowsBatchExt(trimmed) {
		return "", nil, ErrUnsupportedWindowsShim
	}
	info, err := os.Stat(trimmed)
	if err != nil || info.IsDir() {
		return "", nil, fmt.Errorf("%w: %v", ErrUnsupportedWindowsShim, err)
	}
	if info.Size() <= 0 || info.Size() > maxWindowsShimBytes {
		return "", nil, fmt.Errorf("%w: unexpected shim size %d", ErrUnsupportedWindowsShim, info.Size())
	}
	raw, err := os.ReadFile(trimmed)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUnsupportedWindowsShim, err)
	}
	relScript, nodeFlags, ok := parseNpmShimInvocation(string(raw))
	directExe := false
	if !ok {
		relExe, exeOK := parseNpmDirectExeShimInvocation(string(raw))
		if !exeOK {
			return "", nil, ErrUnsupportedWindowsShim
		}
		relScript = relExe
		directExe = true
	}

	shimDir := filepath.Dir(trimmed)
	realShimDir, err := filepath.EvalSymlinks(filepath.Clean(shimDir))
	if err != nil {
		return "", nil, fmt.Errorf("%w: resolve shim dir: %v", ErrUnsupportedWindowsShim, err)
	}
	realShimDir = stripWindowsVerbatimPrefix(realShimDir)
	realShimDir, err = filepath.Abs(filepath.Clean(realShimDir))
	if err != nil {
		return "", nil, fmt.Errorf("%w: abs shim dir: %v", ErrUnsupportedWindowsShim, err)
	}
	realShimDir = stripWindowsVerbatimPrefix(realShimDir)

	var allowedRoot string
	if directExe {
		allowedRoot, err = resolveDirectExeShimAllowedRoot(realShimDir, relScript)
	} else {
		allowedRoot, err = resolveShimAllowedRoot(realShimDir, relScript)
	}
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUnsupportedWindowsShim, err)
	}

	candidateScript := filepath.Join(realShimDir, filepath.FromSlash(relScript))
	realScript, err := filepath.EvalSymlinks(filepath.Clean(candidateScript))
	if err != nil {
		return "", nil, fmt.Errorf("%w: resolve shim target: %v", ErrUnsupportedWindowsShim, err)
	}
	realScript = stripWindowsVerbatimPrefix(realScript)
	realScript, err = filepath.Abs(filepath.Clean(realScript))
	if err != nil {
		return "", nil, fmt.Errorf("%w: abs shim target: %v", ErrUnsupportedWindowsShim, err)
	}
	realScript = stripWindowsVerbatimPrefix(realScript)
	if !isPathWithinRoot(allowedRoot, realScript) {
		return "", nil, fmt.Errorf("%w: shim target escapes allowed directory", ErrUnsupportedWindowsShim)
	}
	scriptInfo, err := os.Stat(realScript)
	if err != nil || !scriptInfo.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%w: shim target is not a regular file", ErrUnsupportedWindowsShim)
	}
	if runtime.GOOS == "windows" && !isWindowsLocalDrivePath(realScript) {
		return "", nil, fmt.Errorf("%w: shim target must be a local drive path", ErrUnsupportedWindowsShim)
	}
	if directExe {
		if !strings.EqualFold(filepath.Ext(realScript), ".exe") {
			return "", nil, fmt.Errorf("%w: direct shim target extension is not .exe", ErrUnsupportedWindowsShim)
		}
		return realScript, nil, nil
	}
	if !isAllowedNodeScriptExt(realScript) {
		return "", nil, fmt.Errorf("%w: shim target extension is not .js/.mjs/.cjs", ErrUnsupportedWindowsShim)
	}

	nodeExe, err := findWindowsNodeExe(realShimDir, searchDirs)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUnsupportedWindowsShim, err)
	}
	prefixArgs := make([]string, 0, len(nodeFlags)+1)
	prefixArgs = append(prefixArgs, nodeFlags...)
	prefixArgs = append(prefixArgs, realScript)
	return nodeExe, prefixArgs, nil
}

func resolveDirectExeShimAllowedRoot(realShimDir, relExe string) (string, error) {
	lowerRel := strings.ToLower(relExe)
	var candidateRoot string
	var parentAnchor string
	switch {
	case strings.HasPrefix(lowerRel, "node_modules/"):
		candidateRoot = filepath.Join(realShimDir, "node_modules")
		parentAnchor = realShimDir
	case strings.HasPrefix(lowerRel, "../node_modules/"):
		parentAnchor = filepath.Dir(realShimDir)
		candidateRoot = filepath.Join(parentAnchor, "node_modules")
	case strings.HasPrefix(lowerRel, "../") &&
		strings.EqualFold(filepath.Base(realShimDir), ".bin") &&
		strings.EqualFold(filepath.Base(filepath.Dir(realShimDir)), "node_modules"):
		parentAnchor = filepath.Dir(realShimDir)
		candidateRoot = parentAnchor
	default:
		return "", errors.New("direct exe shim target must reside inside node_modules")
	}
	realAllowed, err := filepath.EvalSymlinks(filepath.Clean(candidateRoot))
	if err != nil {
		return "", fmt.Errorf("resolve allowed node_modules root: %w", err)
	}
	realAllowed = stripWindowsVerbatimPrefix(realAllowed)
	realAllowed, err = filepath.Abs(filepath.Clean(realAllowed))
	if err != nil {
		return "", fmt.Errorf("abs allowed node_modules root: %w", err)
	}
	realAllowed = stripWindowsVerbatimPrefix(realAllowed)
	if !isPathWithinRoot(parentAnchor, realAllowed) {
		return "", errors.New("node_modules root escapes shim directory tree")
	}
	if runtime.GOOS == "windows" && !isWindowsLocalDrivePath(realAllowed) {
		return "", errors.New("node_modules root must be a local drive path")
	}
	return realAllowed, nil
}

func parseNpmDirectExeShimInvocation(content string) (string, bool) {
	lines := strings.Split(content, "\n")
	var matched string
	for _, rawLine := range lines {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" || isBenignNpmDirectExeBoilerplateLine(line) {
			continue
		}
		m := npmDirectExeShimLineRe.FindStringSubmatch(line)
		if len(m) != 2 {
			return "", false
		}
		prefix := strings.TrimSpace(line[:strings.Index(line, m[0])])
		if !isAllowedNpmShimPrefix(prefix) {
			return "", false
		}
		rel, ok := sanitizeNpmShimRelPathForExts(m[1], false)
		if !ok {
			return "", false
		}
		lowerRel := strings.ToLower(rel)
		if !strings.HasPrefix(lowerRel, "node_modules/") && !strings.HasPrefix(lowerRel, "../") {
			return "", false
		}
		if matched != "" && matched != rel {
			return "", false
		}
		matched = rel
	}
	return matched, matched != ""
}

func isBenignNpmDirectExeBoilerplateLine(line string) bool {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "@echo off", "echo off", "goto start", ":find_dp0", "set dp0=%~dp0", "exit /b", ":start", "setlocal", "call :find_dp0", "endlocal":
		return true
	default:
		return false
	}
}

func resolveShimAllowedRoot(realShimDir, relScript string) (string, error) {
	if !strings.HasPrefix(relScript, "../") {
		return realShimDir, nil
	}
	parentDir := filepath.Dir(realShimDir)
	var candidateRoot string
	if strings.HasPrefix(strings.ToLower(relScript), "../node_modules/") {
		candidateRoot = filepath.Join(parentDir, "node_modules")
	} else if strings.EqualFold(filepath.Base(realShimDir), ".bin") && strings.EqualFold(filepath.Base(parentDir), "node_modules") {
		candidateRoot = parentDir
	} else {
		return "", errors.New("parent traversal outside node_modules is forbidden")
	}
	realAllowed, err := filepath.EvalSymlinks(filepath.Clean(candidateRoot))
	if err != nil {
		return "", fmt.Errorf("resolve allowed node_modules root: %w", err)
	}
	realAllowed = stripWindowsVerbatimPrefix(realAllowed)
	realAllowed, err = filepath.Abs(filepath.Clean(realAllowed))
	if err != nil {
		return "", fmt.Errorf("abs allowed node_modules root: %w", err)
	}
	return stripWindowsVerbatimPrefix(realAllowed), nil
}

func parseNpmShimScriptPath(content string) (string, bool) {
	rel, _, ok := parseNpmShimInvocation(content)
	return rel, ok
}

func parseNpmShimInvocation(content string) (string, []string, bool) {
	lines := strings.Split(content, "\n")
	// If the shim uses %_prog%, confirm it only assigns node / node.exe.
	usesProgVar := strings.Contains(strings.ToLower(content), `"%_prog%"`)
	if usesProgVar && !shimAssignsNodeProg(lines) {
		return "", nil, false
	}

	var matched string
	var matchedFlags []string
	for _, rawLine := range lines {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" {
			continue
		}
		m := npmShimLineRe.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		// Reject lines with unexpected command chaining after the match (the
		// regex is anchored to %*$, and before the match npm cmd-shim uses the
		// exact `endLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & ` prefix
		// or starts directly with `@` / `"%_prog%"`).
		prefix := strings.TrimSpace(line[:strings.Index(line, m[0])])
		if !isAllowedNpmShimPrefix(prefix) {
			continue
		}
		flags, ok := parseAllowedShimNodeFlags(m[1])
		if !ok {
			return "", nil, false
		}
		rel, ok := sanitizeNpmShimRelPath(m[2])
		if !ok {
			return "", nil, false
		}
		if matched != "" && matched != rel {
			return "", nil, false
		}
		matched = rel
		matchedFlags = flags
	}
	return matched, matchedFlags, matched != ""
}

func parseAllowedShimNodeFlags(raw string) ([]string, bool) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return nil, true
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		lower := strings.ToLower(f)
		if _, ok := allowedShimNodeFlags[lower]; !ok {
			return nil, false
		}
		out = append(out, lower)
	}
	return out, true
}

func shimAssignsNodeProg(lines []string) bool {
	sawValid := false
	for _, rawLine := range lines {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "_prog=") {
			continue
		}
		if strings.Contains(lower, `set "_prog=%dp0%\node.exe"`) ||
			strings.Contains(lower, `set "_prog=%~dp0\node.exe"`) ||
			strings.Contains(lower, `set "_prog=node"`) ||
			strings.Contains(lower, `set "_prog=node.exe"`) ||
			strings.Contains(lower, `set _prog=%dp0%\node.exe`) ||
			strings.Contains(lower, `set _prog=node`) {
			sawValid = true
			continue
		}
		// Any other _prog assignment is rejected.
		return false
	}
	return sawValid
}

func isAllowedNpmShimPrefix(prefix string) bool {
	trimmed := strings.TrimSpace(prefix)
	if trimmed == "" || trimmed == "@" {
		return true
	}
	normalized := strings.ToLower(strings.Join(strings.Fields(trimmed), " "))
	return normalized == "endlocal & goto #_undefined_# 2>nul || title %comspec% &" ||
		normalized == "@endlocal & goto #_undefined_# 2>nul || title %comspec% &"
}

func sanitizeNpmShimRelPath(token string) (string, bool) {
	return sanitizeNpmShimRelPathForExts(token, true)
}

func sanitizeNpmShimRelPathForExts(token string, nodeScriptOnly bool) (string, bool) {
	lower := strings.ToLower(token)
	var rest string
	switch {
	case strings.HasPrefix(lower, `%dp0%\`), strings.HasPrefix(lower, `%dp0%/`):
		rest = token[len(`%dp0%\`):]
	case strings.HasPrefix(lower, `%~dp0\`), strings.HasPrefix(lower, `%~dp0/`):
		rest = token[len(`%~dp0\`):]
	case strings.HasPrefix(lower, `%~dp0`):
		rest = token[len(`%~dp0`):]
	default:
		return "", false
	}
	if rest == "" || strings.ContainsAny(rest, "\x00\"'`&|;<>^%$!\r\n") {
		return "", false
	}
	normalized := strings.ReplaceAll(rest, "\\", "/")
	if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, ":") {
		return "", false
	}
	segs := strings.Split(normalized, "/")
	for i, seg := range segs {
		if seg == "" || seg == "." {
			return "", false
		}
		if seg == ".." {
			// Only a single leading ".." is permitted (for Yarn ..\node_modules\...
			// or node_modules\.bin\..\<pkg>\...); any deeper or mid-path traversal
			// is rejected.
			if i != 0 || len(segs) < 2 {
				return "", false
			}
		}
	}
	if nodeScriptOnly {
		if !isAllowedNodeScriptExt(normalized) {
			return "", false
		}
	} else if !strings.EqualFold(filepath.Ext(normalized), ".exe") {
		return "", false
	}
	return normalized, true
}

func isAllowedNodeScriptExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js", ".mjs", ".cjs":
		return true
	default:
		return false
	}
}

func findWindowsNodeExe(shimDir string, searchDirs []string) (string, error) {
	candidates := make([]string, 0, len(searchDirs)+3)
	if shimDir != "" {
		candidates = append(candidates, filepath.Join(shimDir, "node.exe"))
	}
	for _, dir := range searchDirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		candidates = append(candidates, filepath.Join(dir, "node.exe"))
	}
	if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
		candidates = append(candidates, filepath.Join(pf, "nodejs", "node.exe"))
	}
	if pf86 := strings.TrimSpace(os.Getenv("ProgramFiles(x86)")); pf86 != "" {
		candidates = append(candidates, filepath.Join(pf86, "nodejs", "node.exe"))
	}

	seen := make(map[string]struct{}, len(candidates))
	for _, cand := range candidates {
		cleaned := filepath.Clean(cand)
		key := strings.ToLower(cleaned)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		info, err := os.Stat(cleaned)
		if err != nil || info.IsDir() {
			continue
		}
		if realNode, rErr := filepath.EvalSymlinks(cleaned); rErr == nil {
			if absNode, aErr := filepath.Abs(filepath.Clean(realNode)); aErr == nil {
				return absNode, nil
			}
		}
		if absNode, aErr := filepath.Abs(cleaned); aErr == nil {
			return absNode, nil
		}
	}
	return "", errors.New("node.exe not found for npm shim")
}
