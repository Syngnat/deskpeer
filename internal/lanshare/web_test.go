package lanshare

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestEmbeddedWebPageCSPAndUTF8StreamingUploadDownload(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer()
	snap, err := srv.Start(Config{
		Dir:           dir,
		DeviceName:    "My-Workstation",
		ListenAddr:    "127.0.0.1:0",
		AllowUpload:   true,
		AllowDownload: true,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Stop() }()

	client := directHTTPClient()

	// 1. Valid token serves embedded HTML with strict CSP and no leaked host directory path.
	for _, pageURL := range []string{snap.URL, snap.URL + "/"} {
		resp, err := client.Get(pageURL)
		if err != nil {
			t.Fatalf("GET %s: %v", pageURL, err)
		}
		htmlBytes, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", pageURL, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("Content-Type = %q, want text/html", ct)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
			t.Fatalf("missing strict CSP header: %q", csp)
		}
		html := string(htmlBytes)
		if !strings.Contains(html, "DeskPeer LAN Share") || !strings.Contains(html, "mediaInput") {
			t.Fatalf("embedded web HTML missing expected app controls")
		}
		if !strings.Contains(html, "updateTaskRow") || !strings.Contains(html, "application/octet-stream") || !strings.Contains(html, "markSessionExpired") {
			t.Fatalf("embedded web HTML missing in-place progress update, octet-stream header, or 401 expiry guard")
		}
		if strings.Contains(html, dir) {
			t.Fatalf("web HTML leaked host filesystem path %q", dir)
		}
	}

	// 2. Invalid token does not serve HTML.
	badURL := strings.Replace(snap.URL, snap.Token, "invalid-token-00000000", 1)
	resp, err := client.Get(badURL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token web page status = %d, want 401", resp.StatusCode)
	}

	// 3. Browser-style UTF-8 raw streaming upload (?name=...) works for Chinese filenames.
	utf8Name := "测试照片_2026.jpg"
	payload := []byte("binary-jpeg-payload-from-mobile-browser-0123456789")
	uploadURL := snap.URL + "/api/upload?name=" + url.QueryEscape(utf8Name)
	req, err := http.NewRequest(http.MethodPost, uploadURL, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("POST UTF-8 upload: %v", err)
	}
	var upResp struct {
		Files []uploadedItemJSON `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&upResp); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || len(upResp.Files) != 1 || upResp.Files[0].Name != utf8Name {
		t.Fatalf("UTF-8 upload status=%d resp=%+v", resp.StatusCode, upResp)
	}

	// 4. Uploaded UTF-8 file appears in /api/files and downloads byte-exact.
	resp, err = client.Get(snap.URL + "/api/files/" + url.PathEscape(utf8Name))
	if err != nil {
		t.Fatalf("GET UTF-8 download: %v", err)
	}
	gotBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("UTF-8 download status=%d len=%d, want 200 len=%d", resp.StatusCode, len(gotBytes), len(payload))
	}
}
