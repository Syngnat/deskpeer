//go:build linux

package ocr

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os/exec"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const linuxTesseractTimeout = 10 * time.Second

func recognizeImageOS(parent context.Context, img image.Image, opts Options) ([]protocol.OCRTextBlock, error) {
	bin, err := exec.LookPath("tesseract")
	if err != nil {
		return nil, fmt.Errorf("%w: install tesseract-ocr on this Linux host for deskpeer_ocr", ErrUnavailable)
	}
	tmpPath, cleanup, err := writeTempOCRImagePNG(img)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	ctx, cancel := context.WithTimeout(parent, linuxTesseractTimeout)
	defer cancel()

	runWithLang := func(lang string) (string, error) {
		args := []string{tmpPath, "stdout", "--psm", "6"}
		if strings.TrimSpace(lang) != "" {
			args = append(args, "-l", strings.TrimSpace(lang))
		}
		args = append(args, "tsv")
		cmd := exec.CommandContext(ctx, bin, args...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("%s (%w)", strings.TrimSpace(stderr.String()), err)
		}
		return stdout.String(), nil
	}

	lang := strings.TrimSpace(opts.Language)
	if lang == "" {
		if out, err := runWithLang("chi_sim+eng"); err == nil {
			return ParseTesseractTSV(out), nil
		}
		lang = "eng"
	}
	out, err := runWithLang(lang)
	if err != nil {
		return nil, fmt.Errorf("%w: tesseract: %v", ErrUnavailable, err)
	}
	return ParseTesseractTSV(out), nil
}
