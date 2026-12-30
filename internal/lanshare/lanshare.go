package lanshare

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	DefaultTTL           = 30 * time.Minute
	MinTTL               = 1 * time.Minute
	MaxTTL               = 4 * time.Hour
	DefaultMaxFileSize   = int64(64 << 30) // 64 GiB streaming cap
	freeSpaceHeadroom    = int64(128 << 20)
	MaxRecentEvents      = 32
	uploadTempPrefix     = ".deskpeer-lan-upload-"
	maxAuthFailures      = 30
	authFailureWindow    = 2 * time.Minute
	maxTrackedFailIPs    = 1024
	maxConcurrentUploads = 4
	diskCheckInterval    = 16 << 20 // 16 MiB periodic free-space check during streaming
	tokenRandomBytes     = 16       // 128 bits -> 22 base64url chars
)

type timerHandle interface {
	Stop() bool
}

type Config struct {
	Dir           string
	DeviceName    string
	ListenAddr    string // default ":0"
	TTL           time.Duration
	AllowUpload   bool
	AllowDownload bool
	MaxFileSize   int64 // default DefaultMaxFileSize (64 GiB)
	SelectedIP    string
	Addresses     []LANAddress
	WebHandler    http.Handler
	OnChange      func(Snapshot)
}

type TransferEvent struct {
	Direction string    `json:"direction"` // "upload" or "download"
	FileName  string    `json:"file_name"`
	Size      int64     `json:"size"`
	ClientIP  string    `json:"client_ip"`
	Timestamp time.Time `json:"timestamp"`
}

type Snapshot struct {
	Running       bool            `json:"running"`
	Dir           string          `json:"dir"`
	DeviceName    string          `json:"device_name"`
	Port          int             `json:"port"`
	SelectedIP    string          `json:"selected_ip"`
	Addresses     []LANAddress    `json:"addresses"`
	Token         string          `json:"token"`
	URL           string          `json:"url"`
	AllowUpload   bool            `json:"allow_upload"`
	AllowDownload bool            `json:"allow_download"`
	ExpiresAt     time.Time       `json:"expires_at"`
	RecentEvents  []TransferEvent `json:"recent_events"`
}

type authFailBucket struct {
	count   int
	resetAt time.Time
}

type Server struct {
	opMu sync.Mutex // serializes Start/Stop lifecycle transitions

	mu            sync.RWMutex
	gen           uint64
	running       bool
	dir           string
	deviceName    string
	port          int
	selectedIP    string
	addresses     []LANAddress
	token         string
	allowUpload   bool
	allowDownload bool
	maxFileSize   int64
	expiresAt     time.Time
	events        []TransferEvent
	webHandler    http.Handler
	onChange      func(Snapshot)

	httpSrv     *http.Server
	listener    net.Listener
	expiryTimer timerHandle
	uploadSem   chan struct{}
	commitMu    sync.Mutex

	failMu    sync.Mutex
	authFails map[string]authFailBucket

	nowFunc       func() time.Time
	afterFunc     func(time.Duration, func()) timerHandle
	availableDisk func(string) (int64, error)
}

func NewServer() *Server {
	return &Server{
		uploadSem:     make(chan struct{}, maxConcurrentUploads),
		authFails:     make(map[string]authFailBucket),
		nowFunc:       time.Now,
		afterFunc:     func(d time.Duration, fn func()) timerHandle { return time.AfterFunc(d, fn) },
		availableDisk: availableDiskSpace,
	}
}

func (s *Server) nowUTC() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc().UTC()
	}
	return time.Now().UTC()
}

func (s *Server) scheduleAfter(d time.Duration, fn func()) timerHandle {
	if s.afterFunc != nil {
		return s.afterFunc(d, fn)
	}
	return time.AfterFunc(d, fn)
}

