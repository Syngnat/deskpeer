package updatecache

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultUpdatesRepo is the GitHub repository hosting signed DeskPeer desktop updates.
const DefaultUpdatesRepo = "Syngnat/deskpeer-updates"

const (
	defaultStallTimeout       = 15 * time.Second
	defaultHeaderTimeout      = 15 * time.Second
	defaultDialTimeout        = 12 * time.Second
	defaultTLSHandshake       = 10 * time.Second
	defaultProxyCacheTTL      = 60 * time.Second
	defaultMaxAutoRetries     = 5
	defaultMaxTotalRecoveries = 32
	retryProgressResetBytes   = int64(64 << 10) // reset consecutive retry streak after 64 KiB of clean progress
	defaultConcurrency        = 6
	maxConcurrency            = 12
	defaultParallelThreshold  = int64(2 << 20)  // 2 MiB: keep small files & tiny test payloads on zero-overhead single stream
	defaultChunkSize          = int64(2 << 20)  // 2 MiB per parallel chunk
	minChunkSize              = int64(32 << 10) // 32 KiB floor for custom test chunk sizes
	maxEarlyChunkSize         = int64(1 << 20)  // 1 MiB for initial 4 chunks so contiguous prefix streams fast
	diskBufferSize            = 256 << 10       // 256 KiB disk write / socket read buffer
	defaultUserAgent          = "mygo-updater"
	defaultMaxUpdateBytes     = int64(1 << 30) // 1 GiB hard cap
	maxRedirects              = 10
	maxSubRangeChunks         = 4096
	progressThrottleInterval  = 100 * time.Millisecond
)

var defaultRetryBackoff = []time.Duration{
	300 * time.Millisecond,
	800 * time.Millisecond,
	1500 * time.Millisecond,
	3 * time.Second,
	5 * time.Second,
}

// DownloadError wraps network, HTTP status, or stream I/O failures from Open
// so callers can preserve partial update cache files for resumable retry while
// purging corrupt caches on signature or integrity failures.
type DownloadError struct {
	Op  string
	Err error
}

func (e *DownloadError) Error() string {
	if e == nil {
		return ""
	}
	if e.Op == "" {
		return e.Err.Error()
	}
	return fmt.Sprintf("%s: %v", e.Op, e.Err)
}

func (e *DownloadError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Options configures a ResumableSource.
type Options struct {
	ManifestURL       string
	CacheDir          string
	Client            *http.Client
	Proxy             ProxyConfig
	StallTimeout      time.Duration
	MaxAutoRetries    int
	DisableAutoRetry  bool
	RetryBackoff      []time.Duration
	MaxBytes          int64
	Concurrency       int
	ParallelThreshold int64
	ChunkSize         int64
	OnProgress        func(downloaded, total int64)
	// MirrorBase overrides the build-time default (empty keeps it; when no mirror
	// is configured either, SourceAuto degrades to GitHub only).
	MirrorBase string
	// SourceMode is SourceAuto (mirror then GitHub), SourceMirror or
	// SourceGitHub; empty behaves like SourceAuto.
	SourceMode string
}

// ResumableSource implements mygo.UpdateSource with persistent .part caching,
// HTTP Range/If-Range resumption, parallel multi-range downloading over dedicated
// HTTP/1.1 connections, and progress-aware mid-stream reconnect retries.
type ResumableSource struct {
	manifestURL       string
	cacheDir          string
	client            atomic.Pointer[http.Client]
	checkRedirect     func(*http.Request, []*http.Request) error
	stallTimeout      time.Duration
	maxAutoRetries    int
	maxTotalRecover   int
	retryBackoff      []time.Duration
	maxBytes          int64
	concurrency       int
	parallelThreshold int64
	chunkSize         int64
	onProgress        func(downloaded, total int64)
	mirrorBase        string
	sourceMode        atomic.Value // string

	mu              sync.Mutex
	resumedBytes    atomic.Int64
	downloadedBytes atomic.Int64
	totalBytes      atomic.Int64
	lastProgressNS  atomic.Int64
}

// DefaultManifestURL returns the GitHub Releases latest manifest URL for goos/goarch.
func DefaultManifestURL(repo, goos, goarch string) string {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		repo = DefaultUpdatesRepo
	}
	return "https://github.com/" + repo + "/releases/latest/download/update-" + goos + "-" + goarch + ".json"
}

