package lanshare

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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

func TestServerAutoExpiresAfterTTL(t *testing.T) {
	srv := NewServer()
	snap, err := srv.Start(Config{
		Dir:           t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
		TTL:           150 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !srv.Snapshot().Running {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("server did not auto-stop after TTL (url=%s)", snap.URL)
}
