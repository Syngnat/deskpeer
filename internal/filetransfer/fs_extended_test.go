package filetransfer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtendedFileOpsStatSearchPatchAndSafeDelete(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(sub, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("port: 8080\nhost: localhost\nport: 8080\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(sub, "blob.bin")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Stat with SHA-256
	st, err := StatHostPath(cfgPath, true)
	if err != nil {
		t.Fatalf("StatHostPath: %v", err)
	}
	if st.Entry.IsDir || st.Entry.Size == 0 || len(st.SHA256) != 64 {
		t.Fatalf("unexpected StatHostPath result: %+v", st)
	}

	// 2. Search (substring and glob)
	found, trunc, err := SearchHostFiles(context.Background(), root, "*.yaml", 10)
	if err != nil || trunc || len(found) != 1 || found[0].Name != "config.yaml" {
		t.Fatalf("SearchHostFiles glob failed: found=%+v trunc=%v err=%v", found, trunc, err)
	}

	// 3. Patch text file (single replace then replace_all) and reject binary file
	if _, _, err := PatchTextFile(binPath, "\x00", "x", false); err == nil {
		t.Fatalf("expected binary file patch rejected")
	}
	patchedStat, count, err := PatchTextFile(cfgPath, "8080", "9090", false)
	if err != nil || count != 1 || patchedStat.SHA256 == st.SHA256 {
		t.Fatalf("single patch failed: count=%d stat=%+v err=%v", count, patchedStat, err)
	}
	raw, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(raw), "port: 9090") || !strings.Contains(string(raw), "port: 8080") {
		t.Fatalf("single patch content unexpected: %q", string(raw))
	}
	_, countAll, err := PatchTextFile(cfgPath, "port:", "listen_port:", true)
	if err != nil || countAll != 2 {
		t.Fatalf("replaceAll patch failed: count=%d err=%v", countAll, err)
	}

	// 4. Protected delete path validation across OSes
	for _, bad := range []struct{ goos, p, home string }{
		{"windows", `C:\`, `C:\Users\dev`},
		{"windows", `C:\Windows`, `C:\Users\dev`},
		{"windows", `C:\Windows\System32\cmd.exe`, `C:\Users\dev`},
		{"windows", `C:\Windows\SysWOW64\cmd.exe`, `C:\Users\dev`},
		{"windows", `C:\Users\dev`, `C:\Users\dev`},
		{"linux", `/`, `/home/dev`},
		{"linux", `/etc`, `/home/dev`},
		{"linux", `/etc/passwd`, `/home/dev`},
		{"linux", `/home/dev`, `/home/dev`},
		{"darwin", `/System`, `/Users/dev`},
		{"darwin", `/System/Library/CoreServices`, `/Users/dev`},
		{"darwin", `/private/etc/passwd`, `/Users/dev`},
		{"darwin", `/private/var`, `/Users/dev`},
		{"darwin", `/tmp`, `/Users/dev`},
		{"darwin", `/private/tmp`, `/Users/dev`},
	} {
		if _, err := ValidateSafeDeletePathForOS(bad.goos, bad.p, bad.home); err == nil {
			t.Fatalf("expected protected path (%s %q) rejected", bad.goos, bad.p)
		}
	}

	// 5. Move across subdirectories (and refuse overwriting existing file)
	dstDir := filepath.Join(root, "moved")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mvSrc := filepath.Join(sub, "move-me.txt")
	mvDst := filepath.Join(dstDir, "moved.txt")
	if err := os.WriteFile(mvSrc, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	gotDst, err := MoveHostPath(mvSrc, mvDst, root)
	if err != nil || gotDst != mvDst {
		t.Fatalf("MoveHostPath failed: dst=%q err=%v", gotDst, err)
	}
	if _, err := os.Stat(mvSrc); !os.IsNotExist(err) {
		t.Fatalf("expected source gone after move")
	}
	if _, err := MoveHostPath(cfgPath, mvDst, root); err == nil {
		t.Fatalf("expected MoveHostPath to refuse overwriting existing destination")
	}

	// 6. Safe delete on a real temp file (useTrash=false to avoid polluting host Recycle Bin in tests)
	delPath := filepath.Join(sub, "temp.txt")
	if err := os.WriteFile(delPath, []byte("bye"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeDeleteHostPath(delPath, root, false); err != nil {
		t.Fatalf("SafeDeleteHostPath failed: %v", err)
	}
	if _, err := os.Stat(delPath); !os.IsNotExist(err) {
		t.Fatalf("expected deleted file removed, stat err=%v", err)
	}
}

func TestIsDarwinOSRootSymlinkTargetAndAncestorSymlinkRejection(t *testing.T) {
	cases := []struct {
		goos, cur, target string
		want              bool
	}{
		{"darwin", "/var", "private/var", true},
		{"darwin", "/var", "/private/var", true},
		{"darwin", "/tmp", "private/tmp", true},
		{"darwin", "/tmp", "/private/tmp", true},
		{"darwin", "/var", "/etc", false},
		{"darwin", "/etc", "private/etc", false},
		{"darwin", "/var/folders", "private/var/folders", false},
		{"linux", "/var", "private/var", false},
		{"windows", "/tmp", "private/tmp", false},
	}
	for _, tc := range cases {
		if got := isDarwinOSRootSymlinkTarget(tc.goos, tc.cur, tc.target); got != tc.want {
			t.Fatalf("isDarwinOSRootSymlinkTarget(%q, %q, %q) = %v, want %v", tc.goos, tc.cur, tc.target, got, tc.want)
		}
	}

	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realFile := filepath.Join(realDir, "secret.txt")
	if err := os.WriteFile(realFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "escape")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlink creation unavailable in test environment: %v", err)
	}
	throughLink := filepath.Join(linkDir, "secret.txt")
	if _, err := StatHostPath(throughLink, false); err == nil {
		t.Fatalf("expected StatHostPath to reject symlink ancestor path %q", throughLink)
	}
	if _, err := SafeDeleteHostPath(throughLink, root, false); err == nil {
		t.Fatalf("expected SafeDeleteHostPath to reject symlink ancestor path %q", throughLink)
	}
}
