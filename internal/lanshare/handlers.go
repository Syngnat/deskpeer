package lanshare

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/filetransfer"
)

type fileItemJSON struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

type uploadedItemJSON struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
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
	name := s.deviceName
	s.mu.RUnlock()
	if custom != nil {
		custom.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "<!doctype html><meta charset=\"utf-8\"><title>DeskPeer LAN Share</title><h1>DeskPeer LAN Share (%s)</h1>", htmlEscape(name))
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
		if isIgnoredShareEntry(name) {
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
	safeName, err := filetransfer.SafeName(rawName)
	if err != nil || isIgnoredShareEntry(safeName) {
		writeJSONError(w, http.StatusBadRequest, "invalid_name", "invalid file name")
		return
	}

	fullPath := filepath.Join(dir, safeName)
	lstat, err := os.Lstat(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "io_error", "could not access file")
		return
	}
	if lstat.Mode()&os.ModeSymlink != 0 || !lstat.Mode().IsRegular() {
		writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
		return
	}
	resolved, err := filepath.EvalSymlinks(fullPath)
	if err != nil || !isInsideDir(dir, resolved) {
		writeJSONError(w, http.StatusNotFound, "not_found", "file not found")
		return
	}

	f, err := os.Open(resolved)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "io_error", "could not open file")
		return
	}
	defer f.Close()

	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeName}))
	http.ServeContent(w, r, safeName, lstat.ModTime(), f)

	if r.Header.Get("Range") == "" {
		s.recordEvent(TransferEvent{
			Direction: "download",
			FileName:  safeName,
			Size:      lstat.Size(),
			ClientIP:  extractClientIP(r),
			Timestamp: time.Now().UTC(),
		})
	}
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	dir := s.dir
	allowUpload := s.allowUpload
	maxFileSize := s.maxFileSize
	s.mu.RUnlock()
	if !allowUpload {
		writeJSONError(w, http.StatusForbidden, "upload_disabled", "uploads are disabled for this session")
		return
	}

	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	clientIP := extractClientIP(r)
	var uploaded []uploadedItemJSON

	if strings.HasPrefix(strings.ToLower(mediaType), "multipart/") {
		mr, err := r.MultipartReader()
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid_multipart", "invalid multipart upload")
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "invalid_multipart", "failed reading upload stream")
				return
			}
			rawName := part.FileName()
			if strings.TrimSpace(rawName) == "" {
				_ = part.Close()
				continue
			}
			item, status, code, msg := s.streamSaveUpload(dir, rawName, -1, maxFileSize, part)
			_ = part.Close()
			if status != 0 {
				writeJSONError(w, status, code, msg)
				return
			}
			uploaded = append(uploaded, item)
			s.recordEvent(TransferEvent{
				Direction: "upload",
				FileName:  item.Name,
				Size:      item.Size,
				ClientIP:  clientIP,
				Timestamp: time.Now().UTC(),
			})
		}
		if len(uploaded) == 0 {
			writeJSONError(w, http.StatusBadRequest, "no_files", "no files provided in upload")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"files": uploaded})
		return
	}

	rawName := strings.TrimSpace(r.Header.Get("X-File-Name"))
	if rawName == "" {
		rawName = strings.TrimSpace(r.URL.Query().Get("name"))
	}
	if rawName == "" {
		writeJSONError(w, http.StatusBadRequest, "missing_filename", "X-File-Name header or name query is required")
		return
	}
	declaredSize := int64(-1)
	if cl := strings.TrimSpace(r.Header.Get("Content-Length")); cl != "" {
		if parsed, err := strconv.ParseInt(cl, 10, 64); err == nil && parsed >= 0 {
			declaredSize = parsed
		}
	}
	item, status, code, msg := s.streamSaveUpload(dir, rawName, declaredSize, maxFileSize, r.Body)
	if status != 0 {
		writeJSONError(w, status, code, msg)
		return
	}
	s.recordEvent(TransferEvent{
		Direction: "upload",
		FileName:  item.Name,
		Size:      item.Size,
		ClientIP:  clientIP,
		Timestamp: time.Now().UTC(),
	})
	writeJSON(w, http.StatusCreated, map[string]any{"files": []uploadedItemJSON{item}})
}

func (s *Server) streamSaveUpload(
	dir string,
	rawName string,
	declaredSize int64,
	maxFileSize int64,
	src io.Reader,
) (uploadedItemJSON, int, string, string) {
	safeName, err := filetransfer.SafeName(rawName)
	if err != nil || isIgnoredShareEntry(safeName) {
		return uploadedItemJSON{}, http.StatusBadRequest, "invalid_name", "invalid file name"
	}
	if declaredSize > maxFileSize {
		return uploadedItemJSON{}, http.StatusRequestEntityTooLarge, "file_too_large", "file exceeds maximum allowed size"
	}
	if freeBytes, err := filetransfer.AvailableDiskSpace(dir); err == nil {
		need := int64(filetransfer.ResumeFreeSpaceHeadroom)
		if declaredSize > 0 {
			need += declaredSize
		}
		if freeBytes < need {
			return uploadedItemJSON{}, http.StatusInsufficientStorage, "insufficient_disk_space", "insufficient disk space on host"
		}
	}

	tmp, err := os.CreateTemp(dir, uploadTempPrefix+"*.part")
	if err != nil {
		return uploadedItemJSON{}, http.StatusInternalServerError, "io_error", "could not create temporary file"
	}
	tmpPath := tmp.Name()
	cleanupTemp := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	hasher := sha256.New()
	limited := io.LimitReader(src, maxFileSize+1)
	written, copyErr := io.Copy(io.MultiWriter(tmp, hasher), limited)
	if copyErr != nil {
		cleanupTemp()
		return uploadedItemJSON{}, http.StatusBadRequest, "upload_interrupted", "upload stream interrupted"
	}
	if written > maxFileSize {
		cleanupTemp()
		return uploadedItemJSON{}, http.StatusRequestEntityTooLarge, "file_too_large", "file exceeds maximum allowed size"
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return uploadedItemJSON{}, http.StatusInternalServerError, "io_error", "failed to finalize file"
	}

	finalName, err := commitUniqueFile(dir, tmpPath, safeName)
	if err != nil {
		_ = os.Remove(tmpPath)
		return uploadedItemJSON{}, http.StatusInternalServerError, "io_error", "failed to save uploaded file"
	}
	return uploadedItemJSON{
		Name:   finalName,
		Size:   written,
		SHA256: hex.EncodeToString(hasher.Sum(nil)),
	}, 0, "", ""
}

func commitUniqueFile(dir, tmpPath, safeName string) (string, error) {
	ext := filepath.Ext(safeName)
	stem := strings.TrimSuffix(safeName, ext)
	for attempt := 0; attempt < 1000; attempt++ {
		candidate := safeName
		if attempt > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, attempt+1, ext)
		}
		dest := filepath.Join(dir, candidate)
		if _, err := os.Lstat(dest); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			if _, statErr := os.Lstat(dest); statErr == nil {
				continue
			}
			return "", err
		}
		return candidate, nil
	}
	return "", errors.New("could not allocate unique destination filename")
}

func isIgnoredShareEntry(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return true
	}
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, ".deskpeer-") || strings.HasPrefix(lower, "deskpeer-tmp-")
}

func isInsideDir(baseDir, candidate string) bool {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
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

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}