func (s *Server) Start(cfg Config) (Snapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	dir := strings.TrimSpace(cfg.Dir)
	if dir == "" {
		return Snapshot{}, errors.New("share directory is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Snapshot{}, fmt.Errorf("create share directory: %w", err)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return Snapshot{}, fmt.Errorf("resolve share directory: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(absDir); err == nil {
		absDir = resolved
	}

	ttl := cfg.TTL
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if ttl > MaxTTL {
		ttl = MaxTTL
	}
	maxSize := cfg.MaxFileSize
	if maxSize <= 0 || maxSize > DefaultMaxFileSize {
		maxSize = DefaultMaxFileSize
	}

	token, err := generateToken()
	if err != nil {
		return Snapshot{}, err
	}

	listenAddr := strings.TrimSpace(cfg.ListenAddr)
	if listenAddr == "" {
		listenAddr = ":0"
	}

	// Stop any previous active server before sweeping temp uploads and binding.
	_ = s.stopLocked(0)
	sweepStaleTempUploads(absDir)

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return Snapshot{}, fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		return Snapshot{}, errors.New("unexpected listener address")
	}

	addrs := cfg.Addresses
	if len(addrs) == 0 {
		addrs = ListLANAddresses()
	} else {
		addrs = RankLANAddresses(addrs)
	}
	selectedIP := pickSelectedIP(cfg.SelectedIP, addrs, tcpAddr.IP)

	deviceName := strings.TrimSpace(cfg.DeviceName)
	if deviceName == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			deviceName = strings.TrimSpace(h)
		} else {
			deviceName = "DeskPeer"
		}
	}

	srv := &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	s.clearAuthFailures()

	now := s.nowUTC()
	s.mu.Lock()
	s.gen++
	gen := s.gen
	s.running = true
	s.dir = absDir
	s.deviceName = deviceName
	s.port = tcpAddr.Port
	s.selectedIP = selectedIP
	s.addresses = append([]LANAddress(nil), addrs...)
	s.token = token
	s.allowUpload = cfg.AllowUpload
	s.allowDownload = cfg.AllowDownload
	s.maxFileSize = maxSize
	s.expiresAt = now.Add(ttl)
	s.events = nil
	s.webHandler = cfg.WebHandler
	s.onChange = cfg.OnChange
	s.httpSrv = srv
	s.listener = ln
	s.expiryTimer = s.scheduleAfter(ttl, func() {
		_ = s.stopIfGeneration(gen)
	})
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()

	if cb != nil {
		cb(snap)
	}
	return snap, nil
}

func (s *Server) Stop() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.stopLocked(0)
}

func (s *Server) stopIfGeneration(expectedGen uint64) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.stopLocked(expectedGen)
}

// stopLocked shuts down the active HTTP server. When expectedGen > 0, it only
// stops if the current server generation still matches expectedGen.
func (s *Server) stopLocked(expectedGen uint64) error {
	s.mu.Lock()
	if !s.running || (expectedGen != 0 && s.gen != expectedGen) {
		s.mu.Unlock()
		return nil
	}
	s.gen++
	s.running = false
	s.token = ""
	if s.expiryTimer != nil {
		s.expiryTimer.Stop()
		s.expiryTimer = nil
	}
	srv := s.httpSrv
	ln := s.listener
	s.httpSrv = nil
	s.listener = nil
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()

	s.clearAuthFailures()

	var shutdownErr error
	if srv != nil {
		srv.SetKeepAlivesEnabled(false)
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		shutdownErr = srv.Shutdown(ctx)
		cancel()
		if shutdownErr != nil {
			shutdownErr = srv.Close()
		}
	} else if ln != nil {
		_ = ln.Close()
	}

	if cb != nil {
		cb(snap)
	}
	return shutdownErr
}

func (s *Server) RotateToken() (Snapshot, error) {
	token, err := generateToken()
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return Snapshot{}, errors.New("lan share server is not running")
	}
	s.token = token
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
	return snap, nil
}

func (s *Server) ExtendTTL(ttl time.Duration) (Snapshot, error) {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if ttl > MaxTTL {
		ttl = MaxTTL
	}
	now := s.nowUTC()
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return Snapshot{}, errors.New("lan share server is not running")
	}
	s.gen++
	gen := s.gen
	s.expiresAt = now.Add(ttl)
	if s.expiryTimer != nil {
		s.expiryTimer.Stop()
	}
	s.expiryTimer = s.scheduleAfter(ttl, func() {
		_ = s.stopIfGeneration(gen)
	})
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
	return snap, nil
}

func (s *Server) SetPermissions(allowUpload, allowDownload bool) Snapshot {
	s.mu.Lock()
	s.allowUpload = allowUpload
	s.allowDownload = allowDownload
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
	return snap
}

