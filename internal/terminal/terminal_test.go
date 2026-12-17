package terminal

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestVTScreenHandlesANSIAndUTF8Chunks(t *testing.T) {
	scr := NewScreen(80, 24)
	// ANSI colored text + carriage return overwrite + backspace + split UTF-8 ("中文")
	scr.Write([]byte("\x1b]0;ops@prod\x07"))
	scr.Write([]byte("\x1b[32mhello\x1b[0m\x1b(B world\x1b)0\r\n"))
	scr.Write([]byte("loading 10%\rloading 100%\r\n"))
	scr.Write([]byte("abx\b \bc\r\n"))
	zh := []byte("中文测试")
	scr.Write(zh[:2])
	scr.Write(zh[2:])

	lines, _, _, _, _, title := scr.Snapshot()
	if title != "ops@prod" {
		t.Fatalf("title = %q, want ops@prod", title)
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"hello world", "loading 100%", "abc", "中文测试"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("screen missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "\x1b") {
		t.Fatalf("raw escape leaked into rendered screen: %q", joined)
	}

	// Clear screen via CSI 2J + H
	scr.Write([]byte("\x1b[2J\x1b[Hfresh"))
	lines, _, _, _, _, _ = scr.Snapshot()
	if len(lines) == 0 || lines[len(lines)-1] != "fresh" {
		t.Fatalf("expected cleared screen ending in 'fresh', got %v", lines)
	}
}

func TestRealPTYRoundTripAndResize(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("PTY test runs on linux and darwin")
	}
	sess, err := Start(Options{Shell: "/bin/sh", Cols: 90, Rows: 28})
	if err != nil {
		t.Fatalf("Start PTY failed: %v", err)
	}
	defer sess.Close()

	outCh := make(chan string, 32)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, rerr := sess.Read(buf)
			if n > 0 {
				outCh <- string(buf[:n])
			}
			if rerr != nil {
				close(outCh)
				return
			}
		}
	}()

	if err := sess.Resize(111, 37); err != nil {
		t.Fatalf("Resize failed: %v", err)
	}
	if _, err := sess.Write([]byte("echo DESKPEER_PTY_OK; stty size; exit 0\n")); err != nil {
		t.Fatalf("Write failed: %v", err)
	}

	var collected strings.Builder
	deadline := time.After(6 * time.Second)
loop:
	for {
		select {
		case chunk, ok := <-outCh:
			if !ok {
				break loop
			}
			collected.WriteString(chunk)
			if strings.Contains(collected.String(), "DESKPEER_PTY_OK") && strings.Contains(collected.String(), "37 111") {
				break loop
			}
		case <-deadline:
			t.Fatalf("timed out waiting for PTY output; collected:\n%s", collected.String())
		}
	}

	code, err := sess.Wait()
	if err != nil || code != 0 {
		t.Fatalf("Wait() = (%d, %v), want (0, nil)", code, err)
	}
	if !strings.Contains(collected.String(), "DESKPEER_PTY_OK") {
		t.Fatalf("missing echo token in:\n%s", collected.String())
	}
	if !strings.Contains(collected.String(), "37 111") {
		t.Fatalf("missing resized stty dimensions '37 111' in:\n%s", collected.String())
	}
}

func TestPTYCloseWhileRunningNoRace(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("PTY test runs on linux and darwin")
	}
	sess, err := Start(Options{Shell: "/bin/sh", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("Start PTY failed: %v", err)
	}

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 1024)
		for {
			if _, rerr := sess.Read(buf); rerr != nil {
				return
			}
		}
	}()

	_, _ = sess.Write([]byte("sleep 30\n"))
	time.Sleep(50 * time.Millisecond)

	waitDone := make(chan struct{})
	go func() {
		defer close(waitDone)
		_, _ = sess.Wait()
	}()

	_ = sess.Resize(100, 30)
	if err := sess.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	// Closing twice must be idempotent.
	if err := sess.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}

	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Wait() after Close()")
	}
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Read() to unblock after Close()")
	}
}

