package lanshare

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"syngnat.top/deskpeer/internal/filetransfer"
)

type uploadedItemJSON struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

var errInsufficientDiskSpace = errors.New("insufficient disk space on host")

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

	select {
	case s.uploadSem <- struct{}{}:
		defer func() { <-s.uploadSem }()
	default:
		w.Header().Set("Retry-After", "2")
		writeJSONError(w, http.StatusTooManyRequests, "too_many_uploads", "too many concurrent uploads")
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
				Timestamp: s.nowUTC(),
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
		Timestamp: s.nowUTC(),
	})
	writeJSON(w, http.StatusCreated, map[string]any{"files": []uploadedItemJSON{item}})
}

func (s *Server) checkDiskHeadroom(dir string, extraBytes int64) error {
	diskFn := s.availableDisk
	if diskFn == nil {
		diskFn = availableDiskSpace
	}
	freeBytes, err := diskFn(dir)
	if err != nil {
		return nil
	}
	need := freeSpaceHeadroom
	if extraBytes > 0 {
		need += extraBytes
	}
	if freeBytes < need {
		return errInsufficientDiskSpace
	}
	return nil
}

type periodicDiskWriter struct {
	w             io.Writer
	dir           string
	checkFn       func(string, int64) error
	sinceLastChk  int64
	checkInterval int64
}

func (pw *periodicDiskWriter) Write(p []byte) (int, error) {
	pw.sinceLastChk += int64(len(p))
	if pw.sinceLastChk >= pw.checkInterval {
		pw.sinceLastChk = 0
		if err := pw.checkFn(pw.dir, 0); err != nil {
			return 0, err
		}
	}
	return pw.w.Write(p)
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
	if err := s.checkDiskHeadroom(dir, declaredSize); err != nil {
		return uploadedItemJSON{}, http.StatusInsufficientStorage, "insufficient_disk_space", "insufficient disk space on host"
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
	guarded := &periodicDiskWriter{
		w:             tmp,
		dir:           dir,
		checkFn:       s.checkDiskHeadroom,
		checkInterval: diskCheckInterval,
	}
	limited := io.LimitReader(src, maxFileSize+1)
	written, copyErr := io.Copy(io.MultiWriter(guarded, hasher), limited)
	if copyErr != nil {
		cleanupTemp()
		if errors.Is(copyErr, errInsufficientDiskSpace) {
			return uploadedItemJSON{}, http.StatusInsufficientStorage, "insufficient_disk_space", "insufficient disk space on host"
		}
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

	finalName, err := s.commitUniqueFile(dir, tmpPath, safeName)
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

// commitUniqueFile holds commitMu across both the atomic os.Link path and the
// hardlink-unsupported os.Rename fallback so concurrent uploads cannot overwrite.
func (s *Server) commitUniqueFile(dir, tmpPath, safeName string) (string, error) {
	s.commitMu.Lock()
	defer s.commitMu.Unlock()

	ext := filepath.Ext(safeName)
	stem := strings.TrimSuffix(safeName, ext)
	for attempt := 0; attempt < 1000; attempt++ {
		candidate := safeName
		if attempt > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, attempt+1, ext)
		}
		dest := filepath.Join(dir, candidate)
		if err := os.Link(tmpPath, dest); err == nil {
			_ = os.Remove(tmpPath)
			return candidate, nil
		} else if errors.Is(err, os.ErrExist) {
			continue
		} else if isHardlinkUnsupported(err) {
			return commitUniqueRenameLocked(dir, tmpPath, stem, ext)
		} else {
			return "", err
		}
	}
	return "", errors.New("could not allocate unique destination filename")
}

func commitUniqueRenameLocked(dir, tmpPath, stem, ext string) (string, error) {
	for attempt := 0; attempt < 1000; attempt++ {
		candidate := stem + ext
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
