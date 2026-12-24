package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"syngnat.top/deskpeer/internal/updatecache"
)

// desktopStartExe records the executable path at process start so in-place
// self-updates on Linux/Windows still know the original install directory even
// after the running executable is moved aside during an update.
var desktopStartExe, _ = os.Executable()

// Test-overridable hooks for exercising the non-darwin in-directory updater
// deterministically on any host OS.
var (
	desktopUpdaterGOOS       = runtime.GOOS
	desktopUpdaterStartExeFn = func() string { return desktopStartExe }
	desktopUpdaterPubKey     = updatecache.OfficialUpdatePublicKey
)

// useInDirDesktopUpdater reports whether desktop self-updates should use
// updatecache's fixed in-directory staging (<installDir>/.update-staging)
// instead of mygo.Updater's randomized sibling directory next to targetDir.
// macOS must remain on mygo.Updater because .app bundle replacement requires
// mygo's post-exit bundle swap and Relaunch integration.
func useInDirDesktopUpdater() bool {
	return desktopUpdaterGOOS != "darwin"
}

// macAppBundlePathFromExe extracts the enclosing `.app` bundle directory from a
// macOS executable path like `/Applications/DeskPeer.app/Contents/MacOS/DeskPeer`.
// Returns "" when the executable does not reside inside a standard macOS bundle.
func macAppBundlePathFromExe(exe string) string {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil && strings.TrimSpace(real) != "" {
		exe = real
	}
	clean := filepath.Clean(exe)
	macosDir := filepath.Dir(clean)
	if filepath.Base(macosDir) != "MacOS" {
		return ""
	}
	contentsDir := filepath.Dir(macosDir)
	if filepath.Base(contentsDir) != "Contents" {
		return ""
	}
	bundleDir := filepath.Dir(contentsDir)
	if !strings.HasSuffix(bundleDir, ".app") {
		return ""
	}
	return bundleDir
}

func desktopInstallDir() (string, error) {
	if desktopUpdaterGOOS == "linux" && strings.TrimSpace(os.Getenv("APPIMAGE")) != "" {
		return "", errors.New("AppImage builds cannot update themselves")
	}
	exe := strings.TrimSpace(desktopUpdaterStartExeFn())
	if exe == "" {
		return "", errors.New("unable to locate DeskPeer executable")
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil && strings.TrimSpace(real) != "" {
		exe = real
	} else if target, lerr := os.Readlink(exe); lerr == nil && strings.TrimSpace(target) != "" {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(exe), target)
		}
		exe = filepath.Clean(target)
	}
	dir := filepath.Dir(exe)
	if dir == "" || dir == "." {
		return "", errors.New("unable to determine DeskPeer install directory")
	}
	return dir, nil
}

func verifyInstalledDesktopExecutable() (recovered bool, err error) {
	if !useInDirDesktopUpdater() {
		return false, nil
	}
	installDir, derr := desktopInstallDir()
	if derr != nil {
		return false, derr
	}
	return updatecache.VerifyOrRecoverExecutable(installDir, desktopUpdaterStartExeFn())
}

func (a *app) desktopUpdaterEnabled() bool {
	if !useInDirDesktopUpdater() {
		return mygo.Updater.Enabled()
	}
	if appIsDev() {
		return false
	}
	dir, err := desktopInstallDir()
	if err != nil {
		return false
	}
	return updatecache.CanWriteInstallDir(dir)
}

func (a *app) checkDesktopUpdate(ctx context.Context) (*mygo.Update, *updatecache.SignedManifest, error) {
	if !useInDirDesktopUpdater() {
		rel, err := mygo.Updater.Check(ctx)
		return rel, nil, err
	}
	if !a.desktopUpdaterEnabled() {
		return nil, nil, mygo.ErrUpdatesDisabled
	}
	manifest, err := updatecache.CheckSignedManifest(ctx, a.ensureUpdateSource(), appVersion())
	if err != nil || manifest == nil {
		return nil, nil, err
	}
	return signedManifestToMygoUpdate(manifest), manifest, nil
}

func signedManifestToMygoUpdate(m *updatecache.SignedManifest) *mygo.Update {
	if m == nil {
		return nil
	}
	rel := &mygo.Update{
		Version: m.Version,
		Notes:   m.Notes,
	}
	if m.Date != "" {
		rel.Date, _ = time.Parse(time.RFC3339, m.Date)
	}
	return rel
}

func (a *app) installDesktopUpdate(
	ctx context.Context,
	rel *mygo.Update,
	manifest *updatecache.SignedManifest,
	onProgress func(downloaded, total int64),
) error {
	if a.updates.installRelease != nil {
		return a.updates.installRelease(ctx, rel, onProgress)
	}
	if !useInDirDesktopUpdater() || manifest == nil {
		return rel.Install(ctx, onProgress)
	}
	installDir, err := desktopInstallDir()
	if err != nil {
		return err
	}
	if err := updatecache.InstallSignedArchiveWithRunningExe(ctx, a.ensureUpdateSource(), manifest, desktopUpdaterPubKey, installDir, desktopUpdaterStartExeFn(), onProgress); err != nil {
		return err
	}
	if desktopUpdaterGOOS == "linux" {
		_ = updatecache.RefreshLinuxDesktopEntry(installDir, filepath.Base(desktopUpdaterStartExeFn()))
	}
	return nil
}

func cleanDesktopUpdateLeftoversAsync() {
	if !useInDirDesktopUpdater() || appIsDev() {
		return
	}
	if dir, err := desktopInstallDir(); err == nil {
		updatecache.CleanStagingLeftoversAsync(dir)
	}
}