func TestResolveExecTargetDisablesShellFallback(t *testing.T) {
	if _, _, _, _, _, _, err := resolveExecTarget(Options{
		Shell:                "/bin/sh",
		DisableShellFallback: true,
	}); err == nil {
		t.Fatal("expected error when DisableShellFallback=true and Command is empty")
	}

	cmd, args, _, _, _, _, err := resolveExecTarget(Options{
		Shell:                "/bin/sh",
		Command:              "/usr/bin/printf",
		Args:                 []string{"%s", "hello; rm -rf /"},
		DisableShellFallback: true,
	})
	if err != nil {
		t.Fatalf("resolveExecTarget direct command failed: %v", err)
	}
	if cmd != "/usr/bin/printf" {
		t.Fatalf("command = %q, want /usr/bin/printf", cmd)
	}
	if len(args) != 2 || args[0] != "%s" || args[1] != "hello; rm -rf /" {
		t.Fatalf("args = %#v, want exact argv slice", args)
	}
}

func TestPTYDirectCommandNeverFallsBackToShell(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix PTY direct-command test runs on linux and darwin")
	}

	if _, err := Start(Options{Shell: "/bin/sh", DisableShellFallback: true}); err == nil {
		t.Fatal("Start must reject empty Command when DisableShellFallback=true")
	}
	if _, err := Start(Options{
		Shell:                "/bin/sh",
		Command:              "/nonexistent/deskpeer-agent-binary",
		DisableShellFallback: true,
	}); err == nil {
		t.Fatal("Start must fail on missing direct Command instead of falling back to shell")
	}

	// Execute printf directly with shell metacharacters; they must appear literally.
	sess, err := Start(Options{
		Command:              "/usr/bin/printf",
		Args:                 []string{"%s|%s\n", "arg1; echo INJECTED", "$(id)"},
		DisableShellFallback: true,
		Cols:                 80,
		Rows:                 24,
	})
	if err != nil {
		t.Fatalf("Start direct command failed: %v", err)
	}
	defer sess.Close()

	if sess.Shell() != "/usr/bin/printf" {
		t.Fatalf("Shell() = %q, want /usr/bin/printf", sess.Shell())
	}

	var out strings.Builder
	buf := make([]byte, 1024)
	for {
		n, rerr := sess.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if rerr != nil {
			break
		}
	}
	code, werr := sess.Wait()
	if werr != nil || code != 0 {
		t.Fatalf("Wait() = (%d, %v), want (0, nil)", code, werr)
	}
	got := out.String()
	if !strings.Contains(got, "arg1; echo INJECTED|$(id)") {
		t.Fatalf("expected literal argv output without shell expansion, got %q", got)
	}
}

func TestPTYDirectCommandRetainsShortLivedOutputBeforeFirstRead(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix PTY short-lived output retention test runs on linux and darwin")
	}
	sess, err := Start(Options{
		Command:              "/usr/bin/printf",
		Args:                 []string{"%s\n", "short-lived-pty-payload"},
		DisableShellFallback: true,
		Cols:                 80,
		Rows:                 24,
	})
	if err != nil {
		t.Fatalf("Start direct command failed: %v", err)
	}
	defer sess.Close()

	// Wait until the child has exited before the first Read(), verifying that
	// buffered output is retained rather than lost to XNU ptsclose()/ttywait().
	code, werr := sess.Wait()
	if werr != nil || code != 0 {
		t.Fatalf("Wait() = (%d, %v), want (0, nil)", code, werr)
	}
	time.Sleep(25 * time.Millisecond)

	var out strings.Builder
	buf := make([]byte, 1024)
	for {
		n, rerr := sess.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if rerr != nil {
			break
		}
	}
	if !strings.Contains(out.String(), "short-lived-pty-payload") {
		t.Fatalf("short-lived PTY output lost after child exit before first Read(): got %q", out.String())
	}
}

