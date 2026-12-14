package agentcli

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	maxSearchWalkEntries = 6000
	maxSearchWalkDepth   = 10
	maxReadProbeBytes    = 2 * 1024 * 1024
)

var (
	ErrFileNotFound   = errors.New("workspace file not found")
	ErrFileTooLarge   = errors.New("workspace file exceeds preview size limit")
	ErrBinaryFile     = errors.New("binary file cannot be previewed as text")
	ErrInvalidRelPath = errors.New("invalid workspace relative path")
)

var skippedSearchDirs = map[string]bool{
	".git":                  true,
	"node_modules":          true,
	".deskpeer-attachments": true,
	"dist":                  true,
	"build":                 true,
	"target":                true,
	".gradle":               true,
	".build":                true,
	"DerivedData":           true,
	"__pycache__":           true,
	".venv":                 true,
	"venv":                  true,
	".next":                 true,
	".nuxt":                 true,
}

// ResolveWorkspaceFile validates that rawRelPath resolves strictly inside
// realCwd without traversing symlinks or Windows reparse points.
func ResolveWorkspaceFile(realCwd, rawRelPath string) (absPath, relSlash string, err error) {
	cleanCwd := stripWindowsVerbatimPrefix(strings.TrimSpace(realCwd))
	if cleanCwd == "" || !filepath.IsAbs(cleanCwd) {
		return "", "", ErrWorkspaceInvalid
	}
	trimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(rawRelPath))
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return "", "", ErrInvalidRelPath
	}

	var candidate string
	if filepath.IsAbs(trimmed) {
		if !isPathWithinRoot(cleanCwd, trimmed) {
			return "", "", ErrWorkspaceNotAllowed
		}
		candidate = filepath.Clean(trimmed)
	} else {
		cleanedRel := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(trimmed, `\`, "/")))
		if !isSafeRelSubpath(cleanedRel) || cleanedRel == "." {
			return "", "", ErrInvalidRelPath
		}
		candidate = filepath.Join(cleanCwd, cleanedRel)
	}

	err = WithActiveConsoleUserFS(func() error {
		realBase, bErr := filepath.EvalSymlinks(cleanCwd)
		if bErr != nil {
			return ErrWorkspaceInvalid
		}
		realBase = stripWindowsVerbatimPrefix(filepath.Clean(realBase))
		if rErr := winlock.RejectReparsePointPath(realBase); rErr != nil {
			return ErrWorkspaceNotAllowed
		}
		if rErr := winlock.RejectReparsePointPath(candidate); rErr != nil {
			return ErrWorkspaceNotAllowed
		}
		info, lErr := os.Lstat(candidate)
		if lErr != nil {
			if errors.Is(lErr, os.ErrNotExist) {
				// Allow resolving non-existent target (e.g. git_revert_file of deleted file)
				// as long as its existing ancestor stays inside realBase.
				parent := filepath.Dir(candidate)
				if realParent, pErr := filepath.EvalSymlinks(parent); pErr == nil {
					realParent = stripWindowsVerbatimPrefix(filepath.Clean(realParent))
					if !isPathWithinRoot(realBase, realParent) {
						return ErrWorkspaceNotAllowed
					}
				}
				rel, rErr := filepath.Rel(realBase, candidate)
				if rErr != nil || !isSafeRelSubpath(rel) || rel == "." {
					return ErrInvalidRelPath
				}
				absPath = candidate
				relSlash = filepath.ToSlash(rel)
				return ErrFileNotFound
			}
			return lErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrWorkspaceNotAllowed
		}
		resolved, eErr := filepath.EvalSymlinks(candidate)
		if eErr != nil {
			return eErr
		}
		resolved = stripWindowsVerbatimPrefix(filepath.Clean(resolved))
		if !isPathWithinRoot(realBase, resolved) {
			return ErrWorkspaceNotAllowed
		}
		rel, rErr := filepath.Rel(realBase, resolved)
		if rErr != nil || !isSafeRelSubpath(rel) || rel == "." {
			return ErrInvalidRelPath
		}
		absPath = resolved
		relSlash = filepath.ToSlash(rel)
		return nil
	})
	return absPath, relSlash, err
}

// ReadWorkspaceFilePreview reads a bounded line range of a UTF-8/text file
// inside realCwd, rejecting binaries, symlinks, and oversized payloads.
// When rawRelPath is a bare filename not present at workspace root, it safely
// resolves an exact basename match inside realCwd (re-validated via
// ResolveWorkspaceFile so symlink/reparse containment is always enforced).
func ReadWorkspaceFilePreview(realCwd, rawRelPath string, startLine, maxLines int) (protocol.AgentFilePreview, error) {
	absPath, relSlash, err := ResolveWorkspaceFile(realCwd, rawRelPath)
	if errors.Is(err, ErrFileNotFound) {
		trimmed := strings.TrimSpace(rawRelPath)
		if trimmed != "" && !strings.ContainsAny(trimmed, `/\`) && trimmed != "." && trimmed != ".." {
			if matches, sErr := SearchWorkspaceFiles(realCwd, trimmed, 20); sErr == nil {
				for _, m := range matches {
					if strings.EqualFold(filepath.Base(m.Path), trimmed) {
						absPath, relSlash, err = ResolveWorkspaceFile(realCwd, m.Path)
						break
					}
				}
			}
		}
	}
	if err != nil {
		return protocol.AgentFilePreview{}, err
	}
	if startLine <= 0 {
		startLine = 1
	}
	if maxLines <= 0 {
		maxLines = 200
	}
	if maxLines > protocol.AgentMaxFilePreviewLines {
		maxLines = protocol.AgentMaxFilePreviewLines
	}

	var preview protocol.AgentFilePreview
	err = WithActiveConsoleUserFS(func() error {
		info, sErr := os.Stat(absPath)
		if sErr != nil {
			return sErr
		}
		if info.IsDir() {
			return ErrInvalidRelPath
		}
		if info.Size() > maxReadProbeBytes {
			return ErrFileTooLarge
		}
		f, oErr := os.Open(absPath)
		if oErr != nil {
			return oErr
		}
		defer f.Close()
		raw, rErr := io.ReadAll(io.LimitReader(f, maxReadProbeBytes+1))
		if rErr != nil {
			return rErr
		}
		if int64(len(raw)) > maxReadProbeBytes {
			return ErrFileTooLarge
		}
		if isLikelyBinary(raw) {
			preview = protocol.AgentFilePreview{
				Path:     relSlash,
				Size:     info.Size(),
				Binary:   true,
				Language: detectPreviewLanguage(relSlash),
			}
			return ErrBinaryFile
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		lines := strings.Split(text, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		totalLines := len(lines)
		if startLine > totalLines && totalLines > 0 {
			startLine = totalLines
		}
		endIdx := startLine - 1 + maxLines
		if endIdx > totalLines {
			endIdx = totalLines
		}
		var contentBuf strings.Builder
		truncated := endIdx < totalLines
		actualEnd := startLine - 1
		if totalLines == 0 {
			startLine = 0
			actualEnd = 0
		} else {
			for i := startLine - 1; i < endIdx; i++ {
				line := lines[i]
				addLen := len(line) + 1
				if contentBuf.Len()+addLen > protocol.AgentMaxFilePreviewBytes {
					if contentBuf.Len() == 0 && len(line) > protocol.AgentMaxFilePreviewBytes {
						contentBuf.WriteString(truncateUTF8(line, protocol.AgentMaxFilePreviewBytes))
						actualEnd = i + 1
					}
					truncated = true
					break
				}
				contentBuf.WriteString(line)
				contentBuf.WriteByte('\n')
				actualEnd = i + 1
			}
		}
		preview = protocol.AgentFilePreview{
			Path:       relSlash,
			Content:    strings.TrimSuffix(contentBuf.String(), "\n"),
			StartLine:  startLine,
			EndLine:    actualEnd,
			TotalLines: totalLines,
			Size:       info.Size(),
			Truncated:  truncated,
			Language:   detectPreviewLanguage(relSlash),
		}
		return nil
	})
	return preview, err
}

// SearchWorkspaceFiles performs a fast bounded fuzzy search of files inside
// realCwd for @ mention autocomplete.
func SearchWorkspaceFiles(realCwd, query string, limit int) ([]protocol.AgentFileMatch, error) {
	cleanCwd := stripWindowsVerbatimPrefix(strings.TrimSpace(realCwd))
	if cleanCwd == "" || !filepath.IsAbs(cleanCwd) {
		return nil, ErrWorkspaceInvalid
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > protocol.AgentMaxSearchFilesLimit {
		limit = protocol.AgentMaxSearchFilesLimit
	}
	q := strings.ToLower(strings.TrimSpace(query))

	var matches []protocol.AgentFileMatch
	err := WithActiveConsoleUserFS(func() error {
		realBase, bErr := filepath.EvalSymlinks(cleanCwd)
		if bErr != nil {
			return ErrWorkspaceInvalid
		}
		realBase = stripWindowsVerbatimPrefix(filepath.Clean(realBase))
		if rErr := winlock.RejectReparsePointPath(realBase); rErr != nil {
			return ErrWorkspaceNotAllowed
		}
		visited := 0
		return filepath.WalkDir(realBase, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			visited++
			if visited > maxSearchWalkEntries {
				return fs.SkipAll
			}
			if p == realBase {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, rErr := filepath.Rel(realBase, p)
			if rErr != nil || !isSafeRelSubpath(rel) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			name := d.Name()
			if d.IsDir() {
				if skippedSearchDirs[name] && (q == "" || !strings.Contains(q, strings.ToLower(name))) {
					return filepath.SkipDir
				}
				if strings.Count(relSlash, "/") >= maxSearchWalkDepth {
					return filepath.SkipDir
				}
				return nil
			}
			score := fuzzyFileScore(relSlash, name, q)
			if score <= 0 {
				return nil
			}
			var size int64
			if info, iErr := d.Info(); iErr == nil {
				size = info.Size()
			}
			matches = append(matches, protocol.AgentFileMatch{
				Path:  relSlash,
				Name:  name,
				Size:  size,
				Score: score,
			})
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		if len(matches[i].Path) != len(matches[j].Path) {
			return len(matches[i].Path) < len(matches[j].Path)
		}
		return matches[i].Path < matches[j].Path
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}

func fuzzyFileScore(relSlash, baseName, lowerQuery string) int {
	if lowerQuery == "" {
		return 10
	}
	lRel := strings.ToLower(relSlash)
	lBase := strings.ToLower(baseName)
	switch {
	case lBase == lowerQuery:
		return 100
	case strings.HasPrefix(lBase, lowerQuery):
		return 90
	case strings.Contains(lBase, lowerQuery):
		return 80
	case strings.Contains(lRel, lowerQuery):
		return 70
	}
	// Subsequence match on relSlash.
	qi := 0
	for i := 0; i < len(lRel) && qi < len(lowerQuery); i++ {
		if lRel[i] == lowerQuery[qi] {
			qi++
		}
	}
	if qi == len(lowerQuery) {
		return 40
	}
	return 0
}

func isLikelyBinary(data []byte) bool {
	probe := data
	if len(probe) > 8192 {
		probe = probe[:8192]
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return true
	}
	return len(probe) > 0 && !utf8.Valid(probe)
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}

func detectPreviewLanguage(relSlash string) string {
	switch strings.ToLower(filepath.Ext(relSlash)) {
	case ".go":
		return "go"
	case ".ts", ".tsx":
		return "typescript"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".py":
		return "python"
	case ".kt", ".kts":
		return "kotlin"
	case ".swift":
		return "swift"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	case ".c", ".h":
		return "c"
	case ".cpp", ".hpp", ".cc":
		return "cpp"
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".md", ".markdown":
		return "markdown"
	case ".sh", ".bash", ".zsh":
		return "bash"
	case ".sql":
		return "sql"
	case ".xml":
		return "xml"
	case ".html", ".htm":
		return "html"
	case ".css":
		return "css"
	default:
		return "text"
	}
}
