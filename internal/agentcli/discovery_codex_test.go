package agentcli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexAppxResourceDirsOrdersNewestAndSkipsOtherPackages(t *testing.T) {
	oldRoot := `C:\Program Files\WindowsApps\OpenAI.Codex_26.9.0_x64__2p2nqsd0c76g0`
	newRoot := `C:\Program Files\WindowsApps\OpenAI.Codex_26.1212.4238.0_x64__2p2nqsd0c76g0`
	pkgs := []codexAppxPackageEntry{
		{name: "OpenAI.Codex_26.9.0_x64__2p2nqsd0c76g0", root: oldRoot},
		{name: "OpenAI.Codex_26.1212.4238.0_x64__2p2nqsd0c76g0", root: newRoot},
		{name: "OpenAI.Codex_26.1212.4238.0_x64__2p2nqsd0c76g0", root: newRoot},
		{name: "OpenAI.CodexPrimaryRuntime.v26-1215-108-0_26.1215.108.0_x64__3k8sg7r9htsxt", root: `C:\Program Files\WindowsApps\OpenAI.CodexPrimaryRuntime.v26-1215-108-0_26.1215.108.0_x64__3k8sg7r9htsxt`},
	}

	got := codexAppxResourceDirs(pkgs)
	wantNew := filepath.Join(newRoot, "app", "resources")
	wantOld := filepath.Join(oldRoot, "app", "resources")
	if len(got) != 2 || got[0] != wantNew || got[1] != wantOld {
		t.Fatalf("codexAppxResourceDirs = %v, want [%s %s]", got, wantNew, wantOld)
	}
	if isCodexAppxPackageName("OpenAI.CodexPrimaryRuntime.v26-1215-108-0_26.1215.108.0_x64__3k8sg7r9htsxt") {
		t.Fatal("CodexPrimaryRuntime must not be treated as the main Codex client package")
	}
}

func TestExtraSearchDirsIncludesCodexClientBundledLocations(t *testing.T) {
	home := t.TempDir()
	darwinDirs := extraSearchDirsFor("darwin", home, "", "")
	joinedDarwin := strings.Join(darwinDirs, "|")
	for _, want := range []string{
		"/Applications/Codex.app/Contents/Resources",
		filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources"),
	} {
		if !strings.Contains(joinedDarwin, want) {
			t.Fatalf("darwin extra dirs missing Codex client location %q: %v", want, darwinDirs)
		}
	}

	localAppData := filepath.Join(home, "AppData", "Local")
	appData := filepath.Join(home, "AppData", "Roaming")
	winDirs := extraSearchDirsFor("windows", home, localAppData, appData)
	joinedWin := strings.Join(winDirs, "|")
	for _, want := range []string{
		filepath.Join(localAppData, "Programs", "Codex", "resources"),
		filepath.Join(localAppData, "Programs", "Codex", "app", "resources"),
		filepath.Join(localAppData, "Codex", "resources"),
	} {
		if !strings.Contains(joinedWin, want) {
			t.Fatalf("windows extra dirs missing Codex client location %q: %v", want, winDirs)
		}
	}
}