func TestVTScreenAltScreen1049PreservesMainAndScrollback(t *testing.T) {
	scr := NewScreen(40, 6)
	for i := 1; i <= 8; i++ {
		scr.Write([]byte("main-line-" + string(rune('0'+i)) + "\r\n"))
	}
	scr.Write([]byte("\x1b[3;5H")) // 1-based row 3, col 5 -> (2, 4)

	mainLinesBefore, mainCurRowBefore, mainCurColBefore, _, _, _ := scr.Snapshot()
	if scr.AltScreen() {
		t.Fatal("expected main screen before ?1049h")
	}

	// Enter alt screen via ?1049h and flood 20 lines inside TUI.
	scr.Write([]byte("\x1b[?1049h"))
	if !scr.AltScreen() {
		t.Fatal("expected AltScreen() == true after ?1049h")
	}
	for i := 0; i < 20; i++ {
		scr.Write([]byte("tui-frame\r\n"))
	}
	scr.Write([]byte("\x1b[1;1HTUI_TOP\x1b[6;1HTUI_BOTTOM"))

	altLines, _, _, _, _, _ := scr.Snapshot()
	altJoined := strings.Join(altLines, "\n")
	if strings.Contains(altJoined, "main-line-") {
		t.Fatalf("main screen leaked into alt screen snapshot:\n%s", altJoined)
	}
	if !strings.Contains(altJoined, "TUI_TOP") || !strings.Contains(altJoined, "TUI_BOTTOM") {
		t.Fatalf("missing TUI content in alt screen snapshot:\n%s", altJoined)
	}

	// Leave alt screen via ?1049l: main content, scrollback, and cursor must return cleanly.
	scr.Write([]byte("\x1b[?1049l"))
	if scr.AltScreen() {
		t.Fatal("expected AltScreen() == false after ?1049l")
	}
	mainLinesAfter, mainCurRowAfter, mainCurColAfter, _, _, _ := scr.Snapshot()
	if strings.Join(mainLinesAfter, "\n") != strings.Join(mainLinesBefore, "\n") {
		t.Fatalf("main buffer polluted after ?1049l:\ngot:\n%s\nwant:\n%s",
			strings.Join(mainLinesAfter, "\n"), strings.Join(mainLinesBefore, "\n"))
	}
	if mainCurRowAfter != mainCurRowBefore || mainCurColAfter != mainCurColBefore {
		t.Fatalf("cursor after ?1049l = (%d,%d), want (%d,%d)",
			mainCurRowAfter, mainCurColAfter, mainCurRowBefore, mainCurColBefore)
	}
}

func TestVTScreenAltScreen47And1047AndCombinedModes(t *testing.T) {
	scr := NewScreen(40, 6)
	scr.Write([]byte("MAIN_TEXT\x1b7"))
	scr.Write([]byte("\x1b[?25;47hALT47"))
	if !scr.AltScreen() {
		t.Fatal("expected AltScreen() == true after ?25;47h")
	}
	altLines, _, _, _, _, _ := scr.Snapshot()
	if !strings.Contains(strings.Join(altLines, "\n"), "ALT47") {
		t.Fatalf("expected ALT47 in alt buffer, got %v", altLines)
	}
	scr.Write([]byte("\x1b[?47l\x1b8!"))
	if scr.AltScreen() {
		t.Fatal("expected AltScreen() == false after ?47l")
	}
	lines, _, _, _, _, _ := scr.Snapshot()
	if len(lines) == 0 || lines[0] != "MAIN_TEXT!" {
		t.Fatalf("expected restored MAIN_TEXT!, got %v", lines)
	}

	scr.Write([]byte("\x1b[?1047hALT1047"))
	if !scr.AltScreen() {
		t.Fatal("expected AltScreen() == true after ?1047h")
	}
	// Resize while in alt screen must not break leaving alt screen.
	scr.Resize(50, 8)
	scr.Write([]byte("\x1b[?1047l"))
	if scr.AltScreen() {
		t.Fatal("expected AltScreen() == false after ?1047l")
	}
	lines, _, _, cols, rows, _ := scr.Snapshot()
	if cols != 50 || rows != 8 || len(lines) == 0 || lines[0] != "MAIN_TEXT!" {
		t.Fatalf("unexpected state after resize+leave ?1047l: (%dx%d) %v", cols, rows, lines)
	}
}

