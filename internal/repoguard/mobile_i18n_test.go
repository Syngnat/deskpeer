package repoguard

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"
)

// iOS N4 UI plus the shared files N4 renders text from (DeskPeerCore is also scanned via CoreL10n).
// Legacy Views/* are out of scope.
var iosLocalizedSharedFiles = []string{
	"AppViewModel.swift",
	"DeskPeerApp.swift",
	"Localization/L10n.swift",
	"Session/WebRTCSessionEngine.swift",
	"Views/PasswordAuthSheets.swift",
	"Views/QrScannerSheet.swift",
	"Views/UpdatePromptSheet.swift",
}

var (
	iosStringsLineRe    = regexp.MustCompile(`^"((?:[^"\\]|\\.)*)"\s*=\s*"((?:[^"\\]|\\.)*)";\s*$`)
	printfSpecRe        = regexp.MustCompile(`%(?:\d+\$)?[-+ 0#]*\d*(?:\.\d+)?(?:ll|l|h)?[@dsfdiu]`)
	androidNameRe       = regexp.MustCompile(`<(string|plurals|string-array)\s+name="([^"]+)"([^>]*)>`)
	desktopTranslateRe  = regexp.MustCompile(`\bTranslate\(\s*"((?:[^"\\]|\\.)*)"`)
	desktopZhMapEntryRe = regexp.MustCompile(`(?m)^\s*"((?:[^"\\]|\\.)*)":\s*"((?:[^"\\]|\\.)*)",?\s*$`)
)

type swiftLiteral struct {
	line      int
	value     string
	hasInterp bool
	wrapped   bool
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func unescapeStringsValue(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// scanSwiftLiterals returns every string literal that contains Han characters, skipping comments.
func scanSwiftLiterals(src string) []swiftLiteral {
	var out []swiftLiteral
	line := 1
	for i := 0; i < len(src); {
		switch {
		case src[i] == '\n':
			line++
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return out
			}
			line += strings.Count(src[i:i+2+end], "\n")
			i += 2 + end + 2
		case strings.HasPrefix(src[i:], `"""`):
			end := strings.Index(src[i+3:], `"""`)
			if end < 0 {
				return out
			}
			body := src[i+3 : i+3+end]
			if containsHan(body) {
				out = append(out, swiftLiteral{line: line, value: body, hasInterp: true})
			}
			line += strings.Count(body, "\n")
			i += 3 + end + 3
		case src[i] == '"':
			lit, next, interp := readSwiftString(src, i)
			if containsHan(lit) {
				before := strings.TrimRight(src[:i], " \t\r\n")
				lineStart := strings.LastIndex(before, "\n") + 1
				linePrefix := strings.TrimSpace(before[lineStart:])
				// Markdown release-note heading parser cases (e.g. `case "中文", "下载":`) are not UI text.
				if (linePrefix == "case" || strings.HasPrefix(linePrefix, "case ")) && !strings.Contains(linePrefix, "return ") {
					line += strings.Count(src[i:next], "\n")
					i = next
					continue
				}
				wrapped := strings.HasSuffix(before, "L10n.t(") || strings.HasSuffix(before, "L10n.f(") ||
					strings.HasSuffix(before, "CoreL10n.t(") || strings.HasSuffix(before, "CoreL10n.f(") ||
					strings.HasSuffix(before, "CoreL10n.key(") ||
					(strings.HasSuffix(before, ",") && strings.Contains(before[lineStart:], "L10n.matches("))
				out = append(out, swiftLiteral{line: line, value: lit, hasInterp: interp, wrapped: wrapped})
			}
			line += strings.Count(src[i:next], "\n")
			i = next
		default:
			i++
		}
	}
	return out
}

// readSwiftString reads a single-line literal starting at src[start] == '"'.
func readSwiftString(src string, start int) (value string, next int, interp bool) {
	var b strings.Builder
	i := start + 1
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\\' && i+1 < len(src) && src[i+1] == '(':
			interp = true
			depth := 1
			i += 2
			for i < len(src) && depth > 0 {
				switch src[i] {
				case '(':
					depth++
				case ')':
					depth--
				case '"':
					_, n, _ := readSwiftString(src, i)
					i = n - 1
				}
				i++
			}
			b.WriteString("\\(…)")
		case c == '\\' && i+1 < len(src):
			switch src[i+1] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(src[i+1])
			}
			i += 2
		case c == '"':
			return b.String(), i + 1, interp
		case c == '\n':
			return b.String(), i, interp
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), i, interp
}

