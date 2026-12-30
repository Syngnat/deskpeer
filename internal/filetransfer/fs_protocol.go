package filetransfer

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	FSMsgHello          = "hello"
	FSMsgRoots          = "roots"
	FSMsgList           = "list"
	FSMsgStat           = "stat"
	FSMsgSearch         = "search"
	FSMsgMkdir          = "mkdir"
	FSMsgRename         = "rename"
	FSMsgPatch          = "patch"
	FSMsgDelete         = "delete"
	FSMsgDownload       = "download"
	FSMsgDownloadAck    = "download_ack"
	FSMsgCancelTransfer = "cancel_transfer"
	FSMsgResumeQuery    = "resume_query"
	FSMsgResumeAck      = "resume_ack"

	FSCapResumeV1        = "resume_v1"
	FSCapStreamingSHA256 = "streaming_sha256"
	FSCapLargeFiles      = "large_files"

	// MaxFSFrameBytes keeps every JSON message sent over DataChannelFS strictly
	// under the 64 KiB WebRTC SCTP safe single-message payload budget (L-051).
	MaxFSFrameBytes = 52 << 10

	// MaxFolderTransferFiles and MaxFolderTransferBytes cap recursive directory
	// expansion for a single upload/download action to keep memory bounded.
	MaxFolderTransferFiles = 2000
	MaxFolderTransferBytes = int64(256) << 30

	maxPendingFSListAssemblies = 8
)

// FSRoot describes a quick-access shortcut or mounted drive/volume shown in
// the file manager's quick-access bar.
type FSRoot struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Path       string `json:"path"`
	Kind       string `json:"kind"` // "all" | "quick" | "drive"
	TotalBytes int64  `json:"total_bytes,omitempty"`
	FreeBytes  int64  `json:"free_bytes,omitempty"`
}

