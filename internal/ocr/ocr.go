package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	DefaultMaxBlocks = 300
	MaxAllowedBlocks = 800
)

var (
	ErrUnsupported = errors.New("native OCR is not supported on this host")
	ErrUnavailable = errors.New("OCR engine is unavailable on this host")
)

// Options configures host-side OCR recognition on a captured desktop image.
type Options struct {
	Language  string // optional BCP-47 (e.g. "zh-Hans", "en-US") or Tesseract lang (e.g. "chi_sim+eng")
	OffsetX   int    // added to recognized X/CenterX when recognizing a cropped sub-image
	OffsetY   int    // added to recognized Y/CenterY when recognizing a cropped sub-image
	MaxBlocks int
}

// RecognizeImage runs host-native OS OCR on img and returns text blocks with
// monitor-space pixel coordinates.
func RecognizeImage(ctx context.Context, img image.Image, opts Options) ([]protocol.OCRTextBlock, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if img == nil || img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		return nil, errors.New("non-empty image is required for OCR")
	}
	if opts.MaxBlocks <= 0 {
		opts.MaxBlocks = DefaultMaxBlocks
	} else if opts.MaxBlocks > MaxAllowedBlocks {
		opts.MaxBlocks = MaxAllowedBlocks
	}
	blocks, err := recognizeImageOS(ctx, img, opts)
	if err != nil {
		return nil, err
	}
	return SanitizeBlocks(blocks, opts.OffsetX, opts.OffsetY, opts.MaxBlocks), nil
}

// SanitizeBlocks normalizes text, applies crop offsets, computes CenterX/CenterY,
// and caps the slice to maxBlocks.
func SanitizeBlocks(blocks []protocol.OCRTextBlock, offsetX, offsetY, maxBlocks int) []protocol.OCRTextBlock {
	if maxBlocks <= 0 {
		maxBlocks = DefaultMaxBlocks
	}
	out := make([]protocol.OCRTextBlock, 0, min(len(blocks), maxBlocks))
	for _, b := range blocks {
		if len(out) >= maxBlocks {
			break
		}
		text := sanitizeOCRText(b.Text, 240)
		if text == "" {
			continue
		}
		if b.Width < 0 {
			b.Width = 0
		}
		if b.Height < 0 {
			b.Height = 0
		}
		x := b.X + offsetX
		y := b.Y + offsetY
		conf := b.Confidence
		if math.IsNaN(conf) || math.IsInf(conf, 0) || conf < 0 {
			conf = 0
		} else if conf > 1 {
			conf = 1
		}
		out = append(out, protocol.OCRTextBlock{
			Text:       text,
			X:          x,
			Y:          y,
			Width:      b.Width,
			Height:     b.Height,
			CenterX:    x + b.Width/2,
			CenterY:    y + b.Height/2,
			Confidence: math.Round(conf*1000) / 1000,
		})
	}
	return out
}

func sanitizeOCRText(raw string, maxRunes int) string {
	var b strings.Builder
	count := 0
	lastSpace := true
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			if !lastSpace && count < maxRunes {
				b.WriteByte(' ')
				count++
				lastSpace = true
			}
			continue
		}
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

func writeTempOCRImagePNG(img image.Image) (string, func(), error) {
	f, err := os.CreateTemp("", "deskpeer-ocr-*.png")
	if err != nil {
		return "", nil, err
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }
	_ = f.Chmod(0o600)
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

// ParseWinRTOCRJSON parses the JSON array produced by Windows WinRT OcrEngine.
func ParseWinRTOCRJSON(raw []byte) ([]protocol.OCRTextBlock, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	// PowerShell ConvertTo-Json emits an object instead of an array for single-item output.
	if strings.HasPrefix(trimmed, "{") {
		var single protocol.OCRTextBlock
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, err
		}
		return []protocol.OCRTextBlock{single}, nil
	}
	var blocks []protocol.OCRTextBlock
	if err := json.Unmarshal([]byte(trimmed), &blocks); err != nil {
		return nil, err
	}
	return blocks, nil
}

