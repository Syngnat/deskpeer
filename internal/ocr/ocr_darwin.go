//go:build darwin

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

const darwinVisionTimeout = 10 * time.Second

const darwinVisionJXAScript = `
ObjC.import("Foundation");
ObjC.import("AppKit");
ObjC.import("Vision");

function run(argv) {
	var imgPath = String(argv[0] || "");
	var langHint = String(argv[1] || "");
	var nsImg = $.NSImage.alloc.initWithContentsOfFile(imgPath);
	if (!nsImg) return "[]";
	var cgImg = nsImg.CGImageForProposedRectContextHints(null, null, null);
	if (!cgImg) return "[]";

	var req = $.VNRecognizeTextRequest.alloc.init;
	req.recognitionLevel = $.VNRequestTextRecognitionLevelAccurate;
	req.usesLanguageCorrection = true;
	var langs = ["zh-Hans", "en-US"];
	if (langHint) {
		langs = [langHint, "zh-Hans", "en-US"];
	}
	try { req.recognitionLanguages = langs; } catch (e) {}

	var handler = $.VNImageRequestHandler.alloc.initWithCGImageOptions(cgImg, $({}));
	var errPtr = Ref();
	var ok = handler.performRequestsError([req], errPtr);
	if (!ok) return "[]";

	var results = req.results;
	var out = [];
	if (!results) return "[]";
	var count = Number(results.count);
	for (var i = 0; i < count; i++) {
		var obs = results.objectAtIndex(i);
		var cands = obs.topCandidates(1);
		if (!cands || Number(cands.count) === 0) continue;
		var top = cands.objectAtIndex(0);
		var text = ObjC.unwrap(top.string);
		var box = obs.boundingBox;
		out.push({
			text: String(text || ""),
			x: Number(box.origin.x),
			y: Number(box.origin.y),
			width: Number(box.size.width),
			height: Number(box.size.height),
			confidence: Number(top.confidence)
		});
	}
	return JSON.stringify(out);
}
`

func recognizeImageOS(parent context.Context, img image.Image, opts Options) ([]protocol.OCRTextBlock, error) {
	tmpPath, cleanup, err := writeTempOCRImagePNG(img)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	ctx, cancel := context.WithTimeout(parent, darwinVisionTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", darwinVisionJXAScript, tmpPath, strings.TrimSpace(opts.Language))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%w: macOS Vision OCR: %s (%v)", ErrUnavailable, msg, err)
		}
		return nil, fmt.Errorf("%w: macOS Vision OCR: %v", ErrUnavailable, err)
	}
	b := img.Bounds()
	return ParseVisionJSON(stdout.Bytes(), b.Dx(), b.Dy())
}
