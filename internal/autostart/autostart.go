package autostart

import (
	"errors"
	"fmt"
	"html"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	ErrUnsupported  = errors.New("autostart is not supported on this platform")
	ErrNotInstalled = errors.New("DeskPeer autostart is not installed")
)

const ValueName = "DeskPeer Agent"

// IsEmbeddedAgentExecutable reports whether executable is the main DeskPeer
// desktop binary running in multi-mode (DeskPeer.exe, DeskPeer, deskpeer, or
// mygo dev's DeskPeer Dev) rather than a standalone deskpeer-agent binary, and
// therefore needs a leading "--agent" argument when launched as a host agent.
func IsEmbeddedAgentExecutable(executable string) bool {
	trimmed := strings.TrimSpace(executable)
	if trimmed == "" {
		return false
	}
	trimmed = strings.Trim(trimmed, "\"'")
	base := strings.ToLower(path.Base(strings.ReplaceAll(trimmed, `\`, "/")))
	switch base {
	case "deskpeer.exe", "deskpeer", "deskpeer dev", "deskpeer dev.exe", "deskpeer-dev":
		return true
	default:
		return false
	}
}

// ArgvHasAgentFlag reports whether an argument vector (starting at argv[0])
// contains the standalone "--agent" mode switch after argv[0].
func ArgvHasAgentFlag(argv []string) bool {
	for i := 1; i < len(argv); i++ {
		if strings.EqualFold(strings.TrimSpace(argv[i]), "--agent") {
			return true
		}
	}
	return false
}

// MatchesAgentProcessArgv reports whether a process argv (such as Linux
// /proc/<pid>/cmdline) belongs to either a standalone deskpeer-agent binary or
// a unified DeskPeer desktop binary launched in "--agent" mode. It strictly
// rejects GUI DeskPeer processes without "--agent".
func MatchesAgentProcessArgv(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	exe := strings.TrimSpace(argv[0])
	if exe == "" {
		return false
	}
	base := strings.ToLower(path.Base(strings.ReplaceAll(exe, `\`, "/")))
	if strings.Contains(base, "deskpeer-agent") {
		return true
	}
	return IsEmbeddedAgentExecutable(exe) && ArgvHasAgentFlag(argv)
}

// MatchesAgentProcessCommandLine reports whether a flattened OS command line
// (such as `ps -o args=`) belongs to a DeskPeer host agent process rather than
// the interactive DeskPeer GUI window or an unrelated program.
func MatchesAgentProcessCommandLine(cmdLine string) bool {
	trimmed := strings.TrimSpace(cmdLine)
	if trimmed == "" {
		return false
	}
	isStandaloneExe := func(candidate string) bool {
		c := strings.Trim(strings.TrimSpace(candidate), "\"'")
		if c == "" || strings.Contains(c, " -") || strings.Contains(c, " /") {
			return false
		}
		base := strings.ToLower(path.Base(strings.ReplaceAll(c, `\`, "/")))
		return base == "deskpeer-agent" || base == "deskpeer-agent.exe"
	}
	isEmbeddedExe := func(candidate string) bool {
		c := strings.Trim(strings.TrimSpace(candidate), "\"'")
		if c == "" || strings.Contains(c, " -") || strings.Contains(c, " /") {
			return false
		}
		return IsEmbeddedAgentExecutable(c)
	}
	// Legacy or standalone headless deskpeer-agent process.
	tokens := SplitCommandLine(trimmed)
	if len(tokens) > 0 && isStandaloneExe(tokens[0]) {
		return true
	}
	// Handle unquoted macOS path with spaces (e.g. "/My Apps/DeskPeerAgent.app/.../deskpeer-agent --config ...").
	prefixNoFlags := trimmed
	if idx := strings.Index(prefixNoFlags, " -"); idx > 0 {
		prefixNoFlags = prefixNoFlags[:idx]
	}
	if isStandaloneExe(prefixNoFlags) {
		return true
	}
	// Unified desktop binary running with standalone "--agent" flag.
	lower := strings.ToLower(trimmed)
	for searchFrom := 0; searchFrom < len(lower); {
		rel := strings.Index(lower[searchFrom:], "--agent")
		if rel < 0 {
			return false
		}
		pos := searchFrom + rel
		after := pos + len("--agent")
		boundaryBefore := pos > 0 && (trimmed[pos-1] == ' ' || trimmed[pos-1] == '\t')
		boundaryAfter := after == len(trimmed) || trimmed[after] == ' ' || trimmed[after] == '\t'
		if boundaryBefore && boundaryAfter {
			prefix := strings.TrimSpace(trimmed[:pos])
			if isEmbeddedExe(prefix) {
				return true
			}
			// Also handle quoted argv[0] when followed by extra flags before --agent.
			if len(tokens) > 0 && isEmbeddedExe(tokens[0]) {
				return true
			}
		}
		searchFrom = after
	}
	return false
}

// SplitCommandLine splits a shell/Windows command string honoring single and
// double quotes so callers can inspect argv[0] and flags safely.
func SplitCommandLine(raw string) []string {
	var tokens []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	inToken := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case inSingle:
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
		case inDouble:
			if ch == '"' {
				inDouble = false
			} else {
				cur.WriteByte(ch)
			}
		case ch == '\'':
			inSingle = true
			inToken = true
		case ch == '"':
			inDouble = true
			inToken = true
		case ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// ExtractLaunchdConfigPath extracts the value following <string>--config</string>
// in a DeskPeer launchd plist.
func ExtractLaunchdConfigPath(plist string) string {
	const marker = "<string>--config</string>"
	idx := strings.Index(plist, marker)
	if idx < 0 {
		return ""
	}
	rest := plist[idx+len(marker):]
	openIdx := strings.Index(rest, "<string>")
	if openIdx < 0 {
		return ""
	}
	rest = rest[openIdx+len("<string>"):]
	closeIdx := strings.Index(rest, "</string>")
	if closeIdx < 0 {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(rest[:closeIdx]))
}

// ExtractSystemdExecStart returns the ExecStart= command line from a systemd unit file.
func ExtractSystemdExecStart(unit string) string {
	for _, line := range strings.Split(unit, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "ExecStart=") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "ExecStart="))
		}
	}
	return ""
}

func CommandArgs(executable, configPath string) ([]string, error) {
	executable = strings.TrimSpace(executable)
	configPath = strings.TrimSpace(configPath)
	if executable == "" || configPath == "" {
		return nil, errors.New("executable and config path are required")
	}
	if strings.ContainsAny(executable, "\"") || strings.ContainsAny(configPath, "\"") {
		return nil, errors.New("paths must not contain double quotes")
	}
	if IsEmbeddedAgentExecutable(executable) {
		return []string{executable, "--agent", "--config", configPath}, nil
	}
	return []string{executable, "--config", configPath}, nil
}

func BuildCommand(executable, configPath string) (string, error) {
	args, err := CommandArgs(executable, configPath)
	if err != nil {
		return "", err
	}
	if len(args) == 4 && args[1] == "--agent" {
		return fmt.Sprintf("\"%s\" --agent --config \"%s\"", args[0], args[3]), nil
	}
	return fmt.Sprintf("\"%s\" --config \"%s\"", args[0], args[2]), nil
}

// BuildSubcommand formats a Windows command line invoking an agent subcommand
// (such as "lock-screen"), automatically prepending "--agent" when executable
// is the unified DeskPeer desktop binary.
func BuildSubcommand(executable, subcommand string) string {
	executable = strings.TrimSpace(executable)
	subcommand = strings.TrimSpace(subcommand)
	if IsEmbeddedAgentExecutable(executable) {
		return fmt.Sprintf("\"%s\" --agent %s", executable, subcommand)
	}
	return fmt.Sprintf("\"%s\" %s", executable, subcommand)
}

func ValidatePaths(executable, configPath string) error {
	for label, path := range map[string]string{"executable": executable, "config": configPath} {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("%s path is required", label)
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	return nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".deskpeer-autostart-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
