package lanshare

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func directHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
	}
}

func TestRankLANAddressesPrefersPhysicalPrivateIPv4(t *testing.T) {
	ranked := RankLANAddresses([]LANAddress{
		{IP: "127.0.0.1", InterfaceName: "lo"},
		{IP: "169.254.10.2", InterfaceName: "Wi-Fi"},
		{IP: "172.24.0.1", InterfaceName: "vEthernet (WSL)", Virtual: true},
		{IP: "100.80.1.5", InterfaceName: "tailscale0", Virtual: true},
		{IP: "10.0.0.12", InterfaceName: "Ethernet"},
		{IP: "192.168.1.42", InterfaceName: "Wi-Fi"},
		{IP: "192.168.1.42", InterfaceName: "Wi-Fi-dup"},
	})
	if len(ranked) != 4 {
		t.Fatalf("ranked count = %d, want 4 (%+v)", len(ranked), ranked)
	}
	if ranked[0].IP != "192.168.1.42" || ranked[1].IP != "10.0.0.12" {
		t.Fatalf("expected physical private IPv4 first, got %+v", ranked)
	}
}

func TestServerLifecycleTokenRotationAndQRBudget(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer()
	snap, err := srv.Start(Config{
		Dir:           dir,
		DeviceName:    "Test-Desktop",
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
		TTL:           5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Stop() }()

	if !snap.Running || snap.Port == 0 || snap.Token == "" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if len(snap.URL) > 106 {
		t.Fatalf("URL %q length %d exceeds 106-byte QR V5 budget", snap.URL, len(snap.URL))
	}

	client := directHTTPClient()
	drainClose := func(r *http.Response) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	}
	// Valid token returns 200 on /api/info
	resp, err := client.Get(snap.URL + "/api/info")
	if err != nil {
		t.Fatalf("GET /api/info: %v", err)
	}
	drainClose(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/info status = %d, want 200", resp.StatusCode)
	}

	// Wrong token returns 401
	badURL := strings.Replace(snap.URL, snap.Token, "wrong-token-0000000000", 1) + "/api/info"
	resp, err = client.Get(badURL)
	if err != nil {
		t.Fatalf("GET bad token: %v", err)
	}
	drainClose(resp)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token status = %d, want 401", resp.StatusCode)
	}

	// RotateToken invalidates old URL immediately
	oldURL := snap.URL
	rotated, err := srv.RotateToken()
	if err != nil {
		t.Fatalf("RotateToken: %v", err)
	}
	if rotated.Token == snap.Token {
		t.Fatalf("RotateToken did not change token")
	}
	resp, err = client.Get(oldURL + "/api/info")
	if err != nil {
		t.Fatalf("GET old URL after rotate: %v", err)
	}
	drainClose(resp)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old token after rotate status = %d, want 401", resp.StatusCode)
	}
	resp, err = client.Get(rotated.URL + "/api/info")
	if err != nil {
		t.Fatalf("GET rotated URL: %v", err)
	}
	drainClose(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rotated token status = %d, want 200", resp.StatusCode)
	}

	// Stop is idempotent
	if err := srv.Stop(); err != nil {
		t.Fatalf("first Stop: %v", err)
	}
	if err := srv.Stop(); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

