package winlock

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

var (
	// ErrConsoleUserMismatch is returned when DeskPeerService is bound to an
	// explicit owner SID in SCM and the active Windows console user has a
	// different SID (multi-user host isolation).
	ErrConsoleUserMismatch = errors.New("active Windows console user does not match DeskPeer service owner")

	// ErrReparsePointPath is returned when a target path or its parent
	// directory is a symlink or NTFS junction reparse point.
	ErrReparsePointPath = errors.New("refusing to write through a symlink or reparse point")
)

// ServiceBinaryConfig captures the parsed command line and target paths
// registered for DeskPeerService in the Windows Service Control Manager.
type ServiceBinaryConfig struct {
	BinaryPathName string
	ServiceExe     string
	AgentPath      string
	ConfigPath     string
	OwnerSID       string
}

func splitWindowsServiceArgs(commandLine string) []string {
	var args []string
	var cur strings.Builder
	inToken := false
	inQuote := false

	flush := func() {
		if inToken {
			args = append(args, cur.String())
			cur.Reset()
			inToken = false
		}
	}

	for i := 0; i < len(commandLine); i++ {
		ch := commandLine[i]
		switch ch {
		case '"':
			if i > 0 && commandLine[i-1] == '\\' && inQuote {
				// Replace trailing backslash used to escape quote.
				s := cur.String()
				cur.Reset()
				cur.WriteString(s[:len(s)-1])
				cur.WriteByte('"')
				continue
			}
			inQuote = !inQuote
			inToken = true
		case ' ', '\t', '\r', '\n':
			if inQuote {
				cur.WriteByte(ch)
			} else {
				flush()
			}
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	flush()
	return args
}

// ParseServiceBinaryPath parses a Windows SCM BinaryPathName into the
// service executable and its configured --agent / --config paths.
func ParseServiceBinaryPath(commandLine string) ServiceBinaryConfig {
	cfg := ServiceBinaryConfig{
		BinaryPathName: commandLine,
	}
	tokens := splitWindowsServiceArgs(commandLine)
	if len(tokens) == 0 {
		return cfg
	}
	cfg.ServiceExe = tokens[0]
	for i := 1; i < len(tokens); i++ {
		arg := tokens[i]
		switch {
		case arg == "--agent" || arg == "-agent":
			if i+1 < len(tokens) {
				cfg.AgentPath = tokens[i+1]
				i++
			}
		case strings.HasPrefix(arg, "--agent="):
			cfg.AgentPath = strings.TrimPrefix(arg, "--agent=")
		case strings.HasPrefix(arg, "-agent="):
			cfg.AgentPath = strings.TrimPrefix(arg, "-agent=")
		case arg == "--config" || arg == "-config":
			if i+1 < len(tokens) {
				cfg.ConfigPath = tokens[i+1]
				i++
			}
		case strings.HasPrefix(arg, "--config="):
			cfg.ConfigPath = strings.TrimPrefix(arg, "--config=")
		case strings.HasPrefix(arg, "-config="):
			cfg.ConfigPath = strings.TrimPrefix(arg, "-config=")
		case arg == "--owner-sid" || arg == "-owner-sid":
			if i+1 < len(tokens) {
				cfg.OwnerSID = strings.TrimSpace(tokens[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--owner-sid="):
			cfg.OwnerSID = strings.TrimSpace(strings.TrimPrefix(arg, "--owner-sid="))
		case strings.HasPrefix(arg, "-owner-sid="):
			cfg.OwnerSID = strings.TrimSpace(strings.TrimPrefix(arg, "-owner-sid="))
		}
	}
	return cfg
}

// VerifyConsoleUserMatchesOwner enforces that when DeskPeerService is
// registered with a trusted owner SID in SCM, the active interactive console
// user matches that owner. When ownerSID is empty (legacy install without
// --owner-sid), verification succeeds.
func VerifyConsoleUserMatchesOwner(ownerSID, consoleSID string) error {
	owner := strings.TrimSpace(ownerSID)
	if owner == "" {
		return nil
	}
	console := strings.TrimSpace(consoleSID)
	if console == "" {
		return fmt.Errorf("%w: unable to determine active console user SID", ErrConsoleUserMismatch)
	}
	if !strings.EqualFold(owner, console) {
		return fmt.Errorf("%w: console SID %s does not match service owner SID %s", ErrConsoleUserMismatch, console, owner)
	}
	return nil
}

// reparseCheckTargets returns the target path and all of its ancestor
// directories up to (but excluding) bare filesystem roots so write guards can
// reject symlinks/junctions at any depth without falsely flagging drive roots.
func reparseCheckTargets(targetPath string) []string {
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" {
		return nil
	}
	cleaned := filepath.Clean(trimmed)
	var out []string
	seen := make(map[string]struct{}, 8)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || isRootPath(p) {
			return
		}
		key := strings.ToLower(p)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	for cur := cleaned; ; {
		add(cur)
		parent := filepath.Dir(cur)
		if parent == cur || isRootPath(parent) {
			break
		}
		cur = parent
	}
	return out
}

func isRootPath(p string) bool {
	if p == "/" || p == `\` || p == "." {
		return true
	}
	// Windows drive root: "C:", "C:\", "C:/"
	if len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' {
		rest := strings.TrimLeft(p[2:], `\/`)
		if rest == "" {
			return true
		}
	}
	return false
}

func normalizeComparableWindowsPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.Trim(trimmed, `"`)
	if trimmed == "" {
		return ""
	}
	slashed := strings.ReplaceAll(trimmed, `\`, "/")
	cleaned := path.Clean(slashed)
	cleaned = strings.TrimRight(cleaned, "/")
	return strings.ToLower(cleaned)
}

// ServiceConfigMatches reports whether a registered DeskPeerService points
// to the expected agent binary and configuration file.
func ServiceConfigMatches(cfg ServiceBinaryConfig, wantAgentPath, wantConfigPath string) bool {
	wantAgent := normalizeComparableWindowsPath(wantAgentPath)
	wantConfig := normalizeComparableWindowsPath(wantConfigPath)
	if wantAgent == "" && wantConfig == "" {
		return false
	}
	if wantConfig != "" {
		gotConfig := normalizeComparableWindowsPath(cfg.ConfigPath)
		if gotConfig == "" || gotConfig != wantConfig {
			return false
		}
	}
	if wantAgent != "" {
		gotAgent := normalizeComparableWindowsPath(cfg.AgentPath)
		if gotAgent == "" || gotAgent != wantAgent {
			return false
		}
	}
	return true
}
