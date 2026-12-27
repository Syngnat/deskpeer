package updatecache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func parseTestRangeHeader(hdr string, total int) (start, end int, ok bool) {
	if !strings.HasPrefix(hdr, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(hdr, "bytes=")
	sStr, eStr, found := strings.Cut(spec, "-")
	if !found {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(sStr, "%d", &start); err != nil {
		return 0, 0, false
	}
	if eStr == "" {
		end = total - 1
	} else if _, err := fmt.Sscanf(eStr, "%d", &end); err != nil {
		return 0, 0, false
	}
	if start < 0 || end < start || start >= total {
		return 0, 0, false
	}
	if end >= total {
		end = total - 1
	}
	return start, end, true
}

func TestParallelDownloadReassemblesExactPayloadAndBeatsSingleStream(t *testing.T) {
	payload := deterministicPayload(512 * 1024)
	wantSum := sha256.Sum256(payload)
	const etag = `"parallel-v1"`

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	// Simulate per-TCP-flow bandwidth throttling (~1 MiB/s per connection: 16ms per 16 KiB).
	writeThrottled := func(w http.ResponseWriter, ctx context.Context, data []byte) {
		const step = 16 * 1024
		for off := 0; off < len(data); off += step {
			if ctx.Err() != nil {
				return
			}
			end := off + step
			if end > len(data) {
				end = len(data)
			}
			if _, err := w.Write(data[off:end]); err != nil {
				return
			}
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(14 * time.Millisecond):
			}
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}

		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", etag)
		if rng := r.Header.Get("Range"); rng != "" {
			start, end, ok := parseTestRangeHeader(rng, len(payload))
			if !ok {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			slice := payload[start : end+1]
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(slice)))
			w.WriteHeader(http.StatusPartialContent)
			writeThrottled(w, r.Context(), slice)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		w.WriteHeader(http.StatusOK)
		writeThrottled(w, r.Context(), payload)
	}))
	defer srv.Close()

	// Baseline: single-stream (Concurrency: 1).
	singleSrc := NewResumableSource(Options{
		CacheDir:    filepath.Join(t.TempDir(), "single"),
		Client:      srv.Client(),
		Concurrency: 1,
	})
	t0 := time.Now()
	rcSingle, err := singleSrc.Open(context.Background(), srv.URL+"/pkg.tar.gz")
	if err != nil {
		t.Fatalf("single Open: %v", err)
	}
	gotSingle, err := io.ReadAll(rcSingle)
	_ = rcSingle.Close()
	singleDur := time.Since(t0)
	if err != nil || !bytes.Equal(gotSingle, payload) {
		t.Fatalf("single download mismatch: err=%v len=%d", err, len(gotSingle))
	}

	// Optimized: 6-way parallel multi-range.
	maxInFlight.Store(0)
	var progressCallbacks atomic.Int32
	parSrc := NewResumableSource(Options{
		CacheDir:          filepath.Join(t.TempDir(), "parallel"),
		Client:            srv.Client(),
		Concurrency:       6,
		ParallelThreshold: 128 * 1024,
		ChunkSize:         64 * 1024,
		OnProgress: func(downloaded, total int64) {
			if downloaded > 0 && total == int64(len(payload)) {
				progressCallbacks.Add(1)
			}
		},
	})
	t1 := time.Now()
	rcPar, err := parSrc.Open(context.Background(), srv.URL+"/pkg.tar.gz")
	if err != nil {
		t.Fatalf("parallel Open: %v", err)
	}
	gotPar, err := io.ReadAll(rcPar)
	_ = rcPar.Close()
	parDur := time.Since(t1)
	if err != nil {
		t.Fatalf("parallel ReadAll: %v", err)
	}
	if sha256.Sum256(gotPar) != wantSum {
		t.Fatalf("parallel SHA-256 mismatch (len=%d want=%d)", len(gotPar), len(payload))
	}
	if maxInFlight.Load() < 3 {
		t.Fatalf("expected >= 3 concurrent range connections, got %d", maxInFlight.Load())
	}
	if progressCallbacks.Load() < 1 {
		t.Fatal("expected OnProgress callbacks during parallel download")
	}
	t.Logf("throughput comparison (512 KiB throttled): single=%v parallel=%v speedup=%.2fx maxInFlight=%d",
		singleDur, parDur, float64(singleDur)/float64(parDur), maxInFlight.Load())
	if parDur*3 > singleDur*2 {
		t.Fatalf("parallel (%v) was not at least 1.5x faster than single (%v)", parDur, singleDur)
	}
}

