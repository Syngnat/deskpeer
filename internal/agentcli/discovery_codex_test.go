package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
		"/Applications/Codex.app/Contents/Resources/bin",
		filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources"),
		filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources", "bin"),
	} {
		if !strings.Contains(joinedDarwin, want) {
			t.Fatalf("darwin extra dirs missing Codex client location %q: %v", want, darwinDirs)
		}
	}

	localAppData := filepath.Join(home, "AppData", "Local")
	appData := filepath.Join(home, "AppData", "Roaming")
	programFiles := filepath.Join(home, "Program Files")
	// Simulate Windows Codex Desktop relocated binaries in %LOCALAPPDATA%\OpenAI\Codex\bin\<hash>
	// and MSIX LocalCache\Local\OpenAI\Codex\bin\<hash> (normal user ACL fallback when WindowsApps is restricted).
	olderHashDir := filepath.Join(localAppData, "OpenAI", "Codex", "bin", "aaaa1111")
	newerHashDir := filepath.Join(localAppData, "OpenAI", "Codex", "bin", "bbbb2222")
	localCacheBin := filepath.Join(localAppData, "Packages", "OpenAI.Codex_2p2nqsd0c76g0", "LocalCache", "Local", "OpenAI", "Codex", "bin")
	localCacheOlderHash := filepath.Join(localCacheBin, "1111aaaa")
	localCacheNewerHash := filepath.Join(localCacheBin, "2222bbbb")
	runtimeCacheBin := filepath.Join(localAppData, "Packages", "OpenAI.CodexPrimaryRuntime.v26-1130-87-0_3k8sg7r9htsxt", "LocalCache", "Local", "OpenAI", "Codex", "bin")
	for _, d := range []string{olderHashDir, newerHashDir, localCacheBin, localCacheOlderHash, localCacheNewerHash, runtimeCacheBin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "codex.exe"), []byte("exe"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	newTime := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	for _, p := range []string{
		filepath.Join(olderHashDir, "codex.exe"),
		filepath.Join(localCacheOlderHash, "codex.exe"),
	} {
		if err := os.Chtimes(p, oldTime, oldTime); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{
		filepath.Join(newerHashDir, "codex.exe"),
		filepath.Join(localCacheNewerHash, "codex.exe"),
	} {
		if err := os.Chtimes(p, newTime, newTime); err != nil {
			t.Fatal(err)
		}
	}

	mockMSIXDir := filepath.Join(programFiles, "WindowsApps", "OpenAI.Codex_26.1220.0.0_x64__2p2nqsd0c76g0", "app", "resources")
	winDirs := extraSearchDirsForWithWindows("windows", home, localAppData, appData, programFiles, func(pf string) []string {
		if pf != programFiles {
			t.Errorf("appxDirsFn received programFiles=%q, want %q", pf, programFiles)
		}
		return []string{mockMSIXDir}
	})
	joinedWin := strings.Join(winDirs, "|")
	for _, want := range []string{
		mockMSIXDir,
		filepath.Join(programFiles, "OpenAI", "Codex", "bin"),
		filepath.Join(programFiles, "Codex", "resources"),
		filepath.Join(localAppData, "Programs", "Codex", "resources"),
		filepath.Join(localAppData, "Programs", "Codex", "app", "resources"),
		filepath.Join(localAppData, "Programs", "OpenAI", "Codex", "bin"),
		filepath.Join(localAppData, "Codex", "resources"),
		newerHashDir,
		olderHashDir,
		filepath.Join(localAppData, "OpenAI", "Codex", "bin"),
		localCacheNewerHash,
		localCacheOlderHash,
		localCacheBin,
	} {
		if !strings.Contains(joinedWin, want) {
			t.Fatalf("windows extra dirs missing Codex client location %q: %v", want, winDirs)
		}
	}
	if strings.Contains(joinedWin, runtimeCacheBin) {
		t.Fatalf("windows extra dirs must not include CodexPrimaryRuntime cache: %v", winDirs)
	}
	indexOf := func(target string) int {
		for i, d := range winDirs {
			if d == target {
				return i
			}
		}
		return -1
	}
	msixIdx := indexOf(mockMSIXDir)
	standaloneIdx := indexOf(filepath.Join(localAppData, "Programs", "OpenAI", "Codex", "bin"))
	newerIdx := indexOf(newerHashDir)
	olderIdx := indexOf(olderHashDir)
	cacheNewerIdx := indexOf(localCacheNewerHash)
	cacheOlderIdx := indexOf(localCacheOlderHash)
	if msixIdx < 0 || standaloneIdx < 0 || newerIdx < 0 || olderIdx < 0 || cacheNewerIdx < 0 || cacheOlderIdx < 0 {
		t.Fatalf("expected all Codex locations in winDirs: msix=%d standalone=%d newer=%d older=%d cacheNewer=%d cacheOlder=%d",
			msixIdx, standaloneIdx, newerIdx, olderIdx, cacheNewerIdx, cacheOlderIdx)
	}
	if !(msixIdx < standaloneIdx && standaloneIdx < newerIdx && newerIdx < olderIdx && cacheNewerIdx < cacheOlderIdx) {
		t.Fatalf("unexpected Codex discovery priority order: msix=%d standalone=%d newer=%d older=%d cacheNewer=%d cacheOlder=%d",
			msixIdx, standaloneIdx, newerIdx, olderIdx, cacheNewerIdx, cacheOlderIdx)
	}
}

func TestDetectBuiltInCodexHonorsEnvAndRecoversFromStaleWindowsAppsOverride(t *testing.T) {
	t.Setenv("CODEX_CLI_PATH", "")
	// 1) Stale manually-saved WindowsApps\OpenAI.Codex_<old_ver> path recovers via auto-discovery.
	fallbackDir := t.TempDir()
	fallbackCodex := filepath.Join(fallbackDir, "codex.exe")
	if err := os.WriteFile(fallbackCodex, []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	pol := DefaultPolicy()
	pol.Agents = []AgentConfig{{
		ID:         KindCodex,
		Kind:       KindCodex,
		Enabled:    true,
		BinaryPath: `C:\Program Files\WindowsApps\OpenAI.Codex_26.9.0_x64__2p2nqsd0c76g0\app\resources\codex.exe`,
	}}
	prober := func(_ context.Context, binPath string) (string, bool) {
		if binPath == fallbackCodex {
			return "codex-cli 0.180.0-alpha.5.1", true
		}
		return "", false
	}
	detected := detectWithSearchDirsFor(context.Background(), pol, []string{fallbackDir}, "windows", prober)
	var codex DetectedAgent
	for _, a := range detected {
		if a.ID == KindCodex {
			codex = a
			break
		}
	}
	if !codex.Available || !codex.Enabled || codex.BinaryPath != fallbackCodex {
		t.Fatalf("stale WindowsApps override should recover via fallback discovery, got %+v", codex)
	}

	// 2) CODEX_CLI_PATH env var is honored when no explicit policy BinaryPath is set.
	envDir := t.TempDir()
	envCodex := filepath.Join(envDir, "codex.exe")
	if err := os.WriteFile(envCodex, []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_CLI_PATH", envCodex)
	envDetected := detectWithSearchDirsFor(context.Background(), DefaultPolicy(), nil, "windows", func(_ context.Context, binPath string) (string, bool) {
		if binPath == envCodex {
			return "codex-cli 0.180.0-env", true
		}
		return "", false
	})
	var envCodexAgent DetectedAgent
	for _, a := range envDetected {
		if a.ID == KindCodex {
			envCodexAgent = a
			break
		}
	}
	if !envCodexAgent.Available || envCodexAgent.BinaryPath != envCodex || envCodexAgent.Version != "codex-cli 0.180.0-env" {
		t.Fatalf("CODEX_CLI_PATH should make codex discoverable, got %+v", envCodexAgent)
	}

	// 3) Missing non-WindowsApps custom explicit path MUST remain fail-closed.
	missingCustom := filepath.Join(t.TempDir(), "missing-codex.exe")
	customPol := DefaultPolicy()
	customPol.Agents = []AgentConfig{{
		ID:         KindCodex,
		Kind:       KindCodex,
		Enabled:    true,
		BinaryPath: missingCustom,
	}}
	customDetected := detectWithSearchDirsFor(context.Background(), customPol, []string{fallbackDir}, "windows", prober)
	for _, a := range customDetected {
		if a.ID == KindCodex && a.Available {
			t.Fatalf("missing non-WindowsApps explicit path must remain unavailable, got %+v", a)
		}
	}
}

func TestCollectWindowsCodexAppxPackagesUnderLocalSystemUsesHKU(t *testing.T) {
	hkcuCalled := false
	var queriedSIDs []string
	nonCDriveRoot := `D:\WindowsApps\OpenAI.Codex_26.1220.100.0_x64__2p2nqsd0c76g0`

	pkgs := collectWindowsCodexAppxPackages(
		true, // isSystem == true (DeskPeerService)
		[]string{"S-1-5-21-100-200-300-1001", "s-1-5-21-100-200-300-1001", " "},
		func() []codexAppxPackageEntry {
			hkcuCalled = true
			return []codexAppxPackageEntry{{name: "OpenAI.Codex_1.0.0_x64__bad", root: `C:\bad`}}
		},
		func(sid string) []codexAppxPackageEntry {
			queriedSIDs = append(queriedSIDs, sid)
			return []codexAppxPackageEntry{
				{name: "OpenAI.Codex_26.1220.100.0_x64__2p2nqsd0c76g0", root: nonCDriveRoot},
			}
		},
		func() []codexAppxPackageEntry {
			// Simulate C:\Program Files\WindowsApps missing Codex or denied.
			return nil
		},
	)
	if hkcuCalled {
		t.Fatal("LocalSystem must not rely on HKCU (.DEFAULT)")
	}
	if len(queriedSIDs) != 1 || queriedSIDs[0] != "S-1-5-21-100-200-300-1001" {
		t.Fatalf("queriedSIDs = %v, want single deduplicated owner SID", queriedSIDs)
	}
	cands := codexAppxCandidateDirs(pkgs)
	if len(cands) < 2 || cands[0] != nonCDriveRoot+`\app\resources` || cands[1] != nonCDriveRoot+`\app\resources\bin` {
		t.Fatalf("codexAppxCandidateDirs = %v, want D:\\WindowsApps app\\resources and app\\resources\\bin first", cands)
	}
}

func TestCodexAppxChannelVariantsAndCommandLineParsing(t *testing.T) {
	if !isCodexAppxPackageName("OpenAI.CodexBeta_26.1220.1.0_x64__2p2nqsd0c76g0") {
		t.Fatal("expected OpenAI.CodexBeta_* to be recognized")
	}
	if isCodexAppxPackageName("OpenAI.CodexPrimaryRuntime.v26-1130-87-0_26.1130.87.0_x64__3k8sg7r9htsxt") {
		t.Fatal("expected OpenAI.CodexPrimaryRuntime* to be rejected")
	}
	dirs := codexDirsFromCommandLine(`"D:\Apps\Codex\app\Codex.exe" --single-argument "%1"`)
	joined := strings.Join(dirs, "|")
	for _, want := range []string{`D:\Apps\Codex\app\resources`, `D:\Apps\Codex\app\resources\bin`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("codexDirsFromCommandLine missing %q: %v", want, dirs)
		}
	}
	iconDirs := codexDirsFromCommandLine(`E:\Custom\Codex\Codex.exe,0`)
	if !strings.Contains(strings.Join(iconDirs, "|"), `E:\Custom\Codex\resources`) {
		t.Fatalf("DisplayIcon parsing failed: %v", iconDirs)
	}
	if relDirs := codexDirsFromCommandLine(`relative\codex.exe`); len(relDirs) != 0 {
		t.Fatalf("relative path must be rejected, got %v", relDirs)
	}
}

func TestExtraSearchDirsSquirrelAndLinuxCodexDesktopPaths(t *testing.T) {
	home := t.TempDir()
	localAppData := filepath.Join(home, "AppData", "Local")
	for _, ver := range []string{"app-1.0.0", "app-1.2.0"} {
		if err := os.MkdirAll(filepath.Join(localAppData, "Codex", ver, "resources"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	winDirs := extraSearchDirsForWithWindows("windows", home, localAppData, filepath.Join(home, "AppData", "Roaming"), "", nil)
	wantNew := filepath.Join(localAppData, "Codex", "app-1.2.0", "resources")
	wantOld := filepath.Join(localAppData, "Codex", "app-1.0.0", "resources")
	newIdx, oldIdx := -1, -1
	for i, d := range winDirs {
		if d == wantNew && newIdx < 0 {
			newIdx = i
		}
		if d == wantOld && oldIdx < 0 {
			oldIdx = i
		}
	}
	if newIdx < 0 || oldIdx < 0 || newIdx > oldIdx {
		t.Fatalf("Squirrel dirs ordering wrong (new=%d old=%d): %v", newIdx, oldIdx, winDirs)
	}

	linuxDirs := extraSearchDirsFor("linux", home, "", "")
	joinedLinux := strings.Join(linuxDirs, "|")
	for _, want := range []string{"/opt/Codex/resources", filepath.Join(home, ".local", "share", "openai", "codex", "bin")} {
		if !strings.Contains(joinedLinux, want) {
			t.Fatalf("linux extra dirs missing %q: %v", want, linuxDirs)
		}
	}
}

func TestCodexRejectsUNCAndRelativePaths(t *testing.T) {
	badPaths := []string{
		`\\evil.example\share\codex.exe`,
		`//evil.example/share/codex.exe`,
		`\\?\UNC\evil.example\share\codex.exe`,
		`//?/UNC/evil.example/share/codex.exe`,
		`\\.\pipe\codex`,
		`relative\codex.exe`,
		`./codex`,
	}
	for _, raw := range badPaths {
		if got := codexExplicitEnvCandidates(raw, "windows"); len(got) != 0 {
			t.Fatalf("codexExplicitEnvCandidates(%q, windows) = %v, want empty", raw, got)
		}
		if got := codexExplicitEnvCandidates(raw, "linux"); len(got) != 0 {
			t.Fatalf("codexExplicitEnvCandidates(%q, linux) = %v, want empty", raw, got)
		}
		if got := codexDirsFromCommandLine(raw); len(got) != 0 {
			t.Fatalf("codexDirsFromCommandLine(%q) = %v, want empty", raw, got)
		}
		if got := codexDirsFromCommandLine(`"` + raw + `" --arg`); len(got) != 0 {
			t.Fatalf("codexDirsFromCommandLine(quoted %q) = %v, want empty", raw, got)
		}
	}

	pkgs := sortAndDedupCodexAppxPackages([]codexAppxPackageEntry{
		{name: "OpenAI.Codex_26.1220.0.0_x64__2p2nqsd0c76g0", root: `\\evil.example\share\OpenAI.Codex`},
		{name: "OpenAI.Codex_26.1219.0.0_x64__2p2nqsd0c76g0", root: `\\?\UNC\evil.example\share\OpenAI.Codex`},
		{name: "OpenAI.Codex_26.1218.0.0_x64__2p2nqsd0c76g0", root: `\\?\D:\WindowsApps\OpenAI.Codex_26.1218.0.0_x64__2p2nqsd0c76g0`},
	})
	if len(pkgs) != 1 || pkgs[0].root != `D:\WindowsApps\OpenAI.Codex_26.1218.0.0_x64__2p2nqsd0c76g0` {
		t.Fatalf("sortAndDedupCodexAppxPackages = %+v, want only local drive verbatim path", pkgs)
	}
}

func TestCodexExplicitEnvCandidatesDirectoryAndQuotes(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex.exe")
	if err := os.WriteFile(bin, []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	dirCands := codexExplicitEnvCandidates(`"`+dir+`"`, "windows")
	if len(dirCands) != 1 || dirCands[0] != bin {
		t.Fatalf("codexExplicitEnvCandidates(quoted dir) = %v, want [%s]", dirCands, bin)
	}
	fileCands := codexExplicitEnvCandidates(`  "`+bin+`"  `, "windows")
	if len(fileCands) != 1 || fileCands[0] != bin {
		t.Fatalf("codexExplicitEnvCandidates(quoted file) = %v, want [%s]", fileCands, bin)
	}
	if missing := codexExplicitEnvCandidates(filepath.Join(dir, "nonexistent.exe"), "windows"); len(missing) != 0 {
		t.Fatalf("codexExplicitEnvCandidates(missing) = %v, want empty", missing)
	}
}

func TestMergeUniqueCandidatesAndDedupCaseInsensitive(t *testing.T) {
	merged := mergeUniqueCandidates(
		[]string{`C:\Tools\Codex\codex.exe`},
		[]string{`c:\tools\codex\codex.exe`, `D:\Fallback\codex.exe`},
		"windows",
	)
	if len(merged) != 2 || merged[0] != `C:\Tools\Codex\codex.exe` || merged[1] != `D:\Fallback\codex.exe` {
		t.Fatalf("mergeUniqueCandidates(windows) = %v", merged)
	}

	sids := dedupCaseInsensitive([]string{" S-1-5-21-1-1001 ", "s-1-5-21-1-1001", "", "   ", "S-1-5-21-1-1002"})
	if len(sids) != 2 || sids[0] != "S-1-5-21-1-1001" || sids[1] != "S-1-5-21-1-1002" {
		t.Fatalf("dedupCaseInsensitive = %v", sids)
	}
}

func TestIsStaleWindowsCodexAppxPath(t *testing.T) {
	for _, positive := range []string{
		`C:\Program Files\WindowsApps\OpenAI.Codex_26.9.0_x64__2p2nqsd0c76g0\app\resources\codex.exe`,
		`D:\WindowsApps\OpenAI.CodexBeta_26.1220.1.0_x64__2p2nqsd0c76g0\app\resources\codex.exe`,
	} {
		if !isStaleWindowsCodexAppxPath(positive) {
			t.Fatalf("isStaleWindowsCodexAppxPath(%q) = false, want true", positive)
		}
	}
	for _, negative := range []string{
		`C:\Program Files\WindowsApps\OpenAI.CodexPrimaryRuntime.v26-1215-108-0_26.1215.108.0_x64__3k8sg7r9htsxt\codex.exe`,
		`C:\Users\alice\AppData\Local\OpenAI\Codex\bin\codex.exe`,
		`/Applications/Codex.app/Contents/Resources/codex`,
	} {
		if isStaleWindowsCodexAppxPath(negative) {
			t.Fatalf("isStaleWindowsCodexAppxPath(%q) = true, want false", negative)
		}
	}
}

func TestCodexCommandLineUnicodeFoldAndDriveRoot(t *testing.T) {
	// Turkish dotted capital I (İ = U+0130, 2 UTF-8 bytes) expands to 3 bytes
	// under strings.ToLower; indexASCIIFold must not panic or corrupt indices.
	unicodeDirs := codexDirsFromCommandLine(`D:\İstanbul\Codex\Codex.EXE --flag`)
	if len(unicodeDirs) == 0 || unicodeDirs[0] != `D:\İstanbul\Codex\resources` {
		t.Fatalf("codexDirsFromCommandLine(unicode) = %v, want D:\\İstanbul\\Codex\\resources first", unicodeDirs)
	}

	// Bare drive root must produce D:\resources, never drive-relative D:resources.
	for _, raw := range []string{`D:\Codex.exe --flag`, `D:\`, `D:/Codex.exe`} {
		dirs := codexDirsFromCommandLine(raw)
		if len(dirs) == 0 {
			t.Fatalf("codexDirsFromCommandLine(%q) returned empty", raw)
		}
		for _, d := range dirs {
			if strings.HasPrefix(d, "D:") && len(d) >= 3 && d[2] != '\\' && d[2] != '/' {
				t.Fatalf("codexDirsFromCommandLine(%q) emitted drive-relative path %q in %v", raw, d, dirs)
			}
		}
	}
	driveDirs := codexDirsFromCommandLine(`D:\Codex.exe --flag`)
	if driveDirs[0] != `D:\resources` || driveDirs[2] != `D:\app\resources` || driveDirs[len(driveDirs)-1] != `D:\` {
		t.Fatalf("unexpected bare drive root dirs: %v", driveDirs)
	}
}
