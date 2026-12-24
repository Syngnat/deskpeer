package clipboard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/bits"
)

const (
	dibHeaderInfoSize = 40
	dibHeaderV2Size   = 52
	dibHeaderV3Size   = 56
	dibHeaderV4Size   = 108
	dibHeaderV5Size   = 124

	biRGB       = 0
	biBitfields = 3

	dibLCSsRGB      = 0x73524742 // 'sRGB' (LCS_sRGB)
	dibIntentImages = 4          // LCS_GM_IMAGES
	dibDefaultPPM   = 3780       // ~96 DPI

	maxDIBDimension = 16384
	maxDIBPixels    = 32_000_000
	maxDIBRawBytes  = maxDIBPixels*4 + 4096
)

var errDIBDimensionsExceedLimit = errors.New("image dimensions exceed Windows DIB limit")

type windowsClipboardImageSink interface {
	WritePNG(data []byte) error
	WriteDIBV5(data []byte) error
	WriteDIB(data []byte) error
}

type preparedWindowsClipboardImage struct {
	png   []byte
	dibV5 []byte
	dib   []byte
}

// prepareWindowsClipboardImage decodes a validated PNG payload into Windows
// CF_DIBV5 (32-bit BGRA with alpha) and CF_DIB (24-bit BI_RGB BGR composited
// over white) payloads BEFORE OpenClipboard is acquired. Windows never
// auto-synthesizes CF_DIB/CF_BITMAP from a custom registered "PNG" format, so
// publishing PNG + CF_DIBV5 + CF_DIB together ensures both modern alpha-aware
// apps and legacy Win32/GDI apps (WeChat, QQ, Paint, Office, Snipaste) can
// paste images while keeping the exact PNG bytes intact for SHA-256 echo
// suppression on readback.
func prepareWindowsClipboardImage(pngData []byte) (preparedWindowsClipboardImage, error) {
	if len(pngData) == 0 || len(pngData) > MaxBytes {
		return preparedWindowsClipboardImage{}, errors.New("clipboard image has invalid size")
	}
	dibV5, dib, err := encodePNGToDIBFormats(pngData)
	if err != nil {
		if errors.Is(err, errDIBDimensionsExceedLimit) {
			// Extremely large PNGs that still fit within MaxBytes compressed
			// can keep PNG-only without risking giant uncompressed DIB allocations.
			return preparedWindowsClipboardImage{png: pngData}, nil
		}
		return preparedWindowsClipboardImage{}, err
	}
	return preparedWindowsClipboardImage{
		png:   pngData,
		dibV5: dibV5,
		dib:   dib,
	}, nil
}

func writePreparedWindowsClipboardImage(sink windowsClipboardImageSink, img preparedWindowsClipboardImage) error {
	if err := sink.WritePNG(img.png); err != nil {
		return err
	}
	var dibV5Err, dibErr error
	if len(img.dibV5) > 0 {
		dibV5Err = sink.WriteDIBV5(img.dibV5)
	}
	if len(img.dib) > 0 {
		dibErr = sink.WriteDIB(img.dib)
	}
	if len(img.dib) > 0 && dibErr != nil && (len(img.dibV5) == 0 || dibV5Err != nil) {
		return dibErr
	}
	return nil
}

