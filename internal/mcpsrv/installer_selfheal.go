package mcpsrv

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// EmbeddedSkillMarkdown returns the canonical embedded DeskPeer Agent Skill
// markdown content (alias for OfficialSkillMarkdown).
func EmbeddedSkillMarkdown() string {
	return OfficialSkillMarkdown()
}

// SelfHealInstalledClients scans already-installed external AI clients and
// non-destructively updates stale DeskPeer executable paths (preserving
// per-client flags such as --readonly and --allow-devices) as well as refreshing
// drifted SKILL.md files. It never installs into clients that do not already
// have DeskPeer MCP configured.
func SelfHealInstalledClients(opts InstallOptions) ([]ClientID, error) {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()

	explicitExe := strings.TrimSpace(opts.Executable) != ""
	explicitArgs := len(opts.Args) > 0 || opts.ReadOnly

	// Never auto-rewrite real user PATH or MCP configs with an ephemeral
	// `go test` / dev binary when Executable was not explicitly supplied.
	if !explicitExe {
		actual := ResolvedActualExecutable()
		if isEphemeralOrDevExecutable(actual) {
			return nil, nil
		}
		_, _ = EnsureCLIOnPath(PathCLIOptions{
			HomeDir:    opts.HomeDir,
			GOOS:       opts.GOOS,
			Executable: actual,
		})
	}
	opts = resolveInstallOptions(opts)

	if !explicitExe && isEphemeralOrDevExecutable(opts.Executable) {
		return nil, nil
	}

	var extraRequestedArgs []string
	if explicitArgs {
		extraRequestedArgs = opts.Args
	}

	targets := AllClientTargets(opts)
	var (
		healed []ClientID
		errs   []error
	)
	canonicalSkill := EmbeddedSkillMarkdown()

	for _, t := range targets {
		if !t.MCPInstalled {
			continue
		}

		configuredExe, configuredArgs, found, err := readInstalledMCPCommand(t)
		if err != nil {
			errs = append(errs, fmt.Errorf("read %s (%s): %w", t.ID, t.ConfigPath, err))
			continue
		}
		if !found {
			continue
		}

		expectedEntry := expectedMCPEntrypointArg(opts.Executable)
		exeDrifted := strings.TrimSpace(configuredExe) != strings.TrimSpace(opts.Executable)
		entryDrifted := len(configuredArgs) == 0 ||
			(configuredArgs[0] != expectedEntry && (configuredArgs[0] == "--mcp" || configuredArgs[0] == "mcp"))
		mergedArgs := mergeSelfHealArgs(opts.Executable, extraRequestedArgs, configuredArgs)
		sharedCleanup := t.Format == FormatJSONMagpieLibrary && magpieNeedsRedundantSharedCleanup(t.ConfigPath, opts.Executable, mergedArgs)
		configNeedsHeal := exeDrifted || entryDrifted || sharedCleanup

		skillNeedsHeal := false
		if strings.TrimSpace(t.SkillPath) != "" && t.SkillInstalled {
			diskSkill, sErr := os.ReadFile(t.SkillPath)
			if sErr != nil || string(diskSkill) != canonicalSkill {
				skillNeedsHeal = true
			}
		}

		if !configNeedsHeal && !skillNeedsHeal {
			continue
		}

		clientHealed := false
		if configNeedsHeal {
			if err := selfHealMCPConfig(t, opts.GOOS, opts.Executable, mergedArgs); err != nil {
				errs = append(errs, fmt.Errorf("heal %s config (%s): %w", t.ID, t.ConfigPath, err))
				continue
			}
			clientHealed = true
		}
		if skillNeedsHeal {
			if err := installSkillFile(t.SkillPath); err != nil {
				errs = append(errs, fmt.Errorf("heal %s skill (%s): %w", t.ID, t.SkillPath, err))
				continue
			}
			clientHealed = true
		}
		if clientHealed {
			healed = append(healed, t.ID)
		}
	}
	return healed, errors.Join(errs...)
}