func (s *Server) SelectIP(ip string) Snapshot {
	s.mu.Lock()
	trimmed := strings.TrimSpace(ip)
	if trimmed != "" {
		s.selectedIP = trimmed
	}
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
	return snap
}

func (s *Server) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

func (s *Server) snapshotLocked() Snapshot {
	snap := Snapshot{
		Running:       s.running,
		Dir:           s.dir,
		DeviceName:    s.deviceName,
		Port:          s.port,
		SelectedIP:    s.selectedIP,
		Addresses:     append([]LANAddress(nil), s.addresses...),
		Token:         s.token,
		AllowUpload:   s.allowUpload,
		AllowDownload: s.allowDownload,
		ExpiresAt:     s.expiresAt,
		RecentEvents:  append([]TransferEvent(nil), s.events...),
	}
	if s.running && s.selectedIP != "" && s.port > 0 && s.token != "" {
		snap.URL = fmt.Sprintf("http://%s:%d/s/%s", s.selectedIP, s.port, s.token)
	}
	return snap
}

func (s *Server) recordEvent(ev TransferEvent) {
	s.mu.Lock()
	s.events = append([]TransferEvent{ev}, s.events...)
	if len(s.events) > MaxRecentEvents {
		s.events = s.events[:MaxRecentEvents]
	}
	snap := s.snapshotLocked()
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snap)
	}
}

func (s *Server) verifyToken(candidate string) bool {
	now := s.nowUTC()
	s.mu.RLock()
	active := s.running && s.token != "" && now.Before(s.expiresAt)
	expected := s.token
	s.mu.RUnlock()
	if !active || len(candidate) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(expected)) == 1
}

func (s *Server) clearAuthFailures() {
	s.failMu.Lock()
	clear(s.authFails)
	s.failMu.Unlock()
}

func (s *Server) pruneAuthFailuresLocked(now time.Time) {
	for ip, bucket := range s.authFails {
		if now.After(bucket.resetAt) {
			delete(s.authFails, ip)
		}
	}
	for len(s.authFails) >= maxTrackedFailIPs {
		var oldestIP string
		var oldestReset time.Time
		for ip, bucket := range s.authFails {
			if oldestIP == "" || bucket.resetAt.Before(oldestReset) {
				oldestIP = ip
				oldestReset = bucket.resetAt
			}
		}
		if oldestIP == "" {
			break
		}
		delete(s.authFails, oldestIP)
	}
}

func (s *Server) allowAuthAttempt(remoteIP string) bool {
	now := s.nowUTC()
	s.failMu.Lock()
	defer s.failMu.Unlock()
	b, ok := s.authFails[remoteIP]
	if !ok {
		return true
	}
	if now.After(b.resetAt) {
		delete(s.authFails, remoteIP)
		return true
	}
	return b.count < maxAuthFailures
}

func (s *Server) recordAuthFailure(remoteIP string) {
	now := s.nowUTC()
	s.failMu.Lock()
	defer s.failMu.Unlock()
	b, ok := s.authFails[remoteIP]
	if !ok || now.After(b.resetAt) {
		if !ok && len(s.authFails) >= maxTrackedFailIPs {
			s.pruneAuthFailuresLocked(now)
		}
		b = authFailBucket{count: 0, resetAt: now.Add(authFailureWindow)}
	}
	b.count++
	s.authFails[remoteIP] = b
}

func sweepStaleTempUploads(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		name := ent.Name()
		if !strings.HasPrefix(name, uploadTempPrefix) || !strings.HasSuffix(name, ".part") {
			continue
		}
		if ent.Type()&os.ModeSymlink != 0 || ent.IsDir() {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func generateToken() (string, error) {
	var raw [tokenRandomBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate lan share token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func pickSelectedIP(preferred string, addrs []LANAddress, boundIP net.IP) string {
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		for _, a := range addrs {
			if a.IP == preferred {
				return preferred
			}
		}
		if boundIP != nil && !boundIP.IsUnspecified() {
			if ip4 := boundIP.To4(); ip4 != nil && ip4.String() == preferred {
				return preferred
			}
		}
	}
	if boundIP != nil && !boundIP.IsUnspecified() {
		if ip4 := boundIP.To4(); ip4 != nil {
			return ip4.String()
		}
	}
	if len(addrs) > 0 {
		return addrs[0].IP
	}
	return "127.0.0.1"
}
