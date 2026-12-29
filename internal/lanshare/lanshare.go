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

	"syngnat.top/deskpeer/internal/filetransfer"
)

const (
	DefaultTTL         = 30 * time.Minute
	MinTTL             = 1 * time.Minute
	MaxTTL             = 4 * time.Hour
	MaxRecentEvents    = 32
	uploadTempPrefix   = ".deskpeer-lan-upload-"
	maxAuthFailures    = 30
	authFailureWindow  = 2 * time.Minute
	tokenRandomBytes   = 16 // 128 bits -> 22 base64url chars
)

type Config struct {
	Dir           string
	DeviceName    string
	ListenAddr    string // default ":0"
	TTL           time.Duration
	AllowUpload   bool
	AllowDownload bool
	MaxFileSize   int64 // default filetransfer.MaxFileSize (64 GiB)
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
	mu            sync.RWMutex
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
	expiryTimer *time.Timer
	failMu      sync.Mutex
	authFails   map[string]authFailBucket
}

func NewServer() *Server {
	return &Server{
		authFails: make(map[string]authFailBucket),
	}
}

func (s *Server) Start(cfg Config) (Snapshot, error) {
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
	if maxSize <= 0 || maxSize > filetransfer.MaxFileSize {
		maxSize = filetransfer.MaxFileSize
	}

	token, err := generateToken()
	if err != nil {
		return Snapshot{}, err
	}

	listenAddr := strings.TrimSpace(cfg.ListenAddr)
	if listenAddr == "" {
		listenAddr = ":0"
	}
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

	// Stop any previous active server cleanly before replacing state.
	_ = s.Stop()

	now := time.Now().UTC()
	s.mu.Lock()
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
	s.expiryTimer = time.AfterFunc(ttl, func() {
		_ = s.Stop()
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
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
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
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return Snapshot{}, errors.New("lan share server is not running")
	}
	s.expiresAt = time.Now().UTC().Add(ttl)
	if s.expiryTimer != nil {
		s.expiryTimer.Stop()
	}
	s.expiryTimer = time.AfterFunc(ttl, func() {
		_ = s.Stop()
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
	s.mu.RLock()
	active := s.running && s.token != "" && time.Now().UTC().Before(s.expiresAt)
	expected := s.token
	s.mu.RUnlock()
	if !active || len(candidate) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(expected)) == 1
}

func (s *Server) allowAuthAttempt(remoteIP string) bool {
	s.failMu.Lock()
	defer s.failMu.Unlock()
	now := time.Now()
	b, ok := s.authFails[remoteIP]
	if !ok || now.After(b.resetAt) {
		return true
	}
	return b.count < maxAuthFailures
}

func (s *Server) recordAuthFailure(remoteIP string) {
	s.failMu.Lock()
	defer s.failMu.Unlock()
	now := time.Now()
	b, ok := s.authFails[remoteIP]
	if !ok || now.After(b.resetAt) {
		b = authFailBucket{count: 0, resetAt: now.Add(authFailureWindow)}
	}
	b.count++
	s.authFails[remoteIP] = b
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
		return preferred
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
