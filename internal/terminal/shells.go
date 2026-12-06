package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

// ErrShellNotFound is returned when no shell is available or a requested
// shell_id does not match any discovered shell profile on the host.
var ErrShellNotFound = errors.New("requested shell is not available on this host")

type shellEnvConfig struct {
	shellEnv       string
	programFiles   string
	programFiles86 string
	systemRoot     string
	localAppData   string
	comSpec        string
}

// DiscoverShells probes the current host for supported interactive shells and
// marks exactly one profile as IsDefault according to defaultShellID (or the
// OS auto-preference order when defaultShellID is empty or unavailable).
func DiscoverShells(defaultShellID string) []protocol.ShellProfile {
	envPath := filepath.SplitList(os.Getenv("PATH"))
	cfg := shellEnvConfig{
		shellEnv:       strings.TrimSpace(os.Getenv("SHELL")),
		programFiles:   strings.TrimSpace(os.Getenv("ProgramFiles")),
		programFiles86: strings.TrimSpace(os.Getenv("ProgramFiles(x86)")),
		systemRoot:     strings.TrimSpace(os.Getenv("SystemRoot")),
		localAppData:   strings.TrimSpace(os.Getenv("LOCALAPPDATA")),
		comSpec:        strings.TrimSpace(os.Getenv("COMSPEC")),
	}
	if runtime.GOOS == "windows" {
		if winlock.IsRunningAsSystem() {
			if home, err := winlock.ActiveConsoleUserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
				cfg.localAppData = filepath.Join(strings.TrimSpace(home), "AppData", "Local")
			} else {
				cfg.localAppData = ""
			}
			if userPath, err := winlock.ActiveConsoleUserPath(); err == nil && strings.TrimSpace(userPath) != "" {
				envPath = mergeUniquePathLists(filepath.SplitList(userPath), envPath, true)
			}
		}
		if cfg.programFiles == "" {
			cfg.programFiles = `C:\Program Files`
		}
		if cfg.programFiles86 == "" {
			cfg.programFiles86 = `C:\Program Files (x86)`
		}
		if cfg.systemRoot == "" {
			cfg.systemRoot = `C:\Windows`
		}
	}
	var profiles []protocol.ShellProfile
	if runtime.GOOS == "windows" && winlock.IsRunningAsSystem() {
		_ = winlock.WithActiveConsoleUserFS(func() error {
			profiles = discoverShellsWithEnv(runtime.GOOS, cfg, envPath, defaultShellLookupFor(runtime.GOOS, false), defaultShellID)
			return nil
		})
		return profiles
	}
	return discoverShellsWithEnv(runtime.GOOS, cfg, envPath, defaultShellLookup(runtime.GOOS), defaultShellID)
}

// DiscoverShellsForOS is the pure, cross-platform testable core of shell
// discovery. lookup probes candidate paths or executable names and returns
// (resolvedPath, true) when available.
func DiscoverShellsForOS(goos string, envPath []string, lookup func(string) (string, bool), defaultShellID string) []protocol.ShellProfile {
	cfg := shellEnvConfig{}
	if goos == "windows" {
		cfg.programFiles = strings.TrimSpace(os.Getenv("ProgramFiles"))
		if cfg.programFiles == "" {
			cfg.programFiles = `C:\Program Files`
		}
		cfg.programFiles86 = strings.TrimSpace(os.Getenv("ProgramFiles(x86)"))
		if cfg.programFiles86 == "" {
			cfg.programFiles86 = `C:\Program Files (x86)`
		}
		cfg.systemRoot = strings.TrimSpace(os.Getenv("SystemRoot"))
		if cfg.systemRoot == "" {
			cfg.systemRoot = `C:\Windows`
		}
		cfg.localAppData = strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		cfg.comSpec = strings.TrimSpace(os.Getenv("COMSPEC"))
	} else if goos == runtime.GOOS {
		cfg.shellEnv = strings.TrimSpace(os.Getenv("SHELL"))
	}
	if lookup == nil {
		lookup = defaultShellLookup(goos)
	}
	return discoverShellsWithEnv(goos, cfg, envPath, lookup, defaultShellID)
}

