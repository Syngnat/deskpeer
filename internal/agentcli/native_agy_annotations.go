package agentcli

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/winlock"
)

type pbtxtTimestamp struct {
	set     bool
	seconds int64
	nanos   int32
}

func (t pbtxtTimestamp) compare(other pbtxtTimestamp) int {
	if t.set != other.set {
		if t.set {
			return 1
		}
		return -1
	}
	if !t.set {
		return 0
	}
	if t.seconds != other.seconds {
		if t.seconds > other.seconds {
			return 1
		}
		return -1
	}
	if t.nanos != other.nanos {
		if t.nanos > other.nanos {
			return 1
		}
		return -1
	}
	return 0
}

type agyAnnotationMeta struct {
	found       bool
	hasArchived bool
	archived    bool
	archivalTS  pbtxtTimestamp
	lastViewTS  pbtxtTimestamp
	modTime     int64
	title       string
}

// verifySafeDirChainUnderHome walks each relative path segment under home and
// rejects symlinks, NTFS junctions, and reparse points on every traversed
// directory without failing on system/profile junctions above home itself.
func verifySafeDirChainUnderHome(home string, segments ...string) (string, bool) {
	cur := filepath.Clean(strings.TrimSpace(home))
	if cur == "" || cur == "." {
		return "", false
	}
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\`) {
			return "", false
		}
		cur = filepath.Join(cur, seg)
		if winlock.IsReparsePoint(cur) {
			return "", false
		}
		info, err := os.Lstat(cur)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", false
		}
	}
	return cur, true
}

func lstatRegularNoReparse(path string) (os.FileInfo, bool) {
	if winlock.IsReparsePoint(path) {
		return nil, false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	return info, true
}

// readAntigravityAnnotation loads conversation annotation metadata (archive
// status and user-renamed title) from ~/.gemini/antigravity/annotations and
// ~/.gemini/antigravity-cli/annotations without following symlinks or junctions
// under home.
func readAntigravityAnnotation(home, convID string) agyAnnotationMeta {
	if strings.TrimSpace(home) == "" {
		return agyAnnotationMeta{}
	}
	safeID, err := validateSafeConversationFilename(convID)
	if err != nil {
		return agyAnnotationMeta{}
	}
	clientAnn := readAntigravityAnnotationFile(home, "antigravity", safeID+".pbtxt")
	cliAnn := readAntigravityAnnotationFile(home, "antigravity-cli", safeID+".pbtxt")
	return mergeAntigravityAnnotations(clientAnn, cliAnn)
}

func readAntigravityAnnotationFile(home, storeDir, filename string) agyAnnotationMeta {
	annDir, ok := verifySafeDirChainUnderHome(home, ".gemini", storeDir, "annotations")
	if !ok {
		return agyAnnotationMeta{}
	}
	fullPath := filepath.Join(annDir, filename)
	info, ok := lstatRegularNoReparse(fullPath)
	if !ok || info.Size() > maxAntigravityAnnotationBytes {
		return agyAnnotationMeta{}
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return agyAnnotationMeta{}
	}
	defer f.Close()

	fInfo, err := f.Stat()
	if err != nil || !fInfo.Mode().IsRegular() || !os.SameFile(info, fInfo) || fInfo.Size() > maxAntigravityAnnotationBytes {
		return agyAnnotationMeta{}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxAntigravityAnnotationBytes+1))
	if err != nil || int64(len(data)) > maxAntigravityAnnotationBytes {
		return agyAnnotationMeta{}
	}
	meta := parseAntigravityAnnotationPBTXT(data)
	meta.found = true
	meta.modTime = fInfo.ModTime().UnixNano()
	return meta
}

func mergeAntigravityAnnotations(clientAnn, cliAnn agyAnnotationMeta) agyAnnotationMeta {
	if !clientAnn.found {
		return cliAnn
	}
	if !cliAnn.found {
		return clientAnn
	}
	// Resolve authoritative archive state between Desktop Client and CLI stores:
	// 1. Newer explicit archival_status_timestamp (seconds + nanos) always wins.
	// 2. Otherwise, newer file modTime wins (EnsureAgyConversationImported preserves src mtime,
	//    so any subsequent Desktop edit/unarchive/rename outranks the frozen CLI snapshot).
	// 3. Otherwise, newer last_user_view_time (seconds + nanos) wins.
	// 4. When all timestamps are tied, explicit archived field wins; ties default to Desktop Client.
	primary, secondary := clientAnn, cliAnn
	switch {
	case cliAnn.archivalTS.compare(clientAnn.archivalTS) != 0:
		if cliAnn.archivalTS.compare(clientAnn.archivalTS) > 0 {
			primary, secondary = cliAnn, clientAnn
		}
	case cliAnn.modTime != clientAnn.modTime:
		if cliAnn.modTime > clientAnn.modTime {
			primary, secondary = cliAnn, clientAnn
		}
	case cliAnn.lastViewTS.compare(clientAnn.lastViewTS) != 0:
		if cliAnn.lastViewTS.compare(clientAnn.lastViewTS) > 0 {
			primary, secondary = cliAnn, clientAnn
		}
	case cliAnn.hasArchived != clientAnn.hasArchived:
		if cliAnn.hasArchived {
			primary, secondary = cliAnn, clientAnn
		}
	}
	out := primary
	// Prefer a newer non-empty rename (higher modTime) if titles differ.
	if secondary.title != "" && (out.title == "" || secondary.modTime > primary.modTime) {
		out.title = secondary.title
	}
	return out
}