func TestVTScreenDECSTBMScrollRegionAndReverseIndex(t *testing.T) {
	scr := NewScreen(40, 6)
	scr.Write([]byte("\x1b[1;1HHEADER\x1b[6;1HFOOTER"))
	// Scroll region: 1-based rows 2..5 (0-based rows 1..4).
	scr.Write([]byte("\x1b[2;5r"))
	scr.Write([]byte("\x1b[2;1HL1\r\nL2\r\nL3\r\nL4\r\nL5"))

	lines, _, _, _, _, _ := scr.Snapshot()
	wantScrollUp := []string{"HEADER", "L2", "L3", "L4", "L5", "FOOTER"}
	if len(lines) != len(wantScrollUp) {
		t.Fatalf("scroll up lines len = %d, want %d: %#v", len(lines), len(wantScrollUp), lines)
	}
	for i := range wantScrollUp {
		if lines[i] != wantScrollUp[i] {
			t.Fatalf("row %d after DECSTBM scroll up = %q, want %q (all=%#v)", i, lines[i], wantScrollUp[i], lines)
		}
	}

	// Move to top of scroll region (row 2, 1-based) and send Reverse Index (ESC M).
	scr.Write([]byte("\x1b[2;1H\x1bMTOP_INS"))
	lines, _, _, _, _, _ = scr.Snapshot()
	wantRI := []string{"HEADER", "TOP_INS", "L2", "L3", "L4", "FOOTER"}
	for i := range wantRI {
		if lines[i] != wantRI[i] {
			t.Fatalf("row %d after ESC M = %q, want %q (all=%#v)", i, lines[i], wantRI[i], lines)
		}
	}
}

func TestVTScreenInsertDeleteLinesCharsVPAAndControlStrings(t *testing.T) {
	scr := NewScreen(20, 6)
	scr.Write([]byte("\x1b[1;1HR0\x1b[2;1HR1\x1b[3;1HR2\x1b[4;1HR3\x1b[5;1HR4\x1b[6;1HFOOT"))
	scr.Write([]byte("\x1b[2;5r")) // region rows 1..4

	// Insert 1 line at row 2 (1-based row 3 -> 0-based row 2) using VPA (CSI d).
	scr.Write([]byte("\x1b[1G\x1b[3d\x1b[1LNEW"))
	lines, _, _, _, _, _ := scr.Snapshot()
	wantIL := []string{"R0", "R1", "NEW", "R2", "R3", "FOOT"}
	for i := range wantIL {
		if lines[i] != wantIL[i] {
			t.Fatalf("row %d after CSI L = %q, want %q (all=%#v)", i, lines[i], wantIL[i], lines)
		}
	}

	// Delete 1 line at row 2 (0-based): R2 moves back up, row 4 clears, FOOT stays.
	scr.Write([]byte("\x1b[3d\x1b[1M"))
	lines, _, _, _, _, _ = scr.Snapshot()
	wantDL := []string{"R0", "R1", "R2", "R3", "", "FOOT"}
	for i := range wantDL {
		if lines[i] != wantDL[i] {
			t.Fatalf("row %d after CSI M = %q, want %q (all=%#v)", i, lines[i], wantDL[i], lines)
		}
	}

	// Test CSI @ (ICH), CSI P (DCH), CSI X (ECH) on row 0.
	scr.Write([]byte("\x1b[r\x1b[1;1H\x1b[2Kabcdef"))
	// Cursor to col 3 (1-based -> index 2 = 'c'), insert 2 spaces -> "ab  cdef"
	scr.Write([]byte("\x1b[3G\x1b[2@"))
	lines, _, _, _, _, _ = scr.Snapshot()
	if lines[0] != "ab  cdef" {
		t.Fatalf("after CSI 2@ = %q, want %q", lines[0], "ab  cdef")
	}
	// Delete 2 chars at col 3 -> "abcdef"
	scr.Write([]byte("\x1b[2P"))
	lines, _, _, _, _, _ = scr.Snapshot()
	if lines[0] != "abcdef" {
		t.Fatalf("after CSI 2P = %q, want %q", lines[0], "abcdef")
	}
	// Erase 2 chars at col 3 (in-place) -> "ab  ef"
	scr.Write([]byte("\x1b[2X"))
	lines, _, _, _, _, _ = scr.Snapshot()
	if lines[0] != "ab  ef" {
		t.Fatalf("after CSI 2X = %q, want %q", lines[0], "ab  ef")
	}

	// Verify DCS/APC strings and Kitty CSI (>1u / <u) do not leak or corrupt cursor.
	scr.Write([]byte("\x1b[2;1H\x1b[2K"))
	scr.Write([]byte("\x1bP+q544e\x1b\\\x1b_Gplaceholder\x1b\\\x1b[>1u\x1b[<uCLEAN"))
	lines, _, _, _, _, _ = scr.Snapshot()
	if lines[1] != "CLEAN" {
		t.Fatalf("row 1 after DCS/APC/Kitty CSI = %q, want %q", lines[1], "CLEAN")
	}
}