// SetClientReadOnly non-destructively adds or removes `--readonly` on an
// already-installed MCP client entry while preserving custom flags (such as
// `--allow-devices` / `--allow-self`), Magpie's `shared` / `disabled` / `off`
// fields, and skipping non-stdio entries.
func SetClientReadOnly(id ClientID, readOnly bool, opts InstallOptions) error {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()

	opts = resolveInstallOptions(opts)
	target, ok := findClientTarget(id, opts)
	if !ok {
		return fmt.Errorf("unknown MCP client %q", id)
	}
	if !target.MCPInstalled {
		return nil
	}
	configuredExe, configuredArgs, found, err := readInstalledMCPCommand(target)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	exe := strings.TrimSpace(configuredExe)
	if exe == "" {
		exe = opts.Executable
	}
	updatedArgs := updateReadOnlyFlag(exe, configuredArgs, readOnly)
	if slices.Equal(updatedArgs, configuredArgs) && exe == configuredExe {
		return nil
	}
	return selfHealMCPConfig(target, opts.GOOS, exe, updatedArgs)
}

func updateReadOnlyFlag(exe string, existingArgs []string, readOnly bool) []string {
	entry := expectedMCPEntrypointArg(exe)
	out := make([]string, 0, len(existingArgs)+2)
	hasEntry := false
	for _, a := range existingArgs {
		if a == "--readonly" {
			continue
		}
		if len(out) == 0 && (a == "--mcp" || a == "mcp") {
			hasEntry = true
			out = append(out, a)
			continue
		}
		out = append(out, a)
	}
	if !hasEntry {
		out = append([]string{entry}, out...)
	}
	if readOnly {
		out = append(out, "--readonly")
	}
	return out
}

func isTestBinaryExecutable(exe string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exe)))
	return strings.HasSuffix(base, ".test") ||
		strings.HasSuffix(base, ".test.exe") ||
		strings.HasPrefix(base, "__debug_bin")
}