func encodePNGToDIBFormats(pngData []byte) (dibV5 []byte, dib []byte, err error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil {
		return nil, nil, fmt.Errorf("clipboard PNG is invalid: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, nil, errors.New("clipboard PNG has non-positive dimensions")
	}
	if cfg.Width > maxDIBDimension || cfg.Height > maxDIBDimension || int64(cfg.Width)*int64(cfg.Height) > maxDIBPixels {
		return nil, nil, fmt.Errorf("%w (%dx%d)", errDIBDimensionsExceedLimit, cfg.Width, cfg.Height)
	}
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return nil, nil, fmt.Errorf("decode clipboard PNG: %w", err)
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, nil, errors.New("clipboard PNG has non-positive bounds")
	}
	if w > maxDIBDimension || h > maxDIBDimension || int64(w)*int64(h) > maxDIBPixels {
		return nil, nil, fmt.Errorf("%w (%dx%d)", errDIBDimensionsExceedLimit, w, h)
	}

	stride32 := w * 4
	size32 := stride32 * h
	dibV5 = make([]byte, dibHeaderV5Size+size32)
	binary.LittleEndian.PutUint32(dibV5[0:4], dibHeaderV5Size)
	binary.LittleEndian.PutUint32(dibV5[4:8], uint32(int32(w)))
	binary.LittleEndian.PutUint32(dibV5[8:12], uint32(int32(h))) // bottom-up
	binary.LittleEndian.PutUint16(dibV5[12:14], 1)
	binary.LittleEndian.PutUint16(dibV5[14:16], 32)
	binary.LittleEndian.PutUint32(dibV5[16:20], biBitfields)
	binary.LittleEndian.PutUint32(dibV5[20:24], uint32(size32))
	binary.LittleEndian.PutUint32(dibV5[24:28], dibDefaultPPM)
	binary.LittleEndian.PutUint32(dibV5[28:32], dibDefaultPPM)
	binary.LittleEndian.PutUint32(dibV5[40:44], 0x00ff0000) // bV5RedMask
	binary.LittleEndian.PutUint32(dibV5[44:48], 0x0000ff00) // bV5GreenMask
	binary.LittleEndian.PutUint32(dibV5[48:52], 0x000000ff) // bV5BlueMask
	binary.LittleEndian.PutUint32(dibV5[52:56], 0xff000000) // bV5AlphaMask
	binary.LittleEndian.PutUint32(dibV5[56:60], dibLCSsRGB) // bV5CSType
	binary.LittleEndian.PutUint32(dibV5[108:112], dibIntentImages)

	stride24 := ((w*3 + 3) / 4) * 4
	size24 := stride24 * h
	dib = make([]byte, dibHeaderInfoSize+size24)
	binary.LittleEndian.PutUint32(dib[0:4], dibHeaderInfoSize)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(int32(w)))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(int32(h))) // bottom-up
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 24)
	binary.LittleEndian.PutUint32(dib[16:20], biRGB)
	binary.LittleEndian.PutUint32(dib[20:24], uint32(size24))
	binary.LittleEndian.PutUint32(dib[24:28], dibDefaultPPM)
	binary.LittleEndian.PutUint32(dib[28:32], dibDefaultPPM)

	writePixel := func(dst32, dst24 []byte, x int, r, g, b, a byte) {
		o32 := x * 4
		dst32[o32] = b
		dst32[o32+1] = g
		dst32[o32+2] = r
		dst32[o32+3] = a

		o24 := x * 3
		if a == 0xff {
			dst24[o24] = b
			dst24[o24+1] = g
			dst24[o24+2] = r
		} else if a == 0 {
			dst24[o24] = 0xff
			dst24[o24+1] = 0xff
			dst24[o24+2] = 0xff
		} else {
			inv := uint32(255 - a)
			au := uint32(a)
			dst24[o24] = byte((uint32(b)*au + 255*inv + 127) / 255)
			dst24[o24+1] = byte((uint32(g)*au + 255*inv + 127) / 255)
			dst24[o24+2] = byte((uint32(r)*au + 255*inv + 127) / 255)
		}
	}

	switch src := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			dstRowIdx := h - 1 - y
			dst32 := dibV5[dibHeaderV5Size+dstRowIdx*stride32 : dibHeaderV5Size+(dstRowIdx+1)*stride32]
			dst24 := dib[dibHeaderInfoSize+dstRowIdx*stride24 : dibHeaderInfoSize+(dstRowIdx+1)*stride24]
			srcOff := src.PixOffset(bounds.Min.X, bounds.Min.Y+y)
			srcRow := src.Pix[srcOff : srcOff+w*4]
			for x := 0; x < w; x++ {
				s := x * 4
				writePixel(dst32, dst24, x, srcRow[s], srcRow[s+1], srcRow[s+2], srcRow[s+3])
			}
		}
	case *image.RGBA:
		for y := 0; y < h; y++ {
			dstRowIdx := h - 1 - y
			dst32 := dibV5[dibHeaderV5Size+dstRowIdx*stride32 : dibHeaderV5Size+(dstRowIdx+1)*stride32]
			dst24 := dib[dibHeaderInfoSize+dstRowIdx*stride24 : dibHeaderInfoSize+(dstRowIdx+1)*stride24]
			srcOff := src.PixOffset(bounds.Min.X, bounds.Min.Y+y)
			srcRow := src.Pix[srcOff : srcOff+w*4]
			for x := 0; x < w; x++ {
				s := x * 4
				r, g, b, a := srcRow[s], srcRow[s+1], srcRow[s+2], srcRow[s+3]
				if a > 0 && a < 0xff {
					// Unpremultiply RGBA into straight NRGBA for CF_DIBV5.
					au := uint32(a)
					r = byte(min((uint32(r)*255+au/2)/au, 255))
					g = byte(min((uint32(g)*255+au/2)/au, 255))
					b = byte(min((uint32(b)*255+au/2)/au, 255))
				}
				writePixel(dst32, dst24, x, r, g, b, a)
			}
		}
	default:
		for y := 0; y < h; y++ {
			dstRowIdx := h - 1 - y
			dst32 := dibV5[dibHeaderV5Size+dstRowIdx*stride32 : dibHeaderV5Size+(dstRowIdx+1)*stride32]
			dst24 := dib[dibHeaderInfoSize+dstRowIdx*stride24 : dibHeaderInfoSize+(dstRowIdx+1)*stride24]
			for x := 0; x < w; x++ {
				c := color.NRGBAModel.Convert(img.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
				writePixel(dst32, dst24, x, c.R, c.G, c.B, c.A)
			}
		}
	}
	return dibV5, dib, nil
}

