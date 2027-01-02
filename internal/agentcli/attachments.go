package agentcli

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	maxInlineMultimodalImageBytes = 5 * 1024 * 1024
	maxTotalInlineMultimodalBytes = 12 * 1024 * 1024
)

// AttachmentsDirName is the hidden staging subdirectory created inside the
// selected authorized workspace to store files and images uploaded during a
// remote Agent CLI session.
const AttachmentsDirName = ".deskpeer-attachments"

// StagedAttachment represents a host-verified attachment file staged inside
// the active workspace directory. Paths are populated exclusively by the host
// upload manager and never taken from client input.
type StagedAttachment struct {
	ID       string
	Name     string
	MimeType string
	Size     int64
	IsImage  bool
	AbsPath  string
	RelPath  string
}

var imageExtensions = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".webp": true,
	".gif":  true,
	".bmp":  true,
	".heic": true,
	".heif": true,
	".avif": true,
	".tif":  true,
	".tiff": true,
}

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true,
	"COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true,
	"LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// IsImageAttachment reports whether an attachment should be treated as an image
// based on its MIME type or file extension.
func IsImageAttachment(name, mimeType string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if strings.HasPrefix(mt, "image/") && mt != "image/svg+xml" {
		return true
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	return imageExtensions[ext]
}

// SanitizeAttachmentName returns a safe single-segment filename suitable for
// staging inside AttachmentsDirName across macOS, Linux, and Windows.
func SanitizeAttachmentName(raw string) string {
	s := strings.TrimSpace(raw)
	// Strip any client-side directory prefixes using both slash conventions.
	if idx := strings.LastIndexAny(s, `/\`); idx >= 0 {
		s = s[idx+1:]
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0 || unicode.IsControl(r):
			continue
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Trim(strings.TrimSpace(b.String()), ". ")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		cleaned = "attachment"
	}
	ext := filepath.Ext(cleaned)
	stem := strings.TrimSuffix(cleaned, ext)
	if stem == "" {
		stem = "attachment"
	}
	if windowsReservedNames[strings.ToUpper(stem)] {
		stem = "file_" + stem
	}
	const maxNameRunes = 96
	if len([]rune(ext)) > 16 {
		ext = ""
	}
	stemRunes := []rune(stem)
	maxStem := maxNameRunes - len([]rune(ext))
	if maxStem < 8 {
		maxStem = 8
	}
	if len(stemRunes) > maxStem {
		stem = string(stemRunes[:maxStem])
	}
	return stem + ext
}

// ImageAttachmentPaths returns the validated absolute paths of all staged image
// attachments (used by CLIs such as Codex that accept native -i/--image flags).
func ImageAttachmentPaths(attachments []StagedAttachment) []string {
	var out []string
	for _, att := range attachments {
		if att.IsImage && strings.TrimSpace(att.AbsPath) != "" {
			out = append(out, att.AbsPath)
		}
	}
	return out
}

// FormatPromptWithAttachments combines the user's prompt with structured
// references to staged workspace attachments so every Agent CLI can locate and
// inspect both images and files cleanly.
func FormatPromptWithAttachments(prompt string, attachments []StagedAttachment, kind string) string {
	if len(attachments) == 0 {
		return prompt
	}
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		hasImage := false
		hasFile := false
		for _, att := range attachments {
			if att.IsImage {
				hasImage = true
			} else {
				hasFile = true
			}
		}
		switch {
		case hasImage && !hasFile:
			trimmed = "Please inspect the attached image(s)."
		case !hasImage && hasFile:
			trimmed = "Please inspect the attached file(s)."
		default:
			trimmed = "Please inspect the attached image(s) and file(s)."
		}
	}

	var b strings.Builder
	b.WriteString(trimmed)
	b.WriteString("\n\n[Attached files in workspace]\n")
	isGemini := strings.EqualFold(strings.TrimSpace(kind), KindGemini)
	for _, att := range attachments {
		rel := strings.TrimSpace(att.RelPath)
		if rel == "" {
			rel = filepath.ToSlash(filepath.Join(AttachmentsDirName, SanitizeAttachmentName(att.Name)))
		}
		kindLabel := "file"
		if att.IsImage {
			kindLabel = "image"
		}
		pathRef := rel
		if isGemini {
			pathRef = "@" + rel
		}
		var meta []string
		if mt := strings.TrimSpace(att.MimeType); mt != "" {
			meta = append(meta, mt)
		}
		if att.Size > 0 {
			meta = append(meta, formatByteSize(att.Size))
		}
		if len(meta) > 0 {
			fmt.Fprintf(&b, "- %s: %s (%s)\n", kindLabel, pathRef, strings.Join(meta, ", "))
		} else {
			fmt.Fprintf(&b, "- %s: %s\n", kindLabel, pathRef)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func formatByteSize(n int64) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func detectImageMediaType(raw []byte, name, declaredMime string) string {
	switch {
	case len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return "image/png"
	case len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff:
		return "image/jpeg"
	case len(raw) >= 6 && (bytes.Equal(raw[:6], []byte("GIF87a")) || bytes.Equal(raw[:6], []byte("GIF89a"))):
		return "image/gif"
	case len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")):
		return "image/webp"
	case len(raw) >= 2 && bytes.Equal(raw[:2], []byte("BM")):
		return "image/bmp"
	}
	mt := strings.ToLower(strings.TrimSpace(declaredMime))
	if idx := strings.IndexByte(mt, ';'); idx > 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	if strings.HasPrefix(mt, "image/") && mt != "image/svg+xml" {
		if mt == "image/jpg" {
			return "image/jpeg"
		}
		return mt
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".heic":
		return "image/heic"
	case ".heif":
		return "image/heif"
	case ".avif":
		return "image/avif"
	case ".tif", ".tiff":
		return "image/tiff"
	default:
		return ""
	}
}

func isClaudeSupportedImageMediaType(mt string) bool {
	switch mt {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

type loadedInlineImage struct {
	data      string
	mediaType string
}

func loadInlineImageAttachments(realCwd string, attachments []StagedAttachment, claudeOnly bool) []loadedInlineImage {
	if len(attachments) == 0 {
		return nil
	}
	ws := stripWindowsVerbatimPrefix(filepath.Clean(strings.TrimSpace(realCwd)))
	var totalRaw int64
	var out []loadedInlineImage
	for _, att := range attachments {
		if !att.IsImage && !IsImageAttachment(att.Name, att.MimeType) {
			continue
		}
		if att.Size > maxInlineMultimodalImageBytes {
			continue
		}
		cand := stripWindowsVerbatimPrefix(strings.TrimSpace(att.AbsPath))
		if cand == "" && ws != "" && strings.TrimSpace(att.RelPath) != "" {
			cand = filepath.Join(ws, filepath.FromSlash(strings.TrimSpace(att.RelPath)))
		}
		if cand == "" || !filepath.IsAbs(cand) {
			continue
		}
		cand = filepath.Clean(cand)
		if ws != "" && !isPathWithinRoot(ws, cand) {
			continue
		}
		raw, err := readSafeRegularFileBounded(cand, maxInlineMultimodalImageBytes)
		if err != nil || len(raw) == 0 {
			continue
		}
		if totalRaw+int64(len(raw)) > maxTotalInlineMultimodalBytes {
			break
		}
		mt := detectImageMediaType(raw, nonEmptyStr(att.Name, cand), att.MimeType)
		if mt == "" || (claudeOnly && !isClaudeSupportedImageMediaType(mt)) {
			continue
		}
		totalRaw += int64(len(raw))
		out = append(out, loadedInlineImage{
			data:      base64.StdEncoding.EncodeToString(raw),
			mediaType: mt,
		})
	}
	return out
}

func acpSupportsImageBlocks(initResult map[string]any) bool {
	if initResult == nil {
		return false
	}
	if getBool(getMap(initResult, "promptCapabilities"), "image") {
		return true
	}
	if getBool(getMap(getMap(initResult, "agentCapabilities"), "promptCapabilities"), "image") {
		return true
	}
	return getBool(getMap(getMap(initResult, "capabilities"), "promptCapabilities"), "image")
}

func buildACPPromptContentBlocks(realCwd, prompt string, attachments []StagedAttachment, supportsImages bool) []map[string]any {
	blocks := []map[string]any{
		{"type": "text", "text": prompt},
	}
	if !supportsImages || len(attachments) == 0 {
		return blocks
	}
	for _, img := range loadInlineImageAttachments(realCwd, attachments, false) {
		blocks = append(blocks, map[string]any{
			"type":     "image",
			"data":     img.data,
			"mimeType": img.mediaType,
		})
	}
	return blocks
}

func buildClaudeUserContent(realCwd, prompt string, attachments []StagedAttachment) any {
	imgs := loadInlineImageAttachments(realCwd, attachments, true)
	if len(imgs) == 0 {
		return prompt
	}
	blocks := make([]map[string]any, 0, len(imgs)+1)
	for _, img := range imgs {
		blocks = append(blocks, map[string]any{
			"type": "image",
			"source": map[string]any{
				"type":       "base64",
				"media_type": img.mediaType,
				"data":       img.data,
			},
		})
	}
	blocks = append(blocks, map[string]any{
		"type": "text",
		"text": prompt,
	})
	return blocks
}