// NewResumableSource creates a resumable update source with safe high-throughput defaults.
func NewResumableSource(opts Options) *ResumableSource {
	manifestURL := strings.TrimSpace(opts.ManifestURL)
	if manifestURL == "" {
		manifestURL = DefaultManifestURL(DefaultUpdatesRepo, runtime.GOOS, runtime.GOARCH)
	}
	cacheDir := strings.TrimSpace(opts.CacheDir)
	if cacheDir == "" {
		cacheDir = DefaultCacheDir()
	}
	var client *http.Client
	if opts.Client == nil {
		tr, err := newBulkDownloadTransportWithProxy(opts.Proxy)
		if err != nil {
			tr = newBulkDownloadTransport()
		}
		client = &http.Client{Transport: tr}
	} else {
		cloned := *opts.Client
		client = &cloned
	}
	origCheckRedirect := client.CheckRedirect
	checkRedirect := func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("%w: stopped after %d redirects", errInsecureURL, maxRedirects)
		}
		if len(via) > 0 && strings.EqualFold(via[len(via)-1].URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("%w: refusing redirect downgrade from https to %s", errInsecureURL, req.URL.Scheme)
		}
		if err := validateUpdateURL(req.URL.String()); err != nil {
			return err
		}
		if origCheckRedirect != nil {
			return origCheckRedirect(req, via)
		}
		return nil
	}
	client.CheckRedirect = checkRedirect

	stallTimeout := opts.StallTimeout
	if stallTimeout <= 0 {
		stallTimeout = defaultStallTimeout
	}
	maxRetries := opts.MaxAutoRetries
	switch {
	case opts.DisableAutoRetry || opts.MaxAutoRetries < 0:
		maxRetries = 0
	case opts.MaxAutoRetries == 0:
		maxRetries = defaultMaxAutoRetries
	}
	maxTotalRecover := 0
	if maxRetries > 0 {
		maxTotalRecover = defaultMaxTotalRecoveries
		if maxRetries > maxTotalRecover {
			maxTotalRecover = maxRetries
		}
	}
	backoff := opts.RetryBackoff
	if len(backoff) == 0 {
		backoff = defaultRetryBackoff
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 || maxBytes > defaultMaxUpdateBytes {
		maxBytes = defaultMaxUpdateBytes
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	} else if concurrency > maxConcurrency {
		concurrency = maxConcurrency
	}
	parallelThreshold := opts.ParallelThreshold
	if parallelThreshold <= 0 {
		parallelThreshold = defaultParallelThreshold
	}
	chunkSize := opts.ChunkSize
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	} else if chunkSize < minChunkSize {
		chunkSize = minChunkSize
	}
	src := &ResumableSource{
		manifestURL:       manifestURL,
		cacheDir:          cacheDir,
		checkRedirect:     checkRedirect,
		stallTimeout:      stallTimeout,
		maxAutoRetries:    maxRetries,
		maxTotalRecover:   maxTotalRecover,
		retryBackoff:      append([]time.Duration(nil), backoff...),
		maxBytes:          maxBytes,
		concurrency:       concurrency,
		parallelThreshold: parallelThreshold,
		chunkSize:         chunkSize,
		onProgress:        opts.OnProgress,
		mirrorBase:        strings.TrimSpace(opts.MirrorBase),
	}
	if src.mirrorBase == "" {
		src.mirrorBase = mirrorBaseDefault
	}
	src.sourceMode.Store(NormalizeSourceMode(opts.SourceMode))
	src.client.Store(client)
	return src
}