type windowsClipboardSource interface {
	HasPNG() bool
	ReadPNG() ([]byte, error)
	HasDIBV5() bool
	ReadDIBV5() ([]byte, error)
	HasDIB() bool
	ReadDIB() ([]byte, error)
	HasHDrop() bool
	ReadHDrop() ([]string, error)
	HasUnicodeText() bool
	ReadUnicodeText() ([]byte, error)
}

// readWindowsClipboard enforces image-over-HDROP precedence on Windows:
//  1. Registered "PNG"
//  2. CF_DIBV5 (17) -> decodeDIBToPNG
//  3. CF_DIB   (8)  -> decodeDIBToPNG
//  4. CF_HDROP (15) -> KindFiles ONLY when NO image format is present on the clipboard
//  5. CF_UNICODETEXT (13) -> KindText
//
// Screenshot tools (e.g. PixPin, Snipaste, ShareX) frequently place both an
// image format (PNG/CF_DIBV5/CF_DIB) and a CF_HDROP temp file path on the
// clipboard. Never falling through to CF_HDROP when any image format is
// advertised ensures corrupt or oversized screenshots are never uploaded as files.
func readWindowsClipboard(src windowsClipboardSource) (Kind, []byte, error) {
	hasImage := src.HasPNG() || src.HasDIBV5() || src.HasDIB()
	var imageErr error

	if src.HasPNG() {
		raw, err := src.ReadPNG()
		if err != nil {
			imageErr = err
		} else {
			trimmed := trimPNGIEND(raw)
			if len(trimmed) == 0 || len(trimmed) > MaxBytes {
				imageErr = errors.New("clipboard PNG has invalid size")
			} else if _, err := png.DecodeConfig(bytes.NewReader(trimmed)); err != nil {
				imageErr = fmt.Errorf("clipboard PNG is invalid: %w", err)
			} else {
				return KindPNG, trimmed, nil
			}
		}
	}

	if src.HasDIBV5() {
		raw, err := src.ReadDIBV5()
		if err != nil {
			imageErr = err
		} else if encoded, err := decodeDIBToPNG(raw); err != nil {
			imageErr = err
		} else {
			return KindPNG, encoded, nil
		}
	}

	if src.HasDIB() {
		raw, err := src.ReadDIB()
		if err != nil {
			imageErr = err
		} else if encoded, err := decodeDIBToPNG(raw); err != nil {
			imageErr = err
		} else {
			return KindPNG, encoded, nil
		}
	}

	if hasImage {
		if imageErr == nil {
			imageErr = errors.New("clipboard image is unavailable")
		}
		return 0, nil, imageErr
	}

	if src.HasHDrop() {
		if paths, err := src.ReadHDrop(); err == nil && len(paths) > 0 {
			if data, err := EncodeFiles(paths); err == nil {
				return KindFiles, data, nil
			}
		}
	}

	if src.HasUnicodeText() {
		text, err := src.ReadUnicodeText()
		if err != nil {
			return 0, nil, err
		}
		if len(text) == 0 || len(text) > MaxBytes {
			return 0, nil, errors.New("clipboard text has invalid size")
		}
		return KindText, text, nil
	}

	return 0, nil, errors.New("clipboard has no supported content")
}

