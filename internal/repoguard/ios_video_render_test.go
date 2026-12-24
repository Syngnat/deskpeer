package repoguard

import (
	"strings"
	"testing"
)

func swiftMethodBody(clean, signature string) string {
	idx := strings.Index(clean, signature)
	if idx < 0 {
		return ""
	}
	openRel := strings.Index(clean[idx:], "{")
	if openRel < 0 {
		return ""
	}
	open := idx + openRel
	close := matchBrace(clean, open)
	if close < 0 {
		return ""
	}
	return clean[open+1 : close]
}

// TestIOSSoftwareVideoFramesUploadOffMainThread guards the VP9/software-I420
// regression where frame.buffer.toI420() plus three MTLTexture.replace copies
// ran inside MTKView.draw(in:) on the main thread. Hardware AV1/HEVC frames
// stayed on the zero-copy CVPixelBuffer path, so only VP9 starved SwiftUI touch
// delivery and the "reveal password" button/IME focus appeared dead.
func TestIOSSoftwareVideoFramesUploadOffMainThread(t *testing.T) {
	raw := readRepoFile(t, "ios", "DeskPeerApp", "Session", "ZoomableMetalVideoView.swift")
	clean := stripSwiftCommentsAndStrings(strings.ReplaceAll(raw, "\r\n", "\n"))

	drawBody := swiftMethodBody(clean, "func draw(in view: MTKView)")
	if drawBody == "" {
		t.Fatal("ZoomableMetalVideoView.draw(in:) not found")
	}
	for _, forbidden := range []string{"toI420(", "uploadI420Textures"} {
		if strings.Contains(drawBody, forbidden) {
			t.Errorf(
				"ZoomableMetalVideoView.draw(in:) must not perform software I420 conversion or texture upload on the main thread (found %q); keep it on the background upload queue so VP9 cannot starve button taps and IME focus",
				forbidden,
			)
		}
	}

	renderBody := swiftMethodBody(clean, "func renderFrame(_ frame: RTCVideoFrame?)")
	if renderBody == "" {
		t.Fatal("ZoomableMetalVideoView.renderFrame(_:) not found")
	}
	if strings.Contains(renderBody, "toI420(") {
		t.Error("renderFrame(_:) must not convert I420 inline on the WebRTC decoder callback; queue the latest frame to frameUploadQueue")
	}

	uploaderRaw := readRepoFile(t, "ios", "DeskPeerApp", "Session", "SoftwareFrameUploader.swift")
	uploaderClean := stripSwiftCommentsAndStrings(strings.ReplaceAll(uploaderRaw, "\r\n", "\n"))
	for _, required := range []string{"SoftwareFrameUploadRing", "queue.async", "func drain()", "toI420("} {
		if !strings.Contains(uploaderClean, required) {
			t.Errorf("SoftwareFrameUploader.swift missing required off-main software-frame upload path %q", required)
		}
	}
	if strings.Contains(uploaderClean, "DispatchSemaphore") {
		t.Error("SoftwareFrameUploader.swift must not use DispatchSemaphore for slot accounting; deallocating with active slots triggers libdispatch 'semaphore in use' crash, use NSCondition")
	}
	if !strings.Contains(uploaderClean, "NSCondition") {
		t.Error("SoftwareFrameUploader.swift must coordinate slot availability with NSCondition")
	}
	for _, required := range []string{
		"softwareUploader.submit(",
		"softwareUploader.textures(for:",
		"softwareUploader.invalidate(through: sequence)",
		"releaseDraw(slot:",
	} {
		if !strings.Contains(clean, required) {
			t.Errorf("ZoomableMetalVideoView.swift missing required SoftwareFrameUploader wiring %q", required)
		}
	}
}
