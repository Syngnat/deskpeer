package repoguard

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// iosOnChangeTwoParamRe matches the iOS 17+ onChange(of:initial:_:) overload that
// takes a two-parameter (oldValue, newValue) closure.
var iosOnChangeTwoParamRe = regexp.MustCompile(`\.onChange\(of:[^\n]*\)\s*\{\s*[A-Za-z_][A-Za-z0-9_]*\s*,\s*[A-Za-z_][A-Za-z0-9_]*\s+in`)

var (
	iosNetworkTypeRe      = regexp.MustCompile(`\bNW(?:Connection|PathMonitor|Listener|Browser)\b`)
	iosConcurrentQueueRe  = regexp.MustCompile(`attributes:\s*(?:\[\s*)?\.concurrent\b`)
	iosL10nFormatCallRe   = regexp.MustCompile(`\b(?:Core)?L10n\.f\(\s*"((?:[^"\\]|\\.)*)"`)
	iosInt32PercentDRe    = regexp.MustCompile(`%(?:\d+\$)?[-+ 0#]*\d*d\b`)
	iosSheetModifierRe    = regexp.MustCompile(`\.sheet\(`)
	iosStrerrorUnsafeRe   = regexp.MustCompile(`\bstrerror\(`)
	iosTopBarPlacementRe  = regexp.MustCompile(`\.topBar(?:Leading|Trailing)\b`)
	iosViewBuilderOpenRe  = regexp.MustCompile(`\b(?:VStack|HStack|ZStack|LazyVStack|LazyHStack|LazyVGrid|DeskPeerCard|Group)\b`)
	iosControlContinueRe  = regexp.MustCompile(`^(?:else\b|catch\b|\.)`)
	iosNonChildStmtRe     = regexp.MustCompile(`^(?:let|var|typealias)\b`)
)

// TestIOSAppUsesIOS16CompatibleOnChange protects the iOS 16 deployment target.
//
// The local `swiftc -parse` step in tools/verify-local.sh only checks syntax: it
// resolves no availability metadata, so `onChange(of:) { old, new in ... }` parses
// happily on a CommandLineTools-only Mac while `xcodebuild -destination iphoneos`
// fails with "'onChange(of:initial:_:)' is only available in iOS 17.0 or newer".
// That exact regression failed CI job ios (run 48677003564) on 2026-12-11, so the
// single-parameter closure is enforced here, where the local gate can see it.
func TestIOSAppUsesIOS16CompatibleOnChange(t *testing.T) {
	root := repoPath("ios")
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".swift") {
			return walkErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		checked++
		src := strings.ReplaceAll(string(data), "\r\n", "\n")
		if loc := iosOnChangeTwoParamRe.FindStringIndex(src); loc != nil {
			line := 1 + strings.Count(src[:loc[0]], "\n")
			t.Errorf("%s:%d uses .onChange(of:) { old, new in }, which needs iOS 17+; use the single-parameter closure so the iOS 16 deployment target keeps building",
				filepath.ToSlash(filepath.Join("ios", rel)), line)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ios sources: %v", err)
	}
	if checked == 0 {
		t.Fatal("no iOS Swift sources were scanned; the guard is not looking at the app")
	}
}

// TestIOSNetworkConnectionsUseSerialQueues enforces Apple Network.framework's
// serial-queue contract (L-166): passing attributes: .concurrent to NWConnection
// delivers state transitions out of order and races with teardown.
func TestIOSNetworkConnectionsUseSerialQueues(t *testing.T) {
	root := repoPath("ios")
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".swift") {
			return walkErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		src := strings.ReplaceAll(string(data), "\r\n", "\n")
		if !iosNetworkTypeRe.MatchString(src) {
			return nil
		}
		checked++
		if loc := iosConcurrentQueueRe.FindStringIndex(src); loc != nil {
			rel, _ := filepath.Rel(root, path)
			line := 1 + strings.Count(src[:loc[0]], "\n")
			t.Errorf("%s:%d uses a concurrent DispatchQueue alongside Network.framework; use a dedicated serial DispatchQueue per connection (L-166)",
				filepath.ToSlash(filepath.Join("ios", rel)), line)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ios sources: %v", err)
	}
	if checked == 0 {
		t.Fatal("no Network.framework Swift sources were scanned")
	}
}