// decodeDIBToPNG decodes a Windows CF_DIB (8) or CF_DIBV5 (17) bitmap payload
// (BITMAPINFOHEADER 40B, BITMAPV4HEADER 108B, or BITMAPV5HEADER 124B) into a
// PNG image bounded by MaxBytes.
func decodeDIBToPNG(dib []byte) ([]byte, error) {
	if len(dib) < dibHeaderInfoSize {
		return nil, errors.New("DIB header is truncated")
	}
	headerSize := binary.LittleEndian.Uint32(dib[0:4])
	if headerSize != dibHeaderInfoSize && headerSize != dibHeaderV2Size && headerSize != dibHeaderV3Size && headerSize != dibHeaderV4Size && headerSize != dibHeaderV5Size {
		return nil, fmt.Errorf("unsupported DIB header size %d", headerSize)
	}
	if uint64(headerSize) > uint64(len(dib)) {
		return nil, errors.New("DIB header exceeds payload length")
	}

	rawWidth := int32(binary.LittleEndian.Uint32(dib[4:8]))
	rawHeight := int32(binary.LittleEndian.Uint32(dib[8:12]))
	planes := binary.LittleEndian.Uint16(dib[12:14])
	bitCount := binary.LittleEndian.Uint16(dib[14:16])
	compression := binary.LittleEndian.Uint32(dib[16:20])
	clrUsed := binary.LittleEndian.Uint32(dib[32:36])

	if planes != 1 {
		return nil, fmt.Errorf("unsupported DIB plane count %d", planes)
	}
	if bitCount != 24 && bitCount != 32 {
		return nil, fmt.Errorf("unsupported DIB bit depth %d", bitCount)
	}
	if compression != biRGB && compression != biBitfields {
		return nil, fmt.Errorf("unsupported DIB compression %d", compression)
	}
	if compression == biBitfields && bitCount != 32 {
		return nil, errors.New("DIB BI_BITFIELDS requires 32-bit pixels")
	}
	if rawWidth <= 0 || rawHeight == 0 {
		return nil, errors.New("DIB has non-positive dimensions")
	}
	topDown := rawHeight < 0
	width64 := int64(rawWidth)
	height64 := int64(rawHeight)
	if height64 < 0 {
		height64 = -height64
	}
	if width64 > maxDIBDimension || height64 > maxDIBDimension {
		return nil, fmt.Errorf("DIB dimensions %dx%d exceed %d limit", width64, height64, maxDIBDimension)
	}
	if width64*height64 > maxDIBPixels {
		return nil, fmt.Errorf("DIB pixel count %d exceeds %d limit", width64*height64, maxDIBPixels)
	}
	if clrUsed > 1<<16 {
		return nil, errors.New("DIB color table size is invalid")
	}

	pixelOffset := int64(headerSize)
	var rMask, gMask, bMask, aMask uint32
	useMasks := false
	hasAlpha := false

	if compression == biBitfields {
		useMasks = true
		if headerSize == dibHeaderInfoSize {
			if int64(len(dib)) < pixelOffset+12 {
				return nil, errors.New("DIB bitfield masks are truncated")
			}
			rMask = binary.LittleEndian.Uint32(dib[40:44])
			gMask = binary.LittleEndian.Uint32(dib[44:48])
			bMask = binary.LittleEndian.Uint32(dib[48:52])
			pixelOffset += 12
		} else {
			rMask = binary.LittleEndian.Uint32(dib[40:44])
			gMask = binary.LittleEndian.Uint32(dib[44:48])
			bMask = binary.LittleEndian.Uint32(dib[48:52])
			if headerSize >= dibHeaderV3Size {
				aMask = binary.LittleEndian.Uint32(dib[52:56])
				hasAlpha = aMask != 0
			}
		}
	} else if bitCount == 32 {
		hasAlpha = true
	}
	pixelOffset += int64(clrUsed) * 4

	var rShift, rBits, gShift, gBits, bShift, bBits, aShift, aBits uint
	if useMasks {
		var ok bool
		if rShift, rBits, ok = parseBitMask(rMask); !ok {
			return nil, errors.New("DIB red bitfield mask is invalid")
		}
		if gShift, gBits, ok = parseBitMask(gMask); !ok {
			return nil, errors.New("DIB green bitfield mask is invalid")
		}
		if bShift, bBits, ok = parseBitMask(bMask); !ok {
			return nil, errors.New("DIB blue bitfield mask is invalid")
		}
		if rMask&gMask != 0 || rMask&bMask != 0 || gMask&bMask != 0 {
			return nil, errors.New("DIB RGB bitfield masks overlap")
		}
		if aMask != 0 {
			if aShift, aBits, ok = parseBitMask(aMask); !ok {
				return nil, errors.New("DIB alpha bitfield mask is invalid")
			}
			if aMask&(rMask|gMask|bMask) != 0 {
				return nil, errors.New("DIB alpha bitfield mask overlaps RGB")
			}
		}
	}

	width := int(width64)
	height := int(height64)
	var stride int64
	if bitCount == 24 {
		stride = ((width64*3 + 3) / 4) * 4
	} else {
		stride = width64 * 4
	}
	requiredEnd := pixelOffset + stride*height64
	if pixelOffset < 0 || stride <= 0 || requiredEnd > int64(len(dib)) {
		return nil, errors.New("DIB pixel data is truncated")
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	anyNonZeroAlpha := false

	for y := 0; y < height; y++ {
		srcRow := height - 1 - y
		if topDown {
			srcRow = y
		}
		rowOff := int(pixelOffset + int64(srcRow)*stride)
		dstRow := img.Pix[y*img.Stride : y*img.Stride+width*4]

		switch {
		case bitCount == 24:
			for x := 0; x < width; x++ {
				s := rowOff + x*3
				d := x * 4
				dstRow[d] = dib[s+2]
				dstRow[d+1] = dib[s+1]
				dstRow[d+2] = dib[s]
				dstRow[d+3] = 0xff
			}
		case !useMasks:
			for x := 0; x < width; x++ {
				s := rowOff + x*4
				d := x * 4
				a := dib[s+3]
				if a != 0 {
					anyNonZeroAlpha = true
				}
				dstRow[d] = dib[s+2]
				dstRow[d+1] = dib[s+1]
				dstRow[d+2] = dib[s]
				dstRow[d+3] = a
			}
		default:
			for x := 0; x < width; x++ {
				px := binary.LittleEndian.Uint32(dib[rowOff+x*4 : rowOff+x*4+4])
				d := x * 4
				dstRow[d] = extractMaskedByte(px, rMask, rShift, rBits)
				dstRow[d+1] = extractMaskedByte(px, gMask, gShift, gBits)
				dstRow[d+2] = extractMaskedByte(px, bMask, bShift, bBits)
				if hasAlpha {
					a := extractMaskedByte(px, aMask, aShift, aBits)
					if a != 0 {
						anyNonZeroAlpha = true
					}
					dstRow[d+3] = a
				} else {
					dstRow[d+3] = 0xff
				}
			}
		}
	}

	// Many Windows GDI / screenshot apps emit 32-bit BGRX with every alpha byte
	// set to 0x00. Promote all-zero alpha buffers to fully opaque 0xFF.
	if hasAlpha && !anyNonZeroAlpha {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 0xff
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode DIB as PNG: %w", err)
	}
	if buf.Len() > MaxBytes {
		buf.Reset()
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, img); err != nil {
			return nil, fmt.Errorf("encode DIB as PNG: %w", err)
		}
	}
	if buf.Len() == 0 || buf.Len() > MaxBytes {
		return nil, errors.New("encoded clipboard PNG exceeds 8 MiB")
	}
	return buf.Bytes(), nil
}

func parseBitMask(mask uint32) (shift, width uint, ok bool) {
	if mask == 0 {
		return 0, 0, false
	}
	shift = uint(bits.TrailingZeros32(mask))
	shifted := uint64(mask >> shift)
	if shifted&(shifted+1) != 0 {
		return 0, 0, false
	}
	return shift, uint(bits.OnesCount64(shifted)), true
}

func extractMaskedByte(pixel, mask uint32, shift, width uint) byte {
	if mask == 0 || width == 0 {
		return 0
	}
	v := (pixel & mask) >> shift
	if width == 8 {
		return byte(v)
	}
	if width > 8 {
		return byte(v >> (width - 8))
	}
	maxVal := uint32((1 << width) - 1)
	return byte((v*255 + maxVal/2) / maxVal)
}