func TestServerUploadDownloadRangeSecurityAndPermissions(t *testing.T) {
	dir := t.TempDir()
	// Pre-create a regular file, a hidden file, and a subdirectory.
	seedPayload := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz")
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), seedPayload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	srv := NewServer()
	snap, err := srv.Start(Config{
		Dir:           dir,
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
		MaxFileSize:   1024, // 1 KiB cap for fast overflow test
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Stop() }()

	client := directHTTPClient()

	// 1. List excludes hidden files and subdirectories.
	resp, err := client.Get(snap.URL + "/api/files")
	if err != nil {
		t.Fatal(err)
	}
	var listResp struct {
		Files []fileItemJSON `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listResp); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(listResp.Files) != 1 || listResp.Files[0].Name != "existing.txt" {
		t.Fatalf("unexpected file list: %+v", listResp.Files)
	}

	// 2. Range download returns 206 Partial Content with exact slice.
	req, _ := http.NewRequest(http.MethodGet, snap.URL+"/api/files/existing.txt", nil)
	req.Header.Set("Range", "bytes=10-19")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	partial, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(partial) != "ABCDEFGHIJ" {
		t.Fatalf("range download status=%d body=%q, want 206 ABCDEFGHIJ", resp.StatusCode, string(partial))
	}

	// 3. Reject hidden/reserved/traversal download names.
	for _, bad := range []string{".hidden", "CON"} {
		resp, err = client.Get(snap.URL + "/api/files/" + bad)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("download %q status = %d, want 400", bad, resp.StatusCode)
		}
	}

	// 4. Multipart upload saves with SHA-256 and deduplicates colliding filename.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	w1, _ := mw.CreateFormFile("file", "existing.txt")
	uploadBytes := []byte("hello from phone browser")
	_, _ = w1.Write(uploadBytes)
	_ = mw.Close()

	resp, err = client.Post(snap.URL+"/api/upload", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	var upResp struct {
		Files []uploadedItemJSON `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&upResp); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || len(upResp.Files) != 1 {
		t.Fatalf("multipart upload status=%d resp=%+v", resp.StatusCode, upResp)
	}
	if upResp.Files[0].Name != "existing (2).txt" {
		t.Fatalf("collision rename = %q, want \"existing (2).txt\"", upResp.Files[0].Name)
	}
	wantSum := sha256.Sum256(uploadBytes)
	if upResp.Files[0].SHA256 != hex.EncodeToString(wantSum[:]) {
		t.Fatalf("sha256 mismatch: got %q", upResp.Files[0].SHA256)
	}

	// 5. Oversized upload is rejected with 413 and leaves no stray .part temp files.
	oversized := bytes.Repeat([]byte("Z"), 2048)
	req, _ = http.NewRequest(http.MethodPost, snap.URL+"/api/upload", bytes.NewReader(oversized))
	req.Header.Set("X-File-Name", "too-big.bin")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload status = %d, want 413", resp.StatusCode)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), uploadTempPrefix) {
			t.Fatalf("stray temp upload file left behind: %s", e.Name())
		}
	}

	// 6. Permission toggles enforce 403 immediately.
	srv.SetPermissions(false, false)
	resp, err = client.Get(snap.URL + "/api/files")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("download disabled status = %d, want 403", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPost, snap.URL+"/api/upload", strings.NewReader("abc"))
	req.Header.Set("X-File-Name", "blocked.txt")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("upload disabled status = %d, want 403", resp.StatusCode)
	}

	// 7. RecentEvents recorded the upload.
	afterSnap := srv.Snapshot()
	if len(afterSnap.RecentEvents) == 0 || afterSnap.RecentEvents[0].Direction != "upload" {
		t.Fatalf("expected upload event in snapshot, got %+v", afterSnap.RecentEvents)
	}
}

type fakeTimer struct {
	mu      sync.Mutex
	fn      func()
	stopped bool
}

func (ft *fakeTimer) Stop() bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	wasActive := !ft.stopped
	ft.stopped = true
	return wasActive
}

