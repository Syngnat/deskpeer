package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestHostVideoStatsFormattingAndControlHandling(t *testing.T) {
	cs := &controllerSession{id: "sess-host-stats"}
	raw, err := json.Marshal(protocol.ControlMessage{
		Type: protocol.ControlVideoStats,
		HostVideoStats: &protocol.HostVideoStats{
			Encoder:       "nvenc-d3d11",
			Capture:       "dxgi-d3d11-zerocopy",
			Serialized:    true,
			TargetFPS:     60,
			EncodeFPS:     60.0,
			CaptureFPS:    12.5,
			RepeatFPS:     47.5,
			EmptyPackets:  1,
			EncodeMeanMs:  1.4,
			EncodeP95Ms:   2.3,
			CaptureMeanMs: 2.1,
			BitrateKbps:   66355,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleControl(raw)

	line := cs.hostVideoStatsDiagnosticLine(time.Now())
	for _, want := range []string{
		"- **Host Encoder**: `nvenc-d3d11` (`dxgi-d3d11-zerocopy`, serialized)",
		"60.0 fps / 60 target (fresh 12.5 / repeat 47.5, empty 1)",
		"encode 1.4 / 2.3 ms (mean / p95)",
		"capture 2.1 ms",
		"target 66.4 Mbps",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("Host Encoder diagnostic line = %q, missing %q", line, want)
		}
	}

	// Diagnostics markdown report includes the Host Encoder line.
	report := cs.diagnosticsMarkdownReport()
	if !strings.Contains(report, line) {
		t.Fatalf("diagnosticsMarkdownReport missing Host Encoder line:\n%s", report)
	}

	// Sparse FFmpeg stats omit serialized/capture latency cleanly and render pipeDrop when > 0.
	ffLine := formatHostVideoStatsLine(&protocol.HostVideoStats{
		Encoder:     "libsvtav1/fast",
		Capture:     "dxgi",
		TargetFPS:   60,
		EncodeFPS:   58.2,
		PipeDropped: 4,
		BitrateKbps: 24000,
	}, 10*time.Second)
	for _, want := range []string{"`libsvtav1/fast` (`dxgi`)", "58.2 fps / 60 target (pipeDrop 4)", "target 24.0 Mbps", "(updated 10s ago)"} {
		if !strings.Contains(ffLine, want) {
			t.Fatalf("FFmpeg Host Encoder line = %q, missing %q", ffLine, want)
		}
	}
	if strings.Contains(ffLine, "serialized") {
		t.Fatalf("FFmpeg line unexpectedly contained serialized: %q", ffLine)
	}

	// Healthy DXGI capture emits no GDI Capture Hint, while GDI fallback modes emit one.
	if hint := cs.hostCaptureDiagnosticHint(); hint != "" {
		t.Fatalf("expected empty Capture Hint for dxgi-d3d11-zerocopy, got %q", hint)
	}
	for _, capMode := range []string{"gdi", "gdi-cpu", "gdi-nv12", "gdi-yuv420p", "gdigrab"} {
		if hint := hostCaptureDiagnosticHintForStats(&protocol.HostVideoStats{Capture: capMode}); hint == "" {
			t.Fatalf("expected non-empty Capture Hint for %q", capMode)
		}
	}
	cs.updateHostVideoStats(&protocol.HostVideoStats{
		Encoder:    "nvenc-d3d11",
		Capture:    "gdi-cpu",
		TargetFPS:  60,
		EncodeFPS:  28.5,
		CaptureFPS: 28.5,
	})
	if gdiReport := cs.diagnosticsMarkdownReport(); !strings.Contains(gdiReport, "- **Capture Hint**:") {
		t.Fatalf("diagnosticsMarkdownReport missing Capture Hint for gdi-cpu:\n%s", gdiReport)
	}
}
