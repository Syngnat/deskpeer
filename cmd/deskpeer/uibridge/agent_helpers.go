package uibridge

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// FormatAgentModeLabel returns a concise human-readable label for a CLI mode key.
func FormatAgentModeLabel(mode string, translate func(string) string) string {
	tr := translate
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.TrimSpace(mode) {
	case "workspace-write":
		return tr("Workspace Write")
	case "read-only":
		return tr("Read-only")
	case "approve-for-me", "full-auto", "always-approve":
		return tr("Auto Approve")
	case "sandbox":
		return tr("Sandbox")
	case "acceptEdits", "accept-edits":
		return tr("Accept Edits")
	case "auto":
		return tr("Auto")
	case "plan":
		return tr("Plan Only")
	case "dontAsk":
		return tr("Don't Ask")
	case "default":
		return tr("Default")
	case "auto_edit":
		return tr("Auto Edit")
	default:
		return strings.TrimSpace(mode)
	}
}

// FormatCompactFileSize formats a byte count into a short human-readable size label.
func FormatCompactFileSize(n int64) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	case n > 0:
		return fmt.Sprintf("%d B", n)
	default:
		return ""
	}
}

// MarkdownSegment represents either a prose paragraph block or a fenced code block.
type MarkdownSegment struct {
	IsCode bool
	Lang   string
	Body   string
}

// SplitMarkdownCodeBlocks splits markdown text into prose and fenced ``` code segments.
func SplitMarkdownCodeBlocks(raw string) []MarkdownSegment {
	if !strings.Contains(raw, "```") {
		return []MarkdownSegment{{Body: raw}}
	}
	var out []MarkdownSegment
	rest := raw
	for len(rest) > 0 {
		idx := strings.Index(rest, "```")
		if idx < 0 {
			if strings.TrimSpace(rest) != "" {
				out = append(out, MarkdownSegment{Body: rest})
			}
			break
		}
		if idx > 0 {
			prose := strings.TrimRight(rest[:idx], "\n")
			if strings.TrimSpace(prose) != "" {
				out = append(out, MarkdownSegment{Body: prose})
			}
		}
		after := rest[idx+3:]
		nl := strings.IndexByte(after, '\n')
		if nl < 0 {
			out = append(out, MarkdownSegment{Body: rest[idx:]})
			break
		}
		lang := strings.TrimSpace(after[:nl])
		codeRest := after[nl+1:]
		end := strings.Index(codeRest, "```")
		if end < 0 {
			out = append(out, MarkdownSegment{IsCode: true, Lang: lang, Body: strings.TrimRight(codeRest, "\n")})
			break
		}
		out = append(out, MarkdownSegment{IsCode: true, Lang: lang, Body: strings.TrimRight(codeRest[:end], "\n")})
		rest = strings.TrimLeft(codeRest[end+3:], "\r\n")
	}
	if len(out) == 0 {
		return []MarkdownSegment{{Body: raw}}
	}
	return out
}