func discoverShellsWithEnv(
	goos string,
	cfg shellEnvConfig,
	envPath []string,
	lookup func(string) (string, bool),
	defaultShellID string,
) []protocol.ShellProfile {
	if lookup == nil {
		return nil
	}
	goos = strings.ToLower(strings.TrimSpace(goos))
	if goos == "windows" {
		return discoverWindowsShells(cfg, envPath, lookup, defaultShellID)
	}
	return discoverUnixShells(goos, cfg.shellEnv, envPath, lookup, defaultShellID)
}

func discoverWindowsShells(
	cfg shellEnvConfig,
	envPath []string,
	lookup func(string) (string, bool),
	defaultShellID string,
) []protocol.ShellProfile {
	probe := func(cands []string) (string, bool) {
		seen := make(map[string]struct{}, len(cands))
		for _, c := range cands {
			c = strings.TrimSpace(c)
			if c == "" {
				continue
			}
			key := strings.ToLower(c)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			if resolved, ok := lookup(c); ok && strings.TrimSpace(resolved) != "" {
				return strings.TrimSpace(resolved), true
			}
		}
		return "", false
	}

	var profiles []protocol.ShellProfile

	// 1. PowerShell 7 (pwsh)
	var pwshCands []string
	for _, d := range envPath {
		if strings.TrimSpace(d) != "" {
			pwshCands = append(pwshCands, joinOSPath("windows", d, "pwsh.exe"))
		}
	}
	if cfg.programFiles != "" {
		pwshCands = append(pwshCands,
			joinOSPath("windows", cfg.programFiles, `PowerShell\7\pwsh.exe`),
			joinOSPath("windows", cfg.programFiles, `PowerShell\7-preview\pwsh.exe`),
		)
	}
	if cfg.localAppData != "" {
		pwshCands = append(pwshCands, joinOSPath("windows", cfg.localAppData, `Microsoft\WindowsApps\pwsh.exe`))
	}
	pwshCands = append(pwshCands, "pwsh.exe")
	if p, ok := probe(pwshCands); ok {
		profiles = append(profiles, protocol.ShellProfile{ID: "pwsh", Name: "PowerShell 7", Path: p})
	}

	// 2. Windows PowerShell
	var psCands []string
	if cfg.systemRoot != "" {
		psCands = append(psCands, joinOSPath("windows", cfg.systemRoot, `System32\WindowsPowerShell\v1.0\powershell.exe`))
	}
	for _, d := range envPath {
		if strings.TrimSpace(d) != "" {
			psCands = append(psCands, joinOSPath("windows", d, "powershell.exe"))
		}
	}
	psCands = append(psCands, "powershell.exe")
	if p, ok := probe(psCands); ok {
		profiles = append(profiles, protocol.ShellProfile{ID: "powershell", Name: "Windows PowerShell", Path: p})
	}

	// 3. Command Prompt (CMD)
	var cmdCands []string
	if cfg.comSpec != "" && strings.EqualFold(baseOSName("windows", cfg.comSpec), "cmd.exe") {
		cmdCands = append(cmdCands, cfg.comSpec)
	}
	if cfg.systemRoot != "" {
		cmdCands = append(cmdCands, joinOSPath("windows", cfg.systemRoot, `System32\cmd.exe`))
	}
	for _, d := range envPath {
		if strings.TrimSpace(d) != "" {
			cmdCands = append(cmdCands, joinOSPath("windows", d, "cmd.exe"))
		}
	}
	cmdCands = append(cmdCands, "cmd.exe")
	if p, ok := probe(cmdCands); ok {
		profiles = append(profiles, protocol.ShellProfile{ID: "cmd", Name: "Command Prompt (CMD)", Path: p})
	}

	// 4. Git Bash (explicitly scoped to Git install locations to avoid System32\bash.exe WSL alias)
	var gitBashCands []string
	if cfg.programFiles != "" {
		gitBashCands = append(gitBashCands,
			joinOSPath("windows", cfg.programFiles, `Git\bin\bash.exe`),
			joinOSPath("windows", cfg.programFiles, `Git\usr\bin\bash.exe`),
		)
	}
	if cfg.programFiles86 != "" {
		gitBashCands = append(gitBashCands,
			joinOSPath("windows", cfg.programFiles86, `Git\bin\bash.exe`),
			joinOSPath("windows", cfg.programFiles86, `Git\usr\bin\bash.exe`),
		)
	}
	for _, d := range envPath {
		lower := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(d), "/", `\`))
		if strings.Contains(lower, `\git\`) || strings.HasSuffix(lower, `\git`) {
			gitBashCands = append(gitBashCands, joinOSPath("windows", d, "bash.exe"))
		}
	}
	if p, ok := probe(gitBashCands); ok {
		profiles = append(profiles, protocol.ShellProfile{ID: "git-bash", Name: "Git Bash", Path: p})
	}

	// 5. WSL
	var wslCands []string
	if cfg.systemRoot != "" {
		wslCands = append(wslCands, joinOSPath("windows", cfg.systemRoot, `System32\wsl.exe`))
	}
	for _, d := range envPath {
		if strings.TrimSpace(d) != "" {
			wslCands = append(wslCands, joinOSPath("windows", d, "wsl.exe"))
		}
	}
	wslCands = append(wslCands, "wsl.exe")
	if p, ok := probe(wslCands); ok {
		profiles = append(profiles, protocol.ShellProfile{ID: "wsl", Name: "WSL", Path: p})
	}

	applyDefaultShellSelection(profiles, defaultShellID, []string{"pwsh", "powershell", "cmd"})
	return profiles
}

func discoverUnixShells(
	goos string,
	envShell string,
	envPath []string,
	lookup func(string) (string, bool),
	defaultShellID string,
) []protocol.ShellProfile {
	type unixSpec struct {
		id     string
		name   string
		binary string
		paths  []string
	}
	var specs []unixSpec
	if goos == "darwin" {
		specs = []unixSpec{
			{id: "zsh", name: "Zsh", binary: "zsh", paths: []string{"/bin/zsh", "/opt/homebrew/bin/zsh", "/usr/local/bin/zsh"}},
			{id: "bash", name: "Bash", binary: "bash", paths: []string{"/opt/homebrew/bin/bash", "/usr/local/bin/bash", "/bin/bash", "/usr/bin/bash"}},
			{id: "fish", name: "Fish", binary: "fish", paths: []string{"/opt/homebrew/bin/fish", "/usr/local/bin/fish"}},
			{id: "sh", name: "POSIX sh", binary: "sh", paths: []string{"/bin/sh", "/usr/bin/sh"}},
		}
	} else {
		specs = []unixSpec{
			{id: "bash", name: "Bash", binary: "bash", paths: []string{"/bin/bash", "/usr/bin/bash"}},
			{id: "zsh", name: "Zsh", binary: "zsh", paths: []string{"/bin/zsh", "/usr/bin/zsh", "/usr/local/bin/zsh"}},
			{id: "fish", name: "Fish", binary: "fish", paths: []string{"/usr/bin/fish", "/usr/local/bin/fish"}},
			{id: "sh", name: "POSIX sh", binary: "sh", paths: []string{"/bin/sh", "/usr/bin/sh"}},
		}
	}

	envShell = strings.TrimSpace(envShell)
	envShellBase := strings.ToLower(baseOSName(goos, envShell))
	envShellResolved := ""
	if envShell != "" {
		if r, ok := lookup(envShell); ok && strings.TrimSpace(r) != "" {
			envShellResolved = strings.TrimSpace(r)
		}
	}

	probe := func(spec unixSpec) (string, bool) {
		var cands []string
		if envShellResolved != "" && envShellBase == spec.binary {
			cands = append(cands, envShellResolved)
		}
		cands = append(cands, spec.paths...)
		for _, d := range envPath {
			if strings.TrimSpace(d) != "" {
				cands = append(cands, joinOSPath(goos, d, spec.binary))
			}
		}
		cands = append(cands, spec.binary)
		seen := make(map[string]struct{}, len(cands))
		for _, c := range cands {
			if _, dup := seen[c]; dup {
				continue
			}
			seen[c] = struct{}{}
			if resolved, ok := lookup(c); ok && strings.TrimSpace(resolved) != "" {
				return strings.TrimSpace(resolved), true
			}
		}
		return "", false
	}

	var profiles []protocol.ShellProfile
	envShellMatchedID := ""
	for _, spec := range specs {
		if p, ok := probe(spec); ok {
			profiles = append(profiles, protocol.ShellProfile{
				ID:   spec.id,
				Name: spec.name,
				Path: p,
			})
			if envShellResolved != "" && (p == envShellResolved || envShellBase == spec.binary) {
				envShellMatchedID = spec.id
			}
		}
	}

	// Include custom $SHELL when valid and not already covered by standard specs.
	if envShellResolved != "" && envShellMatchedID == "" {
		customID := sanitizeShellID(envShellBase)
		if customID != "" {
			exists := false
			for _, p := range profiles {
				if p.ID == customID || p.Path == envShellResolved {
					exists = true
					envShellMatchedID = p.ID
					break
				}
			}
			if !exists {
				profiles = append(profiles, protocol.ShellProfile{
					ID:   customID,
					Name: baseOSName(goos, envShellResolved),
					Path: envShellResolved,
				})
				envShellMatchedID = customID
			}
		}
	}

	var prefOrder []string
	if envShellMatchedID != "" {
		prefOrder = append(prefOrder, envShellMatchedID)
	}
	if goos == "darwin" {
		prefOrder = append(prefOrder, "zsh", "bash", "sh")
	} else {
		prefOrder = append(prefOrder, "bash", "zsh", "sh")
	}
	applyDefaultShellSelection(profiles, defaultShellID, prefOrder)
	return profiles
}

func applyDefaultShellSelection(profiles []protocol.ShellProfile, configuredDefaultID string, autoOrder []string) {
	if len(profiles) == 0 {
		return
	}
	for i := range profiles {
		profiles[i].IsDefault = false
	}
	want := strings.ToLower(strings.TrimSpace(configuredDefaultID))
	if want != "" {
		for i := range profiles {
			if strings.EqualFold(profiles[i].ID, want) {
				profiles[i].IsDefault = true
				return
			}
		}
	}
	for _, pref := range autoOrder {
		for i := range profiles {
			if strings.EqualFold(profiles[i].ID, pref) {
				profiles[i].IsDefault = true
				return
			}
		}
	}
	profiles[0].IsDefault = true
}

// ShellLaunchArgs returns the fixed interactive arguments for a known shell ID.
func ShellLaunchArgs(shellID string) []string {
	switch strings.ToLower(strings.TrimSpace(shellID)) {
	case "git-bash":
		return []string{"--login", "-i"}
	default:
		return nil
	}
}

// ResolveShellLaunch validates requestedID against the host's discovered shell
// profiles and returns the matching profile plus safe launch arguments.
// When requestedID is non-empty and not in the discovered allowlist, it fails
// closed with ErrShellNotFound so arbitrary binary paths can NEVER be injected.
func ResolveShellLaunch(requestedID, defaultID string) (protocol.ShellProfile, []string, error) {
	profiles := DiscoverShells(defaultID)
	return ResolveShellLaunchFromProfiles(profiles, requestedID, defaultID)
}

// ResolveShellLaunchFromProfiles resolves requestedID/defaultID against a
// pre-discovered slice of ShellProfile values (pure helper for unit tests).
func ResolveShellLaunchFromProfiles(profiles []protocol.ShellProfile, requestedID, defaultID string) (protocol.ShellProfile, []string, error) {
	if len(profiles) == 0 {
		return protocol.ShellProfile{}, nil, ErrShellNotFound
	}
	req := strings.ToLower(strings.TrimSpace(requestedID))
	if req != "" {
		if strings.ContainsAny(req, `/\: `+"\t\r\n\x00") {
			return protocol.ShellProfile{}, nil, fmt.Errorf("%w: %q", ErrShellNotFound, requestedID)
		}
		for _, p := range profiles {
			if strings.EqualFold(p.ID, req) && strings.TrimSpace(p.Path) != "" {
				return p, ShellLaunchArgs(p.ID), nil
			}
		}
		return protocol.ShellProfile{}, nil, fmt.Errorf("%w: %q", ErrShellNotFound, requestedID)
	}
	if def := strings.ToLower(strings.TrimSpace(defaultID)); def != "" {
		for _, p := range profiles {
			if strings.EqualFold(p.ID, def) && strings.TrimSpace(p.Path) != "" {
				return p, ShellLaunchArgs(p.ID), nil
			}
		}
	}
	for _, p := range profiles {
		if p.IsDefault && strings.TrimSpace(p.Path) != "" {
			return p, ShellLaunchArgs(p.ID), nil
		}
	}
	for _, p := range profiles {
		if strings.TrimSpace(p.Path) != "" {
			return p, ShellLaunchArgs(p.ID), nil
		}
	}
	return protocol.ShellProfile{}, nil, ErrShellNotFound
}

func defaultShellLookup(goos string) func(string) (string, bool) {
	return defaultShellLookupFor(goos, true)
}

func defaultShellLookupFor(goos string, allowHostLookPath bool) func(string) (string, bool) {
	return func(candidate string) (string, bool) {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			return "", false
		}
		hasSep := strings.ContainsAny(trimmed, `/\`)
		if hasSep {
			info, err := os.Stat(trimmed)
			if err != nil || info.IsDir() {
				return "", false
			}
			if goos != "windows" && info.Mode()&0o111 == 0 {
				return "", false
			}
			return trimmed, true
		}
		if allowHostLookPath && goos == runtime.GOOS {
			if found, err := exec.LookPath(trimmed); err == nil && found != "" {
				return found, true
			}
		}
		return "", false
	}
}

func joinOSPath(goos, dir, elem string) string {
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	trimmed := strings.TrimRight(strings.TrimSpace(dir), `\/`)
	if trimmed == "" {
		return elem
	}
	return trimmed + sep + elem
}

func baseOSName(goos, p string) string {
	p = strings.TrimRight(strings.TrimSpace(p), `\/`)
	if p == "" {
		return ""
	}
	idx := strings.LastIndexByte(p, '/')
	if goos == "windows" {
		if b := strings.LastIndexByte(p, '\\'); b > idx {
			idx = b
		}
	}
	if idx >= 0 && idx+1 < len(p) {
		return p[idx+1:]
	}
	return p
}

func sanitizeShellID(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 32 {
			break
		}
	}
	return strings.Trim(b.String(), "-_")
}

func mergeUniquePathLists(first, second []string, caseInsensitive bool) []string {
	seen := make(map[string]struct{}, len(first)+len(second))
	out := make([]string, 0, len(first)+len(second))
	add := func(list []string) {
		for _, item := range list {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			key := trimmed
			if caseInsensitive {
				key = strings.ToLower(trimmed)
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, trimmed)
		}
	}
	add(first)
	add(second)
	return out
}