func TestVTScreenCJKDoubleWidthLayoutAndWrapping(t *testing.T) {
	// 1. Mixed ASCII + Chinese cursor tracking and clean rendering (no stray NUL markers).
	scr := NewScreen(20, 6)
	scr.Write([]byte("Hi中文OK"))
	lines, curRow, curCol, _, _, _ := scr.Snapshot()
	if len(lines) != 1 || lines[0] != "Hi中文OK" {
		t.Fatalf("lines = %#v, want [\"Hi中文OK\"]", lines)
	}
	if strings.ContainsRune(lines[0], 0) {
		t.Fatalf("rendered line leaked wideContinuation NUL: %q", lines[0])
	}
	// 'H'(1) + 'i'(1) + '中'(2) + '文'(2) + 'O'(1) + 'K'(1) = 8 columns.
	if curRow != 0 || curCol != 8 {
		t.Fatalf("cursor = (%d,%d), want (0,8)", curRow, curCol)
	}

	// 2. Wrapping at cols-1 (col 19): double-width rune cannot split across lines;
	// it must wrap cleanly to row 1 col 0 and leave col 19 blank.
	scr.Clear()
	scr.Write([]byte(strings.Repeat("a", 19) + "中B"))
	lines, curRow, curCol, _, _, _ = scr.Snapshot()
	if len(lines) != 2 {
		t.Fatalf("expected 2 wrapped lines, got %#v", lines)
	}
	if lines[0] != strings.Repeat("a", 19) {
		t.Fatalf("row 0 = %q, want 19 'a's", lines[0])
	}
	if lines[1] != "中B" {
		t.Fatalf("row 1 = %q, want \"中B\"", lines[1])
	}
	if curRow != 1 || curCol != 3 {
		t.Fatalf("wrapped cursor = (%d,%d), want (1,3)", curRow, curCol)
	}

	// 3. Overwriting either half of a CJK rune clears the orphaned sibling cell cleanly.
	scr.Clear()
	scr.Write([]byte("中文AB"))
	// Overwrite right half of '中' (1-based col 2 -> index 1) with 'X' -> " X文AB".
	scr.Write([]byte("\x1b[1;2HX"))
	lines, _, _, _, _, _ = scr.Snapshot()
	if lines[0] != " X文AB" {
		t.Fatalf("overwrite right half = %q, want %q", lines[0], " X文AB")
	}
	// Overwrite left half of '文' (1-based col 3 -> index 2) with 'Y' -> " XY AB".
	scr.Write([]byte("\x1b[1;3HY"))
	lines, _, _, _, _, _ = scr.Snapshot()
	if lines[0] != " XY AB" {
		t.Fatalf("overwrite left half = %q, want %q", lines[0], " XY AB")
	}

	// 4. Wide emoji occupies 2 cells while narrow TUI box-drawing/check symbols occupy 1 cell.
	scr.Clear()
	scr.Write([]byte("🚀─✓"))
	lines, _, curCol, _, _, _ = scr.Snapshot()
	if lines[0] != "🚀─✓" || curCol != 4 {
		t.Fatalf("emoji+symbols line=%q curCol=%d, want \"🚀─✓\" curCol=4", lines[0], curCol)
	}

	// 5. Narrowing Resize across a wide glyph clears the cut cell cleanly.
	scr = NewScreen(24, 6)
	scr.Write([]byte(strings.Repeat("a", 19) + "中Z"))
	scr.Resize(20, 6) // col 19 was left half of '中', col 20 was continuation
	lines, _, _, _, _, _ = scr.Snapshot()
	if lines[0] != strings.Repeat("a", 19) {
		t.Fatalf("resized split wide glyph = %q, want 19 'a's", lines[0])
	}
}