// ParseVisionJSON converts Apple Vision VNRecognizeTextRequest normalized
// bottom-left bounding boxes (0..1) into top-left pixel coordinates.
func ParseVisionJSON(raw []byte, imgW, imgH int) ([]protocol.OCRTextBlock, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var items []struct {
		Text       string  `json:"text"`
		X          float64 `json:"x"`
		Y          float64 `json:"y"`
		Width      float64 `json:"width"`
		Height     float64 `json:"height"`
		Confidence float64 `json:"confidence"`
	}
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return nil, err
	}
	out := make([]protocol.OCRTextBlock, 0, len(items))
	for _, it := range items {
		px := int(math.Round(it.X * float64(imgW)))
		pw := int(math.Round(it.Width * float64(imgW)))
		ph := int(math.Round(it.Height * float64(imgH)))
		// Vision origin is bottom-left; flip Y to standard top-left screen coordinates.
		py := int(math.Round((1.0 - it.Y - it.Height) * float64(imgH)))
		if px < 0 {
			px = 0
		}
		if py < 0 {
			py = 0
		}
		out = append(out, protocol.OCRTextBlock{
			Text:       it.Text,
			X:          px,
			Y:          py,
			Width:      pw,
			Height:     ph,
			Confidence: it.Confidence,
		})
	}
	return out, nil
}

// ParseTesseractTSV groups word-level `tesseract ... tsv` output into line
// bounding boxes with averaged confidence scores in [0, 1].
func ParseTesseractTSV(tsv string) []protocol.OCRTextBlock {
	type lineKey struct {
		page, block, par, line int
	}
	type lineAccum struct {
		words      []string
		minX, minY int
		maxX, maxY int
		confSum    float64
		confCount  int
	}
	var order []lineKey
	lines := make(map[lineKey]*lineAccum)

	for i, rawLine := range strings.Split(strings.ReplaceAll(tsv, "\r\n", "\n"), "\n") {
		if i == 0 || strings.TrimSpace(rawLine) == "" {
			continue
		}
		cols := strings.Split(rawLine, "\t")
		if len(cols) < 12 {
			continue
		}
		text := strings.TrimSpace(cols[11])
		if text == "" {
			continue
		}
		page, _ := strconv.Atoi(cols[1])
		block, _ := strconv.Atoi(cols[2])
		par, _ := strconv.Atoi(cols[3])
		line, _ := strconv.Atoi(cols[4])
		left, errL := strconv.Atoi(cols[6])
		top, errT := strconv.Atoi(cols[7])
		width, errW := strconv.Atoi(cols[8])
		height, errH := strconv.Atoi(cols[9])
		if errL != nil || errT != nil || errW != nil || errH != nil || width <= 0 || height <= 0 {
			continue
		}
		conf, _ := strconv.ParseFloat(cols[10], 64)
		if conf < 0 {
			conf = 0
		}
		key := lineKey{page: page, block: block, par: par, line: line}
		acc, ok := lines[key]
		if !ok {
			acc = &lineAccum{
				minX: left,
				minY: top,
				maxX: left + width,
				maxY: top + height,
			}
			lines[key] = acc
			order = append(order, key)
		} else {
			if left < acc.minX {
				acc.minX = left
			}
			if top < acc.minY {
				acc.minY = top
			}
			if left+width > acc.maxX {
				acc.maxX = left + width
			}
			if top+height > acc.maxY {
				acc.maxY = top + height
			}
		}
		acc.words = append(acc.words, text)
		acc.confSum += conf / 100.0
		acc.confCount++
	}

	out := make([]protocol.OCRTextBlock, 0, len(order))
	for _, k := range order {
		acc := lines[k]
		avgConf := 0.0
		if acc.confCount > 0 {
			avgConf = acc.confSum / float64(acc.confCount)
		}
		out = append(out, protocol.OCRTextBlock{
			Text:       strings.Join(acc.words, " "),
			X:          acc.minX,
			Y:          acc.minY,
			Width:      acc.maxX - acc.minX,
			Height:     acc.maxY - acc.minY,
			Confidence: avgConf,
		})
	}
	return out
}
