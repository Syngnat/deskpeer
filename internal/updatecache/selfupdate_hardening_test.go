package updatecache

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signedUpdateFixture(t *testing.T, files map[string]string) (pubB64 string, manifest *SignedManifest, src *ResumableSource) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 = base64.StdEncoding.EncodeToString(pub)
	archive := buildTestTarGz(t, files)
	sum := sha256.Sum256(archive)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	t.Cleanup(srv.Close)

	src = NewResumableSource(Options{
		CacheDir:   t.TempDir(),
		Client:     srv.Client(),
		SourceMode: SourceGitHub,
	})
	manifest = &SignedManifest{
		Version:   "0.1.36",
		URL:       srv.URL + "/update.tar.gz",
		Size:      int64(len(archive)),
		Signature: sig,
	}
	return pubB64, manifest, src
}

func TestInstallSignedArchiveAbortsBeforeSwapWhenAntivirusRemovesExtractedExe(t *testing.T) {
	pubB64, manifest, src := signedUpdateFixture(t, map[string]string{
		"DeskPeer.exe":         "new-desktop-v0.1.36",
		"deskpeer-agent.exe":   "new-agent-v0.1.36",
		"deskpeer-service.exe": "new-service-v0.1.36",
		".mygo-files":          "DeskPeer.exe\ndeskpeer-agent.exe\ndeskpeer-service.exe\n",
	})

	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"DeskPeer.exe":         "working-desktop-v0.1.35",
		"deskpeer-agent.exe":   "working-agent-v0.1.35",
		"deskpeer-service.exe": "working-service-v0.1.35",
		".mygo-files":          "DeskPeer.exe\ndeskpeer-agent.exe\ndeskpeer-service.exe\n",
	} {
		if err := os.WriteFile(filepath.Join(installDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	prevHook := testHookAfterExtract
	testHookAfterExtract = func(_, unpackedDir string) {
		_ = os.Remove(filepath.Join(unpackedDir, "DeskPeer.exe"))
	}
	t.Cleanup(func() { testHookAfterExtract = prevHook })

	err := InstallSignedArchive(context.Background(), src, manifest, pubB64, installDir, nil)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "antivirus") {
		t.Fatalf("InstallSignedArchive err = %v, want antivirus/vanished error", err)
	}
	got, readErr := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe"))
	if readErr != nil {
		t.Fatalf("DeskPeer.exe was deleted during aborted update: %v", readErr)
	}
	if string(got) != "working-desktop-v0.1.35" {
		t.Fatalf("DeskPeer.exe = %q, want untouched working-desktop-v0.1.35", string(got))
	}
}

func TestInstallSignedArchivePostSwapAVQuarantineRestoresPreviousExecutable(t *testing.T) {
	pubB64, manifest, src := signedUpdateFixture(t, map[string]string{
		"DeskPeer.exe":       "new-desktop-v0.1.36",
		"deskpeer-agent.exe": "new-agent-v0.1.36",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\n",
	})

	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"DeskPeer.exe":       "working-desktop-v0.1.35",
		"deskpeer-agent.exe": "working-agent-v0.1.35",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\n",
	} {
		if err := os.WriteFile(filepath.Join(installDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Simulate instant AV quarantine right after DeskPeer.exe is placed into installDir.
	prevPlace := testHookAfterPlace
	testHookAfterPlace = func(targetDir, _ string) {
		_ = os.Remove(filepath.Join(targetDir, "DeskPeer.exe"))
	}
	t.Cleanup(func() { testHookAfterPlace = prevPlace })

	err := InstallSignedArchive(context.Background(), src, manifest, pubB64, installDir, nil)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "antivirus") {
		t.Fatalf("InstallSignedArchive err = %v, want post-swap antivirus rollback error", err)
	}
	got, readErr := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe"))
	if readErr != nil {
		t.Fatalf("DeskPeer.exe missing after post-swap rollback: %v", readErr)
	}
	if string(got) != "working-desktop-v0.1.35" {
		t.Fatalf("DeskPeer.exe after rollback = %q, want working-desktop-v0.1.35", string(got))
	}
	gotAgent, _ := os.ReadFile(filepath.Join(installDir, "deskpeer-agent.exe"))
	if string(gotAgent) != "working-agent-v0.1.35" {
		t.Fatalf("deskpeer-agent.exe after rollback = %q, want working-agent-v0.1.35", string(gotAgent))
	}
}

func TestSwapDirectoryEntriesMergesLockedDirectoryPerFileAndSwapsPrimaryExeLast(t *testing.T) {
	pubB64, manifest, src := signedUpdateFixture(t, map[string]string{
		"DeskPeer.exe":         "new-desktop-v0.1.36",
		"deskpeer-agent.exe":   "new-agent-v0.1.36",
		"deskpeer-service.exe": "new-service-v0.1.36",
		"ffmpeg/ffmpeg.exe":    "new-ffmpeg-v0.1.36",
		"ffmpeg/avutil.dll":    "new-avutil-v0.1.36",
		"vdd/driver.dll":       "new-vdd-v0.1.36",
		".mygo-files":          "DeskPeer.exe\ndeskpeer-agent.exe\ndeskpeer-service.exe\nffmpeg\nvdd\n",
	})

	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	for rel, body := range map[string]string{
		"DeskPeer.exe":         "old-desktop-v0.1.35",
		"deskpeer-agent.exe":   "old-agent-v0.1.35",
		"deskpeer-service.exe": "old-service-v0.1.35",
		"ffmpeg/ffmpeg.exe":    "old-ffmpeg-v0.1.35",
		"ffmpeg/stale.dll":     "obsolete-dll",
		"vdd/driver.dll":       "old-vdd-v0.1.35",
		".mygo-files":          "DeskPeer.exe\ndeskpeer-agent.exe\ndeskpeer-service.exe\nffmpeg\nvdd\n",
	} {
		full := filepath.Join(installDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Simulate Windows NTFS refusing directory-level rename of installDir/ffmpeg
	// while permitting per-file renames inside installDir/ffmpeg, and record
	// placement order to verify DeskPeer.exe is swapped AFTER ffmpeg & agent.
	ffmpegDir := filepath.Join(installDir, "ffmpeg")
	var placedBases []string
	origRename := renameFn
	renameFn = func(from, to string) error {
		if filepath.Clean(from) == filepath.Clean(ffmpegDir) {
			return errors.New("Access is denied.")
		}
		if filepath.Dir(to) == installDir {
			placedBases = append(placedBases, filepath.Base(to))
		}
		return origRename(from, to)
	}
	t.Cleanup(func() { renameFn = origRename })

	if err := InstallSignedArchiveWithRunningExe(context.Background(), src, manifest, pubB64, installDir, filepath.Join(installDir, "DeskPeer.exe"), nil); err != nil {
		t.Fatalf("InstallSignedArchive with locked ffmpeg dir failed: %v", err)
	}

	for rel, want := range map[string]string{
		"DeskPeer.exe":         "new-desktop-v0.1.36",
		"deskpeer-agent.exe":   "new-agent-v0.1.36",
		"deskpeer-service.exe": "new-service-v0.1.36",
		"ffmpeg/ffmpeg.exe":    "new-ffmpeg-v0.1.36",
		"ffmpeg/avutil.dll":    "new-avutil-v0.1.36",
		"vdd/driver.dll":       "new-vdd-v0.1.36",
	} {
		got, err := os.ReadFile(filepath.Join(installDir, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("%s = (%q, %v), want %q", rel, string(got), err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(installDir, "ffmpeg", "stale.dll")); !os.IsNotExist(err) {
		t.Fatalf("expected stale.dll removed during per-file directory merge, err=%v", err)
	}

	deskIdx, agentIdx, svcIdx, vddIdx := -1, -1, -1, -1
	for i, b := range placedBases {
		switch b {
		case "DeskPeer.exe":
			deskIdx = i
		case "deskpeer-agent.exe":
			agentIdx = i
		case "deskpeer-service.exe":
			svcIdx = i
		case "vdd":
			vddIdx = i
		}
	}
	if vddIdx < 0 || agentIdx < 0 || deskIdx < 0 || svcIdx < 0 || !(vddIdx < agentIdx && agentIdx < deskIdx && deskIdx < svcIdx) {
		t.Fatalf("expected swap order vdd < deskpeer-agent.exe < DeskPeer.exe < deskpeer-service.exe, got placed=%v", placedBases)
	}
}

func TestSwapDirectoryEntriesProtectsCoreExecutablesAndCaseInsensitiveFileList(t *testing.T) {
	origCI := caseInsensitiveFS
	caseInsensitiveFS = true
	t.Cleanup(func() { caseInsensitiveFS = origCI })

	// Archive has only helper + icon, simulating an incomplete/legacy .mygo-files
	// listing lowercase deskpeer.exe and Uninstall.exe. Protected entries must
	// NEVER be pruned as obsolete.
	pubB64, manifest, src := signedUpdateFixture(t, map[string]string{
		"deskpeer-agent.exe": "new-agent",
		"icon.png":           "new-icon",
		".mygo-files":        "deskpeer-agent.exe\nicon.png\n",
	})

	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"DeskPeer.exe":       "keep-desktop",
		"Uninstall.exe":      "keep-uninstaller",
		"deskpeer-agent.exe": "old-agent",
		"obsolete.dll":       "remove-me",
		".mygo-files":        "DeskPeer.exe\ndeskpeer.exe\nUninstall.exe\ndeskpeer-agent.exe\nobsolete.dll\n",
	} {
		if err := os.WriteFile(filepath.Join(installDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if err := InstallSignedArchive(context.Background(), src, manifest, pubB64, installDir, nil); err != nil {
		t.Fatalf("InstallSignedArchive: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe")); err != nil || string(got) != "keep-desktop" {
		t.Fatalf("DeskPeer.exe was pruned or modified: (%q, %v)", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(installDir, "Uninstall.exe")); err != nil || string(got) != "keep-uninstaller" {
		t.Fatalf("Uninstall.exe was pruned or modified: (%q, %v)", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(installDir, "obsolete.dll")); !os.IsNotExist(err) {
		t.Fatalf("expected obsolete.dll removed, stat err=%v", err)
	}
}

func TestVerifyOrRecoverExecutableRestoresMissingBinaryFromOldStaging(t *testing.T) {
	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	oldDir := filepath.Join(StagingDir(installDir), stagingOldSubdir)
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(oldDir, "DeskPeer.exe.old-12345")
	if err := os.WriteFile(backup, []byte("backup-desktop-v0.1.35"), 0o755); err != nil {
		t.Fatal(err)
	}

	targetExe := filepath.Join(installDir, "DeskPeer.exe")
	recovered, err := VerifyOrRecoverExecutable(installDir, targetExe)
	if err != nil || !recovered {
		t.Fatalf("VerifyOrRecoverExecutable = (recovered=%v, err=%v), want (true, nil)", recovered, err)
	}
	if got, rerr := os.ReadFile(targetExe); rerr != nil || string(got) != "backup-desktop-v0.1.35" {
		t.Fatalf("restored DeskPeer.exe = (%q, %v), want backup-desktop-v0.1.35", string(got), rerr)
	}

	// Second check when exe is present must be a no-op (recovered=false, err=nil).
	recovered2, err2 := VerifyOrRecoverExecutable(installDir, targetExe)
	if err2 != nil || recovered2 {
		t.Fatalf("second VerifyOrRecoverExecutable = (recovered=%v, err=%v), want (false, nil)", recovered2, err2)
	}
}

func TestKeepOldExeBackupsUntilRestartPreservesAndHealsMissingExe(t *testing.T) {
	prevKeep := keepOldExeBackupsUntilRestart
	keepOldExeBackupsUntilRestart = true
	t.Cleanup(func() { keepOldExeBackupsUntilRestart = prevKeep })

	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "DeskPeer.exe"), []byte("old-desktop-v0.1.35"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "deskpeer-agent.exe"), []byte("old-agent-v0.1.35"), 0o755); err != nil {
		t.Fatal(err)
	}

	pubB64, manifest, src := signedUpdateFixture(t, map[string]string{
		"DeskPeer.exe":       "new-desktop-v0.1.36",
		"deskpeer-agent.exe": "new-agent-v0.1.36",
		".mygo-files":        "DeskPeer.exe\ndeskpeer-agent.exe\n",
	})

	if err := InstallSignedArchiveWithRunningExe(context.Background(), src, manifest, pubB64, installDir, filepath.Join(installDir, "DeskPeer.exe"), nil); err != nil {
		t.Fatalf("InstallSignedArchiveWithRunningExe: %v", err)
	}

	// Backup must still be retained in .update-staging/old after swap on Windows.
	oldDir := filepath.Join(StagingDir(installDir), stagingOldSubdir)
	entries, err := os.ReadDir(oldDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected retained old exe backups in %s, got entries=%v err=%v", oldDir, entries, err)
	}

	// Simulate AV deleting live DeskPeer.exe after swap, followed by deskpeer-agent
	// booting and running CleanStagingLeftovers: it must HEAL DeskPeer.exe instead
	// of deleting the backup!
	if err := os.Remove(filepath.Join(installDir, "DeskPeer.exe")); err != nil {
		t.Fatal(err)
	}
	_ = CleanStagingLeftovers(installDir)
	got, err := os.ReadFile(filepath.Join(installDir, "DeskPeer.exe"))
	if err != nil {
		t.Fatalf("CleanStagingLeftovers failed to heal missing DeskPeer.exe: %v", err)
	}
	if string(got) != "old-desktop-v0.1.35" {
		t.Fatalf("healed DeskPeer.exe = %q, want old-desktop-v0.1.35", string(got))
	}

	// Now that live executables exist, CleanStagingLeftovers cleans .update-staging cleanly.
	if !CleanStagingLeftovers(installDir) {
		t.Fatal("expected CleanStagingLeftovers to return true once live executables exist")
	}
	if _, err := os.Stat(StagingDir(installDir)); !os.IsNotExist(err) {
		t.Fatalf("expected .update-staging removed after cleanup, stat err=%v", err)
	}
}

func TestCleanStagingLeftoversDoesNotResurrectRetiredWindowsAgentExeAndOrdersServiceLast(t *testing.T) {
	installDir := filepath.Join(t.TempDir(), "DeskPeer")
	oldDir := filepath.Join(StagingDir(installDir), stagingOldSubdir)
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "DeskPeer.exe"), []byte("v0.1.36"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Retired v0.1.35 deskpeer-agent.exe leftover in .update-staging/old must be deleted,
	// NEVER resurrected into installDir.
	if err := os.WriteFile(filepath.Join(oldDir, "deskpeer-agent.exe.old-999"), []byte("old-v0.1.35-agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !CleanStagingLeftovers(installDir) {
		t.Fatal("CleanStagingLeftovers returned false for retired deskpeer-agent.exe leftover")
	}
	if _, err := os.Stat(filepath.Join(installDir, "deskpeer-agent.exe")); !os.IsNotExist(err) {
		t.Fatalf("retired deskpeer-agent.exe must NOT be resurrected into installDir; stat err=%v", err)
	}

	// Verify orderSwapEntries places deskpeer-service.exe strictly AFTER DeskPeer.exe
	// so a running Windows DeskPeerService never kills an updating DeskPeer.exe mid-swap.
	ordered := orderSwapEntries("", []string{"deskpeer-service.exe", "DeskPeer.exe", "ffmpeg", "vdd"}, "DeskPeer.exe")
	deskIdx, svcIdx := -1, -1
	for i, name := range ordered {
		if name == "DeskPeer.exe" {
			deskIdx = i
		}
		if name == "deskpeer-service.exe" {
			svcIdx = i
		}
	}
	if deskIdx < 0 || svcIdx < 0 || svcIdx <= deskIdx {
		t.Fatalf("orderSwapEntries = %v: deskpeer-service.exe (idx %d) must swap AFTER DeskPeer.exe (idx %d)", ordered, svcIdx, deskIdx)
	}
}

func TestLinuxDesktopUpgradePrunesRetiredAgentWhileStandaloneAgentStaysProtected(t *testing.T) {
	// 1. Linux desktop upgrade from v0.1.37 (deskpeer + deskpeer-agent) to
	// v0.1.38 (unified deskpeer only) must cleanly prune retired deskpeer-agent.
	pubB64, manifest, src := signedUpdateFixture(t, map[string]string{
		"deskpeer":    "new-linux-desktop-v0.1.38",
		".mygo-files": "deskpeer\n",
	})
	desktopDir := filepath.Join(t.TempDir(), "deskpeer-desktop")
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"deskpeer":       "old-linux-desktop-v0.1.37",
		"deskpeer-agent": "retired-linux-desktop-agent-v0.1.37",
		".mygo-files":    "deskpeer\ndeskpeer-agent\n",
	} {
		if err := os.WriteFile(filepath.Join(desktopDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := InstallSignedArchiveWithRunningExe(context.Background(), src, manifest, pubB64, desktopDir, filepath.Join(desktopDir, "deskpeer"), nil); err != nil {
		t.Fatalf("Linux desktop upgrade failed: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(desktopDir, "deskpeer")); err != nil || string(got) != "new-linux-desktop-v0.1.38" {
		t.Fatalf("deskpeer = (%q, %v)", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(desktopDir, "deskpeer-agent")); !os.IsNotExist(err) {
		t.Fatalf("expected retired Linux desktop deskpeer-agent to be pruned on upgrade, stat err=%v", err)
	}

	// 2. Standalone headless Linux deskpeer-agent running itself remains
	// protected via runningExe even if .mygo-files omits it.
	pubB64Headless, manifestHeadless, srcHeadless := signedUpdateFixture(t, map[string]string{
		"icon.png":    "new-icon",
		".mygo-files": "icon.png\n",
	})
	headlessDir := filepath.Join(t.TempDir(), "headless-agent")
	if err := os.MkdirAll(headlessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"deskpeer-agent": "keep-standalone-headless-agent",
		"icon.png":       "old-icon",
		".mygo-files":    "deskpeer-agent\nicon.png\n",
	} {
		if err := os.WriteFile(filepath.Join(headlessDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := InstallSignedArchiveWithRunningExe(context.Background(), srcHeadless, manifestHeadless, pubB64Headless, headlessDir, filepath.Join(headlessDir, "deskpeer-agent"), nil); err != nil {
		t.Fatalf("standalone headless agent update failed: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(headlessDir, "deskpeer-agent")); err != nil || string(got) != "keep-standalone-headless-agent" {
		t.Fatalf("standalone headless deskpeer-agent was unexpectedly pruned: (%q, %v)", string(got), err)
	}
}
