package uibridge

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	fileRefRegexp      = regexp.MustCompile(`(?:^|[\s(\["'\x60])([A-Za-z0-9_.\-/\\]+?\.[A-Za-z0-9]{1,8})(?::([1-9][0-9]{0,5}))?(?:$|[\s)\]"'\x60,:.;!?])`)
	mdFileLinkRegexp   = regexp.MustCompile(`\[([^\]]+?)\]\((file://[^)\s]+)\)`)
	truncatedTagRegexp = regexp.MustCompile(`[^\s\[\]()]*\s*<truncated\s+\d+\s+bytes>\s*[^\s\[\]()]*`)
)

var knownFileRefExts = map[string]bool{
	"go": true, "mod": true, "sum": true,
	"kt": true, "kts": true, "java": true, "xml": true, "gradle": true,
	"swift": true, "m": true, "mm": true, "h": true, "c": true, "cc": true, "cpp": true, "hpp": true,
	"ts": true, "tsx": true, "js": true, "jsx": true, "mjs": true, "cjs": true, "vue": true, "svelte": true,
	"py": true, "rb": true, "rs": true, "php": true, "cs": true, "dart": true, "lua": true, "zig": true,
	"sh": true, "bash": true, "zsh": true, "ps1": true, "bat": true, "cmd": true, "nsh": true,
	"json": true, "jsonc": true, "yaml": true, "yml": true, "toml": true, "ini": true, "cfg": true, "conf": true, "plist": true, "strings": true,
	"md": true, "mdx": true, "txt": true, "rst": true, "csv": true, "sql": true, "graphql": true, "proto": true,
	"html": true, "htm": true, "css": true, "scss": true, "less": true, "svg": true,
	"png": true, "jpg": true, "jpeg": true, "webp": true, "gif": true, "pdf": true, "log": true, "lock": true, "env": true,
}

// IsInternalAgentMetaTool reports whether name is an internal UI-status tool
// (such as Antigravity's update_focus / update_steps) that should not clutter
// the user-visible step list or action counter.
func IsInternalAgentMetaTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "update_focus", "update_steps":
		return true
	default:
		return false
	}
}

// FilterVisibleAgentTools returns tools excluding internal UI-status meta-tools.
func FilterVisibleAgentTools(tools []AgentToolCardState) []AgentToolCardState {
	if len(tools) == 0 {
		return nil
	}
	out := make([]AgentToolCardState, 0, len(tools))
	for _, tc := range tools {
		if IsInternalAgentMetaTool(tc.Name) {
			continue
		}
		out = append(out, tc)
	}
	return out
}

