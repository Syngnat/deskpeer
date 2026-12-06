package agentcli

import (
	"bufio"
	"bytes"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"syngnat.top/deskpeer/internal/winlock"
)

// WithActiveConsoleUserFS executes fn while impersonating the verified active
// Windows console user whenever the current process runs as NT AUTHORITY\SYSTEM.
// On non-Windows platforms or non-System processes it invokes fn directly.
func WithActiveConsoleUserFS(fn func() error) error {
	return winlock.WithActiveConsoleUserFS(fn)
}

func withConsoleUserImpersonation(fn func() error) error {
	return WithActiveConsoleUserFS(fn)
}

// stripWindowsVerbatimPrefix normalizes Windows extended-length verbatim paths
// back to standard Win32 drive or UNC form so path comparisons, containment
// checks, and native workspace discovery agree across APIs:
//   - `\\?\C:\foo` -> `C:\foo`
//   - `\\?\UNC\server\share\foo` -> `\\server\share\foo`
//
// Non-drive / non-UNC device paths (e.g. `\\?\Volume{...}\...`) and Unix paths
// are left untouched.
func stripWindowsVerbatimPrefix(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 6 {
		return raw
	}
	if !strings.HasPrefix(s, `\\?\`) && !strings.HasPrefix(s, `//?/`) {
		return raw
	}
	rest := s[4:]
	// Verbatim UNC path: \\?\UNC\server\share... -> \\server\share...
	if len(rest) >= 4 && strings.EqualFold(rest[:3], "UNC") && (rest[3] == '\\' || rest[3] == '/') {
		sep := `\\`
		if strings.HasPrefix(s, `//?/`) {
			sep = `//`
		}
		return sep + rest[4:]
	}
	// Verbatim drive path: \\?\C:\... or \\?\C: -> C:\... or C:
	if len(rest) >= 2 && isASCIILetter(rest[0]) && rest[1] == ':' && (len(rest) == 2 || rest[2] == '\\' || rest[2] == '/') {
		return rest
	}
	return raw
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// expandUserHomePath expands a leading "~", "~/", or "~\" against the effective
// console/user home directory (avoiding LocalSystem's systemprofile on Windows).
func expandUserHomePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "~") {
		return trimmed
	}
	home := effectiveUserHomeDir()
	if home == "" {
		return trimmed
	}
	if trimmed == "~" {
		return home
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		return filepath.Join(home, trimmed[2:])
	}
	return trimmed
}

// isPathWithinRootForOS checks whether realTarget is equal to or strictly
// contained beneath realRoot for the specified GOOS, normalizing Windows
// verbatim `\\?\` prefixes and drive/UNC case differences.
func isPathWithinRootForOS(goos, realRoot, realTarget string) bool {
	root := stripWindowsVerbatimPrefix(strings.TrimSpace(realRoot))
	target := stripWindowsVerbatimPrefix(strings.TrimSpace(realTarget))
	if root == "" || target == "" {
		return false
	}
	if goos == "windows" {
		rVol, rRest := splitWindowsVolumeAndRest(root)
		tVol, tRest := splitWindowsVolumeAndRest(target)
		if rVol == "" || !strings.EqualFold(rVol, tVol) {
			return false
		}
		rClean := strings.ToLower(path.Clean("/" + rRest))
		tClean := strings.ToLower(path.Clean("/" + tRest))
		if rClean == tClean {
			return true
		}
		if rClean == "/" {
			return strings.HasPrefix(tClean, "/")
		}
		return strings.HasPrefix(tClean, rClean+"/")
	}
	if runtime.GOOS == goos {
		rel, err := filepath.Rel(root, target)
		if err != nil {
			return false
		}
		return isSafeRelSubpath(rel)
	}
	rClean := path.Clean(root)
	tClean := path.Clean(target)
	if rClean == tClean {
		return true
	}
	if rClean == "/" {
		return strings.HasPrefix(tClean, "/")
	}
	return strings.HasPrefix(tClean, rClean+"/")
}

func splitWindowsVolumeAndRest(p string) (vol, rest string) {
	slashed := strings.ReplaceAll(p, `\`, "/")
	// Absolute drive path only: C:/... or bare C: (reject drive-relative C:foo)
	if len(slashed) >= 2 && isASCIILetter(slashed[0]) && slashed[1] == ':' {
		if len(slashed) == 2 {
			return strings.ToUpper(slashed[:2]), ""
		}
		if slashed[2] != '/' {
			return "", ""
		}
		return strings.ToUpper(slashed[:2]), strings.TrimLeft(slashed[2:], "/")
	}
	// UNC path: //server/share/...
	if strings.HasPrefix(slashed, "//") {
		withoutPrefix := slashed[2:]
		parts := strings.SplitN(withoutPrefix, "/", 3)
		if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
			return "", ""
		}
		v := "//" + strings.ToLower(parts[0]) + "/" + strings.ToLower(parts[1])
		if len(parts) == 3 {
			return v, parts[2]
		}
		return v, ""
	}
	return "", ""
}

// scanLinesSkippingOversized iterates over newline-delimited lines in data
// using bufio.Reader. Any single line longer than maxLineBytes is safely
// drained and skipped rather than aborting iteration like bufio.Scanner.
func scanLinesSkippingOversized(data []byte, maxLineBytes int, fn func(line []byte)) {
	if len(data) == 0 || fn == nil {
		return
	}
	if maxLineBytes <= 0 {
		maxLineBytes = 512 * 1024
	}
	br := bufio.NewReaderSize(bytes.NewReader(data), 64*1024)
	var lineBuf bytes.Buffer
	oversized := false
	for {
		chunk, isPrefix, err := br.ReadLine()
		if !oversized && len(chunk) > 0 {
			if lineBuf.Len()+len(chunk) > maxLineBytes {
				oversized = true
				lineBuf.Reset()
			} else {
				lineBuf.Write(chunk)
			}
		}
		if !isPrefix {
			if !oversized {
				trimmed := bytes.TrimSpace(lineBuf.Bytes())
				if len(trimmed) > 0 {
					fn(trimmed)
				}
			}
			lineBuf.Reset()
			oversized = false
		}
		if err != nil {
			if !oversized && lineBuf.Len() > 0 {
				trimmed := bytes.TrimSpace(lineBuf.Bytes())
				if len(trimmed) > 0 {
					fn(trimmed)
				}
			}
			return
		}
	}
}