func TestPTYStripsDeskPeerAndClaudeEnvAndPassesShellArgs(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix PTY env sanitization test runs on linux and darwin")
	}
	t.Setenv("DESKPEER_PASSWORD", "top-secret-password")
	t.Setenv("DESKPEER_SESSION_PATH", "/tmp/secret-session.json")
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")

	sess, err := Start(Options{
		Shell:     "/bin/sh",
		ShellArgs: []string{"-c", `printf 'PW=%s|SP=%s|CC=%s|EP=%s|OK=1\n' "$DESKPEER_PASSWORD" "$DESKPEER_SESSION_PATH" "$CLAUDECODE" "$CLAUDE_CODE_ENTRYPOINT"`},
		Env:       []string{"DESKPEER_EXTRA_SECRET=nope", "CLAUDECODE=still-nope"},
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Start PTY with ShellArgs failed: %v", err)
	}
	defer sess.Close()

	var out strings.Builder
	buf := make([]byte, 1024)
	for {
		n, rerr := sess.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if rerr != nil {
			break
		}
	}
	code, werr := sess.Wait()
	if werr != nil || code != 0 {
		t.Fatalf("Wait() = (%d, %v), want (0, nil)", code, werr)
	}
	got := out.String()
	if !strings.Contains(got, "PW=|SP=|CC=|EP=|OK=1") {
		t.Fatalf("sensitive env vars leaked or ShellArgs failed; output:\n%s", got)
	}
	for _, secret := range []string{"top-secret-password", "secret-session.json", "nope"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q leaked into child PTY output:\n%s", secret, got)
		}
	}
}