func iosLocalizedFiles(t *testing.T) []string {
	t.Helper()
	appDir := repoPath("ios", "DeskPeerApp")
	if _, err := os.Stat(appDir); err != nil {
		t.Skip("ios/DeskPeerApp not present")
	}
	var files []string
	for _, dir := range []string{
		filepath.Join(appDir, "UI", "N4"),
		filepath.Join(appDir, "UI", "Minimal"),
	} {
		if _, statErr := os.Stat(dir); statErr != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".swift") || strings.HasSuffix(path, "Gen.swift") {
				return nil
			}
			files = append(files, path)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range iosLocalizedSharedFiles {
		files = append(files, filepath.Join(appDir, filepath.FromSlash(rel)))
	}
	coreDir := repoPath("ios", "DeskPeerCore", "Sources", "DeskPeerCore")
	if _, err := os.Stat(coreDir); err == nil {
		err = filepath.WalkDir(coreDir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".swift") {
				return err
			}
			files = append(files, path)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func loadIOSStrings(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile(repoPath("ios", "DeskPeerApp", "Resources", "en.lproj", "Localizable.strings"))
	if err != nil {
		t.Fatalf("read en.lproj/Localizable.strings: %v", err)
	}
	entries := map[string]string{}
	inComment := false
	for n, raw := range strings.Split(string(data), "\n") {
		text := strings.TrimSpace(raw)
		if inComment {
			inComment = !strings.Contains(text, "*/")
			continue
		}
		if strings.HasPrefix(text, "/*") {
			inComment = !strings.Contains(text, "*/")
			continue
		}
		if text == "" || strings.HasPrefix(text, "//") {
			continue
		}
		m := iosStringsLineRe.FindStringSubmatch(text)
		if m == nil {
			t.Errorf("Localizable.strings:%d is not a `\"key\" = \"value\";` entry: %s", n+1, text)
			continue
		}
		key := unescapeStringsValue(m[1])
		if _, dup := entries[key]; dup {
			t.Errorf("Localizable.strings:%d duplicate key %q", n+1, key)
		}
		entries[key] = unescapeStringsValue(m[2])
	}
	return entries
}

func sortedSpecs(s string) string {
	specs := printfSpecRe.FindAllString(s, -1)
	sort.Strings(specs)
	return strings.Join(specs, " ")
}

// TestIOSN4UserTextIsLocalized keeps iOS N4 (and the shared files it renders text from) on the L10n channel:
// no raw Chinese literal, no interpolation inside a localized key, and every key has an English entry.
func TestIOSN4UserTextIsLocalized(t *testing.T) {
	entries := loadIOSStrings(t)
	used := map[string]bool{}
	for _, path := range iosLocalizedFiles(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(repoPath(), path)
		for _, lit := range scanSwiftLiterals(string(data)) {
			switch {
			case !lit.wrapped:
				t.Errorf("%s:%d Chinese literal %q must go through L10n.t/L10n.f (use %%@ / %%ld, not interpolation)", filepath.ToSlash(rel), lit.line, lit.value)
			case lit.hasInterp:
				t.Errorf("%s:%d localized key %q must not use string interpolation; use L10n.f with format specifiers", filepath.ToSlash(rel), lit.line, lit.value)
			default:
				used[lit.value] = true
				if _, ok := entries[lit.value]; !ok {
					t.Errorf("%s:%d missing en.lproj entry for %q", filepath.ToSlash(rel), lit.line, lit.value)
				}
			}
		}
	}
	for key, value := range entries {
		if sortedSpecs(key) != sortedSpecs(value) {
			t.Errorf("format specifiers differ for %q => %q", key, value)
		}
		if strings.TrimSpace(value) == "" {
			t.Errorf("empty English text for %q", key)
		}
		if !used[key] {
			t.Errorf("unused en.lproj key %q (remove it or localize the call site)", key)
		}
	}
}

func androidStringNames(t *testing.T, resDir string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(repoPath("android", "app", "src", "main", "res", resDir, "strings.xml"))
	if err != nil {
		t.Fatalf("read %s/strings.xml: %v", resDir, err)
	}
	names := map[string]bool{}
	for _, m := range androidNameRe.FindAllStringSubmatch(string(data), -1) {
		if strings.Contains(m[3], `translatable="false"`) {
			continue
		}
		names[m[2]] = true
	}
	return names
}

// TestAndroidStringsLocaleParity requires every translatable key to exist in both the English and Chinese bundles.
func TestAndroidStringsLocaleParity(t *testing.T) {
	if _, err := os.Stat(repoPath("android", "app", "src", "main", "res", "values", "strings.xml")); err != nil {
		t.Skip("android resources not present")
	}
	en := androidStringNames(t, "values")
	zh := androidStringNames(t, "values-zh")
	for name := range en {
		if !zh[name] {
			t.Errorf("values-zh/strings.xml missing %q", name)
		}
	}
	for name := range zh {
		if !en[name] {
			t.Errorf("values/strings.xml missing %q", name)
		}
	}
}

// TestAndroidN4HasNoHardcodedChinese keeps Android N4 UI text in string resources.
func TestAndroidN4HasNoHardcodedChinese(t *testing.T) {
	dir := repoPath("android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4")
	if _, err := os.Stat(dir); err != nil {
		t.Skip("android N4 not present")
	}
	blockComment := regexp.MustCompile(`(?s)/\*.*?\*/`)
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".kt") || strings.HasSuffix(path, "Gen.kt") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := blockComment.ReplaceAllStringFunc(string(data), func(m string) string {
			return strings.Repeat("\n", strings.Count(m, "\n"))
		})
		rel, _ := filepath.Rel(repoPath(), path)
		for n, line := range strings.Split(text, "\n") {
			if idx := strings.Index(line, "//"); idx >= 0 && (idx == 0 || line[idx-1] != ':') {
				line = line[:idx]
			}
			if containsHan(line) {
				t.Errorf("%s:%d hardcoded Chinese text; move it to values/ and values-zh/ strings.xml", filepath.ToSlash(rel), n+1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSwiftLiteralScannerDetectors(t *testing.T) {
	src := "// 注释\nlet a = \"中文\"\nlet b = L10n.t(\"中文\")\nlet c = L10n.f(\"值 %@\", x)\n" +
		"let d = \"值 \\(x) 中\"\nlet e = L10n.matches(w, \"警告\")\n/* 块 \"注释\" */\nlet f = \"plain\"\n"
	var got []swiftLiteral
	for _, lit := range scanSwiftLiterals(src) {
		got = append(got, lit)
	}
	if len(got) != 5 {
		t.Fatalf("expected 5 Han literals, got %d: %+v", len(got), got)
	}
	want := []struct{ wrapped, interp bool }{{false, false}, {true, false}, {true, false}, {false, true}, {true, false}}
	for i, w := range want {
		if got[i].wrapped != w.wrapped || got[i].hasInterp != w.interp {
			t.Errorf("literal %d (%q): wrapped=%v interp=%v, want %+v", i, got[i].value, got[i].wrapped, got[i].hasInterp, w)
		}
	}
}

// TestDesktopN4TranslateKeysInZhHans verifies every Translate("...") key in Desktop N4 has a Chinese translation.
func TestDesktopN4TranslateKeysInZhHans(t *testing.T) {
	i18nBytes, err := os.ReadFile(repoPath("cmd", "deskpeer", "i18n.go"))
	if err != nil {
		t.Fatalf("read cmd/deskpeer/i18n.go: %v", err)
	}
	i18nSrc := string(i18nBytes)
	start := strings.Index(i18nSrc, "var zhHansMessages = map[string]string{")
	if start < 0 {
		t.Fatal("zhHansMessages map not found in cmd/deskpeer/i18n.go")
	}
	end := strings.Index(i18nSrc[start:], "\n}")
	if end < 0 {
		t.Fatal("zhHansMessages closing brace not found")
	}
	zhMap := map[string]string{}
	for _, m := range desktopZhMapEntryRe.FindAllStringSubmatch(i18nSrc[start:start+end], -1) {
		zhMap[unescapeStringsValue(m[1])] = unescapeStringsValue(m[2])
	}

	n4Dir := repoPath("cmd", "deskpeer", "ui_n4")
	err = filepath.WalkDir(n4Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repoPath(), path)
		for lineNo, line := range strings.Split(string(data), "\n") {
			for _, m := range desktopTranslateRe.FindAllStringSubmatch(line, -1) {
				key := unescapeStringsValue(m[1])
				val, ok := zhMap[key]
				if !ok || strings.TrimSpace(val) == "" {
					t.Errorf("%s:%d Translate(%q) missing Chinese translation in cmd/deskpeer/i18n.go", filepath.ToSlash(rel), lineNo+1, key)
				} else if sortedSpecs(key) != sortedSpecs(val) {
					t.Errorf("%s:%d format specifiers differ for %q => %q", filepath.ToSlash(rel), lineNo+1, key, val)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
