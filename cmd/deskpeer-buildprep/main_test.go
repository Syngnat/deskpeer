package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAgentResourcePath(t *testing.T) {
	tests := []struct {
		goos   string
		goarch string
		want   string
	}{
		{goos: "linux", goarch: "amd64", want: filepath.Join("resources", "linux-amd64", "deskpeer-agent")},
		{goos: "windows", goarch: "amd64", want: filepath.Join("resources", "windows-amd64", "deskpeer-agent.exe")},
	}
	for _, test := range tests {
		if got := agentResourcePath(test.goos, test.goarch); got != test.want {
			t.Fatalf("agentResourcePath(%q, %q) = %q, want %q", test.goos, test.goarch, got, test.want)
		}
	}
}

func TestAgentBundlePath(t *testing.T) {
	want := filepath.Join("resources", "darwin-arm64", "DeskPeerAgent.app")
	if got := agentBundlePath("arm64"); got != want {
		t.Fatalf("agentBundlePath(%q) = %q, want %q", "arm64", got, want)
	}
}

func TestWriteAgentInfoPlistUsesCurrentBundleMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := writeAgentInfoPlist(path, "9.8.7"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	plist := string(data)
	for _, want := range []string{
		"<string>top.syngnat.deskpeer.agent</string>",
		"<key>CFBundleShortVersionString</key><string>9.8.7</string>",
		"<key>CFBundleVersion</key><string>9.8.7</string>",
		"<key>NSAppSleepDisabled</key><true/>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("Info.plist is missing %q:\n%s", want, plist)
		}
	}
}

func TestBuildTargets(t *testing.T) {
	tests := []struct {
		name     string
		hostOS   string
		hostArch string
		raw      string
		want     []buildTarget
	}{
		{
			name:     "native",
			hostOS:   "darwin",
			hostArch: "arm64",
			raw:      "native",
			want:     []buildTarget{{goos: "darwin", goarch: "arm64"}},
		},
		{
			name:     "all macOS",
			hostOS:   "darwin",
			hostArch: "arm64",
			raw:      "all",
			want: []buildTarget{
				{goos: "darwin", goarch: "arm64"},
				{goos: "darwin", goarch: "amd64"},
			},
		},
		{
			name:     "all Windows",
			hostOS:   "windows",
			hostArch: "amd64",
			raw:      "all",
			want: []buildTarget{
				{goos: "windows", goarch: "amd64"},
				{goos: "windows", goarch: "arm64"},
			},
		},
		{
			name:     "explicit",
			hostOS:   "linux",
			hostArch: "amd64",
			raw:      "darwin/arm64, windows/arm64",
			want: []buildTarget{
				{goos: "darwin", goarch: "arm64"},
				{goos: "windows", goarch: "arm64"},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := buildTargets(test.hostOS, test.hostArch, test.raw)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("targets = %#v, want %#v", got, test.want)
			}
		})
	}
	if _, err := buildTargets("darwin", "arm64", "darwin"); err == nil {
		t.Fatal("invalid target accepted")
	}
}

func TestCopyFFmpegRuntime(t *testing.T) {
	root := t.TempDir()
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })
	source := filepath.Join("resources", "windows-amd64", "ffmpeg")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "ffmpeg.exe"), []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyFFmpegRuntime("amd64", "arm64"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join("resources", "windows-arm64", "ffmpeg", "ffmpeg.exe")); err != nil || string(data) != "exe" {
		t.Fatalf("copied runtime = %q, err=%v", data, err)
	}
	notice, err := os.ReadFile(filepath.Join("resources", "windows-arm64", "ffmpeg", "PLATFORM.txt"))
	if err != nil || !strings.Contains(string(notice), "native ARM64") {
		t.Fatalf("platform notice = %q, err=%v", notice, err)
	}
}