// currentSourceMode returns the active Source* mode (SourceAuto when unset).
func (s *ResumableSource) currentSourceMode() string {
	if s == nil {
		return SourceAuto
	}
	if v, ok := s.sourceMode.Load().(string); ok && v != "" {
		return v
	}
	return SourceAuto
}

// SetSourceMode switches between SourceAuto / SourceMirror / SourceGitHub.
func (s *ResumableSource) SetSourceMode(mode string) {
	if s == nil {
		return
	}
	s.sourceMode.Store(NormalizeSourceMode(mode))
}

func (s *ResumableSource) currentClient() *http.Client {
	if c := s.client.Load(); c != nil {
		return c
	}
	return &http.Client{Transport: newBulkDownloadTransport(), CheckRedirect: s.checkRedirect}
}

// SetProxy validates cfg and atomically swaps the underlying update download
// HTTP transport so subsequent update checks and downloads use the new proxy.
func (s *ResumableSource) SetProxy(cfg ProxyConfig) error {
	if s == nil {
		return nil
	}
	norm := cfg.Normalize()
	if err := norm.Validate(); err != nil {
		return err
	}
	tr, err := newBulkDownloadTransportWithProxy(norm)
	if err != nil {
		return err
	}
	next := &http.Client{
		Transport:     tr,
		CheckRedirect: s.checkRedirect,
	}
	prev := s.client.Swap(next)
	if prev != nil {
		if oldTr, ok := prev.Transport.(*http.Transport); ok {
			oldTr.CloseIdleConnections()
		}
	}
	return nil
}

// newBulkDownloadTransport builds an HTTP/1.1-dedicated Transport so parallel
// Range workers open independent TCP flows with 256 KiB read buffers instead of
// multiplexing onto one HTTP/2 stream and contending on Go's HTTP/2 window,
// while caching system proxy lookups for 60s to avoid Windows WPAD 5s stalls.
func newBulkDownloadTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:       defaultDialTimeout,
		KeepAlive:     15 * time.Second,
		FallbackDelay: 250 * time.Millisecond,
	}
	return &http.Transport{
		Proxy:                 newCachedProxyFunc(resolveSystemProxy, defaultProxyCacheTTL),
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          make(map[string]func(string, *tls.Conn) http.RoundTripper),
		MaxIdleConns:          maxConcurrency * 2,
		MaxIdleConnsPerHost:   maxConcurrency,
		MaxConnsPerHost:       maxConcurrency,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   defaultTLSHandshake,
		ResponseHeaderTimeout: defaultHeaderTimeout,
		ExpectContinueTimeout: 1 * time.Second,
		ReadBufferSize:        diskBufferSize,
		WriteBufferSize:       64 << 10,
	}
}

type proxyCacheKey struct {
	gen    uint64
	origin string
}

type proxyCacheEntry struct {
	proxy *url.URL
	err   error
	until time.Time
}

type proxyLookupFlight struct {
	done  chan struct{}
	entry proxyCacheEntry
}

func newCachedProxyFunc(base func(*http.Request) (*url.URL, error), ttl time.Duration) func(*http.Request) (*url.URL, error) {
	if base == nil {
		return nil
	}
	var mu sync.Mutex
	entries := make(map[proxyCacheKey]proxyCacheEntry)
	inflight := make(map[proxyCacheKey]*proxyLookupFlight)

	return func(req *http.Request) (*url.URL, error) {
		if req == nil || req.URL == nil {
			return base(req)
		}
		if isLoopback(req.URL.Hostname()) {
			return nil, nil
		}
		key := proxyCacheKey{
			gen:    currentSystemProxyGen(),
			origin: req.URL.Scheme + "://" + req.URL.Host,
		}
		now := time.Now()

		mu.Lock()
		if e, ok := entries[key]; ok && now.Before(e.until) {
			mu.Unlock()
			return cloneURL(e.proxy), e.err
		}
		if f, ok := inflight[key]; ok {
			mu.Unlock()
			<-f.done
			return cloneURL(f.entry.proxy), f.entry.err
		}
		f := &proxyLookupFlight{done: make(chan struct{})}
		inflight[key] = f
		mu.Unlock()

		p, err := base(req)
		entry := proxyCacheEntry{
			proxy: cloneURL(p),
			err:   err,
			until: time.Now().Add(ttl),
		}

		mu.Lock()
		if len(entries) >= 128 {
			clear(entries)
		}
		if err == nil {
			entries[key] = entry
		}
		f.entry = entry
		delete(inflight, key)
		close(f.done)
		mu.Unlock()

		return cloneURL(entry.proxy), entry.err
	}
}

func cloneURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

// ActiveResumedBytes returns the number of cached bytes reused at the start of
// the most recent Open call.
func (s *ResumableSource) ActiveResumedBytes() int64 {
	if s == nil {
		return 0
	}
	return s.resumedBytes.Load()
}

// ActiveDownloadedBytes returns the latest aggregate downloaded and total byte
// counts across all active connections (including resumed cache bytes).
func (s *ResumableSource) ActiveDownloadedBytes() (downloaded, total int64) {
	if s == nil {
		return 0, 0
	}
	return s.downloadedBytes.Load(), s.totalBytes.Load()
}

func (s *ResumableSource) reportProgress(downloaded, total int64, force bool) {
	if s == nil {
		return
	}
	if total > 0 && downloaded > total {
		downloaded = total
	}
	s.downloadedBytes.Store(downloaded)
	if total > 0 {
		s.totalBytes.Store(total)
	}
	if s.onProgress == nil {
		return
	}
	now := time.Now().UnixNano()
	if !force {
		prev := s.lastProgressNS.Load()
		if prev > 0 && now-prev < int64(progressThrottleInterval) {
			return
		}
		if !s.lastProgressNS.CompareAndSwap(prev, now) {
			return
		}
	} else {
		s.lastProgressNS.Store(now)
	}
	s.onProgress(downloaded, total)
}

func (s *ResumableSource) shouldUseParallel(resp *http.Response, totalSize int64) bool {
	if s.concurrency <= 1 || totalSize < s.parallelThreshold || totalSize <= 0 {
		return false
	}
	if resp.StatusCode == http.StatusPartialContent {
		return true
	}
	return strings.Contains(strings.ToLower(resp.Header.Get("Accept-Ranges")), "bytes")
}

