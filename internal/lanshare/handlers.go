package lanshare

import (
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type fileItemJSON struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /s/{token}", s.withToken(s.handleWebPage))
	mux.HandleFunc("GET /s/{token}/", s.withToken(s.handleWebPage))
	mux.HandleFunc("GET /s/{token}/api/info", s.withToken(s.handleInfo))
	mux.HandleFunc("GET /s/{token}/api/files", s.withToken(s.handleListFiles))
	mux.HandleFunc("GET /s/{token}/api/files/{name}", s.withToken(s.handleDownloadFile))
	mux.HandleFunc("POST /s/{token}/api/upload", s.withToken(s.handleUpload))
	return withSecurityHeaders(mux)
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := extractClientIP(r)
		if !s.allowAuthAttempt(ip) {
			writeJSONError(w, http.StatusTooManyRequests, "rate_limited", "too many invalid token attempts")
			return
		}
		tok := r.PathValue("token")
		if !s.verifyToken(tok) {
			s.recordAuthFailure(ip)
			writeJSONError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired share link")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleWebPage(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	custom := s.webHandler
	s.mu.RUnlock()
	if custom != nil {
		custom.ServeHTTP(w, r)
		return
	}
	defaultWebHandler().ServeHTTP(w, r)
}

func (s *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	info := map[string]any{
		"device_name":    s.deviceName,
		"allow_upload":   s.allowUpload,
		"allow_download": s.allowDownload,
		"expires_at":     s.expiresAt.Unix(),
		"max_file_size":  s.maxFileSize,
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleListFiles(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	dir := s.dir
	allowDownload := s.allowDownload
	s.mu.RUnlock()
	if !allowDownload {
		writeJSONError(w, http.StatusForbidden, "download_disabled", "downloads are disabled for this session")
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "io_error", "could not list shared folder")
		return
	}
	files := make([]fileItemJSON, 0, len(entries))
	for _, ent := range entries {
		name := ent.Name()
		if !isValidDownloadFileName(name) {
			continue
		}
		if ent.Type()&os.ModeSymlink != 0 || ent.IsDir() {
			continue
		}
		info, err := ent.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, fileItemJSON{
			Name:    name,
			Size:    info.Size(),
			ModTime: info.ModTime().UTC().Unix(),
		})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].ModTime != files[j].ModTime {
			return files[i].ModTime > files[j].ModTime
		}
		return files[i].Name < files[j].Name
	})
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	dir := s.dir
	allowDownload := s.allowDownload
	s.mu.RUnlock()
	if !allowDownload {
		writeJSONError(w, http.StatusForbidden, "download_disabled", "downloads are disabled for this session")
		return
	}

	rawName := r.PathValue("name")
	if !isValidDownloadFileName(rawName) {
		writeJSONError(w, http.StatusBadRequest, "invalid_name", "invalid file name")
		return
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "io_error", "could not open shared folder")
		return
	}
	defer root.Close()

	lstat, err := root.Lstat(rawName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
			return
		}
		writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
		return
	}
	if lstat.Mode()&os.ModeSymlink != 0 || !lstat.Mode().IsRegular() {
		writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
		return
	}

	f, err := root.Open(rawName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "io_error", "could not open file")
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
		return
	}

	disp := mime.FormatMediaType("attachment", map[string]string{"filename": rawName})
	if disp == "" {
		disp = "attachment"
	}
	w.Header().Set("Content-Disposition", disp)
	http.ServeContent(w, r, rawName, fi.ModTime(), f)

	if r.Method == http.MethodGet && r.Header.Get("Range") == "" {
		s.recordEvent(TransferEvent{
			Direction: "download",
			FileName:  rawName,
			Size:      fi.Size(),
			ClientIP:  extractClientIP(r),
			Timestamp: s.nowUTC(),
		})
	}
}

func isValidDownloadFileName(name string) bool {
	if name == "" || name == "." || name == ".." || isIgnoredShareEntry(name) {
		return false
	}
	if strings.ContainsAny(name, `/\`) {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	stem := strings.ToUpper(strings.TrimSuffix(name, filepath.Ext(name)))
	switch stem {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return false
	}
	return true
}

func isIgnoredShareEntry(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(name), "deskpeer-tmp-")
}

func extractClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}
