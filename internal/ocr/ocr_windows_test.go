//go:build windows

package ocr

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWinRTOCRStdinBlockFailsFastAndParsesCleanly(t *testing.T) {
	psBin := windowsPowerShellBinary()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. Verify blank-line-free & { ... } stdin execution halts immediately on
	// terminating errors with non-zero exit code (no base64 / ScriptBlock::Create).
	wrapped := wrapPowerShellStdinScript("$ErrorActionPreference = 'Stop'\n\nthrow 'boom'\n\nWrite-Output 'AFTER_THROW'\n")
	cmd := exec.CommandContext(ctx, psBin, "-NoProfile", "-NonInteractive", "-Command", "-")
	cmd.Stdin = strings.NewReader(wrapped)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil {
		t.Fatalf("expected non-zero exit on terminating error, got nil (stdout=%q stderr=%q)", stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "AFTER_THROW") {
		t.Fatalf("script continued past terminating error: stdout=%q", stdout.String())
	}

	// 2. Verify wrapped winrtOCRScript contains no internal blank lines and parses cleanly via PowerShell 5.1 AST.
	ocrWrapped := wrapPowerShellStdinScript(winrtOCRScript)
	body := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(ocrWrapped, "& {\n"), "}\n\n"), "\n")
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			t.Fatalf("wrapPowerShellStdinScript left blank line inside & { ... } block")
		}
	}
	parseCmd := exec.CommandContext(ctx, psBin, "-NoProfile", "-NonInteractive", "-Command", "-")
	parseCmd.Stdin = strings.NewReader("& {\n$tokens = $null\n$errs = $null\n$text = @'\n" + body + "\n'@\n$null = [System.Management.Automation.Language.Parser]::ParseInput($text, [ref]$tokens, [ref]$errs)\nif ($errs.Count -gt 0) { throw ($errs[0].Message) }\n}\n\n")
	var parseOut, parseErr bytes.Buffer
	parseCmd.Stdout = &parseOut
	parseCmd.Stderr = &parseErr
	if err := parseCmd.Run(); err != nil {
		t.Fatalf("winrtOCRScript failed PowerShell AST parse: %v (stderr=%q)", err, parseErr.String())
	}
}
