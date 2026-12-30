package agentcli

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeSyntheticPE writes a minimal valid PE32+ (amd64) executable header with
// the requested Windows subsystem (2 = IMAGE_SUBSYSTEM_WINDOWS_GUI,
// 3 = IMAGE_SUBSYSTEM_WINDOWS_CUI) so tests can exercise PE subsystem guards
// deterministically on every OS without shipping binary fixtures.
func writeSyntheticPE(t *testing.T, path string, subsystem uint16) {
	t.Helper()
	writeSyntheticPEWithArch(t, path, true, subsystem)
}

func writeSyntheticPEWithArch(t *testing.T, path string, pe64 bool, subsystem uint16) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const peOffset = 0x80
	var optHeaderSize uint16 = 0xE0 // PE32 standard optional header size (224 bytes)
	var machine uint16 = 0x014C     // IMAGE_FILE_MACHINE_I386
	var magic uint16 = 0x010B       // PE32
	rvaCountOff := 92
	if pe64 {
		optHeaderSize = 0xF0 // PE32+ standard optional header size (240 bytes)
		machine = 0x8664     // IMAGE_FILE_MACHINE_AMD64
		magic = 0x020B       // PE32+
		rvaCountOff = 108
	}
	buf := make([]byte, peOffset+4+20+int(optHeaderSize))
	// DOS header: "MZ" + e_lfanew at 0x3C.
	buf[0] = 'M'
	buf[1] = 'Z'
	binary.LittleEndian.PutUint32(buf[0x3C:0x40], peOffset)
	// PE signature: "PE\0\0".
	copy(buf[peOffset:peOffset+4], []byte{'P', 'E', 0, 0})
	// COFF FileHeader (20 bytes).
	coff := peOffset + 4
	binary.LittleEndian.PutUint16(buf[coff+0:coff+2], machine)
	binary.LittleEndian.PutUint16(buf[coff+2:coff+4], 0)
	binary.LittleEndian.PutUint16(buf[coff+16:coff+18], optHeaderSize)
	binary.LittleEndian.PutUint16(buf[coff+18:coff+20], 0x0002) // IMAGE_FILE_EXECUTABLE_IMAGE
	// OptionalHeader32 / OptionalHeader64 (Subsystem sits at offset 68 in both).
	opt := coff + 20
	binary.LittleEndian.PutUint16(buf[opt+0:opt+2], magic)
	binary.LittleEndian.PutUint16(buf[opt+68:opt+70], subsystem)
	binary.LittleEndian.PutUint32(buf[opt+rvaCountOff:opt+rvaCountOff+4], 16)

	if err := os.WriteFile(path, buf, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDetectBuiltInSkipsWindowsGUISubsystemAppsLikeOpenCodeDesktop(t *testing.T) {
	tmp := t.TempDir()
	guiDir := filepath.Join(tmp, "AppData", "Local", "Programs", "OpenCode")
	cliDir := filepath.Join(tmp, ".opencode", "bin")
	guiExe := filepath.Join(guiDir, "opencode.exe")
	cliExe := filepath.Join(cliDir, "opencode.exe")

	writeSyntheticPE(t, guiExe, 2) // IMAGE_SUBSYSTEM_WINDOWS_GUI (OpenCode Desktop)
	writeSyntheticPE(t, cliExe, 3) // IMAGE_SUBSYSTEM_WINDOWS_CUI (OpenCode CLI)

	var probed []string
	prober := func(_ context.Context, binPath string) (string, bool) {
		probed = append(probed, binPath)
		if binPath == cliExe {
			return "1.2.3", true
		}
		return "", false
	}

	// Even when guiDir comes FIRST in searchDirs, GUI OpenCode.exe MUST NEVER
	// be executed by prober, and discovery must fall through to the CUI CLI.
	detected := detectWithSearchDirsFor(context.Background(), DefaultPolicy(), []string{guiDir, cliDir}, "windows", prober)
	for _, p := range probed {
		if p == guiExe {
			t.Fatalf("discovery executed Windows GUI desktop binary %q (wakes up OpenCode window and kills it on timeout)", guiExe)
		}
	}
	var got DetectedAgent
	for _, a := range detected {
		if a.ID == KindOpenCode {
			got = a
			break
		}
	}
	if !got.Available || got.BinaryPath != cliExe || got.Version != "1.2.3" {
		t.Fatalf("expected CUI opencode CLI %q to be detected, got %+v", cliExe, got)
	}
}

func TestInspectWindowsPEExecutableSupportsPE32AndRejectsUNCAndFailClosedErrors(t *testing.T) {
	tmp := t.TempDir()
	gui32 := filepath.Join(tmp, "gui32.exe")
	cui32 := filepath.Join(tmp, "cui32.exe")
	writeSyntheticPEWithArch(t, gui32, false, peSubsystemWindowsGUI)
	writeSyntheticPEWithArch(t, cui32, false, peSubsystemWindowsCUI)

	if isGUI, err := inspectWindowsPEExecutable(gui32); err != nil || !isGUI {
		t.Fatalf("PE32 GUI got isGUI=%v err=%v, want true, nil", isGUI, err)
	}
	if isGUI, err := inspectWindowsPEExecutable(cui32); err != nil || isGUI {
		t.Fatalf("PE32 CUI got isGUI=%v err=%v, want false, nil", isGUI, err)
	}
	if err := validateWindowsLaunchExecutable(gui32); !errors.Is(err, ErrWindowsGUIBinary) {
		t.Fatalf("validateWindowsLaunchExecutable(PE32 GUI) = %v, want ErrWindowsGUIBinary", err)
	}

	for _, unc := range []string{
		`\\attacker\share\opencode.exe`,
		`//attacker/share/opencode.exe`,
		`\\?\UNC\attacker\share\opencode.exe`,
	} {
		if _, err := inspectWindowsPEExecutable(unc); !errors.Is(err, ErrWindowsUNCExecutable) {
			t.Fatalf("inspectWindowsPEExecutable(%q) = %v, want ErrWindowsUNCExecutable", unc, err)
		}
		if _, _, err := resolveLaunchTarget("windows", unc, []string{"--version"}, nil); !errors.Is(err, ErrWindowsUNCExecutable) {
			t.Fatalf("resolveLaunchTarget(%q) = %v, want ErrWindowsUNCExecutable", unc, err)
		}
	}

	// Non-ENOENT open errors must fail closed rather than silently returning isGUI=false.
	if runtime.GOOS != "windows" {
		loopA := filepath.Join(tmp, "loop_a.exe")
		loopB := filepath.Join(tmp, "loop_b.exe")
		if err := os.Symlink(loopB, loopA); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(loopA, loopB); err != nil {
			t.Fatal(err)
		}
		if _, err := inspectWindowsPEExecutable(loopA); err == nil {
			t.Fatal("expected symlink-loop .exe to fail closed with non-nil error")
		}
	}
}

func TestDetectBuiltInDoesNotLaunchWhenOnlyWindowsGUIAppExists(t *testing.T) {
	tmp := t.TempDir()
	guiDir := filepath.Join(tmp, "Programs", "OpenCode")
	guiExe := filepath.Join(guiDir, "opencode.exe")
	writeSyntheticPE(t, guiExe, 2) // IMAGE_SUBSYSTEM_WINDOWS_GUI

	probed := 0
	prober := func(_ context.Context, _ string) (string, bool) {
		probed++
		return "should-never-run", true
	}

	detected := detectWithSearchDirsFor(context.Background(), DefaultPolicy(), []string{guiDir}, "windows", prober)
	if probed != 0 {
		t.Fatalf("expected 0 probe executions for Windows GUI binary, got %d", probed)
	}
	for _, a := range detected {
		if a.ID == KindOpenCode {
			if a.Available {
				t.Fatalf("GUI-only OpenCode.exe must not be marked available as CLI: %+v", a)
			}
			if a.BinaryPath != "" {
				t.Fatalf("auto-discovery should skip GUI OpenCode.exe without poisoning BinaryPath: %+v", a)
			}
			return
		}
	}
	t.Fatal("missing opencode in detected results")
}

func TestWindowsCmdShimWrappingGUIBinaryIsRejectedAcrossDiscoveryCustomAndLaunch(t *testing.T) {
	tmp := t.TempDir()
	shimDir := filepath.Join(tmp, "shimbin")
	guiExe := filepath.Join(shimDir, "node_modules", "opencode-ai", "bin", "opencode-gui.exe")
	writeSyntheticPE(t, guiExe, peSubsystemWindowsGUI)

	shimPath := filepath.Join(shimDir, "opencode.cmd")
	shimBody := "@ECHO off\r\n\"%~dp0\\node_modules\\opencode-ai\\bin\\opencode-gui.exe\" %*\r\n"
	if err := os.WriteFile(shimPath, []byte(shimBody), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. resolveLaunchTarget chokepoint (used by RunStream/OpenPTY/probes) MUST reject it.
	if _, _, err := resolveLaunchTarget("windows", shimPath, []string{"--version"}, []string{shimDir}); !errors.Is(err, ErrWindowsGUIBinary) {
		t.Fatalf("resolveLaunchTarget(GUI shim) = %v, want ErrWindowsGUIBinary", err)
	}

	// 2. detectBuiltIn MUST skip the GUI-wrapping shim cleanly without running prober or poisoning BinaryPath.
	probed := 0
	prober := func(_ context.Context, _ string) (string, bool) {
		probed++
		return "should-not-run", true
	}
	detected := detectWithSearchDirsFor(context.Background(), DefaultPolicy(), []string{shimDir}, "windows", prober)
	if probed != 0 {
		t.Fatalf("detectBuiltIn executed GUI-wrapping shim %d times", probed)
	}
	for _, a := range detected {
		if a.ID == KindOpenCode {
			if a.Available || a.BinaryPath != "" {
				t.Fatalf("GUI-wrapping shim should be skipped cleanly in auto-discovery, got %+v", a)
			}
		}
	}

	// 3. detectCustom MUST reject both direct GUI .exe and GUI-wrapping .cmd shim.
	for _, customPath := range []string{guiExe, shimPath} {
		custom := detectCustom(context.Background(), AgentConfig{
			ID:         "custom-gui",
			Name:       "Custom GUI",
			Enabled:    true,
			BinaryPath: customPath,
		}, []string{shimDir}, "windows", prober)
		if custom.Available {
			t.Fatalf("detectCustom(%q) marked GUI target Available=true: %+v", customPath, custom)
		}
		if !strings.Contains(custom.StatusReason, "GUI") {
			t.Fatalf("detectCustom(%q) StatusReason = %q, want GUI rejection reason", customPath, custom.StatusReason)
		}
	}
	if probed != 0 {
		t.Fatalf("detectCustom probed GUI targets %d times", probed)
	}
}

func TestProbePoliciesRefuseWindowsGUISubsystemBinary(t *testing.T) {
	tmp := t.TempDir()
	guiExe := filepath.Join(tmp, "OpenCode.exe")
	writeSyntheticPE(t, guiExe, 2)

	ran := 0
	execFn := func(_ context.Context, _ string, _ []string) (string, bool) {
		ran++
		return "bad", true
	}

	if reason, ok := probeBinaryVersionWithPolicy(context.Background(), "windows", guiExe, []string{tmp}, false, execFn, execFn); ok || ran != 0 {
		t.Fatalf("probeBinaryVersionWithPolicy executed GUI binary: ok=%v ran=%d reason=%q", ok, ran, reason)
	}
	if out, ok := probeBinaryHelpWithPolicy(context.Background(), "windows", guiExe, []string{"--help"}, []string{tmp}, false, execFn, execFn); ok || ran != 0 {
		t.Fatalf("probeBinaryHelpWithPolicy executed GUI binary: ok=%v ran=%d out=%q", ok, ran, out)
	}
}

func TestWindowsExtraSearchDirsPreferCLIBinDirsOverBareProgramsApps(t *testing.T) {
	tmp := t.TempDir()
	localAppData := filepath.Join(tmp, "AppData", "Local")
	appData := filepath.Join(tmp, "AppData", "Roaming")
	if err := os.MkdirAll(filepath.Join(localAppData, "Programs", "OpenCode"), 0o755); err != nil {
		t.Fatal(err)
	}

	dirs := extraSearchDirsForWithWindowsNVM("windows", tmp, localAppData, appData, "", nil, "", "")
	opencodeCLIIndex := -1
	bareProgramsOpenCodeIndex := -1
	for i, d := range dirs {
		lower := strings.ToLower(filepath.ToSlash(d))
		if strings.HasSuffix(lower, "/.opencode/bin") && opencodeCLIIndex < 0 {
			opencodeCLIIndex = i
		}
		if strings.HasSuffix(lower, "/programs/opencode") && bareProgramsOpenCodeIndex < 0 {
			bareProgramsOpenCodeIndex = i
		}
	}
	if opencodeCLIIndex < 0 {
		t.Fatalf("expected ~/.opencode/bin in Windows search dirs, got %v", dirs)
	}
	if bareProgramsOpenCodeIndex >= 0 && opencodeCLIIndex > bareProgramsOpenCodeIndex {
		t.Fatalf("expected ~/.opencode/bin (idx=%d) before bare Programs/OpenCode (idx=%d) in %v", opencodeCLIIndex, bareProgramsOpenCodeIndex, dirs)
	}
}