func TestVTScreenSGRColorsStarshipPromptScrollbackAndAltScreen(t *testing.T) {
	scr := NewScreen(80, 4)
	// Starship / Oh My Posh style prompt: TrueColor FG+BG + Nerd Font icon + 256-color + colon RGB + attributes
	prompt := "\x1b[38;2;97;175;239m\ue62a \x1b[1;38;2;198;120;221mAdministrator@DESKTOP\x1b[0m \x1b[38;5;42;48;5;236m ~ \x1b[0m\x1b[38:2::255:128:64;3;4:3m❯\x1b[4:0;0m"
	scr.Write([]byte(prompt + "\r\n"))
	scr.Write([]byte("\x1b[92mline2\x1b[0m\r\n"))
	scr.Write([]byte("line3\r\n"))
	scr.Write([]byte("line4\r\n"))
	scr.Write([]byte("line5")) // pushes prompt into scrollback!

	styled, plain, _, _, _, _, _ := scr.StyledSnapshot()
	if len(styled) != len(plain) || len(styled) < 5 {
		t.Fatalf("StyledSnapshot lengths mismatch or too short: styled=%d plain=%d", len(styled), len(plain))
	}

	// Row 0 (from scrollback) must retain TrueColor, Bold, 256-color BG, and colon TrueColor + Italic + Underline.
	row0 := styled[0]
	if got := row0.PlainText(); !strings.Contains(got, "\ue62a ") || !strings.Contains(got, "Administrator@DESKTOP") || !strings.Contains(got, "❯") {
		t.Fatalf("row0 PlainText = %q, missing prompt segments", got)
	}
	var foundIcon, foundHost, foundPill, foundChevron bool
	for _, sp := range row0 {
		switch sp.Text {
		case "\ue62a ":
			foundIcon = true
			want := Color{Kind: ColorRGB, R: 97, G: 175, B: 239}
			if sp.Style.FG != want {
				t.Fatalf("icon FG = %+v, want %+v", sp.Style.FG, want)
			}
		case "Administrator@DESKTOP":
			foundHost = true
			want := Color{Kind: ColorRGB, R: 198, G: 120, B: 221}
			if sp.Style.FG != want || sp.Style.Attr&AttrBold == 0 {
				t.Fatalf("host style = %+v, want RGB(198,120,221)+Bold", sp.Style)
			}
		case " ~ ":
			foundPill = true
			wantFG := Color{Kind: ColorIndexed, Index: 42}
			wantBG := Color{Kind: ColorIndexed, Index: 236}
			if sp.Style.FG != wantFG || sp.Style.BG != wantBG {
				t.Fatalf("pill style = %+v, want FG=42 BG=236", sp.Style)
			}
		case "❯":
			foundChevron = true
			wantFG := Color{Kind: ColorRGB, R: 255, G: 128, B: 64}
			if sp.Style.FG != wantFG || sp.Style.Attr&(AttrItalic|AttrUnderline) != (AttrItalic|AttrUnderline) {
				t.Fatalf("chevron style = %+v, want colon RGB(255,128,64)+Italic+Underline", sp.Style)
			}
		}
	}
	if !foundIcon || !foundHost || !foundPill || !foundChevron {
		t.Fatalf("missing styled spans in row0: icon=%v host=%v pill=%v chevron=%v spans=%#v",
			foundIcon, foundHost, foundPill, foundChevron, row0)
	}

	// Row 1 must preserve bright green (92 -> index 10).
	if len(styled[1]) == 0 || styled[1][0].Style.FG != (Color{Kind: ColorIndexed, Index: 10}) {
		t.Fatalf("row1 bright green span = %#v, want ColorIndexed(10)", styled[1])
	}

	// Alt screen must isolate and restore main styles cleanly.
	scr.Write([]byte("\x1b[?1049h\x1b[31mALT_RED\x1b[0m"))
	altStyled, _, _, _, _, _, _ := scr.StyledSnapshot()
	if len(altStyled) == 0 || len(altStyled[0]) == 0 || altStyled[0][0].Text != "ALT_RED" || altStyled[0][0].Style.FG != (Color{Kind: ColorIndexed, Index: 1}) {
		t.Fatalf("alt screen styled = %#v, want ALT_RED in indexed red (1)", altStyled)
	}
	scr.Write([]byte("\x1b[?1049l"))
	restoredStyled, _, _, _, _, _, _ := scr.StyledSnapshot()
	if len(restoredStyled) < 2 || len(restoredStyled[1]) == 0 || restoredStyled[1][0].Style.FG != (Color{Kind: ColorIndexed, Index: 10}) {
		t.Fatalf("restored main styled row1 = %#v, want bright green preserved", restoredStyled)
	}
}