func (ft *fakeTimer) fire() {
	ft.mu.Lock()
	fn := ft.fn
	ft.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func TestServerAutoExpiresAfterTTLAndGenerationGuardsStaleTimers(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var timersMu sync.Mutex
	var timers []*fakeTimer

	srv := NewServer()
	srv.nowFunc = func() time.Time { return now }
	srv.afterFunc = func(_ time.Duration, fn func()) timerHandle {
		ft := &fakeTimer{fn: fn}
		timersMu.Lock()
		timers = append(timers, ft)
		timersMu.Unlock()
		return ft
	}

	snap, err := srv.Start(Config{
		Dir:           t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
		TTL:           30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	// Extend TTL adds cumulatively (30m -> 60m) and schedules a new generation timer;
	// firing the stale first timer must NOT stop the server.
	ext1, err := srv.ExtendTTL(30 * time.Minute)
	if err != nil {
		t.Fatalf("ExtendTTL #1: %v", err)
	}
	if !ext1.ExpiresAt.Equal(now.Add(60 * time.Minute)) {
		t.Fatalf("ExtendTTL #1 ExpiresAt = %v, want %v (cumulative 60m)", ext1.ExpiresAt, now.Add(60*time.Minute))
	}
	// Repeated extensions clamp strictly at now + MaxTTL (4h).
	var extMax Snapshot
	for i := 0; i < 10; i++ {
		extMax, err = srv.ExtendTTL(30 * time.Minute)
		if err != nil {
			t.Fatalf("ExtendTTL #%d: %v", i+2, err)
		}
	}
	if !extMax.ExpiresAt.Equal(now.Add(MaxTTL)) {
		t.Fatalf("clamped ExpiresAt = %v, want %v (MaxTTL)", extMax.ExpiresAt, now.Add(MaxTTL))
	}
	timersMu.Lock()
	if len(timers) < 2 {
		timersMu.Unlock()
		t.Fatalf("expected >= 2 scheduled timers, got %d", len(timers))
	}
	staleTimer := timers[0]
	liveTimer := timers[len(timers)-1]
	timersMu.Unlock()

	staleTimer.fire()
	if !srv.Snapshot().Running {
		t.Fatalf("stale pre-ExtendTTL timer stopped running server (url=%s)", snap.URL)
	}

	// Advancing virtual clock past ExpiresAt rejects token before timer fires.
	now = extMax.ExpiresAt.Add(time.Second)
	if srv.verifyToken(snap.Token) {
		t.Fatal("expected verifyToken to reject expired token before timer fires")
	}

	// Firing the current generation timer stops the server deterministically without wall-clock sleeps.
	liveTimer.fire()
	if srv.Snapshot().Running {
		t.Fatalf("current generation expiry timer did not stop server (url=%s)", snap.URL)
	}
	if _, err := srv.RotateToken(); err == nil {
		t.Fatal("expected RotateToken to error when stopped")
	}
	if _, err := srv.ExtendTTL(DefaultTTL); err == nil {
		t.Fatal("expected ExtendTTL to error when stopped")
	}
}

func TestOnChangeCallingStopDoesNotDeadlock(t *testing.T) {
	srv := NewServer()
	done := make(chan struct{})
	var called atomic.Bool
	_, err := srv.Start(Config{
		Dir:        t.TempDir(),
		ListenAddr: "127.0.0.1:0",
		OnChange: func(snap Snapshot) {
			if snap.Running && called.CompareAndSwap(false, true) {
				_ = srv.Stop()
				close(done)
			}
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("OnChange calling Stop deadlocked under opMu")
	}
	if srv.Snapshot().Running {
		t.Fatal("expected server stopped after OnChange called Stop")
	}
}

func TestDownloadSafetyHEADSkippingRateLimitRecoveryAndIPValidation(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "doc.txt"), []byte("hello-doc"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkCreated := os.Symlink(outsideFile, filepath.Join(dir, "escape.txt")) == nil

	// Non-mutating validation preserves POSIX colon filenames while rejecting traversal & DOS stems.
	if !isValidDownloadFileName("backup-2026:10:30.tar.gz") {
		t.Fatal("expected POSIX colon filename to be valid for download without mutation")
	}
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, ".hidden", "CON", "NUL.txt", "bad\x00name"} {
		if isValidDownloadFileName(bad) {
			t.Fatalf("expected invalid download name %q to be rejected", bad)
		}
	}

	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	srv := NewServer()
	srv.nowFunc = func() time.Time { return now }
	snap, err := srv.Start(Config{
		Dir:           dir,
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
		Addresses: []LANAddress{
			{IP: "127.0.0.1", InterfaceName: "lo"},
			{IP: "192.168.1.42", InterfaceName: "Wi-Fi"},
		},
		SelectedIP: "127.0.0.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	// SelectIP ignores invalid or unlisted IPs and accepts listed ones.
	afterBadIP := srv.SelectIP("not-an-ip;rm")
	if afterBadIP.SelectedIP != "127.0.0.1" {
		t.Fatalf("invalid SelectIP mutated selectedIP to %q", afterBadIP.SelectedIP)
	}
	afterUnlisted := srv.SelectIP("10.99.99.99")
	if afterUnlisted.SelectedIP != "127.0.0.1" {
		t.Fatalf("unlisted SelectIP mutated selectedIP to %q", afterUnlisted.SelectedIP)
	}
	// IPv6 URL formatting uses net.JoinHostPort brackets.
	srv.mu.Lock()
	srv.selectedIP = "::1"
	ipv6URL := srv.snapshotLocked().URL
	srv.selectedIP = "127.0.0.1"
	srv.mu.Unlock()
	if !strings.HasPrefix(ipv6URL, "http://[::1]:") {
		t.Fatalf("expected bracketed IPv6 URL, got %q", ipv6URL)
	}

	client := directHTTPClient()

	// HEAD does not record a download event.
	headResp, err := client.Head(snap.URL + "/api/files/doc.txt")
	if err != nil {
		t.Fatal(err)
	}
	headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", headResp.StatusCode)
	}
	if len(srv.Snapshot().RecentEvents) != 0 {
		t.Fatalf("HEAD request recorded download event: %+v", srv.Snapshot().RecentEvents)
	}

	// Symlink escape returns 404 when symlinks can be created on the host.
	if symlinkCreated {
		escResp, err := client.Get(snap.URL + "/api/files/escape.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, escResp.Body)
		escResp.Body.Close()
		if escResp.StatusCode != http.StatusNotFound {
			t.Fatalf("symlink escape download status = %d, want 404", escResp.StatusCode)
		}
	}

	// Declared Content-Length pre-check returns 507 without creating any temp file.
	srv.availableDisk = func(string) (int64, error) { return freeSpaceHeadroom + 512, nil }
	reqFull, _ := http.NewRequest(http.MethodPost, snap.URL+"/api/upload?name=precheck.bin", bytes.NewReader(bytes.Repeat([]byte("X"), 2048)))
	reqFull.Header.Set("Content-Type", "application/octet-stream")
	respFull, err := client.Do(reqFull)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, respFull.Body)
	respFull.Body.Close()
	if respFull.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("declaredSize pre-check status = %d, want 507", respFull.StatusCode)
	}

	// HTTP 429 rate-limit lockout after maxAuthFailures and recovery after virtual clock window.
	badURL := strings.Replace(snap.URL, snap.Token, "bad-token-000000000000", 1) + "/api/info"
	for i := 0; i < maxAuthFailures; i++ {
		r, err := client.Get(badURL)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, r.StatusCode)
		}
	}
	r429, err := client.Get(badURL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, r429.Body)
	r429.Body.Close()
	if r429.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("post-limit status = %d, want 429", r429.StatusCode)
	}
	now = now.Add(authFailureWindow + time.Second)
	rRec, err := client.Get(snap.URL + "/api/info")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, rRec.Body)
	rRec.Body.Close()
	if rRec.StatusCode != http.StatusOK {
		t.Fatalf("post-window recovery status = %d, want 200", rRec.StatusCode)
	}
}