// CleanAgentToolSummary strips JSON-escaped outer quotes and double backslashes
// emitted by Antigravity transcript logs so commands and paths display cleanly
// even when connected to older remote hosts.
func CleanAgentToolSummary(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if uq, err := strconv.Unquote(s); err == nil {
			s = uq
		} else {
			inner := s[1 : len(s)-1]
			inner = strings.ReplaceAll(inner, `\\`, `\`)
			inner = strings.ReplaceAll(inner, `\"`, `"`)
			s = inner
		}
	} else if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `…"`) {
		inner := strings.TrimSuffix(strings.TrimPrefix(s, `"`), `…"`)
		inner = strings.ReplaceAll(inner, `\\`, `\`)
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		s = inner + "…"
	} else if strings.HasPrefix(s, `"`) && strings.Contains(s, `\\`) {
		inner := strings.TrimPrefix(s, `"`)
		inner = strings.ReplaceAll(inner, `\\`, `\`)
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		s = inner
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
	return strings.TrimSpace(s)
}

// AgentToolTooltip returns a clean tooltip describing one tool step.
func AgentToolTooltip(tc AgentToolCardState) string {
	clean := CleanAgentToolSummary(tc.Summary)
	if clean == "" {
		return strings.TrimSpace(tc.Name)
	}
	if strings.TrimSpace(tc.Name) == "" {
		return clean
	}
	return strings.TrimSpace(tc.Name) + " " + clean
}

// ClassifyAgentToolKind normalizes tool names emitted across all supported
// Agent CLIs (Codex, Claude, Antigravity, OpenCode, Cursor, DeepSeek, Grok,
// etc.) into a concise category: "edit", "run", "read", "search", or "other".
func ClassifyAgentToolKind(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "edit", "edit_file", "write", "write_file", "write_to_file",
		"replace_file_content", "multi_replace_file_content",
		"multiedit", "notebookedit", "file_change", "filechange",
		"apply_patch", "patch", "str_replace_editor", "str_replace",
		"create_file", "delete_file", "save_file", "update_file", "modify_file":
		return "edit"
	case "bash", "shell", "run_command", "exec", "execute",
		"command_execution", "commandexecution", "exec_command", "shell_command",
		"local_shell", "local_shell_call", "run_shell_command", "execute_command",
		"terminal", "write_stdin", "command", "cmd":
		return "run"
	case "read", "read_file", "view_file", "view_file_outline", "view_code_item",
		"open_file", "view_image", "imageview", "cat", "get_file":
		return "read"
	case "grep", "grep_search", "search", "find_by_name", "glob", "list_dir",
		"ls", "list_files", "listfiles", "web_search", "websearch", "web_search_call",
		"webfetch", "fetch", "search_web":
		return "search"
	default:
		return "other"
	}
}

// ExtractToolFilePath returns a workspace-relative (or clean) file path when
// tc is a file read/edit tool with a concrete path summary.
func ExtractToolFilePath(tc AgentToolCardState, cwd string) string {
	kind := ClassifyAgentToolKind(tc.Name)
	if kind != "read" && kind != "edit" {
		return ""
	}
	clean := CleanAgentToolSummary(tc.Summary)
	if clean == "" || strings.Contains(clean, "…") || strings.Contains(clean, ", ") {
		return ""
	}
	return RelativizeWorkspacePath(cwd, clean)
}

// RelativizeWorkspacePath converts a file:// URI or absolute path inside cwd
// (including Windows paths with mixed slashes or drive-letter case) into a
// forward-slash workspace-relative path. Paths outside cwd are returned cleaned.
func RelativizeWorkspacePath(cwd, raw string) string {
	p, _ := ParseFileURLOrPath(raw)
	if p == "" {
		return ""
	}
	normP := normalizeSlashPath(p)
	normCwd := strings.TrimRight(normalizeSlashPath(cwd), "/")
	if normCwd != "" {
		if len(normP) > len(normCwd) &&
			strings.EqualFold(normP[:len(normCwd)], normCwd) &&
			normP[len(normCwd)] == '/' {
			return strings.TrimLeft(normP[len(normCwd)+1:], "/")
		}
	}
	return normP
}

// ParseFileURLOrPath decodes file:///...#L10-L20 links or raw file paths into
// a cleaned path and optional 1-based start line.
func ParseFileURLOrPath(raw string) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}
	line := 0
	if hash := strings.IndexByte(s, '#'); hash >= 0 {
		frag := s[hash+1:]
		s = s[:hash]
		line = parseLineFragment(frag)
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if parsed, err := url.Parse(s); err == nil {
			pathPart := parsed.Path
			if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
				pathPart = "//" + parsed.Host + pathPart
			}
			if unescaped, uErr := url.PathUnescape(pathPart); uErr == nil {
				pathPart = unescaped
			}
			if len(pathPart) >= 3 && pathPart[0] == '/' && isASCIIAlphaByte(pathPart[1]) && pathPart[2] == ':' {
				pathPart = pathPart[1:]
			}
			s = pathPart
		}
	}
	s = strings.TrimSpace(s)
	if line == 0 {
		if idx := strings.LastIndexByte(s, ':'); idx > 1 {
			if n, err := strconv.Atoi(s[idx+1:]); err == nil && n > 0 {
				line = n
				s = s[:idx]
			}
		}
	}
	return s, line
}

func parseLineFragment(frag string) int {
	f := strings.TrimSpace(frag)
	if f == "" {
		return 0
	}
	if f[0] == 'L' || f[0] == 'l' {
		f = f[1:]
	}
	if dash := strings.IndexByte(f, '-'); dash >= 0 {
		f = f[:dash]
	}
	if n, err := strconv.Atoi(f); err == nil && n > 0 {
		return n
	}
	return 0
}

func normalizeSlashPath(p string) string {
	s := strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	return s
}

func isASCIIAlphaByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func looksLikeWorkspaceFilePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "http") || strings.Contains(p, "://") {
		return false
	}
	if strings.HasPrefix(p, ".") && !strings.ContainsAny(p, `/\`) {
		return false
	}
	dot := strings.LastIndexByte(p, '.')
	if dot <= 0 || dot >= len(p)-1 {
		return false
	}
	ext := p[dot+1:]
	if strings.ContainsAny(ext, `/\`) {
		return false
	}
	// Reject camelCase/PascalCase struct field identifiers like p.StageBG or ui.Box.
	if ext != strings.ToLower(ext) {
		return false
	}
	if knownFileRefExts[ext] {
		return true
	}
	return strings.ContainsAny(p, `/\`) && len(ext) <= 6
}

// ExtractFileRefs scans text for workspace-like file or file:line references,
// including Markdown file:// links.
func ExtractFileRefs(text string) []AgentFilePathRef {
	return ExtractFileRefsWithContext(text, "", nil)
}

// ExtractFileRefsWithContext extracts workspace file references from text,
// preferring real paths from Markdown file:// links and tool call summaries,
// relativized against cwd, and filtering broken <truncated ...> fragments.
func ExtractFileRefsWithContext(text, cwd string, tools []AgentToolCardState) []AgentFilePathRef {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	cleanedText := truncatedTagRegexp.ReplaceAllString(text, " ")

	// Index full paths observed in tool calls by lowercase basename.
	toolByBase := make(map[string]string)
	for _, tc := range tools {
		p := ExtractToolFilePath(tc, cwd)
		if p == "" || !strings.Contains(p, "/") {
			continue
		}
		base := strings.ToLower(ShortPathLabel(p))
		if base != "" {
			if _, exists := toolByBase[base]; !exists {
				toolByBase[base] = p
			}
		}
	}

	seenKey := make(map[string]struct{})
	seenBase := make(map[string]struct{})
	out := make([]AgentFilePathRef, 0, 12)
	addRef := func(path string, line int, label string) {
		if len(out) >= 16 {
			return
		}
		p := strings.TrimSpace(path)
		if p == "" || !looksLikeWorkspaceFilePath(p) {
			return
		}
		lbl := strings.TrimSpace(label)
		if lbl == "" {
			lbl = p
		}
		if line > 0 && !strings.Contains(lbl, ":") {
			lbl = fmt.Sprintf("%s:%d", lbl, line)
		}
		key := strings.ToLower(p)
		if line > 0 {
			key = fmt.Sprintf("%s:%d", key, line)
		}
		if _, dup := seenKey[key]; dup {
			return
		}
		seenKey[key] = struct{}{}
		if base := strings.ToLower(ShortPathLabel(p)); base != "" {
			seenBase[base] = struct{}{}
		}
		out = append(out, AgentFilePathRef{Path: p, Line: line, Label: lbl})
	}

	// 1. Parse Markdown file:// links first so we get full real paths + line numbers.
	masked := mdFileLinkRegexp.ReplaceAllStringFunc(cleanedText, func(full string) string {
		sub := mdFileLinkRegexp.FindStringSubmatch(full)
		if len(sub) < 3 {
			return full
		}
		rawLabel := strings.Trim(strings.TrimSpace(sub[1]), "`")
		rawPath, line := ParseFileURLOrPath(sub[2])
		rel := RelativizeWorkspacePath(cwd, rawPath)
		if rel == "" {
			return " "
		}
		chipLabel := ShortPathLabel(rel)
		if rawLabel != "" && !strings.ContainsAny(rawLabel, " \t\n") && looksLikeWorkspaceFilePath(rawLabel) {
			chipLabel = rawLabel
		}
		addRef(rel, line, chipLabel)
		return " "
	})

	// 2. Scan remaining text for plain paths and bare filenames.
	for _, m := range fileRefRegexp.FindAllStringSubmatch(masked, 24) {
		if len(m) < 2 {
			continue
		}
		p := strings.TrimSpace(m[1])
		if !looksLikeWorkspaceFilePath(p) {
			continue
		}
		line := 0
		if len(m) >= 3 && m[2] != "" {
			if n, err := strconv.Atoi(m[2]); err == nil && n > 0 {
				line = n
			}
		}
		resolved := RelativizeWorkspacePath(cwd, p)
		lbl := p
		if !strings.ContainsAny(resolved, `/\`) {
			baseKey := strings.ToLower(resolved)
			if _, already := seenBase[baseKey]; already && line == 0 {
				continue
			}
			if fromTool, ok := toolByBase[baseKey]; ok {
				resolved = fromTool
			}
		}
		addRef(resolved, line, lbl)
	}
	return out
}