// TestIOSL10nFormatUsesLongIntForSwiftInt enforces L10n.swift's documented rule
// that Swift 64-bit Int arguments passed to L10n.f/CoreL10n.f use %ld, not %d.
func TestIOSL10nFormatUsesLongIntForSwiftInt(t *testing.T) {
	root := repoPath("ios")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".swift") {
			return walkErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		src := strings.ReplaceAll(string(data), "\r\n", "\n")
		rel, _ := filepath.Rel(root, path)
		for _, m := range iosL10nFormatCallRe.FindAllStringSubmatchIndex(src, -1) {
			fmtStr := src[m[2]:m[3]]
			if iosInt32PercentDRe.MatchString(fmtStr) {
				line := 1 + strings.Count(src[:m[0]], "\n")
				t.Errorf("%s:%d L10n.f/CoreL10n.f format %q uses %%d for Swift Int; use %%ld (L-166)",
					filepath.ToSlash(filepath.Join("ios", rel)), line, fmtStr)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ios sources: %v", err)
	}
}

// TestIOSSettingsViewsAvoidStackedSheetsAndOversizedViewBuilders guards iOS
// Settings views against >10-child TupleView parameter-pack expansion on iOS 16,
// stacked/nested .sheet modifiers, and non-thread-safe strerror in concurrent probes (L-166).
func TestIOSSettingsViewsAvoidStackedSheetsAndOversizedViewBuilders(t *testing.T) {
	settingsFiles := []string{
		"ios/DeskPeerApp/Views/SettingsView.swift",
		"ios/DeskPeerApp/UI/N4/Screens/N4SettingsView.swift",
		"ios/DeskPeerApp/UI/Minimal/Screens/MinimalMeView.swift",
		"ios/DeskPeerApp/Views/UpdateProxyCard.swift",
		"ios/DeskPeerApp/UI/N4/Screens/N4UpdateProxyCard.swift",
		"ios/DeskPeerApp/Views/UpdatePromptSheet.swift",
	}

	for _, rel := range settingsFiles {
		src := strings.ReplaceAll(readRepoFile(t, strings.Split(rel, "/")...), "\r\n", "\n")
		if sheets := iosSheetModifierRe.FindAllStringIndex(src, -1); len(sheets) > 1 {
			t.Errorf("%s has %d .sheet(...) modifiers; consolidate into a single top-level .sheet(item:) (L-166)", rel, len(sheets))
		}
		for _, block := range scanSwiftViewBuilderBlocks(src) {
			if block.children > 10 {
				t.Errorf("%s:%d %s block has %d direct child views (limit 10 for iOS 16 deployment target; extract section subviews, L-166)",
					rel, block.line, block.kind, block.children)
			}
		}
	}

	updateSrc := strings.ReplaceAll(readRepoFile(t, "ios", "DeskPeerCore", "Sources", "DeskPeerCore", "UpdateSourceConfig.swift"), "\r\n", "\n")
	if loc := iosStrerrorUnsafeRe.FindStringIndex(updateSrc); loc != nil {
		line := 1 + strings.Count(updateSrc[:loc[0]], "\n")
		t.Errorf("ios/DeskPeerCore/Sources/DeskPeerCore/UpdateSourceConfig.swift:%d calls non-thread-safe strerror(); use strerror_r() (L-166)", line)
	}
}

type swiftViewBuilderBlock struct {
	kind     string
	line     int
	children int
}

// stripSwiftCommentsAndStrings replaces comment bodies and string contents with
// spaces while keeping newlines intact so line numbers and brace nesting match.
func stripSwiftCommentsAndStrings(src string) string {
	b := []byte(src)
	out := make([]byte, len(b))
	for i := 0; i < len(b); {
		switch {
		case i+1 < len(b) && b[i] == '/' && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				out[i] = ' '
				i++
			}
		case i+1 < len(b) && b[i] == '/' && b[i+1] == '*':
			out[i], out[i+1] = ' ', ' '
			i += 2
			depth := 1
			for i < len(b) && depth > 0 {
				if i+1 < len(b) && b[i] == '/' && b[i+1] == '*' {
					out[i], out[i+1] = ' ', ' '
					i += 2
					depth++
				} else if i+1 < len(b) && b[i] == '*' && b[i+1] == '/' {
					out[i], out[i+1] = ' ', ' '
					i += 2
					depth--
				} else if b[i] == '\n' {
					out[i] = '\n'
					i++
				} else {
					out[i] = ' '
					i++
				}
			}
		case b[i] == '"':
			out[i] = '"'
			i++
			for i < len(b) {
				if b[i] == '\\' && i+1 < len(b) {
					if b[i+1] == '(' {
						// String interpolation: keep balanced parens blanked out.
						out[i], out[i+1] = ' ', ' '
						i += 2
						depth := 1
						for i < len(b) && depth > 0 {
							if b[i] == '(' {
								depth++
							} else if b[i] == ')' {
								depth--
							}
							if b[i] == '\n' {
								out[i] = '\n'
							} else {
								out[i] = ' '
							}
							i++
						}
						continue
					}
					out[i], out[i+1] = ' ', ' '
					i += 2
					continue
				}
				if b[i] == '"' {
					out[i] = '"'
					i++
					break
				}
				if b[i] == '\n' {
					out[i] = '\n'
				} else {
					out[i] = ' '
				}
				i++
			}
		default:
			out[i] = b[i]
			i++
		}
	}
	return string(out)
}