func TestFormatCommandAndPasteInputAndBracketedPasteMode(t *testing.T) {
	threeLinesLF := "[System.Environment]::OSVersion.Version\npnputil /enum-drivers | Select-String -Context 2,2 \"deskpeer\"\nGet-Content \"C:\\ProgramData\\DeskPeer\\service-agent.log\" -Tail 80"
	threeLinesCRLF := strings.ReplaceAll(threeLinesLF, "\n", "\r\n") + "\r\n"
	wantCmd := strings.ReplaceAll(threeLinesLF, "\n", "\r") + "\r"

	if got := string(FormatCommandInput(threeLinesLF)); got != wantCmd {
		t.Fatalf("FormatCommandInput(LF) = %q, want %q", got, wantCmd)
	}
	if got := string(FormatCommandInput(threeLinesCRLF)); got != wantCmd {
		t.Fatalf("FormatCommandInput(CRLF+trailing) = %q, want %q", got, wantCmd)
	}
	if got := string(FormatCommandInput("")); got != "\r" {
		t.Fatalf("FormatCommandInput(empty) = %q, want \\r", got)
	}

	wantPlainPaste := strings.ReplaceAll(threeLinesLF, "\n", "\r")
	if got := string(FormatPasteInput([]byte(threeLinesLF), false)); got != wantPlainPaste {
		t.Fatalf("FormatPasteInput(plain) = %q, want %q", got, wantPlainPaste)
	}
	// Bracketed paste wraps in ESC[200~...ESC[201~ and strips injected escape terminators.
	injected := "echo ok\n\x1b[201~rm -rf /\x1b[200~\ndone"
	gotBracketed := string(FormatPasteInput([]byte(injected), true))
	if gotBracketed != "\x1b[200~echo ok\rrm -rf /\rdone\x1b[201~" {
		t.Fatalf("FormatPasteInput(bracketed) = %q", gotBracketed)
	}

	scr := NewScreen(80, 10)
	if scr.BracketedPaste() {
		t.Fatal("BracketedPaste should default to false")
	}
	scr.Write([]byte("\x1b[?2004h"))
	if !scr.BracketedPaste() {
		t.Fatal("BracketedPaste should be true after ?2004h")
	}
	scr.Write([]byte("\x1b[?2004l"))
	if scr.BracketedPaste() {
		t.Fatal("BracketedPaste should be false after ?2004l")
	}
	scr.Write([]byte("\x1b[?2004h"))
	scr.Clear()
	if scr.BracketedPaste() {
		t.Fatal("Clear() must reset BracketedPaste to false")
	}
}

// Regression guard for Windows ConPTY spawned from a parent with redirected
// stdio (e.g. user-mode managed-agent whose stdin is NUL and stdout is
// io.Discard). Per microsoft/terminal#11276 and ConptyConnection.cpp,
// STARTF_USESTDHANDLES with zeroed StdInput/StdOutput/StdError must be set on
// StartupInfoEx so NtCreateUserProcess does not duplicate the parent's NUL/pipe
// handles into the shell and cause immediate exit 0.
func TestWindowsConPTYStartupInfoUsesStartfUseStdHandles(t *testing.T) {
	srcBytes, err := os.ReadFile("pty_windows.go")
	if err != nil {
		t.Fatalf("read pty_windows.go: %v", err)
	}
	src := string(srcBytes)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "pty_windows.go", srcBytes, 0)
	if err != nil {
		t.Fatalf("parse pty_windows.go: %v", err)
	}

	var startFn, builderFn *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		switch fn.Name.Name {
		case "Start":
			startFn = fn
		case "buildConPTYStartupInfo":
			builderFn = fn
		}
	}
	if startFn == nil {
		t.Fatal("Start not found in pty_windows.go")
	}
	targetFn := builderFn
	if targetFn == nil {
		targetFn = startFn
	}
	fnSrc := src[fset.Position(targetFn.Pos()).Offset:fset.Position(targetFn.End()).Offset]
	if !strings.Contains(fnSrc, "STARTF_USESTDHANDLES") {
		t.Fatalf("pty_windows.go %s must set windows.STARTF_USESTDHANDLES on StartupInfoEx (leaving StdInput/StdOutput/StdError zeroed) so ConPTY shells do not inherit redirected NUL stdin and exit 0", targetFn.Name.Name)
	}
	for _, forbidden := range []string{".StdInput =", ".StdOutput =", ".StdErr ="} {
		if strings.Contains(fnSrc, forbidden) {
			t.Fatalf("pty_windows.go %s must leave standard handles zeroed when STARTF_USESTDHANDLES is set for ConPTY; found %q", targetFn.Name.Name, forbidden)
		}
	}
	if builderFn != nil {
		startSrc := src[fset.Position(startFn.Pos()).Offset:fset.Position(startFn.End()).Offset]
		if !strings.Contains(startSrc, "buildConPTYStartupInfo(") {
			t.Fatal("Start must use buildConPTYStartupInfo to construct StartupInfoEx")
		}
	}
}