func TestServerConcurrentSameFilenameUploadsDoNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer()
	snap, err := srv.Start(Config{
		Dir:           dir,
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	const workers = 4
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	savedNames := make([]string, workers)
	wantPayloads := make(map[string]bool, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		payload := fmt.Sprintf("unique-phone-photo-payload-%d-0123456789", i)
		wantPayloads[payload] = true
		wg.Add(1)
		go func(idx int, body string) {
			defer wg.Done()
			<-startGate
			client := directHTTPClient()
			req, _ := http.NewRequest(http.MethodPost, snap.URL+"/api/upload?name=IMG_0001.JPG", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/octet-stream")
			resp, err := client.Do(req)
			if err != nil {
				errs[idx] = err
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				raw, _ := io.ReadAll(resp.Body)
				errs[idx] = fmt.Errorf("status=%d body=%s", resp.StatusCode, string(raw))
				return
			}
			var out struct {
				Files []uploadedItemJSON `json:"files"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				errs[idx] = err
				return
			}
			if len(out.Files) != 1 {
				errs[idx] = fmt.Errorf("unexpected files count: %+v", out.Files)
				return
			}
			savedNames[idx] = out.Files[0].Name
		}(i, payload)
	}
	close(startGate)
	wg.Wait()

	seenNames := make(map[string]bool, workers)
	seenPayloads := make(map[string]bool, workers)
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d failed: %v", i, errs[i])
		}
		if seenNames[savedNames[i]] {
			t.Fatalf("duplicate saved filename %q across concurrent uploads: %v", savedNames[i], savedNames)
		}
		seenNames[savedNames[i]] = true
		data, err := os.ReadFile(filepath.Join(dir, savedNames[i]))
		if err != nil {
			t.Fatalf("read saved file %q: %v", savedNames[i], err)
		}
		seenPayloads[string(data)] = true
	}
	for want := range wantPayloads {
		if !seenPayloads[want] {
			t.Fatalf("concurrent upload payload lost/overwritten: missing %q; savedNames=%v", want, savedNames)
		}
	}
}

func TestPickSelectedIPDropsStaleIPAfterNetworkChange(t *testing.T) {
	addrs := []LANAddress{
		{IP: "10.0.0.5", InterfaceName: "Wi-Fi"},
		{IP: "172.16.0.9", InterfaceName: "Ethernet"},
	}
	if got := pickSelectedIP("192.168.1.99", addrs, nil); got != "10.0.0.5" {
		t.Fatalf("stale preferred IP kept = %q, want fallback 10.0.0.5", got)
	}
	if got := pickSelectedIP("172.16.0.9", addrs, nil); got != "172.16.0.9" {
		t.Fatalf("valid preferred IP = %q, want 172.16.0.9", got)
	}
}

func TestAuthFailureBucketEvictsExpiredAndCapsSize(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	srv := NewServer()
	srv.nowFunc = func() time.Time { return now }

	for i := 0; i < maxTrackedFailIPs+50; i++ {
		srv.recordAuthFailure(fmt.Sprintf("10.0.%d.%d", i/256, i%256))
	}
	srv.failMu.Lock()
	size := len(srv.authFails)
	srv.failMu.Unlock()
	if size > maxTrackedFailIPs {
		t.Fatalf("authFails size = %d exceeds cap %d", size, maxTrackedFailIPs)
	}

	now = now.Add(authFailureWindow + time.Second)
	if !srv.allowAuthAttempt("10.0.0.0") {
		t.Fatal("expected expired auth failure bucket to allow attempt")
	}
	srv.clearAuthFailures()
	srv.failMu.Lock()
	cleared := len(srv.authFails)
	srv.failMu.Unlock()
	if cleared != 0 {
		t.Fatalf("expected authFails cleared, got %d", cleared)
	}
}

func TestStartSweepsCrashLeftoverPartFiles(t *testing.T) {
	dir := t.TempDir()
	stalePart := filepath.Join(dir, uploadTempPrefix+"crash123.part")
	userFile := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(stalePart, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv := NewServer()
	if _, err := srv.Start(Config{
		Dir:           dir,
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	if _, err := os.Stat(stalePart); !os.IsNotExist(err) {
		t.Fatalf("expected stale crash .part file removed on Start, stat err=%v", err)
	}
	if _, err := os.Stat(userFile); err != nil {
		t.Fatalf("expected regular user file preserved, stat err=%v", err)
	}
}

func TestUploadConcurrencyLimitAndStreamingDiskSpaceGuard(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer()

	// 1. Streaming disk space guard aborts with 507 when free space drops below headroom mid-stream.
	var diskCalls atomic.Int32
	srv.availableDisk = func(string) (int64, error) {
		if diskCalls.Add(1) == 1 {
			return freeSpaceHeadroom + (64 << 20), nil
		}
		return freeSpaceHeadroom - 1, nil
	}
	snap, err := srv.Start(Config{
		Dir:           dir,
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	// Stream slightly more than diskCheckInterval (16 MiB) with unknown Content-Length (-1) via io.Pipe.
	pr, pw := io.Pipe()
	go func() {
		chunk := bytes.Repeat([]byte("A"), 1<<20)
		for i := 0; i < 18; i++ {
			if _, wErr := pw.Write(chunk); wErr != nil {
				_ = pw.CloseWithError(wErr)
				return
			}
		}
		_ = pw.Close()
	}()
	client := directHTTPClient()
	req, _ := http.NewRequest(http.MethodPost, snap.URL+"/api/upload?name=stream-full.bin", pr)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("streaming disk guard request failed: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("mid-stream disk exhaustion status = %d, want 507", resp.StatusCode)
	}
	entries, _ := os.ReadDir(dir)
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), uploadTempPrefix) {
			t.Fatalf("stray temp .part left after 507 abort: %s", ent.Name())
		}
	}

	// 2. Upload concurrency semaphore returns 429 when all slots are occupied.
	for i := 0; i < maxConcurrentUploads; i++ {
		srv.uploadSem <- struct{}{}
	}
	defer func() {
		for i := 0; i < maxConcurrentUploads; i++ {
			<-srv.uploadSem
		}
	}()
	req2, _ := http.NewRequest(http.MethodPost, snap.URL+"/api/upload?name=blocked.bin", strings.NewReader("hi"))
	req2.Header.Set("Content-Type", "application/octet-stream")
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatalf("saturated upload request failed: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusTooManyRequests || resp2.Header.Get("Retry-After") == "" {
		t.Fatalf("saturated upload status=%d Retry-After=%q, want 429 with Retry-After", resp2.StatusCode, resp2.Header.Get("Retry-After"))
	}
}