func scanSwiftViewBuilderBlocks(src string) []swiftViewBuilderBlock {
	clean := stripSwiftCommentsAndStrings(src)
	var blocks []swiftViewBuilderBlock

	for _, m := range iosViewBuilderOpenRe.FindAllStringIndex(clean, -1) {
		kind := clean[m[0]:m[1]]
		// Skip type declarations or annotations like `struct DeskPeerCard` or `: Group`.
		lineStart := strings.LastIndex(clean[:m[0]], "\n") + 1
		prefix := strings.TrimSpace(clean[lineStart:m[0]])
		if strings.HasPrefix(prefix, "struct ") || strings.HasPrefix(prefix, "enum ") || strings.HasPrefix(prefix, "extension ") || strings.HasSuffix(prefix, ":") {
			continue
		}

		i := m[1]
		// Skip whitespace
		for i < len(clean) && (clean[i] == ' ' || clean[i] == '\t') {
			i++
		}
		// Optional initializer parameter list (...)
		if i < len(clean) && clean[i] == '(' {
			depth := 1
			i++
			for i < len(clean) && depth > 0 {
				if clean[i] == '(' {
					depth++
				} else if clean[i] == ')' {
					depth--
				}
				i++
			}
			if depth != 0 {
				continue
			}
		}
		for i < len(clean) && (clean[i] == ' ' || clean[i] == '\t' || clean[i] == '\n') {
			i++
		}
		if i >= len(clean) || clean[i] != '{' {
			continue
		}
		openBrace := i
		closeBrace := matchBrace(clean, openBrace)
		if closeBrace < 0 {
			continue
		}
		children := countSwiftBuilderChildren(clean[openBrace+1 : closeBrace])
		line := 1 + strings.Count(clean[:m[0]], "\n")
		blocks = append(blocks, swiftViewBuilderBlock{kind: kind, line: line, children: children})
	}
	return blocks
}