// Manifest fetches the platform update manifest JSON stream with transient retries.
// Manifest fetches the platform update manifest, honoring the mirror preference
// exactly like Open.
func (s *ResumableSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	var firstErr error
	for _, candidate := range sourceCandidates(s.manifestURL, s.mirrorBase, s.currentSourceMode()) {
		rc, err := s.manifestOnce(ctx, candidate)
		if err == nil {
			return rc, nil
		}
		if firstErr == nil {
			firstErr = err
		}
		if errors.Is(err, errInsecureURL) || ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, firstErr
}

func (s *ResumableSource) manifestOnce(ctx context.Context, manifestURL string) (io.ReadCloser, error) {
	if err := validateUpdateURL(manifestURL); err != nil {
		return nil, &DownloadError{Op: "manifest", Err: err}
	}
	var lastErr error
	for attempt := 0; attempt <= s.maxAutoRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		resp, reqCancel, err := s.doRequest(ctx, manifestURL, http.Header{})
		if err != nil {
			lastErr = err
			if errors.Is(err, errInsecureURL) {
				return nil, &DownloadError{Op: "manifest", Err: err}
			}
		} else if resp.StatusCode == http.StatusOK {
			return wrapStallReader(resp.Body, reqCancel, s.stallTimeout, true), nil
		} else {
			_ = resp.Body.Close()
			reqCancel()
			lastErr = fmt.Errorf("unexpected HTTP %d fetching manifest", resp.StatusCode)
			if !isRetryableStatus(resp.StatusCode) {
				return nil, &DownloadError{Op: "manifest", Err: lastErr}
			}
		}
		if attempt < s.maxAutoRetries {
			if err := sleepWithContext(ctx, s.backoffDuration(attempt)); err != nil {
				return nil, err
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, &DownloadError{Op: "manifest", Err: lastErr}
}

// Open opens rawURL for reading, resuming from a verified .part cache if present
// and accelerating large Range-capable assets with parallel HTTP/1.1 workers.
// Open opens rawURL for reading, honoring the configured mirror preference.
//
// SourceAuto tries the Alibaba ShenZhen mirror first and falls back to GitHub on
// any transport/HTTP failure (404/403/5xx, timeout, TLS), so a stale or
// unreachable mirror never blocks updates. SourceMirror / SourceGitHub pin one
// origin. Cache keys stay per-URL, so a mirror attempt can never corrupt a
// GitHub resume and vice versa.
func (s *ResumableSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	if err := validateUpdateURL(rawURL); err != nil {
		return nil, &DownloadError{Op: "open", Err: err}
	}
	candidates := sourceCandidates(rawURL, s.mirrorBase, s.currentSourceMode())
	var firstErr error
	for _, candidate := range candidates {
		rc, err := s.openOne(ctx, candidate)
		if err == nil {
			return rc, nil
		}
		if firstErr == nil {
			firstErr = err
		}
		if errors.Is(err, errInsecureURL) || ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, firstErr
}

func (s *ResumableSource) openOne(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	if err := validateUpdateURL(rawURL); err != nil {
		return nil, &DownloadError{Op: "open", Err: err}
	}

	s.mu.Lock()
	if err := os.MkdirAll(s.cacheDir, 0o700); err != nil {
		s.mu.Unlock()
		return nil, &DownloadError{Op: "prepare cache dir", Err: err}
	}
	key := cacheKey(rawURL)
	s.pruneStaleLocked(key)
	partPath := filepath.Join(s.cacheDir, key+".part")
	metaPath := filepath.Join(s.cacheDir, key+".meta.json")
	cachedSize, meta := s.inspectCacheLocked(rawURL, partPath, metaPath)
	s.mu.Unlock()

	s.downloadedBytes.Store(cachedSize)
	s.totalBytes.Store(meta.TotalSize)

	if cachedSize > 0 && meta.TotalSize > 0 && cachedSize == meta.TotalSize {
		s.resumedBytes.Store(cachedSize)
		if info, err := os.Lstat(partPath); err == nil && info.Mode().IsRegular() && info.Size() == meta.TotalSize {
			if f, err := os.Open(partPath); err == nil {
				return &localPartReader{f: f}, nil
			}
		}
		cachedSize = 0
		meta = partMeta{URL: rawURL}
		s.resumedBytes.Store(0)
	}

	if meta.Segmented && cachedSize > 0 && meta.TotalSize > 0 {
		rc, fallbackFresh, err := s.openSegmentedResume(ctx, rawURL, partPath, metaPath, meta)
		if err != nil {
			return nil, err
		}
		if !fallbackFresh {
			return rc, nil
		}
		cachedSize = 0
		meta = partMeta{URL: rawURL}
	}

	return s.openWithRangeProbe(ctx, rawURL, partPath, metaPath, cachedSize, meta)
}

func (s *ResumableSource) openWithRangeProbe(
	ctx context.Context,
	rawURL, partPath, metaPath string,
	cachedSize int64,
	meta partMeta,
) (io.ReadCloser, error) {
	for fallbacks := 0; fallbacks < 2; fallbacks++ {
		headers := http.Header{}
		headers.Set("Accept-Encoding", "identity")
		if cachedSize > 0 {
			headers.Set("Range", fmt.Sprintf("bytes=%d-", cachedSize))
			if ifRange := ifRangeValidator(meta); ifRange != "" {
				headers.Set("If-Range", ifRange)
			}
		}

		resp, reqCancel, err := s.doRequestWithRetry(ctx, rawURL, headers)
		if err != nil {
			return nil, err
		}

		switch resp.StatusCode {
		case http.StatusPartialContent:
			if cachedSize <= 0 {
				_ = resp.Body.Close()
				reqCancel()
				s.removePartFiles(partPath, metaPath)
				continue
			}
			start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
			if !ok || start != cachedSize || end < start || strongETagsConflict(meta.ETag, resp.Header.Get("ETag")) {
				_ = resp.Body.Close()
				reqCancel()
				s.removePartFiles(partPath, metaPath)
				cachedSize = 0
				meta = partMeta{URL: rawURL}
				continue
			}
			effectiveTotal := total
			if effectiveTotal <= 0 && resp.ContentLength > 0 {
				sum, okAdd := checkedAddInt64(cachedSize, resp.ContentLength)
				if !okAdd {
					_ = resp.Body.Close()
					reqCancel()
					s.removePartFiles(partPath, metaPath)
					cachedSize = 0
					meta = partMeta{URL: rawURL}
					continue
				}
				effectiveTotal = sum
			}
			if (meta.TotalSize > 0 && effectiveTotal > 0 && effectiveTotal != meta.TotalSize) ||
				(meta.TotalSize > 0 && end >= meta.TotalSize) {
				_ = resp.Body.Close()
				reqCancel()
				s.removePartFiles(partPath, metaPath)
				cachedSize = 0
				meta = partMeta{URL: rawURL}
				continue
			}
			if effectiveTotal > s.maxBytes || end >= s.maxBytes {
				_ = resp.Body.Close()
				reqCancel()
				s.removePartFiles(partPath, metaPath)
				return nil, &DownloadError{Op: "open", Err: fmt.Errorf("update archive exceeds max allowed size (%d)", s.maxBytes)}
			}
			newMeta := mergeResponseMeta(rawURL, resp.Header, effectiveTotal, meta)
			if s.shouldUseParallel(resp, newMeta.TotalSize) && newMeta.TotalSize-cachedSize > s.chunkSize/2 {
				initialCompleted := []byteRange{{Start: 0, End: cachedSize - 1}}
				pr, err := s.startParallelReader(ctx, rawURL, partPath, metaPath, newMeta, initialCompleted, resp, reqCancel, cachedSize, end, false)
				if err != nil {
					_ = resp.Body.Close()
					reqCancel()
					return nil, err
				}
				return pr, nil
			}
			_ = s.writeMeta(metaPath, newMeta)
			s.resumedBytes.Store(cachedSize)
			return &resumableReader{
				ctx:             ctx,
				src:             s,
				rawURL:          rawURL,
				partPath:        partPath,
				metaPath:        metaPath,
				meta:            newMeta,
				offset:          cachedSize,
				totalSize:       newMeta.TotalSize,
				rangeEnd:        end,
				prefixRemaining: cachedSize,
				respBody:        wrapStallReader(resp.Body, reqCancel, s.stallTimeout, false),
				reqCancel:       reqCancel,
			}, nil

		case http.StatusOK:
			if resp.ContentLength > s.maxBytes {
				_ = resp.Body.Close()
				reqCancel()
				s.removePartFiles(partPath, metaPath)
				return nil, &DownloadError{Op: "open", Err: fmt.Errorf("update archive exceeds max allowed size (%d)", s.maxBytes)}
			}
			s.removePartFiles(partPath, metaPath)
			var total int64
			if resp.ContentLength > 0 {
				total = resp.ContentLength
			}
			newMeta := mergeResponseMeta(rawURL, resp.Header, total, partMeta{URL: rawURL})
			if s.shouldUseParallel(resp, newMeta.TotalSize) {
				pr, err := s.startParallelReader(ctx, rawURL, partPath, metaPath, newMeta, nil, resp, reqCancel, 0, newMeta.TotalSize-1, true)
				if err != nil {
					_ = resp.Body.Close()
					reqCancel()
					return nil, err
				}
				return pr, nil
			}
			f, err := os.OpenFile(partPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
			if err != nil {
				_ = resp.Body.Close()
				reqCancel()
				return nil, &DownloadError{Op: "create part file", Err: err}
			}
			_ = s.writeMeta(metaPath, newMeta)
			s.resumedBytes.Store(0)
			r := &resumableReader{
				ctx:        ctx,
				src:        s,
				rawURL:     rawURL,
				partPath:   partPath,
				metaPath:   metaPath,
				meta:       newMeta,
				offset:     0,
				totalSize:  newMeta.TotalSize,
				rangeEnd:   -1,
				appendFile: f,
				respBody:   wrapStallReader(resp.Body, reqCancel, s.stallTimeout, true),
				reqCancel:  reqCancel,
			}
			r.initAppendBuf()
			return r, nil

		case http.StatusRequestedRangeNotSatisfiable:
			contentRange := resp.Header.Get("Content-Range")
			_ = resp.Body.Close()
			reqCancel()
			start, _, total, ok := parseContentRange(contentRange)
			if ok && start == -1 && total > 0 && cachedSize == total && (meta.TotalSize <= 0 || total == meta.TotalSize) && total <= s.maxBytes {
				newMeta := mergeResponseMeta(rawURL, resp.Header, total, meta)
				_ = s.writeMeta(metaPath, newMeta)
				s.resumedBytes.Store(cachedSize)
				if info, err := os.Lstat(partPath); err == nil && info.Mode().IsRegular() && info.Size() == cachedSize {
					if f, err := os.Open(partPath); err == nil {
						return &localPartReader{f: f}, nil
					}
				}
			}
			s.removePartFiles(partPath, metaPath)
			cachedSize = 0
			meta = partMeta{URL: rawURL}
			continue

		default:
			_ = resp.Body.Close()
			reqCancel()
			if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
				s.removePartFiles(partPath, metaPath)
			}
			return nil, &DownloadError{
				Op:  "open",
				Err: fmt.Errorf("unexpected HTTP %d downloading update", resp.StatusCode),
			}
		}
	}
	return nil, &DownloadError{Op: "open", Err: errors.New("exhausted fallback attempts")}
}

func (s *ResumableSource) doRequestWithRetry(ctx context.Context, rawURL string, headers http.Header) (*http.Response, context.CancelFunc, error) {
	var lastErr error
	for attempt := 0; attempt <= s.maxAutoRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		resp, reqCancel, err := s.doRequest(ctx, rawURL, headers)
		if err == nil {
			if !isRetryableStatus(resp.StatusCode) || attempt == s.maxAutoRetries {
				return resp, reqCancel, nil
			}
			_ = resp.Body.Close()
			reqCancel()
			lastErr = fmt.Errorf("HTTP %d from update server", resp.StatusCode)
		} else {
			lastErr = err
			if errors.Is(err, errInsecureURL) {
				return nil, nil, &DownloadError{Op: "request", Err: err}
			}
		}
		if attempt < s.maxAutoRetries {
			if err := sleepWithContext(ctx, s.backoffDuration(attempt)); err != nil {
				return nil, nil, err
			}
		}
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	return nil, nil, &DownloadError{Op: "request", Err: lastErr}
}

func (s *ResumableSource) doRequest(ctx context.Context, rawURL string, headers http.Header) (*http.Response, context.CancelFunc, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	for k, vals := range headers {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("User-Agent", defaultUserAgent)

	resp, err := s.currentClient().Do(req)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return resp, cancel, nil
}

func (s *ResumableSource) backoffDuration(attempt int) time.Duration {
	if attempt < 0 || len(s.retryBackoff) == 0 {
		return 300 * time.Millisecond
	}
	if attempt >= len(s.retryBackoff) {
		return s.retryBackoff[len(s.retryBackoff)-1]
	}
	return s.retryBackoff[attempt]
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusRequestTimeout ||
		(code >= 500 && code <= 599)
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
