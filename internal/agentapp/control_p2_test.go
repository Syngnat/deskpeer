package agentapp

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/mobilebridge"
	"syngnat.top/deskpeer/internal/ocr"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/uiauto"
)

func TestComputeImageDiffRegionIdenticalAndPartialCrop(t *testing.T) {
	prev := image.NewRGBA(image.Rect(0, 0, 200, 120))
	cur := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			c := color.RGBA{R: 30, G: 40, B: 50, A: 255}
			prev.SetRGBA(x, y, c)
			cur.SetRGBA(x, y, c)
		}
	}
	changed, ratio, _ := computeImageDiffRegion(prev, cur)
	if changed || ratio != 0 {
		t.Fatalf("expected identical images unchanged, got changed=%v ratio=%v", changed, ratio)
	}

	// Paint a small changed badge in [80..100, 40..55]
	for y := 40; y < 55; y++ {
		for x := 80; x < 100; x++ {
			cur.SetRGBA(x, y, color.RGBA{R: 240, G: 80, B: 60, A: 255})
		}
	}
	changed, ratio, rect := computeImageDiffRegion(prev, cur)
	if !changed || ratio <= 0 || ratio >= 0.2 {
		t.Fatalf("expected small partial diff, got changed=%v ratio=%v rect=%v", changed, ratio, rect)
	}
	if rect.Min.X > 80 || rect.Max.X < 100 || rect.Min.Y > 40 || rect.Max.Y < 55 {
		t.Fatalf("diff rect did not enclose changed region: %v", rect)
	}
}

func TestMCPGuardrailBlocksInputAndPersistsAuditTimeline(t *testing.T) {
	dir := t.TempDir()
	guardPath := filepath.Join(dir, "mcp-guardrails.json")
	auditPath := filepath.Join(dir, "mcp-audit-timeline.json")

	ag := &agent{
		mcpGuardrailPath: guardPath,
		mcpAuditPath:     auditPath,
		uiForegroundWinFn: func(context.Context) (protocol.UIWindowInfo, bool) {
			return protocol.UIWindowInfo{ID: "0x1", App: "WeChat.exe", Title: "微信", Focused: true}, true
		},
	}
	sess := &liveSession{
		agent:          ag,
		id:             "sess-guard-1",
		controllerName: "DeskPeer MCP (Test)",
		ctx:            context.Background(),
	}

	clickRaw, _ := json.Marshal(input.Event{Type: "mouse", Action: "down", Button: "left", X: 0.5, Y: 0.5})
	if !sess.isMCPInputBlockedByGuardrail(clickRaw) {
		t.Fatalf("expected WeChat click blocked by default guardrail blacklist")
	}

	// Mouse move is always allowed so pointer tracking never stalls.
	moveRaw, _ := json.Marshal(input.Event{Type: "mouse", Action: "move", X: 0.5, Y: 0.5})
	if sess.isMCPInputBlockedByGuardrail(moveRaw) {
		t.Fatalf("expected passive mouse move not blocked")
	}

	entries, err := hostsession.LoadMCPAuditTimeline(auditPath, 10)
	if err != nil || len(entries) == 0 || !entries[0].Blocked || entries[0].Kind != "guardrail" {
		t.Fatalf("expected blocked guardrail entry persisted to audit timeline, got entries=%+v err=%v", entries, err)
	}
}

func TestFitOCRControlMessageStaysUnderSCTPLimit(t *testing.T) {
	blocks := make([]protocol.OCRTextBlock, 0, 800)
	for i := 0; i < 800; i++ {
		blocks = append(blocks, protocol.OCRTextBlock{
			Text:       "Very long OCR line recognized from a dense engineering table with measurements and coordinates 1234567890",
			X:          i,
			Y:          i,
			Width:      200,
			Height:     20,
			CenterX:    i + 100,
			CenterY:    i + 10,
			Confidence: 0.95,
		})
	}
	fitted := fitOCRControlMessage("req-ocr-1", 1, 1920, 1080, blocks)
	raw, err := json.Marshal(fitted)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > controlUIAutoMaxFrameBytes {
		t.Fatalf("fitted OCR frame %d exceeds limit %d", len(raw), controlUIAutoMaxFrameBytes)
	}
	if len(fitted.OCRBlocks) == 0 {
		t.Fatalf("expected non-empty OCR blocks after fitting")
	}
	// Ensure hook signatures compile cleanly against ocr, uiauto, and mobilebridge types.
	var _ func(context.Context, image.Image, ocr.Options) ([]protocol.OCRTextBlock, error)
	var _ func(context.Context, uiauto.ActionOptions) (protocol.UIActionResult, error)
	var _ func(context.Context, string, mobilebridge.ActionRequest) (mobilebridge.ActionResponse, error)
}

func TestFitMobileActionControlMessageHeavyJSONEscapingNoPanicAndBounded(t *testing.T) {
	// Heavy '<' '>' '&' characters inflate json.Marshal up to 6x inside outer ControlMessage.MobilePayload,
	// previously triggering a slice-bounds panic and overflowing the 48 KiB SCTP frame limit (L-051).
	heavy := strings.Repeat("<>\"&中", 5000)
	fitted := fitMobileActionControlMessage("req-mob-1", mobilebridge.ActionResponse{
		OK:     true,
		Serial: "EMU-5554",
		Action: "shell",
		Output: heavy,
	})
	raw, err := json.Marshal(fitted)
	if err != nil {
		t.Fatalf("marshal fitted mobile frame: %v", err)
	}
	if len(raw) > controlUIAutoMaxFrameBytes {
		t.Fatalf("outer mobile ControlMessage frame %d exceeds %d-byte SCTP budget", len(raw), controlUIAutoMaxFrameBytes)
	}
	var inner mobilebridge.ActionResponse
	if err := json.Unmarshal([]byte(fitted.MobilePayload), &inner); err != nil {
		t.Fatalf("unmarshal inner MobilePayload: %v", err)
	}
	if !utf8.ValidString(inner.Output) {
		t.Fatalf("truncated mobile output produced invalid UTF-8")
	}
}

func TestMCPGuardrailWhitelistFailsClosedWhenForegroundUnknown(t *testing.T) {
	dir := t.TempDir()
	guardPath := filepath.Join(dir, "mcp-guardrails.json")
	auditPath := filepath.Join(dir, "mcp-audit-timeline.json")

	pol := hostsession.DefaultMCPGuardrailPolicy()
	pol.Mode = hostsession.MCPGuardrailModeWhitelist
	pol.AllowedApps = []string{"notepad"}
	if err := hostsession.SaveMCPGuardrailPolicy(guardPath, pol); err != nil {
		t.Fatal(err)
	}

	ag := &agent{
		mcpGuardrailPath: guardPath,
		mcpAuditPath:     auditPath,
		uiForegroundWinFn: func(context.Context) (protocol.UIWindowInfo, bool) {
			return protocol.UIWindowInfo{}, false
		},
	}
	sess := &liveSession{
		agent:          ag,
		id:             "sess-wl-failclosed",
		controllerName: "DeskPeer MCP (Test)",
		ctx:            context.Background(),
	}

	clickRaw, _ := json.Marshal(input.Event{Type: "mouse", Action: "down", Button: "left", X: 0.5, Y: 0.5})
	if !sess.isMCPInputBlockedByGuardrail(clickRaw) {
		t.Fatalf("expected whitelist mode to fail closed when active foreground window cannot be determined")
	}
}
