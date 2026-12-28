package mcpsrv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var atomicWriteMu sync.Mutex

func upsertJSONSection(path, containerKey, itemKey string, entry map[string]any) error {
	root := make(map[string]any)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		parsed, pErr := parseJSONObject(data, true)
		if pErr != nil {
			return fmt.Errorf("parse existing %s: %w", path, pErr)
		}
		root = parsed
	}
	var section map[string]any
	if rawSection, exists := root[containerKey]; exists && rawSection != nil {
		var ok bool
		section, ok = rawSection.(map[string]any)
		if !ok {
			return fmt.Errorf("existing %q in %s is not a JSON object", containerKey, path)
		}
	}
	if section == nil {
		section = make(map[string]any)
	}
	section[itemKey] = entry
	root[containerKey] = section
	return writeFormattedJSONObject(path, root)
}

func removeJSONSection(path, containerKey, itemKey string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	root, pErr := parseJSONObject(data, true)
	if pErr != nil {
		return fmt.Errorf("parse existing %s: %w", path, pErr)
	}
	rawSection, exists := root[containerKey]
	if !exists || rawSection == nil {
		return nil
	}
	section, ok := rawSection.(map[string]any)
	if !ok {
		return fmt.Errorf("existing %q in %s is not a JSON object", containerKey, path)
	}
	if _, hasItem := section[itemKey]; !hasItem {
		return nil
	}
	delete(section, itemKey)
	root[containerKey] = section
	return writeFormattedJSONObject(path, root)
}

func writeFormattedJSONObject(path string, root map[string]any) error {
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(path, encoded, 0o600)
}

// parseJSONObject parses a JSON (or JSONC with // line comments, closed /* */
// block comments, and trailing commas) object while failing closed on any
// non-standard comment syntax (such as # comments or unterminated /*) or
// malformed JSON so user configuration is never corrupted.
func parseJSONObject(data []byte, allowJSONC bool) (map[string]any, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	cleaned := data
	if allowJSONC {
		var err error
		cleaned, err = sanitizeJSONC(data)
		if err != nil {
			return nil, err
		}
	}
	if len(bytes.TrimSpace(cleaned)) == 0 {
		return make(map[string]any), nil
	}
	var root map[string]any
	if err := json.Unmarshal(cleaned, &root); err != nil {
		return nil, err
	}
	if root == nil {
		root = make(map[string]any)
	}
	return root, nil
}

func sanitizeJSONC(src []byte) ([]byte, error) {
	noComments := make([]byte, 0, len(src))
	inString := false
	escaped := false
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inString {
			noComments = append(noComments, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			noComments = append(noComments, ch)
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) && src[i] == '\n' {
				noComments = append(noComments, '\n')
			}
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			closed := false
			for i+1 < len(src) {
				if src[i] == '\n' {
					noComments = append(noComments, '\n')
				}
				if src[i] == '*' && src[i+1] == '/' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, errors.New("unterminated block comment in JSONC")
			}
			continue
		}
		noComments = append(noComments, ch)
	}
	if inString {
		return nil, errors.New("unterminated string literal in JSONC")
	}

	// Strip valid JSONC trailing commas before '}' or ']' outside string literals.
	out := make([]byte, 0, len(noComments))
	var prevNonWS byte
	for i := 0; i < len(noComments); i++ {
		ch := noComments[i]
		if inString {
			out = append(out, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
				prevNonWS = '"'
			}
			continue
		}
		if ch == '"' {
			inString = true
			out = append(out, ch)
			continue
		}
		if ch == ',' && prevNonWS != 0 && prevNonWS != '{' && prevNonWS != '[' && prevNonWS != ',' {
			j := i + 1
			for j < len(noComments) && isJSONWhitespace(noComments[j]) {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, ch)
		if !isJSONWhitespace(ch) {
			prevNonWS = ch
		}
	}
	return out, nil
}

func isJSONWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

var codexSectionHeaderRe = regexp.MustCompile(`(?m)^\s*\[mcp_servers\.deskpeer\]\s*$`)

func renderCodexSection(exe string, args []string) string {
	quotedArgs := make([]string, 0, len(args))
	for _, a := range args {
		quotedArgs = append(quotedArgs, strconvQuoteTOML(a))
	}
	return fmt.Sprintf("[mcp_servers.deskpeer]\ncommand = %s\nargs = [%s]\n",
		strconvQuoteTOML(exe),
		strings.Join(quotedArgs, ", "),
	)
}

func strconvQuoteTOML(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func upsertCodexTOML(path, exe string, args []string) error {
	existing := ""
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		existing = string(data)
	}
	cleaned := stripCodexDeskPeerSection(existing)
	section := renderCodexSection(exe, args)
	var out string
	if strings.TrimSpace(cleaned) == "" {
		out = section
	} else {
		out = strings.TrimRight(cleaned, "\r\n") + "\n\n" + section
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(path, []byte(out), 0o600)
}

func removeCodexTOML(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	cleaned := stripCodexDeskPeerSection(string(data))
	if cleaned == string(data) {
		return nil
	}
	return atomicWriteFile(path, []byte(cleaned), 0o600)
}

func stripCodexDeskPeerSection(src string) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []string
	skipping := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if trimmed == "[mcp_servers.deskpeer]" || strings.HasPrefix(trimmed, "[mcp_servers.deskpeer.") {
				skipping = true
				continue
			}
			skipping = false
		}
		if !skipping {
			out = append(out, line)
		}
	}
	res := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if res != "" {
		res += "\n"
	}
	return res
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	atomicWriteMu.Lock()
	defer atomicWriteMu.Unlock()

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return err
	}
	var renameErr error
	attempts := 1
	if runtime.GOOS == "windows" {
		// Windows NTFS MoveFileExW can transiently fail with ERROR_ACCESS_DENIED
		// or sharing violation when another process (e.g., Magpie, Defender)
		// briefly inspects the target file.
		attempts = 6
	}
	for i := 0; i < attempts; i++ {
		if renameErr = os.Rename(tmp, path); renameErr == nil {
			return nil
		}
		if i+1 < attempts {
			time.Sleep(time.Duration(i+1) * 15 * time.Millisecond)
		}
	}
	cleanup()
	return renameErr
}