func matchBrace(s string, openIdx int) int {
	depth := 0
	for i := openIdx; i < len(s); i++ {
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func countSwiftBuilderChildren(body string) int {
	depthBrace, depthParen, depthBracket := 0, 0, 0
	count := 0
	for _, rawLine := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if depthBrace == 0 && depthParen == 0 && depthBracket == 0 && trimmed != "" {
			if !strings.HasPrefix(trimmed, "}") &&
				!iosControlContinueRe.MatchString(trimmed) &&
				!iosNonChildStmtRe.MatchString(trimmed) {
				count++
			}
		}
		for i := 0; i < len(rawLine); i++ {
			switch rawLine[i] {
			case '{':
				depthBrace++
			case '}':
				depthBrace--
			case '(':
				depthParen++
			case ')':
				depthParen--
			case '[':
				depthBracket++
			case ']':
				depthBracket--
			}
		}
	}
	return count
}

// TestIOSWebRTCEngineDoesNotReadReadyStateInsideStateLock enforces that
// WebRTCSessionEngine never reads RTCDataChannel.readyState while holding
// stateLock. libwebrtc implements readyState via a synchronous blocking hop to
// signaling_thread, whose delegate callbacks also acquire stateLock (AB-BA stall).
func TestIOSWebRTCEngineDoesNotReadReadyStateInsideStateLock(t *testing.T) {
	path := repoPath("ios", "DeskPeerApp", "Session", "WebRTCSessionEngine.swift")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	clean := stripSwiftCommentsAndStrings(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	lockRe := regexp.MustCompile(`\bwithStateLock\b`)
	for _, m := range lockRe.FindAllStringIndex(clean, -1) {
		i := m[1]
		for i < len(clean) && (clean[i] == ' ' || clean[i] == '\t' || clean[i] == '\n') {
			i++
		}
		// Handle both `withStateLock { ... }` and `withStateLock({ ... })`.
		if i < len(clean) && clean[i] == '(' {
			i++
			for i < len(clean) && (clean[i] == ' ' || clean[i] == '\t' || clean[i] == '\n') {
				i++
			}
		}
		if i >= len(clean) || clean[i] != '{' {
			continue
		}
		closeIdx := matchBrace(clean, i)
		if closeIdx < 0 {
			continue
		}
		body := clean[i+1 : closeIdx]
		if strings.Contains(body, ".readyState") {
			line := 1 + strings.Count(clean[:m[0]], "\n")
			t.Errorf("ios/DeskPeerApp/Session/WebRTCSessionEngine.swift:%d reads .readyState inside withStateLock; extract the channel reference out of stateLock first to prevent main-thread/signaling-thread stalls", line)
		}
	}
}

// TestIOSEnvironmentThemeTypesAreReferenceTypes guards against SwiftUI main-thread
// stack overflow (L-169): SwiftUI's @Environment stores its value inline by value
// inside every subscribing View struct, so value-type theme/surface structs inflate
// every leaf component by ~6 KB and explode function stack frames to 55-65 KB.
func TestIOSEnvironmentThemeTypesAreReferenceTypes(t *testing.T) {
	checks := []struct {
		rel      string
		typeName string
	}{
		{"ios/DeskPeerApp/UI/Design/ThemeStyle.swift", "DeskPeerThemeStyle"},
		{"ios/DeskPeerApp/UI/Design/ThemeStyle.swift", "DeskPeerSurfaceStyle"},
		{"ios/DeskPeerApp/UI/Design/Components/DeskPeerSlider.swift", "DeskPeerSliderStyle"},
		{"ios/DeskPeerApp/Theme/DeskPeerTheme.swift", "DeskPeerPalette"},
		{"ios/DeskPeerApp/UI/N4/Styles/N4Styles.swift", "N4Palette"},
	}

	for _, c := range checks {
		src := stripSwiftCommentsAndStrings(strings.ReplaceAll(readRepoFile(t, strings.Split(c.rel, "/")...), "\r\n", "\n"))
		classRe := regexp.MustCompile(`\bfinal\s+class\s+` + regexp.QuoteMeta(c.typeName) + `\b`)
		structRe := regexp.MustCompile(`\bstruct\s+` + regexp.QuoteMeta(c.typeName) + `\b`)
		if structRe.MatchString(src) || !classRe.MatchString(src) {
			t.Errorf("%s must declare %s as an immutable `final class` (8-byte reference) rather than `struct` so SwiftUI @Environment views do not overflow the 1 MB iOS main-thread stack (L-169)", c.rel, c.typeName)
		}
	}
}

// TestIOSAllViewsAvoidOversizedViewBuilders enforces the <= 10 direct child
// ViewBuilder contract across all iOS SwiftUI app screens so Xcode 16 never
// synthesizes oversized parameter-pack TupleViews on the iOS 16 target (L-166, L-169).
func TestIOSAllViewsAvoidOversizedViewBuilders(t *testing.T) {
	root := repoPath("ios", "DeskPeerApp")
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".swift") {
			return walkErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		checked++
		rel, _ := filepath.Rel(repoPath(), path)
		relSlash := filepath.ToSlash(rel)
		src := strings.ReplaceAll(string(data), "\r\n", "\n")
		for _, block := range scanSwiftViewBuilderBlocks(src) {
			if block.children > 10 {
				t.Errorf("%s:%d %s block has %d direct child views (limit 10 for iOS 16 deployment target; split into <= 8-child Groups or subviews, L-166/L-169)",
					relSlash, block.line, block.kind, block.children)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ios/DeskPeerApp: %v", err)
	}
	if checked == 0 {
		t.Fatal("no iOS app Swift sources were scanned")
	}
}

// TestIOSAppUsesIOS16CompatibleToolbarPlacement bans iOS 17+ .topBarLeading /
// .topBarTrailing placements that emit weak external symbols on iOS 16 (L-169).
func TestIOSAppUsesIOS16CompatibleToolbarPlacement(t *testing.T) {
	root := repoPath("ios")
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".swift") {
			return walkErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		checked++
		src := stripSwiftCommentsAndStrings(strings.ReplaceAll(string(data), "\r\n", "\n"))
		if loc := iosTopBarPlacementRe.FindStringIndex(src); loc != nil {
			rel, _ := filepath.Rel(repoPath(), path)
			line := 1 + strings.Count(src[:loc[0]], "\n")
			t.Errorf("%s:%d uses iOS 17+ ToolbarItemPlacement .topBarLeading/.topBarTrailing; use .navigationBarLeading/.navigationBarTrailing for iOS 16 compatibility (L-169)",
				filepath.ToSlash(rel), line)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ios sources: %v", err)
	}
	if checked == 0 {
		t.Fatal("no iOS Swift sources were scanned")
	}
}