// FSEntry describes one file or directory row inside a file pane.
type FSEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	IsDir    bool   `json:"is_dir"`
	Size     int64  `json:"size"`
	ModTime  int64  `json:"mod_time"`
	Hidden   bool   `json:"hidden,omitempty"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// FSBreadcrumb is one clickable path segment in the pane navigation bar.
type FSBreadcrumb struct {
	Label string
	Path  string
}

// TransferItem is a flattened item produced by CollectTransferItems for
// recursive folder upload/download.
type TransferItem struct {
	LocalPath string
	RelPath   string // forward-slash relative path inside destination dir
	Size      int64
	IsDir     bool // true only for empty directories that still need creation
}

// FSMessage is the single JSON envelope exchanged on DataChannelFS ("fs").
type FSMessage struct {
	Type        string    `json:"type"`
	RequestID   string    `json:"request_id,omitempty"`
	Path        string    `json:"path,omitempty"`
	NewPath     string    `json:"new_path,omitempty"`
	Name        string    `json:"name,omitempty"`
	Paths       []string  `json:"paths,omitempty"`
	TransferID  string    `json:"transfer_id,omitempty"`
	OK          bool      `json:"ok,omitempty"`
	Error       string    `json:"error,omitempty"`
	ErrorCode   string    `json:"error_code,omitempty"`
	Platform    string    `json:"platform,omitempty"`
	DeviceName  string    `json:"device_name,omitempty"`
	Separator   string    `json:"separator,omitempty"`
	HomeDir     string    `json:"home_dir,omitempty"`
	DownloadDir string    `json:"download_dir,omitempty"`
	Roots       []FSRoot  `json:"roots,omitempty"`
	Parent      string    `json:"parent,omitempty"`
	Entries     []FSEntry `json:"entries,omitempty"`
	Entry       *FSEntry  `json:"entry,omitempty"`
	ChunkIdx    int       `json:"chunk_idx,omitempty"`
	ChunkCnt    int       `json:"chunk_cnt,omitempty"`
	FileCount   int       `json:"file_count,omitempty"`
	TotalBytes  int64     `json:"total_bytes,omitempty"`
	EmptyDirs   []string  `json:"empty_dirs,omitempty"`
	Query       string    `json:"query,omitempty"`
	MaxResults  int       `json:"max_results,omitempty"`
	OldText     string    `json:"old_text,omitempty"`
	NewText     string    `json:"new_text,omitempty"`
	ReplaceAll  bool      `json:"replace_all,omitempty"`
	Matches     int       `json:"matches,omitempty"`
	UseTrash     bool      `json:"use_trash,omitempty"`
	Confirm      bool      `json:"confirm,omitempty"`
	SHA256       string    `json:"sha256,omitempty"`
	Capabilities []string  `json:"capabilities,omitempty"`
	ResumeKey    string    `json:"resume_key,omitempty"`
	Fingerprint  string    `json:"fingerprint,omitempty"`
	FileSize     int64     `json:"file_size,omitempty"`
	DestDir      string    `json:"dest_dir,omitempty"`
	RelPath      string    `json:"rel_path,omitempty"`
	ResumeOffset int64     `json:"resume_offset,omitempty"`
	TailSHA256   string    `json:"tail_sha256,omitempty"`
	SkipRelPaths []string  `json:"skip_rel_paths,omitempty"`
}

func EncodeFSMessage(msg FSMessage) ([]byte, error) {
	if strings.TrimSpace(msg.Type) == "" {
		return nil, errors.New("fs message type is required")
	}
	return json.Marshal(msg)
}

func DecodeFSMessage(data []byte) (FSMessage, error) {
	if len(data) == 0 {
		return FSMessage{}, errors.New("empty fs message")
	}
	var msg FSMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return FSMessage{}, err
	}
	if strings.TrimSpace(msg.Type) == "" {
		return FSMessage{}, errors.New("fs message type is required")
	}
	return msg, nil
}

// EncodeFSListResponses splits a potentially large directory listing into one
// or more FSMessage JSON frames, each strictly <= MaxFSFrameBytes.
func EncodeFSListResponses(base FSMessage, entries []FSEntry) ([][]byte, error) {
	base.Type = FSMsgList
	base.Entries = nil
	base.ChunkIdx = 0
	base.ChunkCnt = 1
	if len(entries) == 0 {
		frame, err := json.Marshal(base)
		if err != nil {
			return nil, err
		}
		if len(frame) > MaxFSFrameBytes {
			return nil, fmt.Errorf("fs list envelope exceeds %d bytes", MaxFSFrameBytes)
		}
		return [][]byte{frame}, nil
	}

	// Measure base envelope overhead conservatively (reserve 96 bytes for chunk counters).
	overheadBytes, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}
	budget := MaxFSFrameBytes - len(overheadBytes) - 96
	if budget < 256 {
		return nil, fmt.Errorf("fs list envelope overhead (%d bytes) leaves insufficient chunk budget", len(overheadBytes))
	}

	var batches [][]FSEntry
	var current []FSEntry
	currentBytes := 2 // "[]"
	for _, entry := range entries {
		encoded, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		addLen := len(encoded) + 1 // comma
		if len(current) > 0 && currentBytes+addLen > budget {
			batches = append(batches, current)
			current = nil
			currentBytes = 2
		}
		current = append(current, entry)
		currentBytes += addLen
	}
	if len(current) > 0 {
		batches = append(batches, current)
	}

	frames := make([][]byte, 0, len(batches))
	total := len(batches)
	for i, batch := range batches {
		msg := base
		msg.Entries = batch
		msg.ChunkIdx = i
		msg.ChunkCnt = total
		frame, err := json.Marshal(msg)
		if err != nil {
			return nil, err
		}
		if len(frame) > MaxFSFrameBytes {
			return nil, fmt.Errorf("fs list chunk %d exceeds %d bytes (%d)", i, MaxFSFrameBytes, len(frame))
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

type pendingFSList struct {
	chunks   map[int][]FSEntry
	chunkCnt int
}

// FSListAssembler reassembles chunked FSMsgList responses keyed by RequestID.
type FSListAssembler struct {
	mu      sync.Mutex
	pending map[string]*pendingFSList
	order   []string
}

const maxFSListChunks = 4096

// Add ingests a list chunk. When all chunks for RequestID have arrived it
// returns the merged slice in chunk order and true.
func (a *FSListAssembler) Add(msg FSMessage) ([]FSEntry, bool) {
	if msg.ChunkCnt <= 1 {
		return append([]FSEntry(nil), msg.Entries...), true
	}
	if msg.ChunkCnt > maxFSListChunks {
		return nil, false
	}
	if msg.ChunkIdx < 0 || msg.ChunkIdx >= msg.ChunkCnt || msg.RequestID == "" {
		return append([]FSEntry(nil), msg.Entries...), true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending == nil {
		a.pending = make(map[string]*pendingFSList)
	}
	st := a.pending[msg.RequestID]
	if st == nil || st.chunkCnt != msg.ChunkCnt {
		for len(a.pending) >= maxPendingFSListAssemblies && len(a.order) > 0 {
			oldest := a.order[0]
			a.order = a.order[1:]
			delete(a.pending, oldest)
		}
		initCap := msg.ChunkCnt
		if initCap > 64 {
			initCap = 64
		}
		st = &pendingFSList{
			chunks:   make(map[int][]FSEntry, initCap),
			chunkCnt: msg.ChunkCnt,
		}
		a.pending[msg.RequestID] = st
		a.order = append(a.order, msg.RequestID)
	}
	st.chunks[msg.ChunkIdx] = append([]FSEntry(nil), msg.Entries...)
	if len(st.chunks) < st.chunkCnt {
		return nil, false
	}
	var merged []FSEntry
	for i := 0; i < st.chunkCnt; i++ {
		merged = append(merged, st.chunks[i]...)
	}
	delete(a.pending, msg.RequestID)
	for i, existing := range a.order {
		if existing == msg.RequestID {
			a.order = append(a.order[:i], a.order[i+1:]...)
			break
		}
	}
	return merged, true
}

// BuildBreadcrumbs turns a Windows or POSIX path into clickable breadcrumb
// segments starting with the virtual "all" root (Path == "").
func BuildBreadcrumbs(path, separator string) []FSBreadcrumb {
	crumbs := []FSBreadcrumb{{Label: "All", Path: ""}}
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return crumbs
	}
	isWindows := separator == `\` || (len(trimmed) >= 2 && trimmed[1] == ':' && ((trimmed[0] >= 'A' && trimmed[0] <= 'Z') || (trimmed[0] >= 'a' && trimmed[0] <= 'z'))) || strings.HasPrefix(trimmed, `\\`)
	if isWindows {
		norm := strings.ReplaceAll(trimmed, "/", `\`)
		norm = strings.TrimRight(norm, `\`)
		if len(norm) == 2 && norm[1] == ':' {
			crumbs = append(crumbs, FSBreadcrumb{Label: norm, Path: norm + `\`})
			return crumbs
		}
		if strings.HasPrefix(norm, `\\`) {
			rest := strings.TrimPrefix(norm, `\\`)
			parts := strings.Split(rest, `\`)
			if len(parts) >= 2 {
				acc := `\\` + parts[0] + `\` + parts[1]
				crumbs = append(crumbs, FSBreadcrumb{Label: acc, Path: acc})
				for _, seg := range parts[2:] {
					if seg == "" {
						continue
					}
					acc += `\` + seg
					crumbs = append(crumbs, FSBreadcrumb{Label: seg, Path: acc})
				}
				return crumbs
			}
		}
		parts := strings.Split(norm, `\`)
		acc := ""
		for i, seg := range parts {
			if seg == "" {
				continue
			}
			if i == 0 && len(seg) == 2 && seg[1] == ':' {
				acc = seg + `\`
				crumbs = append(crumbs, FSBreadcrumb{Label: seg, Path: acc})
				continue
			}
			if strings.HasSuffix(acc, `\`) {
				acc += seg
			} else if acc != "" {
				acc += `\` + seg
			} else {
				acc = seg
			}
			crumbs = append(crumbs, FSBreadcrumb{Label: seg, Path: acc})
		}
		return crumbs
	}

	// POSIX path
	if trimmed == "/" {
		crumbs = append(crumbs, FSBreadcrumb{Label: "/", Path: "/"})
		return crumbs
	}
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	acc := ""
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		acc += "/" + seg
		crumbs = append(crumbs, FSBreadcrumb{Label: seg, Path: acc})
	}
	return crumbs
}

// FormatFSSize formats byte counts compactly for file table columns.
func FormatFSSize(size int64, isDir bool) string {
	if isDir {
		return "--"
	}
	if size < 0 {
		return "0 B"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case size >= gb:
		return fmt.Sprintf("%.1f GB", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.1f KB", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

// FormatFSModTime formats a Unix timestamp as compact "MM-DD HH:MM".
func FormatFSModTime(unixSec int64) string {
	if unixSec <= 0 {
		return "--"
	}
	return time.Unix(unixSec, 0).Local().Format("01-02 15:04")
}