func mergeSelfHealArgs(newExe string, requestedArgs, configuredArgs []string) []string {
	entry := expectedMCPEntrypointArg(newExe)
	out := []string{entry}
	for _, a := range configuredArgs {
		if a == "--mcp" || a == "mcp" {
			continue
		}
		out = append(out, a)
	}
	for _, a := range requestedArgs {
		if a == "--mcp" || a == "mcp" {
			continue
		}
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

func readInstalledMCPCommand(t ClientTarget) (exe string, args []string, found bool, err error) {
	if t.Format == FormatJSONMagpieLibrary {
		return readMagpieDeskPeerCommand(t.ConfigPath)
	}
	data, err := os.ReadFile(t.ConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, false, nil
		}
		return "", nil, false, err
	}
	if t.Format == FormatTOMLCodex {
		return parseCodexDeskPeerCommand(string(data))
	}

	root, err := parseJSONObject(data, true)
	if err != nil {
		return "", nil, false, err
	}
	section, _ := root[jsonContainerKeyForFormat(t.Format)].(map[string]any)
	if section == nil {
		return "", nil, false, nil
	}
	entry, ok := section["deskpeer"].(map[string]any)
	if !ok {
		return "", nil, false, nil
	}

	switch t.Format {
	case FormatJSONOpenCode:
		cmdSlice, ok := toStringSlice(entry["command"])
		if !ok || len(cmdSlice) == 0 {
			return "", nil, true, nil
		}
		return cmdSlice[0], cmdSlice[1:], true, nil
	case FormatJSONZedContextSrvs:
		switch cmdVal := entry["command"].(type) {
		case map[string]any:
			pathStr, _ := cmdVal["path"].(string)
			argSlice, _ := toStringSlice(cmdVal["args"])
			return pathStr, argSlice, true, nil
		case string:
			argSlice, _ := toStringSlice(entry["args"])
			return cmdVal, argSlice, true, nil
		default:
			return "", nil, true, nil
		}
	default:
		// FormatJSONMCPServers and FormatJSONVSCodeServers
		cmdStr, _ := entry["command"].(string)
		argSlice, _ := toStringSlice(entry["args"])
		return cmdStr, argSlice, true, nil
	}
}

func selfHealMCPConfig(t ClientTarget, goos, newExe string, newArgs []string) error {
	if t.Format == FormatJSONMagpieLibrary {
		return upsertMagpieLibrary(t.ConfigPath, goos, newExe, newArgs, nil, true)
	}
	if t.Format == FormatTOMLCodex {
		return selfHealCodexTOML(t.ConfigPath, newExe, newArgs)
	}

	data, err := os.ReadFile(t.ConfigPath)
	if err != nil {
		return err
	}
	root, err := parseJSONObject(data, true)
	if err != nil {
		return fmt.Errorf("parse existing %s: %w", t.ConfigPath, err)
	}
	containerKey := jsonContainerKeyForFormat(t.Format)
	section, ok := root[containerKey].(map[string]any)
	if !ok || section == nil {
		return fmt.Errorf("missing %q object in %s", containerKey, t.ConfigPath)
	}
	existingEntry, ok := section["deskpeer"].(map[string]any)
	if !ok {
		return fmt.Errorf("missing deskpeer object in %s", t.ConfigPath)
	}

	entry := cloneShallowMap(existingEntry)
	switch t.Format {
	case FormatJSONOpenCode:
		if _, hasType := entry["type"]; !hasType {
			entry["type"] = "local"
		}
		if _, hasEnabled := entry["enabled"]; !hasEnabled {
			entry["enabled"] = true
		}
		cmd := make([]string, 0, 1+len(newArgs))
		cmd = append(cmd, newExe)
		cmd = append(cmd, newArgs...)
		entry["command"] = cmd
	case FormatJSONVSCodeServers:
		if typ, _ := entry["type"].(string); strings.TrimSpace(typ) == "" {
			entry["type"] = "stdio"
		}
		entry["command"] = newExe
		entry["args"] = newArgs
	case FormatJSONZedContextSrvs:
		var cmdObj map[string]any
		if existingCmd, isMap := entry["command"].(map[string]any); isMap {
			cmdObj = cloneShallowMap(existingCmd)
		} else {
			cmdObj = make(map[string]any)
			delete(entry, "args")
		}
		cmdObj["path"] = newExe
		cmdObj["args"] = newArgs
		entry["command"] = cmdObj
	default:
		entry["command"] = newExe
		entry["args"] = newArgs
	}

	section["deskpeer"] = entry
	root[containerKey] = section
	return writeFormattedJSONObject(t.ConfigPath, root)
}

func cloneShallowMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func toStringSlice(raw any) ([]string, bool) {
	switch v := raw.(type) {
	case []string:
		out := make([]string, len(v))
		copy(out, v)
		return out, true
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

func parseCodexDeskPeerCommand(src string) (exe string, args []string, found bool, err error) {
	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	inDeskPeer := false
	var sectionLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if trimmed == "[mcp_servers.deskpeer]" {
				inDeskPeer = true
				found = true
				continue
			}
			if inDeskPeer {
				break
			}
		}
		if inDeskPeer {
			sectionLines = append(sectionLines, line)
		}
	}
	if !found {
		return "", nil, false, nil
	}

	for i := 0; i < len(sectionLines); i++ {
		trimmed := strings.TrimSpace(stripTOMLComment(sectionLines[i]))
		if trimmed == "" {
			continue
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eq])
		val := strings.TrimSpace(trimmed[eq+1:])
		switch key {
		case "command":
			parsed, pErr := parseTOMLStringLiteral(val)
			if pErr != nil {
				return "", nil, true, fmt.Errorf("parse codex command: %w", pErr)
			}
			exe = parsed
		case "args":
			rawArr := val
			for !tomlArrayClosed(rawArr) && i+1 < len(sectionLines) {
				i++
				rawArr += "\n" + stripTOMLComment(sectionLines[i])
			}
			parsedArgs, pErr := parseTOMLStringArray(rawArr)
			if pErr != nil {
				return "", nil, true, fmt.Errorf("parse codex args: %w", pErr)
			}
			args = parsedArgs
		}
	}
	return exe, args, true, nil
}

