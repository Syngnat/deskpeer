package repoguard

import (
	"go/scanner"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWindowsDesktopAVHygieneContract prevents DeskPeer.exe (the main Windows
// desktop binary) from re-introducing static/LOLBin patterns that trigger
// heuristic antivirus false positives (Huorong Backdoor/Agent.oi, Bingdun,
// Defender) and ensures release.yml keeps DeskPeer.exe unstripped with an
// explicit asInvoker manifest.
func TestWindowsDesktopAVHygieneContract(t *testing.T) {
	root := repoPath()

	// 1. cmd/deskpeer must NEVER pull in internal/vdd/vddsetup (crypt32.dll root
	// certificate store writes and pnputil.exe driver installation belong strictly
	// to elevated cmd/deskpeer-service). Collect all in-repo Windows packages
	// linked into DeskPeer.exe so the static marker check covers every transitive dep.
	const modulePrefix = "syngnat.top/deskpeer/"
	listCmd := exec.Command("go", "list", "-deps", "./cmd/deskpeer")
	listCmd.Dir = root
	listCmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	out, err := listCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/deskpeer (windows/amd64): %v\n%s", err, string(out))
	}
	checkedDirs := make([]string, 0, 64)
	seenDirs := make(map[string]bool)
	for _, dep := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		dep = strings.TrimSpace(dep)
		if dep == "syngnat.top/deskpeer/internal/vdd/vddsetup" {
			t.Fatalf("cmd/deskpeer must not depend on %s (keep crypt32/pnputil isolated in cmd/deskpeer-service)", dep)
		}
		if strings.HasPrefix(dep, modulePrefix) {
			relDir := strings.TrimPrefix(dep, modulePrefix)
			dir := filepath.Join(root, filepath.FromSlash(relDir))
			if !seenDirs[dir] {
				seenDirs[dir] = true
				checkedDirs = append(checkedDirs, dir)
			}
		}
	}
	if len(checkedDirs) < 10 {
		t.Fatalf("unexpectedly few in-repo packages resolved for ./cmd/deskpeer: %d", len(checkedDirs))
	}

	// 2. High-risk LOLBin / memory-inspection / privilege-escalation literals must
	// not appear in production Go sources linked into DeskPeer.exe.
	forbidden := []string{
		"-EncodedCommand",
		"-WindowStyle",
		"ScriptBlock]::Create",
		"ReadProcessMemory",
		"rundll32.exe",
		"CertAddEncodedCertificateToStore",
		"pnputil.exe",
		"SeTcbPrivilege",
	}
	for _, dir := range checkedDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			raw, err := os.ReadFile(full)
			if err != nil {
				t.Fatalf("ReadFile(%s): %v", full, err)
			}
			src := stripGoComments(full, raw)
			for _, needle := range forbidden {
				if strings.Contains(src, needle) {
					rel, _ := filepath.Rel(root, full)
					t.Errorf("%s contains forbidden Windows AV-trigger marker %q", filepath.ToSlash(rel), needle)
				}
			}
		}
	}

	// 3. cmd/deskpeer-service must also avoid rundll32.exe LOLBin lock fallback.
	svcPipe := readRepoFile(t, "cmd", "deskpeer-service", "control_pipe_windows.go")
	if strings.Contains(svcPipe, "rundll32.exe") {
		t.Error("cmd/deskpeer-service/control_pipe_windows.go must not invoke rundll32.exe")
	}

	// 4. release.yml must retain Go symbols/DWARF and desktop asInvoker resources
	// on Windows builds to minimize stripped-Go heuristic detections.
	releaseYML := readRepoFile(t, ".github", "workflows", "release.yml")
	for _, required := range []string{
		"-desktop-winres",
		`MYGO_LDFLAGS: "-s=false -w=false"`,
		"-clean-desktop-winres",
		`level="asInvoker"`,
		".zdebug_info",
	} {
		if !strings.Contains(releaseYML, required) {
			t.Errorf(".github/workflows/release.yml missing Windows AV hygiene requirement %q", required)
		}
	}
}

func stripGoComments(filename string, src []byte) string {
	fset := token.NewFileSet()
	file := fset.AddFile(filename, fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0) // skip comments
	var b strings.Builder
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if lit != "" {
			b.WriteString(lit)
		} else {
			b.WriteString(tok.String())
		}
		b.WriteByte(' ')
	}
	return b.String()
}
