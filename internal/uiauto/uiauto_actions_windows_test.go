//go:build windows

package uiauto

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWrapPowerShellStdinScriptSingleAtomicBlock(t *testing.T) {
	wrapped := wrapPowerShellStdinScript(winUIAActionScript)
	if !strings.HasPrefix(wrapped, "& {\n") || !strings.HasSuffix(wrapped, "}\n\n") {
		t.Fatalf("unexpected wrapped script framing")
	}
	body := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(wrapped, "& {\n"), "}\n\n"), "\n")
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			t.Fatalf("wrapped PowerShell stdin script must not contain blank lines inside & { ... }")
		}
	}

	// Verify PowerShell 5.1 aborts atomically on the first error and never
	// continues to subsequent statements (such as InvokeMethodOnNull).
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, windowsUIAHostPowerShell(), "-NoProfile", "-NonInteractive", "-Command", "-")
	cmd.Stdin = strings.NewReader(wrapped)
	cmd.Env = append(os.Environ(),
		"UIA_WIN_HWND=0x0",
		"UIA_NODE=NonExistent",
		"UIA_ACTION=invoke",
		"UIA_VALUE=",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatalf("expected non-zero exit for invalid HWND 0x0, got stdout=%q", stdout.String())
	}
	if strings.Contains(stderr.String(), "InvokeMethodOnNull") {
		t.Fatalf("PowerShell continued past first Stop error in stdin script: %s", stderr.String())
	}
}