// ParentDirWithinRoots returns the parent directory of dir if and only if dir is strictly
// inside one of allowedRoots (never climbing above an allowed root). Supports both POSIX
// ('/') and Windows ('\') host paths regardless of the controller's local OS.
func ParentDirWithinRoots(dir string, allowedRoots []string) (string, bool) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" || len(allowedRoots) == 0 {
		return "", false
	}
	winStyle := isWindowsPath(trimmed)
	sep := "/"
	if winStyle {
		sep = `\`
	}
	normDir := normalizeRemotePath(trimmed, winStyle)
	if normDir == "" {
		return "", false
	}
	// If already at an allowed root, do not allow climbing above it.
	for _, r := range allowedRoots {
		nr := normalizeRemotePath(r, isWindowsPath(r) || winStyle)
		if nr != "" && remotePathsEqual(normDir, nr, winStyle) {
			return "", false
		}
	}
	parent, ok := remoteParentPath(normDir, sep, winStyle)
	if !ok {
		return "", false
	}
	for _, r := range allowedRoots {
		nr := normalizeRemotePath(r, isWindowsPath(r) || winStyle)
		if nr != "" && isPathEqualOrUnder(parent, nr, sep, winStyle) {
			return parent, true
		}
	}
	return "", false
}

func isWindowsPath(p string) bool {
	if len(p) >= 2 && p[1] == ':' && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) {
		return true
	}
	return strings.Contains(p, `\`) && !strings.Contains(p, "/")
}

func normalizeRemotePath(p string, winStyle bool) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	if winStyle {
		s = strings.ReplaceAll(s, "/", `\`)
		for len(s) > 3 && strings.HasSuffix(s, `\`) {
			s = s[:len(s)-1]
		}
		if len(s) == 2 && s[1] == ':' {
			s += `\`
		}
		return s
	}
	for len(s) > 1 && strings.HasSuffix(s, "/") {
		s = s[:len(s)-1]
	}
	return s
}

func remoteParentPath(normDir, sep string, winStyle bool) (string, bool) {
	if winStyle {
		if len(normDir) <= 3 && strings.HasSuffix(normDir, `:\`) {
			return "", false
		}
		idx := strings.LastIndex(normDir, sep)
		if idx < 0 {
			return "", false
		}
		if idx <= 2 && len(normDir) >= 3 && normDir[1] == ':' {
			return normDir[:3], true
		}
		return normDir[:idx], true
	}
	if normDir == "/" {
		return "", false
	}
	idx := strings.LastIndex(normDir, sep)
	if idx < 0 {
		return "", false
	}
	if idx == 0 {
		return "/", true
	}
	return normDir[:idx], true
}

func remotePathsEqual(a, b string, winStyle bool) bool {
	if winStyle {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isPathEqualOrUnder(path, root, sep string, winStyle bool) bool {
	if remotePathsEqual(path, root, winStyle) {
		return true
	}
	prefix := root
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if winStyle {
		return len(path) > len(prefix) && strings.EqualFold(path[:len(prefix)], prefix)
	}
	return strings.HasPrefix(path, prefix)
}

// IsPathWithinAnyRoot reports whether path equals or sits strictly under at least
// one directory in allowedRoots, supporting both POSIX and Windows remote paths.
func IsPathWithinAnyRoot(path string, allowedRoots []string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || len(allowedRoots) == 0 {
		return false
	}
	winStyle := isWindowsPath(trimmed)
	normPath := normalizeRemotePath(trimmed, winStyle)
	if normPath == "" {
		return false
	}
	for _, r := range allowedRoots {
		rWin := isWindowsPath(r) || winStyle
		sep := "/"
		if rWin {
			sep = `\`
		}
		nr := normalizeRemotePath(r, rWin)
		np := normalizeRemotePath(trimmed, rWin)
		if nr != "" && np != "" && isPathEqualOrUnder(np, nr, sep, rWin) {
			return true
		}
	}
	return false
}

// ShortPathLabel returns a compact display name for a remote POSIX or Windows path.
func ShortPathLabel(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	winStyle := isWindowsPath(trimmed)
	norm := normalizeRemotePath(trimmed, winStyle)
	if norm == "/" || (winStyle && len(norm) <= 3 && strings.HasSuffix(norm, `:\`)) {
		return norm
	}
	sep := "/"
	if winStyle {
		sep = `\`
	}
	if idx := strings.LastIndex(norm, sep); idx >= 0 && idx+1 < len(norm) {
		return norm[idx+1:]
	}
	return norm
}

// EstimateAgentPtySize estimates terminal cols and rows from a scroll container's bounds.
func EstimateAgentPtySize(bounds ui.Rect, padX, padY, fontSize, lineHeight float32) (cols, rows int, ok bool) {
	innerW := bounds.W - 2*padX
	innerH := bounds.H - 2*padY
	if innerW < 40 || innerH < 24 || fontSize <= 0 || lineHeight <= 0 {
		return 0, 0, false
	}
	charW := fontSize * 0.61
	lineH := fontSize * lineHeight
	cols = int(innerW / charW)
	rows = int(innerH / lineH)
	if cols < 20 {
		cols = 20
	} else if cols > 300 {
		cols = 300
	}
	if rows < 8 {
		rows = 8
	} else if rows > 120 {
		rows = 120
	}
	return cols, rows, true
}

// ApplyAutoScroll pins scroll to bottom when new output arrives and the user is near the bottom
// (or when force is true, e.g., right after submitting a prompt).
func ApplyAutoScroll(scroll *ui.ScrollState, follow, force bool) {
	if scroll == nil {
		return
	}
	if force || (follow && (scroll.MaxY <= 0 || scroll.Y >= scroll.MaxY-32)) {
		scroll.Y = math.MaxFloat32
	}
}

// ComputeTerminalCaretRect computes the IME candidate-window anchor rect in
// scroll-local coordinates from the VT screen cursor row/col and scroll offset.
func ComputeTerminalCaretRect(curRow, curCol int, scroll *ui.ScrollState, padX, padY, fontSize, lineHeight float32) ui.Rect {
	if fontSize <= 0 {
		fontSize = 12.5
	}
	if lineHeight <= 0 {
		lineHeight = 1.4
	}
	if curRow < 0 {
		curRow = 0
	}
	if curCol < 0 {
		curCol = 0
	}
	charW := fontSize * 0.61
	lineH := fontSize * lineHeight
	scrollY := float32(0)
	if scroll != nil && scroll.Y > 0 {
		if scroll.MaxY > 0 && scroll.Y > scroll.MaxY {
			scrollY = scroll.MaxY
		} else {
			scrollY = scroll.Y
		}
	}
	y := padY + float32(curRow)*lineH - scrollY
	if y < padY {
		y = padY
	}
	x := padX + float32(curCol)*charW
	return ui.Rect{X: x, Y: y, W: 2, H: lineH}
}

// RenderTerminalLinesWithCursor formats VT screen lines and overlays a subtle
// block cursor marker at (curRow, curCol) when showCursor is true.
func RenderTerminalLinesWithCursor(lines []string, curRow, curCol int, showCursor bool) string {
	if len(lines) == 0 {
		if showCursor {
			return "█"
		}
		return ""
	}
	if !showCursor || curRow < 0 || curRow >= len(lines) || curCol < 0 {
		return strings.Join(lines, "\n")
	}
	out := make([]string, len(lines))
	copy(out, lines)
	runes := []rune(out[curRow])
	if curCol < len(runes) {
		if runes[curCol] == ' ' {
			runes[curCol] = '█'
		} else {
			withCursor := make([]rune, 0, len(runes)+1)
			withCursor = append(withCursor, runes[:curCol]...)
			withCursor = append(withCursor, '▎')
			withCursor = append(withCursor, runes[curCol:]...)
			runes = withCursor
		}
	} else {
		for len(runes) < curCol {
			runes = append(runes, ' ')
		}
		runes = append(runes, '█')
	}
	out[curRow] = string(runes)
	return strings.Join(out, "\n")
}
