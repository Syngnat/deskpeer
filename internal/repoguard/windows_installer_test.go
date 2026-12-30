package repoguard

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestWindowsInstallerNormalizesDoubledDeskPeerDir(t *testing.T) {
	nsh := readRepoFile(t, "packaging", "windows", "installer.nsh")

	if !strings.Contains(nsh, `!include "FileFunc.nsh"`) {
		t.Errorf(`packaging/windows/installer.nsh must include "FileFunc.nsh"`)
	}
	if !strings.Contains(nsh, `!include "WinMessages.nsh"`) {
		t.Errorf(`packaging/windows/installer.nsh must include "WinMessages.nsh"`)
	}

	macroParams, macroBody := extractNSISMacro(t, nsh, "NormalizeDeskPeerInstallDir")

	verifyMode := func(section, id string) (syncUI string) {
		t.Helper()
		re := regexp.MustCompile(`!insertmacro\s+NormalizeDeskPeerInstallDir\s+` + regexp.QuoteMeta(id) + `(?:\s+(\S+))?`)
		m := re.FindStringSubmatch(section)
		if m == nil {
			t.Fatalf("missing !insertmacro NormalizeDeskPeerInstallDir %s in:\n%s", id, section)
		}
		if len(macroParams) >= 2 && m[1] == "" {
			t.Fatalf("NormalizeDeskPeerInstallDir %s missing SYNC_UI argument", id)
		}
		return m[1]
	}

	customInitBody := extractNSISBlock(t, nsh, `!macro customInit`, `!macroend`)
	verifyInstDirBody := extractNSISBlock(t, nsh, `Function .onVerifyInstDir`, `FunctionEnd`)
	initSyncUI := verifyMode(customInitBody, "init")
	verifySyncUI := verifyMode(verifyInstDirBody, "verify")
	if len(macroParams) >= 2 {
		if initSyncUI != "0" {
			t.Errorf("customInit must call NormalizeDeskPeerInstallDir init 0, got %q", initSyncUI)
		}
		if verifySyncUI != "1" {
			t.Errorf(".onVerifyInstDir must call NormalizeDeskPeerInstallDir verify 1, got %q", verifySyncUI)
		}
	}

	cases := []struct {
		name          string
		in            string
		mode          string // "init" or "verify"
		hasDialog     bool
		existingFiles []string
		wantOut       string
		wantSyncedUI  []string
	}{
		{
			name:    "default_install_dir_unchanged",
			in:      `C:\Users\Alice\AppData\Local\Programs\DeskPeer`,
			mode:    "verify",
			wantOut: `C:\Users\Alice\AppData\Local\Programs\DeskPeer`,
		},
		{
			name:    "parent_dir_appends_deskpeer_without_ui_sync",
			in:      `D:\Apps`,
			mode:    "verify",
			wantOut: `D:\Apps\DeskPeer`,
		},
		{
			name:    "drive_root_with_backslash_appends_deskpeer",
			in:      `D:\`,
			mode:    "verify",
			wantOut: `D:\DeskPeer`,
		},
		{
			name:    "bare_drive_colon_appends_deskpeer",
			in:      `D:`,
			mode:    "verify",
			wantOut: `D:\DeskPeer`,
		},
		{
			name:    "single_deskpeer_unchanged_without_ui_sync",
			in:      `D:\DeskPeer`,
			mode:    "verify",
			wantOut: `D:\DeskPeer`,
		},
		{
			name:         "doubled_root_deskpeer_verify_collapses_and_syncs_ui",
			in:           `D:\DeskPeer\DeskPeer`,
			mode:         "verify",
			hasDialog:    true,
			wantOut:      `D:\DeskPeer`,
			wantSyncedUI: []string{`D:\DeskPeer`},
		},
		{
			name:      "doubled_root_deskpeer_init_collapses_without_ui_sync",
			in:        `D:\DeskPeer\DeskPeer`,
			mode:      "init",
			hasDialog: false,
			wantOut:   `D:\DeskPeer`,
		},
		{
			name:         "doubled_nested_deskpeer_verify_collapses_and_syncs_ui",
			in:           `D:\Apps\DeskPeer\DeskPeer`,
			mode:         "verify",
			hasDialog:    true,
			wantOut:      `D:\Apps\DeskPeer`,
			wantSyncedUI: []string{`D:\Apps\DeskPeer`},
		},
		{
			name:         "doubled_mixed_case_deskpeer_verify_preserves_parent_case",
			in:           `D:\Apps\deskpeer\DeskPeer`,
			mode:         "verify",
			hasDialog:    true,
			wantOut:      `D:\Apps\deskpeer`,
			wantSyncedUI: []string{`D:\Apps\deskpeer`},
		},
		{
			name:         "tripled_deskpeer_verify_collapses_to_single_and_syncs_ui",
			in:           `D:\Apps\DeskPeer\DeskPeer\DeskPeer`,
			mode:         "verify",
			hasDialog:    true,
			wantOut:      `D:\Apps\DeskPeer`,
			wantSyncedUI: []string{`D:\Apps\DeskPeer`},
		},
		{
			name:    "single_deskpeer_trailing_backslash_trimmed",
			in:      `D:\DeskPeer\`,
			mode:    "verify",
			wantOut: `D:\DeskPeer`,
		},
		{
			name:    "single_deskpeer_double_trailing_backslashes_trimmed",
			in:      `D:\DeskPeer\\`,
			mode:    "verify",
			wantOut: `D:\DeskPeer`,
		},
		{
			name:    "single_deskpeer_trailing_space_trimmed",
			in:      `D:\DeskPeer `,
			mode:    "verify",
			wantOut: `D:\DeskPeer`,
		},
		{
			name:    "single_deskpeer_trailing_backslash_and_space_trimmed",
			in:      `D:\DeskPeer\ `,
			mode:    "verify",
			wantOut: `D:\DeskPeer`,
		},
		{
			name:          "existing_custom_install_preserved",
			in:            `D:\CustomDir`,
			mode:          "verify",
			existingFiles: []string{`D:\CustomDir\DeskPeer.exe`},
			wantOut:       `D:\CustomDir`,
		},
		{
			name:          "existing_legacy_doubled_install_preserved",
			in:            `D:\DeskPeer\DeskPeer`,
			mode:          "verify",
			hasDialog:     true,
			existingFiles: []string{`D:\DeskPeer\DeskPeer\DeskPeer.exe`},
			wantOut:       `D:\DeskPeer\DeskPeer`,
		},
		{
			name:          "browse_appended_to_existing_single_install_collapses_and_syncs_ui",
			in:            `D:\DeskPeer\DeskPeer`,
			mode:          "verify",
			hasDialog:     true,
			existingFiles: []string{`D:\DeskPeer\DeskPeer.exe`},
			wantOut:       `D:\DeskPeer`,
			wantSyncedUI:  []string{`D:\DeskPeer`},
		},
		{
			name:    "empty_instdir_stays_empty",
			in:      "",
			mode:    "verify",
			wantOut: "",
		},
		{
			name:    "only_backslashes_trimmed_to_empty",
			in:      `\\\`,
			mode:    "verify",
			wantOut: "",
		},
		{
			name:    "only_spaces_trimmed_to_empty",
			in:      "   ",
			mode:    "verify",
			wantOut: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.mode
			syncUI := ""
			if len(macroParams) >= 2 {
				if tc.mode == "init" {
					syncUI = initSyncUI
				} else {
					syncUI = verifySyncUI
				}
			}
			gotOut, syncedUI, err := runNormalizeMacro(macroParams, macroBody, id, syncUI, tc.in, tc.hasDialog, tc.existingFiles)
			if err != nil {
				t.Fatalf("interpret NormalizeDeskPeerInstallDir: %v", err)
			}
			if gotOut != tc.wantOut {
				t.Errorf("$INSTDIR = %q, want %q", gotOut, tc.wantOut)
			}
			if !equalStringSlices(syncedUI, tc.wantSyncedUI) {
				t.Errorf("IDC_DIR WM_SETTEXT calls = %q, want %q", syncedUI, tc.wantSyncedUI)
			}
		})
	}
}

func TestWindowsInstallerConfiguresFirewallRules(t *testing.T) {
	nsh := readRepoFile(t, "packaging", "windows", "installer.nsh")
	customInstallBody := extractNSISBlock(t, nsh, `!macro customInstall`, `!macroend`)
	customUnInstallBody := extractNSISBlock(t, nsh, `!macro customUnInstall`, `!macroend`)

	for _, want := range []string{
		`Delete "$INSTDIR\deskpeer-agent.exe"`,
		`netsh advfirewall firewall add rule name="DeskPeer" dir=in action=allow program="$INSTDIR\DeskPeer.exe"`,
		`netsh advfirewall firewall delete rule name="DeskPeer Agent"`,
		`nsExec::ExecToStack '"$INSTDIR\DeskPeer.exe" --mcp-path-sync'`,
	} {
		if !strings.Contains(customInstallBody, want) {
			t.Errorf("customInstall missing firewall/upgrade/PATH rule %q", want)
		}
	}
	if strings.Contains(customInstallBody, `add rule name="DeskPeer Agent"`) {
		t.Errorf("customInstall should no longer register retired standalone deskpeer-agent.exe firewall rule")
	}
	for _, want := range []string{
		`IfFileExists "$INSTDIR\DeskPeer.exe" 0 done_path_remove`,
		`nsExec::ExecToStack '"$INSTDIR\DeskPeer.exe" --mcp-path-remove'`,
		`done_path_remove:`,
		`netsh advfirewall firewall delete rule name="DeskPeer"`,
		`netsh advfirewall firewall delete rule name="DeskPeer Agent"`,
	} {
		if !strings.Contains(customUnInstallBody, want) {
			t.Errorf("customUnInstall missing PATH/firewall cleanup %q", want)
		}
	}
	// Verify every nsExec::ExecToStack in customUnInstall has two matching Pop cleanups.
	if gotExec, gotPop := strings.Count(customUnInstallBody, "nsExec::ExecToStack"), strings.Count(customUnInstallBody, "Pop $"); gotPop < gotExec*2 {
		t.Errorf("customUnInstall stack imbalance: %d nsExec::ExecToStack calls but only %d Pop instructions", gotExec, gotPop)
	}
}

func TestWindowsInstallerStopsServiceWithPollingAndConditionallyRestarts(t *testing.T) {
	nsh := readRepoFile(t, "packaging", "windows", "installer.nsh")
	if !strings.Contains(nsh, "Var DeskPeerServiceWasRunning") {
		t.Fatal("installer.nsh must declare Var DeskPeerServiceWasRunning")
	}

	containsParams, containsBody := extractNSISMacro(t, nsh, "DeskPeerStrContains")
	stopParams, stopBody := extractNSISMacro(t, nsh, "StopDeskPeerProcesses")
	customInitBody := extractNSISBlock(t, nsh, `!macro customInit`, `!macroend`)
	customInstallBody := extractNSISBlock(t, nsh, `!macro customInstall`, `!macroend`)
	customUnInstallBody := extractNSISBlock(t, nsh, `!macro customUnInstall`, `!macroend`)

	if !strings.Contains(customInitBody, "!insertmacro StopDeskPeerProcesses init") {
		t.Fatalf("customInit must invoke StopDeskPeerProcesses init:\n%s", customInitBody)
	}
	if !strings.Contains(customUnInstallBody, "!insertmacro StopDeskPeerProcesses uninstall") {
		t.Fatalf("customUnInstall must invoke StopDeskPeerProcesses uninstall:\n%s", customUnInstallBody)
	}

	expandContains := func(src string) string {
		var out []string
		for _, line := range strings.Split(src, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "!insertmacro DeskPeerStrContains ") {
				toks, err := tokenizeNSISLine(trimmed)
				if err != nil {
					t.Fatalf("tokenize %q: %v", trimmed, err)
				}
				args := toks[2:]
				if len(args) != len(containsParams) {
					t.Fatalf("DeskPeerStrContains arg count = %d, want %d in %q", len(args), len(containsParams), trimmed)
				}
				exp := containsBody
				for i, p := range containsParams {
					exp = strings.ReplaceAll(exp, "${"+p+"}", args[i])
				}
				out = append(out, exp)
				continue
			}
			out = append(out, line)
		}
		return strings.Join(out, "\n")
	}

	runServiceFlow := func(t *testing.T, queryResponses []struct {
		code string
		out  string
	}, opts struct {
		silent          bool
		elevated        bool
		runasFails      bool
		serviceExeExist bool
	}) (wasRunning string, cmds []string, shellWaits []string, sleeps int) {
		t.Helper()
		stopExpanded := stopBody
		if len(stopParams) >= 1 {
			stopExpanded = strings.ReplaceAll(stopExpanded, "${"+stopParams[0]+"}", "init")
		}
		stopExpanded = expandContains(stopExpanded)
		combined := stopExpanded + "\n" + customInstallBody

		var instrs []nsisInstr
		labels := map[string]int{}
		for _, rawLine := range strings.Split(combined, "\n") {
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.HasSuffix(trimmed, ":") && !strings.ContainsAny(trimmed, " \t") {
				lbl := strings.TrimSuffix(trimmed, ":")
				if _, dup := labels[lbl]; dup {
					t.Fatalf("duplicate NSIS label %q", lbl)
				}
				labels[lbl] = len(instrs)
				continue
			}
			toks, err := tokenizeNSISLine(trimmed)
			if err != nil {
				t.Fatalf("tokenize %q: %v", trimmed, err)
			}
			if len(toks) > 0 {
				instrs = append(instrs, nsisInstr{raw: trimmed, args: toks})
			}
		}

		regs := map[string]string{
			"$0":                         "s0",
			"$1":                         "s1",
			"$2":                         "s2",
			"$3":                         "s3",
			"$R0":                        "sR0",
			"$R1":                        "sR1",
			"$R2":                        "sR2",
			"$R3":                        "sR3",
			"$INSTDIR":                   `C:\DeskPeer`,
			"$SMPROGRAMS":                `C:\StartMenu`,
			"$DeskPeerServiceWasRunning": "",
		}
		expandVars := func(s string) string {
			// Replace longer variable names first so $R0 is not matched by $R etc.
			for _, k := range []string{"$DeskPeerServiceWasRunning", "$SMPROGRAMS", "$INSTDIR", "$R0", "$R1", "$R2", "$R3", "$0", "$1", "$2", "$3"} {
				s = strings.ReplaceAll(s, k, regs[k])
			}
			return s
		}
		resolveJump := func(ip int, target string) int {
			if target == "" || target == "0" {
				return ip + 1
			}
			dst, ok := labels[target]
			if !ok {
				t.Fatalf("unknown NSIS label %q", target)
			}
			return dst
		}

		var stack []string
		queryIdx := 0
		steps := 0
		errFlag := false
		for ip := 0; ip < len(instrs); {
			steps++
			if steps > 500000 {
				t.Fatalf("possible infinite loop in NSIS service macro at %q", instrs[ip].raw)
			}
			ins := instrs[ip]
			switch ins.args[0] {
			case "Push":
				stack = append(stack, regs[ins.args[1]])
				ip++
			case "Pop":
				if len(stack) == 0 {
					t.Fatalf("stack underflow at %q", ins.raw)
				}
				regs[ins.args[1]] = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				ip++
			case "StrCpy":
				src := expandVars(ins.args[2])
				maxlen, start := "", ""
				if len(ins.args) >= 4 {
					maxlen = expandVars(ins.args[3])
				}
				if len(ins.args) >= 5 {
					start = expandVars(ins.args[4])
				}
				regs[ins.args[1]] = evalNSISStrCpy(src, maxlen, start)
				ip++
			case "StrLen":
				regs[ins.args[1]] = strconv.Itoa(len(expandVars(ins.args[2])))
				ip++
			case "StrCmp":
				a := expandVars(ins.args[1])
				b := expandVars(ins.args[2])
				ifEq := ins.args[3]
				ifNe := "0"
				if len(ins.args) >= 5 {
					ifNe = ins.args[4]
				}
				if strings.EqualFold(a, b) {
					ip = resolveJump(ip, ifEq)
				} else {
					ip = resolveJump(ip, ifNe)
				}
			case "IntCmp":
				v1, _ := strconv.Atoi(expandVars(ins.args[1]))
				v2, _ := strconv.Atoi(expandVars(ins.args[2]))
				ifEq := ins.args[3]
				ifLt := "0"
				ifGt := "0"
				if len(ins.args) >= 5 {
					ifLt = ins.args[4]
				}
				if len(ins.args) >= 6 {
					ifGt = ins.args[5]
				}
				switch {
				case v1 == v2:
					ip = resolveJump(ip, ifEq)
				case v1 < v2:
					ip = resolveJump(ip, ifLt)
				default:
					ip = resolveJump(ip, ifGt)
				}
			case "IntOp":
				v1, _ := strconv.Atoi(expandVars(ins.args[2]))
				v2, _ := strconv.Atoi(expandVars(ins.args[4]))
				switch ins.args[3] {
				case "+":
					regs[ins.args[1]] = strconv.Itoa(v1 + v2)
				case "-":
					regs[ins.args[1]] = strconv.Itoa(v1 - v2)
				default:
					t.Fatalf("unsupported IntOp %q", ins.raw)
				}
				ip++
			case "Goto":
				ip = resolveJump(ip, ins.args[1])
			case "IfFileExists":
				targetPath := expandVars(ins.args[1])
				exists := opts.serviceExeExist && strings.HasSuffix(strings.ToLower(targetPath), `deskpeer-service.exe`)
				if exists {
					ip = resolveJump(ip, ins.args[2])
				} else if len(ins.args) >= 4 {
					ip = resolveJump(ip, ins.args[3])
				} else {
					ip++
				}
			case "IfSilent":
				if opts.silent {
					ip = resolveJump(ip, ins.args[1])
				} else if len(ins.args) >= 3 {
					ip = resolveJump(ip, ins.args[2])
				} else {
					ip++
				}
			case "ClearErrors":
				errFlag = false
				ip++
			case "IfErrors":
				if errFlag {
					ip = resolveJump(ip, ins.args[1])
				} else if len(ins.args) >= 3 {
					ip = resolveJump(ip, ins.args[2])
				} else {
					ip++
				}
			case "ExecShellWait":
				verb := expandVars(ins.args[1])
				exe := expandVars(ins.args[2])
				params := ""
				if len(ins.args) >= 4 {
					params = expandVars(ins.args[3])
				}
				shellWaits = append(shellWaits, strings.TrimSpace(verb+" "+exe+" "+params))
				if opts.runasFails {
					errFlag = true
				}
				ip++
			case "Sleep":
				if ins.args[1] != "500" {
					t.Fatalf("expected 500ms sleep step, got %q", ins.raw)
				}
				sleeps++
				ip++
			case "nsExec::ExecToStack":
				cmd := expandVars(ins.args[1])
				cmds = append(cmds, cmd)
				code, out := "0", ""
				switch {
				case cmd == "sc.exe query DeskPeerService":
					if queryIdx < len(queryResponses) {
						code = queryResponses[queryIdx].code
						out = queryResponses[queryIdx].out
						queryIdx++
					} else if len(queryResponses) > 0 {
						last := queryResponses[len(queryResponses)-1]
						code, out = last.code, last.out
					}
				case strings.Contains(cmd, "setup-install") || cmd == "sc.exe stop DeskPeerService":
					if !opts.elevated {
						code = "5"
						out = "Access is denied"
					}
				}
				// nsExec::ExecToStack pushes output first, then exit code on top of stack.
				stack = append(stack, out, code)
				ip++
			case "CreateShortCut", "Delete":
				ip++
			default:
				t.Fatalf("unsupported NSIS instruction %q", ins.raw)
			}
		}
		if len(stack) != 0 {
			t.Fatalf("unbalanced stack after service flow: %v", stack)
		}
		return regs["$DeskPeerServiceWasRunning"], cmds, shellWaits, sleeps
	}

	containsCmd := func(cmds []string, target string) bool {
		for _, c := range cmds {
			if c == target {
				return true
			}
		}
		return false
	}

	t.Run("fresh_non_elevated_install_runs_elevated_setup_install", func(t *testing.T) {
		wasRunning, cmds, shellWaits, sleeps := runServiceFlow(t, []struct{ code, out string }{
			{code: "1060", out: "The specified service does not exist"},
		}, struct {
			silent, elevated, runasFails, serviceExeExist bool
		}{serviceExeExist: true})
		if wasRunning != "0" {
			t.Fatalf("wasRunning = %q, want 0", wasRunning)
		}
		if sleeps != 0 {
			t.Fatalf("sleeps = %d, want 0", sleeps)
		}
		if containsCmd(cmds, "sc.exe stop DeskPeerService") || containsCmd(cmds, "sc.exe start DeskPeerService") {
			t.Fatalf("unexpected raw sc.exe stop/start on fresh install: %v", cmds)
		}
		if !containsCmd(shellWaits, `runas C:\DeskPeer\deskpeer-service.exe setup-install`) {
			t.Fatalf("expected elevated setup-install via runas on fresh user install, got shellWaits=%v cmds=%v", shellWaits, cmds)
		}
	})

	t.Run("fresh_elevated_install_runs_setup_install_without_uac", func(t *testing.T) {
		wasRunning, cmds, shellWaits, _ := runServiceFlow(t, []struct{ code, out string }{
			{code: "1060", out: "The specified service does not exist"},
		}, struct {
			silent, elevated, runasFails, serviceExeExist bool
		}{elevated: true, serviceExeExist: true})
		if wasRunning != "0" {
			t.Fatalf("wasRunning = %q, want 0", wasRunning)
		}
		if !containsCmd(cmds, `"C:\DeskPeer\deskpeer-service.exe" setup-install`) {
			t.Fatalf("expected direct setup-install when elevated, got cmds=%v", cmds)
		}
		if len(shellWaits) != 0 {
			t.Fatalf("unexpected runas UAC prompt when already elevated: %v", shellWaits)
		}
		for _, c := range cmds {
			if strings.HasPrefix(strings.ToLower(c), "netsh ") {
				t.Fatalf("elevated setup-install should not flash duplicate raw netsh via nsExec: %v", cmds)
			}
		}
	})

	t.Run("silent_non_elevated_install_does_not_block_on_uac", func(t *testing.T) {
		_, _, shellWaits, _ := runServiceFlow(t, []struct{ code, out string }{
			{code: "1060", out: "The specified service does not exist"},
		}, struct {
			silent, elevated, runasFails, serviceExeExist bool
		}{silent: true, serviceExeExist: true})
		if len(shellWaits) != 0 {
			t.Fatalf("silent install must not invoke runas UAC prompt, got %v", shellWaits)
		}
	})

	t.Run("running_service_polls_until_stopped_and_runs_setup_install", func(t *testing.T) {
		wasRunning, cmds, shellWaits, sleeps := runServiceFlow(t, []struct{ code, out string }{
			{code: "0", out: "STATE : 4  RUNNING\r\n"},
			{code: "0", out: "STATE : 3  STOP_PENDING\r\n"},
			{code: "0", out: "STATE : 3  STOP_PENDING\r\n"},
			{code: "0", out: "STATE : 1  STOPPED\r\n"},
		}, struct {
			silent, elevated, runasFails, serviceExeExist bool
		}{elevated: true, serviceExeExist: true})
		if wasRunning != "1" {
			t.Fatalf("wasRunning = %q, want 1", wasRunning)
		}
		if sleeps != 2 {
			t.Fatalf("sleeps = %d, want 2", sleeps)
		}
		if !containsCmd(cmds, "sc.exe stop DeskPeerService") || !containsCmd(cmds, `"C:\DeskPeer\deskpeer-service.exe" setup-install`) {
			t.Fatalf("running service must be stopped and reinstalled via setup-install: %v", cmds)
		}
		if len(shellWaits) != 0 {
			t.Fatalf("unexpected runas prompt when elevated: %v", shellWaits)
		}
	})

	t.Run("stuck_service_respects_10s_bounded_poll_and_fallback_start_on_uac_cancel", func(t *testing.T) {
		wasRunning, cmds, shellWaits, sleeps := runServiceFlow(t, []struct{ code, out string }{
			{code: "0", out: "STATE : 4  RUNNING\r\n"},
			{code: "0", out: "STATE : 3  STOP_PENDING\r\n"},
		}, struct {
			silent, elevated, runasFails, serviceExeExist bool
		}{runasFails: true, serviceExeExist: true})
		if wasRunning != "1" {
			t.Fatalf("wasRunning = %q, want 1", wasRunning)
		}
		if sleeps != 20 {
			t.Fatalf("sleeps = %d, want 20 (10s bound)", sleeps)
		}
		if !containsCmd(shellWaits, `runas C:\DeskPeer\deskpeer-service.exe stop`) || !containsCmd(shellWaits, `runas C:\DeskPeer\deskpeer-service.exe setup-install`) {
			t.Fatalf("expected runas stop and setup-install when non-elevated: %v", shellWaits)
		}
		if !containsCmd(cmds, "sc.exe start DeskPeerService") {
			t.Fatalf("expected fallback sc.exe start after UAC decline when service was running: %v", cmds)
		}
	})
	if !strings.Contains(customUnInstallBody, `setup-uninstall`) {
		t.Fatalf("customUnInstall must invoke deskpeer-service.exe setup-uninstall:\n%s", customUnInstallBody)
	}
}

func TestWindowsInstallerFollowsSystemLanguage(t *testing.T) {
	var cfg struct {
		Bindings string `json:"bindings"`
		I18n     *struct {
			Dir    string `json:"dir"`
			Source string `json:"source"`
		} `json:"i18n"`
	}
	mygoRaw := readRepoFile(t, "mygo.json")
	if err := json.Unmarshal([]byte(mygoRaw), &cfg); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if cfg.I18n == nil {
		t.Fatal("mygo.json must configure \"i18n\" so MyGo emits multi-language NSIS MUI_LANGUAGE tables (English + SimpChinese)")
	}
	if !strings.HasPrefix(filepath.ToSlash(strings.TrimSpace(cfg.Bindings)), ".mygo/") {
		t.Fatalf("mygo.json bindings = %q; must live under .mygo/ so mygo build/generate does not write a stray locales.ts in repo root", cfg.Bindings)
	}
	dir := strings.TrimSpace(cfg.I18n.Dir)
	if dir == "" {
		dir = "locales"
	}
	source := strings.TrimSpace(cfg.I18n.Source)
	if source == "" {
		source = "en"
	}
	if source != "en" {
		t.Fatalf("mygo.json i18n.source = %q, want \"en\" (fallback language for non-Chinese Windows)", source)
	}

	dirParts := strings.Split(filepath.ToSlash(dir), "/")
	for _, tag := range []string{"en", "zh-Hans"} {
		parts := append(append([]string{}, dirParts...), tag+".json")
		raw := readRepoFile(t, parts...)
		var catalog map[string]any
		if err := json.Unmarshal([]byte(raw), &catalog); err != nil {
			t.Fatalf("%s is not a valid JSON object: %v", filepath.Join(parts...), err)
		}
	}

	genParts := append(append([]string{}, dirParts...), "catalog_gen.go")
	genSrc := readRepoFile(t, genParts...)
	if !strings.Contains(genSrc, `_ "github.com/egoist/mygo/locales/zh-Hans"`) {
		t.Errorf("%s must import github.com/egoist/mygo/locales/zh-Hans (run `go tool mygo generate`)", filepath.Join(genParts...))
	}

	mainGo := readRepoFile(t, "cmd", "deskpeer", "main.go")
	wantImport := `"syngnat.top/deskpeer/` + filepath.ToSlash(dir) + `"`
	if !strings.Contains(mainGo, wantImport) {
		t.Errorf("cmd/deskpeer/main.go must import %s so mygo build registers the app catalog", wantImport)
	}

	nsh := readRepoFile(t, "packaging", "windows", "installer.nsh")
	for i := 0; i < len(nsh); i++ {
		if nsh[i] >= 0x80 {
			t.Fatalf("packaging/windows/installer.nsh byte %d (0x%02x) is non-ASCII; keep installer.nsh pure ASCII so NSIS !include is immune to Windows ANSI code-page decoding", i, nsh[i])
		}
	}
}

func TestWindowsInstallerNSISCompilesWhenMakensisAvailable(t *testing.T) {
	tool := findMakensis()
	if tool == "" {
		t.Skip("makensis not available on this host")
	}

	absInclude, err := filepath.Abs(repoPath("packaging", "windows", "installer.nsh"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dummyExe := filepath.Join(dir, "DeskPeer.exe")
	if err := os.WriteFile(dummyExe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Compile full MyGo-style multi-language MUI2 wrapper to verify installer.nsh hooks compile cleanly.
	muiNSI := filepath.Join(dir, "compile-check.nsi")
	muiOut := filepath.Join(dir, "compile-check.exe")
	muiScript := fmt.Sprintf(`Unicode true
Name "DeskPeer"
OutFile %q
InstallDir "$LOCALAPPDATA\Programs\DeskPeer"
RequestExecutionLevel user
!define MUI_FINISHPAGE_RUN "$INSTDIR\DeskPeer.exe"
!define MUI_FINISHPAGE_SHOWREADME
!define MUI_FINISHPAGE_SHOWREADME_TEXT "$(MYGO_DESKTOP_SHORTCUT)"
!define MUI_FINISHPAGE_SHOWREADME_FUNCTION CreateDesktopShortcut
!include "MUI2.nsh"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
LangString MYGO_DESKTOP_SHORTCUT ${LANG_ENGLISH} "Create a desktop shortcut"
LangString MYGO_DESKTOP_SHORTCUT ${LANG_SIMPCHINESE} "创建桌面快捷方式"
!include %q
!ifmacrodef customInit
Function .onInit
  !insertmacro customInit
FunctionEnd
!endif
Section
  SetOutPath "$INSTDIR"
  File %q
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  !ifmacrodef customInstall
    !insertmacro customInstall
  !endif
SectionEnd
Function CreateDesktopShortcut
  SetOutPath "$INSTDIR"
  CreateShortCut "$DESKTOP\DeskPeer.lnk" "$INSTDIR\DeskPeer.exe"
FunctionEnd
Section "Uninstall"
  !ifmacrodef customUnInstall
    !insertmacro customUnInstall
  !endif
  RMDir /r "$INSTDIR"
SectionEnd
`, muiOut, absInclude, dummyExe)
	if err := writeUTF8BOMFile(muiNSI, muiScript); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(tool, "-V2", muiNSI).CombinedOutput(); err != nil || strings.Contains(strings.ToLower(string(out)), "warning") {
		t.Fatalf("makensis compile failed or warned: %v\n%s", err, out)
	}

	if runtime.GOOS != "windows" {
		return
	}

	// 2. On Windows CI/dev machines, compile and run a real NSIS executable exercising the macro.
	existingDir := filepath.Join(dir, "existing-install")
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existingDir, "DeskPeer.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(dir, "report.txt")
	runtimeNSI := filepath.Join(dir, "runtime-check.nsi")
	runtimeOut := filepath.Join(dir, "runtime-check.exe")
	runtimeScript := fmt.Sprintf(`Unicode true
SilentInstall silent
Name "DeskPeerTest"
OutFile %q
!include %q
Section
  StrCpy $INSTDIR "D:\DeskPeer\DeskPeer"
  !insertmacro NormalizeDeskPeerInstallDir case1 0
  StrCpy $R1 "$INSTDIR"

  StrCpy $INSTDIR "D:\Apps"
  !insertmacro NormalizeDeskPeerInstallDir case2 0
  StrCpy $R2 "$INSTDIR"

  StrCpy $INSTDIR "D:\DeskPeer\\"
  !insertmacro NormalizeDeskPeerInstallDir case3 0
  StrCpy $R3 "$INSTDIR"

  StrCpy $INSTDIR %q
  !insertmacro NormalizeDeskPeerInstallDir case4 0
  StrCpy $R4 "$INSTDIR"

  FileOpen $R0 %q w
  FileWrite $R0 "$R1|$R2|$R3|$R4"
  FileClose $R0
SectionEnd
`, runtimeOut, absInclude, existingDir, reportPath)
	if err := writeUTF8BOMFile(runtimeNSI, runtimeScript); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(tool, "-V2", runtimeNSI).CombinedOutput(); err != nil {
		t.Fatalf("makensis runtime harness failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(runtimeOut, "/S").CombinedOutput(); err != nil {
		t.Fatalf("run runtime-check.exe: %v\n%s", err, out)
	}
	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read runtime report: %v", err)
	}
	got := string(reportBytes)
	want := strings.Join([]string{`D:\DeskPeer`, `D:\Apps\DeskPeer`, `D:\DeskPeer`, existingDir}, "|")
	if got != want {
		t.Fatalf("real NSIS runtime result = %q, want %q", got, want)
	}
}

func findMakensis() string {
	if p, err := exec.LookPath("makensis"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
			if root := os.Getenv(env); root != "" {
				p := filepath.Join(root, "NSIS", "makensis.exe")
				if info, err := os.Stat(p); err == nil && !info.IsDir() {
					return p
				}
			}
		}
	}
	return ""
}

func writeUTF8BOMFile(path, content string) error {
	b := append([]byte{0xEF, 0xBB, 0xBF}, content...)
	return os.WriteFile(path, b, 0o644)
}

func extractNSISMacro(t *testing.T, src, name string) (params []string, body string) {
	t.Helper()
	lines := strings.Split(src, "\n")
	prefix := "!macro " + name
	start := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == prefix || strings.HasPrefix(trimmed, prefix+" ") || strings.HasPrefix(trimmed, prefix+"\t") {
			fields := strings.Fields(trimmed)
			params = fields[2:]
			start = i + 1
			continue
		}
		if start >= 0 && strings.TrimSpace(line) == "!macroend" {
			return params, strings.Join(lines[start:i], "\n")
		}
	}
	t.Fatalf("!macro %s ... !macroend not found", name)
	return nil, ""
}

func extractNSISBlock(t *testing.T, src, startLine, endLine string) string {
	t.Helper()
	lines := strings.Split(src, "\n")
	start := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == startLine {
			start = i + 1
			continue
		}
		if start >= 0 && trimmed == endLine {
			return strings.Join(lines[start:i], "\n")
		}
	}
	t.Fatalf("block %q ... %q not found", startLine, endLine)
	return ""
}

type nsisInstr struct {
	raw  string
	args []string
}

func runNormalizeMacro(
	macroParams []string,
	macroBody string,
	id, syncUI, initialInstDir string,
	hasDialog bool,
	existingFiles []string,
) (string, []string, error) {
	return runNormalizeMacroWithDepth(macroParams, macroBody, id, syncUI, initialInstDir, hasDialog, existingFiles, 0)
}

func runNormalizeMacroWithDepth(
	macroParams []string,
	macroBody string,
	id, syncUI, initialInstDir string,
	hasDialog bool,
	existingFiles []string,
	depth int,
) (string, []string, error) {
	if depth > 5 {
		return "", nil, fmt.Errorf("re-entrant WM_SETTEXT verify depth exceeded %d", depth)
	}

	expanded := macroBody
	if len(macroParams) >= 1 {
		expanded = strings.ReplaceAll(expanded, "${"+macroParams[0]+"}", id)
	}
	if len(macroParams) >= 2 {
		expanded = strings.ReplaceAll(expanded, "${"+macroParams[1]+"}", syncUI)
	}

	var instrs []nsisInstr
	labels := map[string]int{}
	ifStack := []bool{true}

	for _, rawLine := range strings.Split(expanded, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "!if ") {
			active := ifStack[len(ifStack)-1]
			cond, err := evalNSISIf(strings.TrimSpace(strings.TrimPrefix(trimmed, "!if ")))
			if err != nil {
				return "", nil, err
			}
			ifStack = append(ifStack, active && cond)
			continue
		}
		if trimmed == "!endif" {
			if len(ifStack) == 1 {
				return "", nil, fmt.Errorf("unmatched !endif")
			}
			ifStack = ifStack[:len(ifStack)-1]
			continue
		}
		if !ifStack[len(ifStack)-1] {
			continue
		}
		if strings.HasSuffix(trimmed, ":") && !strings.ContainsAny(trimmed, " \t") {
			labels[strings.TrimSuffix(trimmed, ":")] = len(instrs)
			continue
		}
		toks, err := tokenizeNSISLine(trimmed)
		if err != nil {
			return "", nil, fmt.Errorf("tokenize %q: %w", trimmed, err)
		}
		if len(toks) > 0 {
			instrs = append(instrs, nsisInstr{raw: trimmed, args: toks})
		}
	}

	regs := map[string]string{
		"$INSTDIR": initialInstDir,
		"$0":       "sentinel0",
		"$1":       "sentinel1",
		"$2":       "sentinel2",
		"$3":       "sentinel3",
	}
	existing := make(map[string]struct{}, len(existingFiles))
	for _, f := range existingFiles {
		existing[strings.ToLower(f)] = struct{}{}
	}

	var stack []string
	var syncedUI []string
	expandVars := func(s string) string {
		for k, v := range regs {
			s = strings.ReplaceAll(s, k, v)
		}
		return s
	}
	resolveJump := func(ip int, target string) (int, error) {
		if target == "" || target == "0" {
			return ip + 1, nil
		}
		if strings.HasPrefix(target, "+") {
			delta, err := strconv.Atoi(target[1:])
			if err != nil {
				return 0, fmt.Errorf("invalid relative jump %q", target)
			}
			return ip + delta, nil
		}
		if strings.HasPrefix(target, "-") {
			delta, err := strconv.Atoi(target[1:])
			if err != nil {
				return 0, fmt.Errorf("invalid relative jump %q", target)
			}
			return ip - delta, nil
		}
		dst, ok := labels[target]
		if !ok {
			return 0, fmt.Errorf("unknown label %q", target)
		}
		return dst, nil
	}

	steps := 0
	for ip := 0; ip < len(instrs); {
		steps++
		if steps > 10000 {
			return "", nil, fmt.Errorf("possible infinite loop in NSIS macro after %d steps", steps)
		}
		ins := instrs[ip]
		op := ins.args[0]
		switch op {
		case "Push":
			stack = append(stack, regs[ins.args[1]])
			ip++
		case "Pop":
			if len(stack) == 0 {
				return "", nil, fmt.Errorf("stack underflow at %q", ins.raw)
			}
			regs[ins.args[1]] = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			ip++
		case "StrCpy":
			dst := ins.args[1]
			src := expandVars(ins.args[2])
			maxlen := ""
			start := ""
			if len(ins.args) >= 4 {
				maxlen = expandVars(ins.args[3])
			}
			if len(ins.args) >= 5 {
				start = expandVars(ins.args[4])
			}
			regs[dst] = evalNSISStrCpy(src, maxlen, start)
			ip++
		case "StrCmp":
			a := expandVars(ins.args[1])
			b := expandVars(ins.args[2])
			ifEq := ins.args[3]
			ifNe := "0"
			if len(ins.args) >= 5 {
				ifNe = ins.args[4]
			}
			var err error
			if strings.EqualFold(a, b) {
				ip, err = resolveJump(ip, ifEq)
			} else {
				ip, err = resolveJump(ip, ifNe)
			}
			if err != nil {
				return "", nil, err
			}
		case "Goto":
			var err error
			ip, err = resolveJump(ip, ins.args[1])
			if err != nil {
				return "", nil, err
			}
		case "${GetFileName}":
			path := expandVars(ins.args[1])
			if idx := strings.LastIndex(path, `\`); idx >= 0 {
				regs[ins.args[2]] = path[idx+1:]
			} else {
				regs[ins.args[2]] = ""
			}
			ip++
		case "${GetParent}":
			path := expandVars(ins.args[1])
			if idx := strings.LastIndex(path, `\`); idx >= 0 {
				regs[ins.args[2]] = path[:idx]
			} else {
				regs[ins.args[2]] = ""
			}
			ip++
		case "IfFileExists":
			path := strings.ToLower(expandVars(ins.args[1]))
			ifTrue := ins.args[2]
			ifFalse := "0"
			if len(ins.args) >= 4 {
				ifFalse = ins.args[3]
			}
			_, ok := existing[path]
			var err error
			if ok {
				ip, err = resolveJump(ip, ifTrue)
			} else {
				ip, err = resolveJump(ip, ifFalse)
			}
			if err != nil {
				return "", nil, err
			}
		case "FindWindow":
			if hasDialog && ins.args[2] == "#32770" {
				regs[ins.args[1]] = "100"
			} else {
				regs[ins.args[1]] = "0"
			}
			ip++
		case "GetDlgItem":
			hwnd := expandVars(ins.args[2])
			ctrlID := expandVars(ins.args[3])
			if hasDialog && hwnd != "0" && hwnd != "" && ctrlID == "1019" {
				regs[ins.args[1]] = "1019"
			} else {
				regs[ins.args[1]] = "0"
			}
			ip++
		case "SendMessage":
			hwnd := expandVars(ins.args[1])
			msg := ins.args[2]
			wparam := expandVars(ins.args[4])
			if hwnd != "1019" {
				return "", nil, fmt.Errorf("SendMessage targeted unexpected hwnd %q", hwnd)
			}
			if msg != "${WM_SETTEXT}" {
				return "", nil, fmt.Errorf("SendMessage sent unexpected msg %q", msg)
			}
			text := strings.TrimPrefix(wparam, "STR:")
			syncedUI = append(syncedUI, text)
			if text != regs["$INSTDIR"] {
				regs["$INSTDIR"] = text
			}
			// Simulate synchronous EN_CHANGE -> .onVerifyInstDir callback triggered by WM_SETTEXT.
			nextOut, nestedSyncs, err := runNormalizeMacroWithDepth(macroParams, macroBody, id, syncUI, text, hasDialog, existingFiles, depth+1)
			if err != nil {
				return "", nil, err
			}
			regs["$INSTDIR"] = nextOut
			syncedUI = append(syncedUI, nestedSyncs...)
			ip++
		default:
			return "", nil, fmt.Errorf("unsupported NSIS instruction %q", ins.raw)
		}
	}

	if len(stack) != 0 {
		return "", nil, fmt.Errorf("unbalanced NSIS stack at end of macro: depth=%d", len(stack))
	}
	for _, r := range []struct {
		name string
		want string
	}{
		{"$0", "sentinel0"},
		{"$1", "sentinel1"},
		{"$2", "sentinel2"},
		{"$3", "sentinel3"},
	} {
		if regs[r.name] != r.want {
			return "", nil, fmt.Errorf("register %s clobbered: got %q, want %q", r.name, regs[r.name], r.want)
		}
	}

	return regs["$INSTDIR"], syncedUI, nil
}

func evalNSISIf(expr string) (bool, error) {
	parts := strings.Split(expr, "==")
	if len(parts) != 2 {
		return false, fmt.Errorf("unsupported !if expression %q", expr)
	}
	lhs := strings.Trim(strings.TrimSpace(parts[0]), `"`)
	rhs := strings.Trim(strings.TrimSpace(parts[1]), `"`)
	return lhs == rhs, nil
}

func tokenizeNSISLine(line string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inToken := false
	inQuote := byte(0)

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			inToken = true
			continue
		}
		if ch == ' ' || ch == '\t' {
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		if ch == ';' && !inToken {
			break
		}
		cur.WriteByte(ch)
		inToken = true
	}
	if inQuote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out, nil
}

func evalNSISStrCpy(src, maxlenStr, startStr string) string {
	start := 0
	if startStr != "" {
		v, err := strconv.Atoi(startStr)
		if err == nil {
			if v < 0 {
				start = len(src) + v
				if start < 0 {
					start = 0
				}
			} else {
				start = v
			}
		}
	}
	if start >= len(src) {
		return ""
	}
	sub := src[start:]
	if maxlenStr == "" {
		return sub
	}
	maxlen, err := strconv.Atoi(maxlenStr)
	if err != nil {
		return sub
	}
	if maxlen < 0 {
		end := len(sub) + maxlen
		if end <= 0 {
			return ""
		}
		return sub[:end]
	}
	if maxlen >= len(sub) {
		return sub
	}
	return sub[:maxlen]
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
