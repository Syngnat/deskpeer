package filetransfer

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)


var (
	ErrClipboardFilesDisabled = errors.New("clipboard file transfers are disabled")
	ErrFileRejectedOrCanceled = errors.New("file transfer was rejected or canceled")
)

const (
	ChunkSize                  = 60 << 10
	MaxChunkFrameSize          = ChunkSize + chunkHeaderSize
	maxBufferedBytes           = 512 << 10
	MaxFileSize                = int64(64) << 30
	MaxClipboardFiles          = 32
	MaxClipboardPasteFiles     = 256
	MaxClipboardBatchBytes     = int64(2 << 30)
	maxActiveTransfers         = 16
	maxPendingClipboardBatches = 16
	maxAuthorizedPasteBatches  = 16
	maxRejectedClipboardIDs    = 256
	PurposeClipboard           = "clipboard"
	PurposeClipboardPaste      = "clipboard_paste"
	ClipboardStagingSubdir     = ".deskpeer-clipboard"

	frameManifest byte = 1
	frameChunk    byte = 2
	frameComplete byte = 3
	frameCancel   byte = 4

	chunkHeaderSize = 1 + 32 + 8
)

type Manifest struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256,omitempty"`
	Modified    time.Time `json:"modified,omitempty"`
	Purpose     string    `json:"purpose,omitempty"`
	BatchID     string    `json:"batch_id,omitempty"`
	BatchIndex  int       `json:"batch_index,omitempty"`
	BatchCount  int       `json:"batch_count,omitempty"`
	DestDir     string    `json:"dest_dir,omitempty"`
	RelPath     string    `json:"rel_path,omitempty"`
	TransferID  string    `json:"transfer_id,omitempty"`
	Offset      int64     `json:"offset,omitempty"`
	ResumeKey   string    `json:"resume_key,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
}

type SendOptions struct {
	Purpose         string
	BatchID         string
	BatchIndex      int
	BatchCount      int
	DestDir         string
	RelPath         string
	TransferID      string
	StreamingSHA256 bool
	ResumeOffset    int64
	ResumeKey       string
	Fingerprint     string
	MaxFileSize     int64
	CancelReason    func() string
}

type Complete struct {
	ID          string `json:"id"`
	SHA256      string `json:"sha256,omitempty"`
	RangeSHA256 string `json:"range_sha256,omitempty"`
}

type Cancel struct {
	ID     string `json:"id"`
	Reason string `json:"reason,omitempty"`
}

type Event struct {
	Type         string
	Path         string
	Manifest     Manifest
	Sent         int64
	Total        int64
	CancelReason string
}

type SendFunc func([]byte) error
type BufferedFunc func() uint64
type ProgressFunc func(event Event)

func EncodeManifest(manifest Manifest) ([]byte, error) {
	payload, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	return append([]byte{frameManifest}, payload...), nil
}

func EncodeComplete(complete Complete) ([]byte, error) {
	payload, err := json.Marshal(complete)
	if err != nil {
		return nil, err
	}
	return append([]byte{frameComplete}, payload...), nil
}

func EncodeCancel(cancel Cancel) ([]byte, error) {
	payload, err := json.Marshal(cancel)
	if err != nil {
		return nil, err
	}
	return append([]byte{frameCancel}, payload...), nil
}

func EncodeChunk(id string, offset int64, payload []byte) ([]byte, error) {
	if len(id) != 32 {
		return nil, errors.New("file id must be 32 hex characters")
	}
	if offset < 0 {
		return nil, errors.New("file offset is negative")
	}
	out := make([]byte, chunkHeaderSize+len(payload))
	out[0] = frameChunk
	copy(out[1:33], id)
	binary.BigEndian.PutUint64(out[33:41], uint64(offset))
	copy(out[41:], payload)
	return out, nil
}

func Decode(data []byte) (Type string, manifest Manifest, complete Complete, cancel Cancel, id string, offset int64, payload []byte, err error) {
	if len(data) == 0 {
		return "", Manifest{}, Complete{}, Cancel{}, "", 0, nil, errors.New("empty file frame")
	}
	switch data[0] {
	case frameManifest:
		Type = "manifest"
		err = json.Unmarshal(data[1:], &manifest)
		id = manifest.ID
	case frameComplete:
		Type = "complete"
		err = json.Unmarshal(data[1:], &complete)
		id = complete.ID
	case frameCancel:
		Type = "cancel"
		err = json.Unmarshal(data[1:], &cancel)
		id = cancel.ID
	case frameChunk:
		Type = "chunk"
		if len(data) < chunkHeaderSize {
			err = errors.New("file chunk is too short")
			return
		}
		id = string(data[1:33])
		offset = int64(binary.BigEndian.Uint64(data[33:41]))
		payload = data[chunkHeaderSize:]
	default:
		err = errors.New("unknown file frame type")
	}
	return
}

func validateManifest(manifest Manifest) error {
	if manifest.Purpose != "" && manifest.Purpose != PurposeClipboard && manifest.Purpose != PurposeClipboardPaste {
		return errors.New("unknown file transfer purpose")
	}
	isClipboard := manifest.Purpose == PurposeClipboard || manifest.Purpose == PurposeClipboardPaste
	if manifest.Purpose == PurposeClipboard {
		if len(manifest.BatchID) != 32 || manifest.BatchCount < 1 || manifest.BatchCount > MaxClipboardFiles || manifest.BatchIndex < 0 || manifest.BatchIndex >= manifest.BatchCount {
			return errors.New("clipboard batch metadata is invalid")
		}
		if strings.TrimSpace(manifest.DestDir) != "" || strings.TrimSpace(manifest.RelPath) != "" || strings.TrimSpace(manifest.TransferID) != "" {
			return errors.New("clipboard transfer must not specify custom destination")
		}
	} else if manifest.Purpose == PurposeClipboardPaste {
		if !IsValidHex32(manifest.BatchID) || manifest.BatchCount < 1 || manifest.BatchCount > MaxClipboardPasteFiles || manifest.BatchIndex < 0 || manifest.BatchIndex >= manifest.BatchCount {
			return errors.New("clipboard paste batch metadata is invalid")
		}
		if strings.TrimSpace(manifest.DestDir) != "" || strings.TrimSpace(manifest.TransferID) != "" {
			return errors.New("clipboard paste transfer must not specify custom destination")
		}
	} else if manifest.BatchID != "" || manifest.BatchIndex != 0 || manifest.BatchCount != 0 {
		return errors.New("batch metadata requires clipboard purpose")
	}
	if len(manifest.TransferID) > 64 {
		return errors.New("transfer id is too long")
	}
	if strings.TrimSpace(manifest.RelPath) != "" {
		if _, err := SafeRelPath(manifest.RelPath); err != nil {
			return err
		}
	}
	if len(manifest.ID) != 32 {
		return errors.New("file id must be 32 hex characters")
	}
	if manifest.Size < 0 || manifest.Size > MaxFileSize {
		return errors.New("file size is outside the allowed range")
	}
	if isClipboard {
		if manifest.Size > MaxClipboardBatchBytes {
			return errors.New("clipboard file exceeds 2 GiB")
		}
		if manifest.Offset != 0 || strings.TrimSpace(manifest.ResumeKey) != "" || strings.TrimSpace(manifest.Fingerprint) != "" {
			return errors.New("clipboard transfer must not specify resume metadata")
		}
		if !isValidSHA256Hex(manifest.SHA256) {
			return errors.New("file checksum must be SHA-256 hex")
		}
	} else {
		if manifest.Offset < 0 || manifest.Offset > manifest.Size {
			return errors.New("file resume offset is outside file size")
		}
		if rk := strings.TrimSpace(manifest.ResumeKey); rk != "" && !IsValidResumeKey(rk) {
			return errors.New("invalid resume key")
		}
		if fp := strings.TrimSpace(manifest.Fingerprint); fp != "" && (!strings.HasPrefix(fp, ResumeFingerprintPrefix) || len(fp) != len(ResumeFingerprintPrefix)+64) {
			return errors.New("invalid file fingerprint")
		}
		if manifest.Offset > 0 {
			if strings.TrimSpace(manifest.ResumeKey) == "" || strings.TrimSpace(manifest.Fingerprint) == "" {
				return errors.New("resumed transfer requires resume_key and fingerprint")
			}
			if strings.TrimSpace(manifest.SHA256) != "" {
				return errors.New("resumed transfer must use streaming range checksum")
			}
		} else if strings.TrimSpace(manifest.SHA256) != "" && !isValidSHA256Hex(manifest.SHA256) {
			return errors.New("file checksum must be SHA-256 hex")
		}
	}
	_, err := SafeName(manifest.Name)
	return err
}

// SafeRelPath validates a forward-slash relative path for folder uploads and
// downloads (e.g. "project/src/main.go"). It rejects absolute paths,
// backslashes, traversal segments, drive prefixes, and excessive nesting.
func SafeRelPath(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasSuffix(rel, "/") || strings.Contains(rel, `\`) {
		return "", errors.New("invalid relative file path")
	}
	parts := strings.Split(rel, "/")
	if len(parts) == 0 || len(parts) > 16 {
		return "", errors.New("relative path exceeds maximum depth")
	}
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.Contains(part, ":") {
			return "", errors.New("invalid relative path segment")
		}
		safe, err := SafeName(part)
		if err != nil {
			return "", err
		}
		cleaned = append(cleaned, safe)
	}
	return strings.Join(cleaned, "/"), nil
}

func SafeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\\`) {
		return "", errors.New("invalid file name")
	}
	var cleaned strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) {
			cleaned.WriteByte('_')
			continue
		}
		cleaned.WriteRune(r)
	}
	name = strings.TrimRight(cleaned.String(), ". ")
	if name == "" {
		return "", errors.New("invalid file name")
	}
	if len(name) > 200 {
		return "", errors.New("file name is too long")
	}
	upper := strings.ToUpper(name)
	stem, _, _ := strings.Cut(upper, ".")
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "COM鹿", "COM虏", "COM鲁",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "LPT鹿", "LPT虏", "LPT鲁":
		return "", errors.New("reserved file name")
	}
	return name, nil
}

func linkOrRenameUnique(tempPath, baseDir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	candidate := filepath.Join(baseDir, name)
	for i := 0; i < 10000; i++ {
		if i > 0 {
			candidate = filepath.Join(baseDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		err := os.Link(tempPath, candidate)
		if err == nil {
			_ = os.Remove(tempPath)
			return candidate, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if errors.Is(err, errors.ErrUnsupported) || errors.Is(err, os.ErrPermission) {
			break
		}
		break
	}
	dest := uniqueDestination(baseDir, name)
	if err := os.Rename(tempPath, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func uniqueDestination(baseDir, name string) string {
	dest := filepath.Join(baseDir, name)
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		return dest
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(baseDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(baseDir, fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano(), ext))
}

func randomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand failed")
	}
	return hex.EncodeToString(b[:])
}