func TestParallelDownloadPersistsSegmentsAndResumesOnlyMissing(t *testing.T) {
	payload := deterministicPayload(384 * 1024)
	wantSum := sha256.Sum256(payload)
	const etag = `"seg-resume-v1"`

	var failMiddle atomic.Bool
	failMiddle.Store(true)
	var resumeMu sync.Mutex
	resumeUnique := make([]bool, len(payload))
	middle502Hit := make(chan struct{})
	var hitOnce sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", etag)
		rng := r.Header.Get("Range")
		if rng == "" {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
			// Flush chunk 0 so Worker 0 persists progress, then wait until a Range worker
			// hits the injected 502 (or request is canceled) so loopback scheduling never
			// lets Worker 0 consume the entire 200 stream before Range workers start.
			_, _ = w.Write(payload[:64*1024])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			select {
			case <-middle502Hit:
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
			}
			_, _ = w.Write(payload[64*1024:])
			return
		}
		start, end, ok := parseTestRangeHeader(rng, len(payload))
		if !ok {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		// Force failure on a middle chunk during phase 1 while letting other chunks finish.
		if failMiddle.Load() && start >= 128*1024 && start < 256*1024 {
			hitOnce.Do(func() { close(middle502Hit) })
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if !failMiddle.Load() {
			resumeMu.Lock()
			for i := start; i <= end; i++ {
				resumeUnique[i] = true
			}
			resumeMu.Unlock()
		}
		slice := payload[start : end+1]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(slice)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(slice)
	}))
	defer srv.Close()

	cacheDir := filepath.Join(t.TempDir(), "updates")
	src := NewResumableSource(Options{
		CacheDir:          cacheDir,
		Client:            srv.Client(),
		Concurrency:       4,
		ParallelThreshold: 128 * 1024,
		ChunkSize:         64 * 1024,
		DisableAutoRetry:  true,
	})

	rawURL := srv.URL + "/deskpeer-seg.tar.gz"
	rc1, err := src.Open(context.Background(), rawURL)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}
	_, readErr := io.ReadAll(rc1)
	_ = rc1.Close()
	if readErr == nil {
		t.Fatal("expected error when middle chunk returned 502 with DisableAutoRetry")
	}
	var dlErr *DownloadError
	if !errors.As(readErr, &dlErr) {
		t.Fatalf("expected *DownloadError, got %T (%v)", readErr, readErr)
	}

	// Verify segmented metadata persisted completed ranges.
	metaPath := filepath.Join(cacheDir, cacheKey(rawURL)+".meta.json")
	meta, err := readMeta(metaPath)
	if err != nil {
		t.Fatalf("readMeta after partial failure: %v", err)
	}
	if !meta.Segmented || completedBytes(meta.CompletedRanges) == 0 || completedBytes(meta.CompletedRanges) >= int64(len(payload)) {
		t.Fatalf("unexpected persisted segmented meta: %+v", meta)
	}

	// Phase 2: server healthy; Open must resume ONLY missing ranges.
	failMiddle.Store(false)
	rc2, err := src.Open(context.Background(), rawURL)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	got, err := io.ReadAll(rc2)
	_ = rc2.Close()
	if err != nil {
		t.Fatalf("second ReadAll failed: %v", err)
	}
	if sha256.Sum256(got) != wantSum {
		t.Fatal("SHA-256 mismatch after segmented resume")
	}
	if src.ActiveResumedBytes() <= 0 {
		t.Fatalf("expected ActiveResumedBytes() > 0, got %d", src.ActiveResumedBytes())
	}
	resumeMu.Lock()
	uniqueServed := 0
	for _, seen := range resumeUnique {
		if seen {
			uniqueServed++
		}
	}
	resumeMu.Unlock()
	if uniqueServed >= len(payload) {
		t.Fatalf("segmented resume covered full payload (%d >= %d)", uniqueServed, len(payload))
	}
}

func TestParallelDownloadReResolvesExpiredSignedCDNURL(t *testing.T) {
	payload := deterministicPayload(256 * 1024)
	wantSum := sha256.Sum256(payload)
	const etag = `"cdn-expire-v1"`

	var redirectVersion atomic.Int32
	var v1Hits atomic.Int32
	var v2Hits atomic.Int32
	cdnExpired := make(chan struct{})
	var expireOnce sync.Once

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release/download" {
			ver := redirectVersion.Add(1)
			target := "/cdn/v1"
			if ver >= 2 {
				target = "/cdn/v2"
			}
			http.Redirect(w, r, srv.URL+target, http.StatusFound)
			return
		}
		if r.URL.Path == "/cdn/v1" {
			if v1Hits.Add(1) >= 2 {
				// Simulate signed GitHub CDN URL expiring mid-download.
				expireOnce.Do(func() { close(cdnExpired) })
				w.WriteHeader(http.StatusForbidden)
				return
			}
		} else if r.URL.Path == "/cdn/v2" {
			v2Hits.Add(1)
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", etag)
		if rng := r.Header.Get("Range"); rng != "" {
			start, end, ok := parseTestRangeHeader(rng, len(payload))
			if !ok {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			slice := payload[start : end+1]
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(slice)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(slice)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:64*1024])
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		select {
		case <-cdnExpired:
		case <-r.Context().Done():
			return
		case <-time.After(2 * time.Second):
		}
		_, _ = w.Write(payload[64*1024:])
	}))
	defer srv.Close()

	src := NewResumableSource(Options{
		CacheDir:          filepath.Join(t.TempDir(), "updates"),
		Client:            srv.Client(),
		Concurrency:       4,
		ParallelThreshold: 128 * 1024,
		ChunkSize:         64 * 1024,
		RetryBackoff:      []time.Duration{5 * time.Millisecond},
	})
	rc, err := src.Open(context.Background(), srv.URL+"/release/download")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("ReadAll across CDN expiry failed: %v", err)
	}
	if sha256.Sum256(got) != wantSum {
		t.Fatal("SHA-256 mismatch after CDN URL re-resolution")
	}
	if v2Hits.Load() == 0 {
		t.Fatal("expected workers to re-resolve expired /cdn/v1 to /cdn/v2")
	}
}

