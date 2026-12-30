package filetransfer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeRelPathAndValidation(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"a.txt", "a.txt"},
		{"project/src/main.go", "project/src/main.go"},
		{"简历/2026/最终版.pdf", "简历/2026/最终版.pdf"},
	}
	for _, tc := range valid {
		got, err := SafeRelPath(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("SafeRelPath(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	invalid := []string{
		"",
		"/etc/passwd",
		"../secret.txt",
		"a/../b.txt",
		`a\b.txt`,
		"C:/Windows/win.ini",
		"a/b/",
		"CON/file.txt",
		"a/b/c/d/e/f/g/h/i/j/k/l/m/n/o/p/q/r.txt",
	}
	for _, bad := range invalid {
		if got, err := SafeRelPath(bad); err == nil {
			t.Fatalf("SafeRelPath(%q) unexpectedly succeeded with %q", bad, got)
		}
	}
}

func TestEncodeFSListResponsesChunksUnderSCTPLimit(t *testing.T) {
	entries := make([]FSEntry, 800)
	for i := range entries {
		entries[i] = FSEntry{
			Name:    fmt.Sprintf("video-recording-2026-12-06-%04d.mp4", i),
			Path:    fmt.Sprintf("/Users/alice/Downloads/video-recording-2026-12-06-%04d.mp4", i),
			Size:    int64(i+1) * 1024 * 1024,
			ModTime: 1796566246,
		}
	}
	frames, err := EncodeFSListResponses(FSMessage{
		RequestID: "req-big",
		Path:      "/Users/alice/Downloads",
		Parent:    "/Users/alice",
		OK:        true,
	}, entries)
	if err != nil {
		t.Fatalf("EncodeFSListResponses: %v", err)
	}
	if len(frames) < 2 {
		t.Fatalf("expected >= 2 chunks for 800 entries, got %d", len(frames))
	}
	var asm FSListAssembler
	var merged []FSEntry
	done := false
	for i, frame := range frames {
		if len(frame) > MaxFSFrameBytes {
			t.Fatalf("chunk %d size %d exceeds MaxFSFrameBytes (%d)", i, len(frame), MaxFSFrameBytes)
		}
		msg, err := DecodeFSMessage(frame)
		if err != nil {
			t.Fatalf("DecodeFSMessage chunk %d: %v", i, err)
		}
		var ok bool
		merged, ok = asm.Add(msg)
		if i < len(frames)-1 && ok {
			t.Fatalf("assembler completed early at chunk %d", i)
		}
		done = ok
	}
	if !done || len(merged) != len(entries) {
		t.Fatalf("assembled done=%v count=%d, want true/%d", done, len(merged), len(entries))
	}
	if merged[0].Name != entries[0].Name || merged[799].Name != entries[799].Name {
		t.Fatalf("assembled ordering mismatch: first=%q last=%q", merged[0].Name, merged[799].Name)
	}
}

func TestBuildBreadcrumbsWindowsAndPOSIX(t *testing.T) {
	win := BuildBreadcrumbs(`E:\Desktop\project_assets`, `\`)
	wantWin := []FSBreadcrumb{
		{Label: "All", Path: ""},
		{Label: "E:", Path: `E:\`},
		{Label: "Desktop", Path: `E:\Desktop`},
		{Label: "project_assets", Path: `E:\Desktop\project_assets`},
	}
	if len(win) != len(wantWin) {
		t.Fatalf("win crumbs = %+v, want %+v", win, wantWin)
	}
	for i := range wantWin {
		if win[i] != wantWin[i] {
			t.Fatalf("win[%d] = %+v, want %+v", i, win[i], wantWin[i])
		}
	}

	posix := BuildBreadcrumbs("/Users/alice/Desktop", "/")
	wantPosix := []FSBreadcrumb{
		{Label: "All", Path: ""},
		{Label: "Users", Path: "/Users"},
		{Label: "alice", Path: "/Users/alice"},
		{Label: "Desktop", Path: "/Users/alice/Desktop"},
	}
	if len(posix) != len(wantPosix) {
		t.Fatalf("posix crumbs = %+v, want %+v", posix, wantPosix)
	}
	for i := range wantPosix {
		if posix[i] != wantPosix[i] {
			t.Fatalf("posix[%d] = %+v, want %+v", i, posix[i], wantPosix[i])
		}
	}
}

func TestLocalFSCRUDProtectionAndRecursiveCollect(t *testing.T) {
	root := t.TempDir()
	// MakeDir + Rename + ListDir (dirs sorted before files) + Delete
	created, err := MakeDir(root, "docs")
	if err != nil {
		t.Fatalf("MakeDir: %v", err)
	}
	if !created.IsDir || created.Name != "docs" {
		t.Fatalf("created entry = %+v", created)
	}
	if err := os.WriteFile(filepath.Join(root, "alpha.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	renamed, err := RenamePath(created.Path, "notes")
	if err != nil {
		t.Fatalf("RenamePath: %v", err)
	}
	if filepath.Base(renamed) != "notes" {
		t.Fatalf("renamed = %q", renamed)
	}
	// Duplicate sibling rename must fail without clobbering.
	if _, err := RenamePath(renamed, "alpha.txt"); err == nil {
		t.Fatal("expected collision error renaming over existing alpha.txt")
	}

	resolved, _, entries, err := ListDir(root, root, root)
	if err != nil {
		t.Fatalf("ListDir: %v", err)
	}
	if resolved != filepath.Clean(root) || len(entries) != 2 {
		t.Fatalf("ListDir = (%q, %+v)", resolved, entries)
	}
	if !entries[0].IsDir || entries[0].Name != "notes" || entries[1].IsDir || entries[1].Name != "alpha.txt" {
		t.Fatalf("dirs-first sort violated: %+v", entries)
	}

	// Protected root / home deletion must fail closed.
	if err := DeletePaths([]string{root}, root); err == nil {
		t.Fatal("expected DeletePaths to refuse deleting homeDir itself")
	}
	if err := DeletePaths([]string{"/"}, root); err == nil {
		t.Fatal("expected DeletePaths to refuse deleting /")
	}

	// Recursive CollectTransferItems captures nested files + empty dirs, skips symlinks.
	sub := filepath.Join(renamed, "sub")
	emptySub := filepath.Join(renamed, "empty_dir")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(emptySub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "deep.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	items, total, err := CollectTransferItems([]string{renamed, filepath.Join(root, "alpha.txt")})
	if err != nil {
		t.Fatalf("CollectTransferItems: %v", err)
	}
	if total != int64(len("payload")+len("hello")) {
		t.Fatalf("total bytes = %d", total)
	}
	var rels []string
	for _, it := range items {
		rels = append(rels, fmt.Sprintf("%s(dir=%v)", it.RelPath, it.IsDir))
	}
	joined := strings.Join(rels, ",")
	for _, want := range []string{"notes/sub/deep.txt(dir=false)", "notes/empty_dir(dir=true)", "alpha.txt(dir=false)"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("CollectTransferItems missing %q in %s", want, joined)
		}
	}

	// DeletePaths removes created folder cleanly.
	if err := DeletePaths([]string{renamed}, root); err != nil {
		t.Fatalf("DeletePaths: %v", err)
	}
	if _, err := os.Stat(renamed); !os.IsNotExist(err) {
		t.Fatalf("expected %q to be deleted", renamed)
	}
}

func TestReceiverDestResolverAndRelPathSubdirCreation(t *testing.T) {
	srcDir := t.TempDir()
	defaultDir := t.TempDir()
	customDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "report.txt")
	if err := os.WriteFile(srcFile, []byte("dual-pane transfer payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Default controller Receiver ignores remote DestDir unless allowed/resolved.
	rxDefault, err := NewReceiver(defaultDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rxDefault.Close()

	var savedDefault string
	_, err = SendFileWithOptions(nil, srcFile, func(frame []byte) error {
		ev, herr := rxDefault.Handle(frame)
		if herr != nil {
			return herr
		}
		if ev.Type == "complete" {
			savedDefault = ev.Path
		}
		return nil
	}, nil, nil, SendOptions{
		DestDir:    customDir,
		RelPath:    "nested/report.txt",
		TransferID: "xfer-1",
	})
	if err != nil {
		t.Fatalf("SendFileWithOptions default rx: %v", err)
	}
	if !strings.HasPrefix(savedDefault, filepath.Join(defaultDir, "nested")) {
		t.Fatalf("receiver without allowDestDir/resolver wrote outside baseDir: %q", savedDefault)
	}

	// 2. Receiver with SetDestResolver saves directly into approved directory + RelPath.
	rxCustom, err := NewReceiver(defaultDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rxCustom.Close()
	rxCustom.SetDestResolver(func(m Manifest) (string, error) {
		if m.TransferID == "xfer-2" {
			return customDir, nil
		}
		return "", nil
	})
	var savedCustom string
	_, err = SendFileWithOptions(nil, srcFile, func(frame []byte) error {
		ev, herr := rxCustom.Handle(frame)
		if herr != nil {
			return herr
		}
		if ev.Type == "complete" {
			savedCustom = ev.Path
		}
		return nil
	}, nil, nil, SendOptions{
		RelPath:    "folderA/subB/report.txt",
		TransferID: "xfer-2",
	})
	if err != nil {
		t.Fatalf("SendFileWithOptions custom rx: %v", err)
	}
	wantPath := filepath.Join(customDir, "folderA", "subB", "report.txt")
	if savedCustom != wantPath {
		t.Fatalf("savedCustom = %q, want %q", savedCustom, wantPath)
	}
	data, err := os.ReadFile(savedCustom)
	if err != nil || string(data) != "dual-pane transfer payload" {
		t.Fatalf("saved file content = %q, err=%v", string(data), err)
	}
}

func TestValidateAbsoluteHostPathForOSAndRenameProtection(t *testing.T) {
	badWin := []string{
		"",
		"relative\\path",
		"C:relative.txt",
		`\\server\share\file.txt`,
		`\\.\PhysicalDrive0`,
		`\\?\C:\Windows\System32`,
		`C:\Users\alice\doc.txt:hidden`,
		"C:\\Users\\alice\x00bad",
	}
	for _, p := range badWin {
		if _, err := ValidateAbsoluteHostPathForOS("windows", p); err == nil {
			t.Fatalf("ValidateAbsoluteHostPathForOS(windows, %q) succeeded, want error", p)
		}
	}
	for _, good := range []string{`C:\`, `C:\Users\alice\Documents`, `D:\Work\file.txt`} {
		if _, err := ValidateAbsoluteHostPathForOS("windows", good); err != nil {
			t.Fatalf("ValidateAbsoluteHostPathForOS(windows, %q) failed: %v", good, err)
		}
	}
	for _, badPosix := range []string{"", "rel/dir", "/tmp/a\x00b"} {
		if _, err := ValidateAbsoluteHostPathForOS("linux", badPosix); err == nil {
			t.Fatalf("ValidateAbsoluteHostPathForOS(linux, %q) succeeded, want error", badPosix)
		}
	}

	// RenamePathProtected refuses renaming homeDir and supports case-only renames.
	home := t.TempDir()
	if _, err := RenamePathProtected(home, "hijack", home); err == nil {
		t.Fatal("RenamePathProtected allowed renaming homeDir")
	}
	orig := filepath.Join(home, "readme.txt")
	if err := os.WriteFile(orig, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	renamed, err := RenamePathProtected(orig, "Readme.txt", home)
	if err != nil {
		t.Fatalf("case-only RenamePathProtected failed: %v", err)
	}
	if filepath.Base(renamed) != "Readme.txt" {
		t.Fatalf("renamed = %q, want Readme.txt", renamed)
	}
	if b, err := os.ReadFile(renamed); err != nil || string(b) != "hello" {
		t.Fatalf("renamed file read = %q, err=%v", string(b), err)
	}
}

func TestReceiverSymlinkSubdirRejectionAndCancelByTransferID(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	symSub := filepath.Join(base, "escape")
	if err := os.Symlink(outside, symSub); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	rx, err := NewReceiver(base)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()

	// 1. Symlink RelPath segment must fail closed.
	badManifest := Manifest{
		ID:         strings.Repeat("a", 32),
		Name:       "pwn.txt",
		Size:       4,
		SHA256:     strings.Repeat("0", 64),
		RelPath:    "escape/pwn.txt",
		TransferID: "dl-sym",
	}
	mf, err := EncodeManifest(badManifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rx.Handle(mf); err == nil {
		t.Fatal("expected symlink RelPath rejection")
	}

	// 2. CancelByTransferID cleans up active temp file & marks subsequent chunks ErrFileRejectedOrCanceled.
	cancelID := strings.Repeat("b", 32)
	okManifest := Manifest{
		ID:         cancelID,
		Name:       "big.bin",
		Size:       100,
		SHA256:     strings.Repeat("0", 64),
		TransferID: "dl-cancel-1",
	}
	mf2, err := EncodeManifest(okManifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rx.Handle(mf2); err != nil {
		t.Fatalf("start cancelable file: %v", err)
	}
	rx.CancelByTransferID("dl-cancel-1")
	cf, err := EncodeChunk(cancelID, 0, []byte("abcd"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rx.Handle(cf); !errors.Is(err, ErrFileRejectedOrCanceled) {
		t.Fatalf("post-cancel chunk err = %v, want ErrFileRejectedOrCanceled", err)
	}

	// 3. FSListAssembler rejects abusive ChunkCnt > 4096.
	var asm FSListAssembler
	if _, done := asm.Add(FSMessage{RequestID: "abuse", ChunkIdx: 0, ChunkCnt: 50000}); done {
		t.Fatal("assembler must reject oversized ChunkCnt")
	}
}

func TestResumableWireModelsRoundTripAndOmitempty(t *testing.T) {
	hello := FSMessage{
		Type:         FSMsgHello,
		OK:           true,
		Capabilities: []string{FSCapResumeV1, FSCapStreamingSHA256, FSCapLargeFiles},
	}
	rawHello, err := EncodeFSMessage(hello)
	if err != nil {
		t.Fatalf("EncodeFSMessage hello: %v", err)
	}
	decHello, err := DecodeFSMessage(rawHello)
	if err != nil {
		t.Fatalf("DecodeFSMessage hello: %v", err)
	}
	if len(decHello.Capabilities) != 3 || decHello.Capabilities[0] != FSCapResumeV1 {
		t.Fatalf("decoded capabilities = %v, want %v", decHello.Capabilities, hello.Capabilities)
	}

	// Legacy hello without capabilities must decode cleanly.
	legacyHello, err := DecodeFSMessage([]byte(`{"type":"hello","ok":true}`))
	if err != nil {
		t.Fatalf("DecodeFSMessage legacy hello: %v", err)
	}
	if len(legacyHello.Capabilities) != 0 {
		t.Fatalf("legacy hello capabilities = %v, want empty", legacyHello.Capabilities)
	}

	query := FSMessage{
		Type:        FSMsgResumeQuery,
		RequestID:   "rq-1",
		TransferID:  "tx-1",
		Name:        "archive.iso",
		RelPath:     "iso/archive.iso",
		DestDir:     "/tmp/dest",
		FileSize:    int64(5) << 30,
		Fingerprint: "dp-fp-v1:0123456789abcdef",
		ResumeKey:   "abcdef0123456789abcdef0123456789",
	}
	rawQuery, err := EncodeFSMessage(query)
	if err != nil {
		t.Fatalf("EncodeFSMessage resume_query: %v", err)
	}
	decQuery, err := DecodeFSMessage(rawQuery)
	if err != nil {
		t.Fatalf("DecodeFSMessage resume_query: %v", err)
	}
	if decQuery.Type != FSMsgResumeQuery || decQuery.FileSize != query.FileSize || decQuery.Fingerprint != query.Fingerprint || decQuery.ResumeKey != query.ResumeKey || decQuery.DestDir != query.DestDir || decQuery.RelPath != query.RelPath {
		t.Fatalf("decoded resume_query mismatch: %+v", decQuery)
	}

	ack := FSMessage{
		Type:         FSMsgResumeAck,
		RequestID:    "rq-1",
		OK:           true,
		ResumeKey:    query.ResumeKey,
		ResumeOffset: int64(4) << 20,
		TailSHA256:   strings.Repeat("b", 64),
	}
	rawAck, err := EncodeFSMessage(ack)
	if err != nil {
		t.Fatalf("EncodeFSMessage resume_ack: %v", err)
	}
	decAck, err := DecodeFSMessage(rawAck)
	if err != nil {
		t.Fatalf("DecodeFSMessage resume_ack: %v", err)
	}
	if decAck.ResumeOffset != ack.ResumeOffset || decAck.TailSHA256 != ack.TailSHA256 || !decAck.OK {
		t.Fatalf("decoded resume_ack mismatch: %+v", decAck)
	}

	// Streaming Manifest omits empty SHA256 and round-trips resume metadata.
	mFrame, err := EncodeManifest(Manifest{
		ID:          strings.Repeat("c", 32),
		Name:        "video.mkv",
		Size:        int64(4) << 30,
		Offset:      int64(8) << 20,
		ResumeKey:   query.ResumeKey,
		Fingerprint: query.Fingerprint,
	})
	if err != nil {
		t.Fatalf("EncodeManifest: %v", err)
	}
	if strings.Contains(string(mFrame[1:]), `"sha256"`) {
		t.Fatalf("streaming manifest should omit empty sha256: %s", string(mFrame[1:]))
	}
	typ, decM, _, _, _, _, _, err := Decode(mFrame)
	if err != nil || typ != "manifest" {
		t.Fatalf("Decode manifest: typ=%q err=%v", typ, err)
	}
	if decM.SHA256 != "" || decM.Offset != int64(8)<<20 || decM.ResumeKey != query.ResumeKey || decM.Fingerprint != query.Fingerprint {
		t.Fatalf("decoded manifest mismatch: %+v", decM)
	}

	// Complete supports both SHA256 / RangeSHA256 and legacy minimal {"id":...}.
	cFrame, err := EncodeComplete(Complete{
		ID:          strings.Repeat("c", 32),
		SHA256:      strings.Repeat("1", 64),
		RangeSHA256: strings.Repeat("2", 64),
	})
	if err != nil {
		t.Fatalf("EncodeComplete: %v", err)
	}
	typ, _, decC, _, _, _, _, err := Decode(cFrame)
	if err != nil || typ != "complete" || decC.SHA256 != strings.Repeat("1", 64) || decC.RangeSHA256 != strings.Repeat("2", 64) {
		t.Fatalf("Decode complete mismatch: typ=%q comp=%+v err=%v", typ, decC, err)
	}
	legacyCFrame := append([]byte{frameComplete}, []byte(`{"id":"`+strings.Repeat("d", 32)+`"}`)...)
	typ, _, decLegacyC, _, _, _, _, err := Decode(legacyCFrame)
	if err != nil || typ != "complete" || decLegacyC.SHA256 != "" || decLegacyC.RangeSHA256 != "" {
		t.Fatalf("Decode legacy complete mismatch: typ=%q comp=%+v err=%v", typ, decLegacyC, err)
	}
}
