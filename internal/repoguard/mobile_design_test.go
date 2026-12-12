package repoguard

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	kotlinDesignForbiddenImport = regexp.MustCompile(`import\s+top\.syngnat\.deskpeer\.ui\.(n4\.(kit|screens)|minimal|screens)`)
	mobileRawColor              = regexp.MustCompile(`Color\(0x|Color\(red:|Color\(\.sRGB|#colorLiteral|#[0-9A-Fa-f]{6}`)
)

func TestMobileDesignLayerIsolation(t *testing.T) {
	root := filepath.Join("..", "..")
	dirs := []string{
		filepath.Join(root, "android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "design"),
		filepath.Join(root, "ios", "DeskPeerApp", "UI", "Design"),
	}
	checked := 0
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			name := d.Name()
			if strings.HasSuffix(name, "TokensGen.kt") || strings.HasSuffix(name, "TokensGen.swift") {
				return nil
			}
			switch filepath.Ext(name) {
			case ".kt", ".swift":
			default:
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			lines := strings.Count(string(raw), "\n") + 1
			if lines > maxHandwrittenUILines {
				t.Errorf("%s: %d lines exceeds %d-line UI file limit", path, lines, maxHandwrittenUILines)
			}
			code := stripLineComments(string(raw))
			if mobileRawColor.MatchString(code) {
				t.Errorf("%s: contains a raw color; use generated design tokens", path)
			}
			if strings.HasSuffix(name, ".kt") && kotlinDesignForbiddenImport.MatchString(code) {
				t.Errorf("%s: design layer must not import N4/minimal/screens UI", path)
			}
			if strings.HasSuffix(name, ".swift") && filepath.Base(filepath.Dir(path)) == "Components" {
				if strings.Contains(code, "N4") || strings.Contains(code, "Minimal") {
					t.Errorf("%s: shared SwiftUI component must not reference N4/minimal types", path)
				}
			}
			checked++
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	if checked == 0 {
		t.Fatal("no mobile design-layer files found")
	}
}

func stripLineComments(src string) string {
	var b strings.Builder
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}