func TestInstallDarwinFFmpeg(t *testing.T) {
	root := t.TempDir()
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })

	source := filepath.Join(root, "ffmpeg-runtime", "arm64")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "ffmpeg"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "LICENSE.txt"), []byte("license"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installDarwinFFmpeg("arm64", filepath.Join(root, "ffmpeg-runtime")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join("resources", "darwin-arm64", "ffmpeg")
	if data, err := os.ReadFile(filepath.Join(target, "ffmpeg")); err != nil || string(data) != "binary" {
		t.Fatalf("bundled binary = %q, err=%v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "LICENSE.txt")); err != nil || string(data) != "license" {
		t.Fatalf("bundled license = %q, err=%v", data, err)
	}
}

func TestPrepareTargetsCleansStaleDesktopAgentsForMacOSAndLinux(t *testing.T) {
	root := t.TempDir()
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })

	// Seed stale standalone agent artifacts that desktop buildprep must remove.
	staleMacBundle := filepath.Join("resources", "darwin-arm64", "DeskPeerAgent.app", "Contents", "MacOS")
	if err := os.MkdirAll(staleMacBundle, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleMacBundle, "deskpeer-agent"), []byte("stale-mac"), 0o755); err != nil {
		t.Fatal(err)
	}
	staleLinuxDir := filepath.Join("resources", "linux-amd64")
	if err := os.MkdirAll(staleLinuxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleLinuxDir, "deskpeer-agent"), []byte("stale-linux"), 0o755); err != nil {
		t.Fatal(err)
	}

	macFFmpegSrc := filepath.Join(root, "mac-ffmpeg", "arm64")
	linuxFFmpegSrc := filepath.Join(root, "linux-ffmpeg", "amd64")
	for _, dir := range []string{macFFmpegSrc, linuxFFmpegSrc} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte("ff"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	targets := []buildTarget{
		{goos: "darwin", goarch: "arm64"},
		{goos: "linux", goarch: "amd64"},
	}
	if err := prepareTargets(targets, filepath.Join(root, "mac-ffmpeg"), filepath.Join(root, "linux-ffmpeg"), "", "", "", ""); err != nil {
		t.Fatalf("prepareTargets: %v", err)
	}

	if _, err := os.Stat(filepath.Join("resources", "darwin-arm64", "DeskPeerAgent.app")); !os.IsNotExist(err) {
		t.Fatalf("expected stale DeskPeerAgent.app removed, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join("resources", "linux-amd64", "deskpeer-agent")); !os.IsNotExist(err) {
		t.Fatalf("expected stale linux deskpeer-agent removed, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join("resources", "darwin-arm64", "ffmpeg", "ffmpeg")); err != nil {
		t.Fatalf("expected macOS FFmpeg directly under resources/darwin-arm64/ffmpeg: %v", err)
	}
	if _, err := os.Stat(filepath.Join("resources", "linux-amd64", "ffmpeg", "ffmpeg")); err != nil {
		t.Fatalf("expected Linux FFmpeg under resources/linux-amd64/ffmpeg: %v", err)
	}
}

func TestInstallLinuxFFmpeg(t *testing.T) {
	root := t.TempDir()
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })

	source := filepath.Join(root, "ffmpeg-runtime", "amd64")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "ffmpeg"), []byte("linux-ffmpeg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "LICENSE.txt"), []byte("LGPL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installLinuxFFmpeg("amd64", filepath.Join(root, "ffmpeg-runtime")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join("resources", "linux-amd64", "ffmpeg")
	if data, err := os.ReadFile(filepath.Join(target, "ffmpeg")); err != nil || string(data) != "linux-ffmpeg" {
		t.Fatalf("bundled binary = %q, err=%v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "LICENSE.txt")); err != nil || string(data) != "LGPL" {
		t.Fatalf("bundled license = %q, err=%v", data, err)
	}
	if err := installLinuxFFmpeg("arm64", filepath.Join(root, "ffmpeg-runtime")); err == nil {
		t.Fatal("expected error when Linux arm64 ffmpeg is missing")
	}
}

func TestInstallWindowsVDDExtractsAndVerifiesChecksum(t *testing.T) {
	root := t.TempDir()
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })

	zipPath := filepath.Join(root, "deskpeer-vdd-win64.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	archiveFiles := map[string]string{
		"DeskPeerIddDriver.dll": "dll-bytes",
		"DeskPeerIddDriver.inf": "inf-bytes",
		"deskpeeridddriver.cat": "cat-bytes",
		"DeskPeerIddDriver.cer": "cer-bytes",
		"LICENSE.MS-PL.txt":     "MS-PL",
		"NOTICE.md":             "notice",
	}
	expectedFiles := map[string]string{
		"DeskPeerIddDriver.dll": "dll-bytes",
		"DeskPeerIddDriver.inf": "inf-bytes",
		"DeskPeerIddDriver.cat": "cat-bytes",
		"DeskPeerIddDriver.cer": "cer-bytes",
		"LICENSE.MS-PL.txt":     "MS-PL",
		"NOTICE.md":             "notice",
	}
	for name, content := range archiveFiles {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	rawZip, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(rawZip)
	wantSHA := hex.EncodeToString(sum[:])

	if err := installWindowsVDD("amd64", zipPath, "deadbeef"); err == nil {
		t.Fatal("expected sha256 mismatch error")
	}
	if err := installWindowsVDD("amd64", zipPath, wantSHA); err != nil {
		t.Fatalf("installWindowsVDD: %v", err)
	}
	for name, want := range expectedFiles {
		got, err := os.ReadFile(filepath.Join("resources", "windows-amd64", "vdd", name))
		if err != nil || string(got) != want {
			t.Fatalf("extracted %s = (%q, %v), want %q", name, got, err, want)
		}
	}
}