func TestSingleStreamProgressResetsRetryBudgetAcrossManyDrops(t *testing.T) {
	// 512 KiB file with a TCP drop every 80 KiB (6 drops total) while MaxAutoRetries=2.
	// Old fixed-total retry budget failed at drop #3; progress-resetting retries recover all 6!
	payload := deterministicPayload(512 * 1024)
	wantSum := sha256.Sum256(payload)
	const dropEvery = 80 * 1024
	const etag = `"flaky-link-v1"`

	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("ETag", etag)
		start := 0
		if rng := r.Header.Get("Range"); rng != "" {
			var ok bool
			start, _, ok = parseTestRangeHeader(rng, len(payload))
			if !ok {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)-start))
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			w.WriteHeader(http.StatusOK)
		}
		end := start + dropEvery
		if end >= len(payload) {
			_, _ = w.Write(payload[start:])
			return
		}
		_, _ = w.Write(payload[start:end])
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
	}))
	defer srv.Close()

	src := NewResumableSource(Options{
		CacheDir:       filepath.Join(t.TempDir(), "updates"),
		Client:         srv.Client(),
		Concurrency:    1,
		MaxAutoRetries: 2,
		RetryBackoff:   []time.Duration{2 * time.Millisecond},
	})
	rc, err := src.Open(context.Background(), srv.URL+"/flaky.tar.gz")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("ReadAll over flaky link failed: %v", err)
	}
	if sha256.Sum256(got) != wantSum {
		t.Fatal("SHA-256 mismatch after multi-drop recovery")
	}
	if requests.Load() < 6 {
		t.Fatalf("expected >= 6 requests across 6 drops, got %d", requests.Load())
	}
}

func TestCachedProxyFuncDeduplicatesConcurrentLookups(t *testing.T) {
	var calls atomic.Int32
	proxyURL, _ := url.Parse("http://127.0.0.1:7890")
	base := func(_ *http.Request) (*url.URL, error) {
		calls.Add(1)
		time.Sleep(25 * time.Millisecond)
		return proxyURL, nil
	}
	cached := newCachedProxyFunc(base, time.Minute)
	req, _ := http.NewRequest(http.MethodGet, "https://release-assets.githubusercontent.com/file.tar.gz", nil)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := cached(req)
			if err != nil || got == nil || got.Host != "127.0.0.1:7890" {
				t.Errorf("unexpected proxy result: got=%v err=%v", got, err)
			}
		}()
	}
	wg.Wait()
	if gotCalls := calls.Load(); gotCalls != 1 {
		t.Fatalf("expected 1 singleflight proxy lookup across 8 workers, got %d", gotCalls)
	}
}

func TestBulkDownloadTransportUsesMultiConnectionHTTP11(t *testing.T) {
	tr := newBulkDownloadTransport()
	if tr.ForceAttemptHTTP2 {
		t.Fatal("bulk download transport must disable ForceAttemptHTTP2 so parallel range workers use independent TCP flows")
	}
	if tr.TLSNextProto == nil || len(tr.TLSNextProto) != 0 {
		t.Fatalf("expected empty non-nil TLSNextProto map to disable HTTP/2 ALPN, got %#v", tr.TLSNextProto)
	}
	if tr.ReadBufferSize < 256*1024 {
		t.Fatalf("ReadBufferSize = %d, want >= 256 KiB", tr.ReadBufferSize)
	}
	if tr.ResponseHeaderTimeout > 20*time.Second {
		t.Fatalf("ResponseHeaderTimeout = %v, want <= 20s", tr.ResponseHeaderTimeout)
	}
	if tr.MaxConnsPerHost < defaultConcurrency {
		t.Fatalf("MaxConnsPerHost = %d, want >= %d", tr.MaxConnsPerHost, defaultConcurrency)
	}
	if _, err := os.Stat(os.TempDir()); err != nil {
		t.Fatal(err)
	}
}