func selfHealCodexTOML(path, newExe string, newArgs []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	quotedArgs := make([]string, 0, len(newArgs))
	for _, a := range newArgs {
		quotedArgs = append(quotedArgs, strconvQuoteTOML(a))
	}
	cmdLine := "command = " + strconvQuoteTOML(newExe)
	argsLine := "args = [" + strings.Join(quotedArgs, ", ") + "]"

	var out []string
	inDeskPeer := false
	replacedCmd := false
	replacedArgs := false

	flushMissing := func() {
		if !replacedCmd {
			out = append(out, cmdLine)
			replacedCmd = true
		}
		if !replacedArgs {
			out = append(out, argsLine)
			replacedArgs = true
		}
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if inDeskPeer {
				flushMissing()
				inDeskPeer = false
			}
			if trimmed == "[mcp_servers.deskpeer]" {
				inDeskPeer = true
			}
			out = append(out, line)
			continue
		}
		if inDeskPeer {
			noComment := strings.TrimSpace(stripTOMLComment(line))
			if eq := strings.IndexByte(noComment, '='); eq > 0 {
				key := strings.TrimSpace(noComment[:eq])
				val := strings.TrimSpace(noComment[eq+1:])
				if key == "command" {
					if !replacedCmd {
						out = append(out, cmdLine)
						replacedCmd = true
					}
					continue
				}
				if key == "args" {
					rawArr := val
					for !tomlArrayClosed(rawArr) && i+1 < len(lines) {
						i++
						rawArr += "\n" + stripTOMLComment(lines[i])
					}
					if !replacedArgs {
						out = append(out, argsLine)
						replacedArgs = true
					}
					continue
				}
			}
		}
		out = append(out, line)
	}
	if inDeskPeer {
		flushMissing()
	}

	res := strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
	return atomicWriteFile(path, []byte(res), 0o600)
}

func stripTOMLComment(line string) string {
	inDouble := false
	inSingle := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inDouble {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		switch ch {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '#':
			return line[:i]
		}
	}
	return line
}

func tomlArrayClosed(s string) bool {
	inDouble := false
	inSingle := false
	escaped := false
	depth := 0
	sawOpen := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inDouble {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		switch ch {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '[':
			sawOpen = true
			depth++
		case ']':
			depth--
			if sawOpen && depth <= 0 {
				return true
			}
		}
	}
	return false
}

func parseTOMLStringLiteral(token string) (string, error) {
	token = strings.TrimSpace(token)
	if len(token) < 2 {
		return "", fmt.Errorf("invalid TOML string %q", token)
	}
	if token[0] == '\'' && token[len(token)-1] == '\'' {
		return token[1 : len(token)-1], nil
	}
	if token[0] == '"' && token[len(token)-1] == '"' {
		var out string
		if err := json.Unmarshal([]byte(token), &out); err != nil {
			return "", err
		}
		return out, nil
	}
	return "", fmt.Errorf("unsupported TOML string %q", token)
}

func parseTOMLStringArray(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") || !strings.HasSuffix(raw, "]") {
		return nil, fmt.Errorf("invalid TOML array %q", raw)
	}
	inner := raw[1 : len(raw)-1]
	var out []string
	for i := 0; i < len(inner); {
		for i < len(inner) && (isJSONWhitespace(inner[i]) || inner[i] == ',') {
			i++
		}
		if i >= len(inner) {
			break
		}
		switch inner[i] {
		case '"':
			j := i + 1
			escaped := false
			for j < len(inner) {
				if escaped {
					escaped = false
				} else if inner[j] == '\\' {
					escaped = true
				} else if inner[j] == '"' {
					break
				}
				j++
			}
			if j >= len(inner) || inner[j] != '"' {
				return nil, fmt.Errorf("unterminated double-quoted TOML string in %q", raw)
			}
			var s string
			if err := json.Unmarshal([]byte(inner[i:j+1]), &s); err != nil {
				return nil, err
			}
			out = append(out, s)
			i = j + 1
		case '\'':
			j := i + 1
			for j < len(inner) && inner[j] != '\'' {
				j++
			}
			if j >= len(inner) || inner[j] != '\'' {
				return nil, fmt.Errorf("unterminated single-quoted TOML string in %q", raw)
			}
			out = append(out, inner[i+1:j])
			i = j + 1
		default:
			return nil, fmt.Errorf("unexpected token in TOML array %q at %q", raw, inner[i:])
		}
	}
	return out, nil
}
