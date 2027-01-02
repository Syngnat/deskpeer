package agentcli

import (
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

var (
	ruleForcePush = highRiskRule{
		reason: "force_push",
		title:  "Force push or history rewrite",
		risk:   protocol.AgentRiskHigh,
	}
	ruleHardReset = highRiskRule{
		reason: "hard_reset",
		title:  "Destructive Git reset or clean",
		risk:   protocol.AgentRiskHigh,
	}
	ruleDestructiveDelete = highRiskRule{
		reason: "destructive_delete",
		title:  "Recursive or root-level deletion",
		risk:   protocol.AgentRiskHigh,
	}
	rulePrivilegedExec = highRiskRule{
		reason: "privileged_exec",
		title:  "Privileged or system-level command",
		risk:   protocol.AgentRiskHigh,
	}
	ruleNetworkPipeExec = highRiskRule{
		reason: "network_pipe_exec",
		title:  "Remote script pipe execution",
		risk:   protocol.AgentRiskHigh,
	}
)

type shellSegment struct {
	raw         string
	pipedToNext bool
}

// unwrapNestedShellCommand unwraps nested bash/sh/pwsh/powershell/cmd -c
// wrappers up to 4 layers deep.
func unwrapNestedShellCommand(raw string) string {
	cur := strings.TrimSpace(raw)
	for depth := 0; depth < 4 && cur != ""; depth++ {
		next := strings.TrimSpace(UnwrapShellCommand(cur))
		if next == "" || next == cur {
			break
		}
		cur = next
	}
	return cur
}

// splitCompoundShellSegments splits a shell command string on unquoted `;`,
// `&&`, `||`, `|`, and newlines while recording whether each segment pipes its
// stdout into the following segment.
func splitCompoundShellSegments(cmd string) []shellSegment {
	var out []shellSegment
	var cur strings.Builder
	var quote byte

	flush := func(piped bool) {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		if s != "" {
			out = append(out, shellSegment{raw: s, pipedToNext: piped})
		}
	}

	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(cmd) {
				cur.WriteByte(c)
				i++
				cur.WriteByte(cmd[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			cur.WriteByte(c)
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			cur.WriteByte(c)
			continue
		}
		if c == '\\' && i+1 < len(cmd) {
			cur.WriteByte(c)
			i++
			cur.WriteByte(cmd[i])
			continue
		}
		switch c {
		case ';', '\n':
			flush(false)
		case '&':
			if i+1 < len(cmd) && cmd[i+1] == '&' {
				flush(false)
				i++
				continue
			}
			cur.WriteByte(c)
		case '|':
			if i+1 < len(cmd) && cmd[i+1] == '|' {
				flush(false)
				i++
				continue
			}
			flush(true)
		default:
			cur.WriteByte(c)
		}
	}
	flush(false)
	return out
}

func splitShellWords(seg string) []string {
	var words []string
	var cur strings.Builder
	var quote byte
	inWord := false

	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}

	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(seg) {
				i++
				cur.WriteByte(seg[i])
				continue
			}
			if c == quote {
				quote = 0
				continue
			}
			cur.WriteByte(c)
			inWord = true
			continue
		}
		switch c {
		case ' ', '\t', '\r':
			flush()
		case '\'', '"':
			quote = c
			inWord = true
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	flush()
	return words
}

func normalizeShellCommandExe(tok string) string {
	cleaned := strings.Trim(strings.TrimSpace(tok), "()[]{}")
	if cleaned == "" {
		return ""
	}
	// Do not strip trailing ':' so log prefixes like "sudo:" are never confused
	// with actual `sudo` command invocations.
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(cleaned, `\`, "/")))
	base = strings.TrimSuffix(base, ".exe")
	base = strings.TrimSuffix(base, ".cmd")
	base = strings.TrimSuffix(base, ".bat")
	return base
}

func isEnvAssignmentToken(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := tok[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9' && i > 0) || c == '_') {
			return false
		}
	}
	return true
}

func stripLeadingCommandModifiers(tokens []string) (exe string, args []string) {
	i := 0
	for i < len(tokens) {
		tok := strings.TrimSpace(tokens[i])
		if tok == "" || tok == "&" {
			i++
			continue
		}
		if isEnvAssignmentToken(tok) {
			i++
			continue
		}
		norm := normalizeShellCommandExe(tok)
		switch norm {
		case "env", "command", "nohup", "time", "nice":
			i++
			for i < len(tokens) && (strings.HasPrefix(tokens[i], "-") || isEnvAssignmentToken(tokens[i])) {
				i++
			}
			continue
		}
		return norm, tokens[i+1:]
	}
	return "", nil
}

func isNetworkDownloaderExe(exe string) bool {
	switch exe {
	case "curl", "wget", "irm", "invoke-restmethod", "iwr", "invoke-webrequest", "fetch":
		return true
	default:
		return false
	}
}

func isPipeExecInterpreterExe(exe string, args []string) bool {
	switch exe {
	case "sh", "bash", "zsh", "dash", "ksh", "ash", "fish",
		"pwsh", "powershell", "cmd", "iex", "invoke-expression":
		return true
	case "sudo", "doas", "gsudo":
		_, rest := stripSudoFlags(args)
		innerExe, innerArgs := stripLeadingCommandModifiers(rest)
		return isPipeExecInterpreterExe(innerExe, innerArgs)
	case "python", "python3", "node", "perl", "ruby":
		if len(args) == 0 {
			return true
		}
		for _, a := range args {
			if a == "-" {
				return true
			}
		}
	}
	return false
}

func stripSudoFlags(args []string) (flags []string, rest []string) {
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--" {
			return flags, args[i+1:]
		}
		if !strings.HasPrefix(a, "-") {
			return flags, args[i:]
		}
		flags = append(flags, a)
		switch a {
		case "-u", "-g", "-C", "-D", "-R", "-T", "-h", "-p", "-r", "-t":
			if i+1 < len(args) {
				i += 2
				continue
			}
		}
		i++
	}
	return flags, nil
}

// matchHighRiskShellCommand analyzes a shell command (including nested wrappers,
// pipelines, and flag permutations). When toolLevel is true, broader tool-gate
// mutations (such as non-forced `git push`, `rm <file>`, `kill`, `chmod`) also
// classify as high-risk so ModeApproveForMe still prompts the user mid-turn.
func matchHighRiskShellCommand(rawCmd string, toolLevel bool) (highRiskRule, bool) {
	trimmed := strings.TrimSpace(rawCmd)
	if trimmed == "" {
		return highRiskRule{}, false
	}
	unwrapped := unwrapNestedShellCommand(trimmed)
	candidates := []string{unwrapped}
	if unwrapped != trimmed {
		candidates = append(candidates, trimmed)
	}

	for _, cand := range candidates {
		lowerCand := strings.ToLower(cand)
		if (strings.Contains(lowerCand, "<(curl ") || strings.Contains(lowerCand, "<(wget ")) &&
			(strings.Contains(lowerCand, "bash ") || strings.Contains(lowerCand, "sh ") || strings.Contains(lowerCand, "zsh ")) {
			return ruleNetworkPipeExec, true
		}

		segs := splitCompoundShellSegments(cand)
		sawDownloaderInPipe := false
		for idx, seg := range segs {
			inner := unwrapNestedShellCommand(seg.raw)
			if inner != seg.raw {
				if r, ok := matchHighRiskShellCommand(inner, toolLevel); ok {
					return r, true
				}
			}
			tokens := splitShellWords(inner)
			exe, args := stripLeadingCommandModifiers(tokens)
			if exe == "" {
				sawDownloaderInPipe = false
				continue
			}

			isPipedFromPrev := idx > 0 && segs[idx-1].pipedToNext
			if isPipedFromPrev && isPipeExecInterpreterExe(exe, args) {
				if sawDownloaderInPipe || exe == "sh" || exe == "bash" || exe == "zsh" || exe == "pwsh" || exe == "powershell" || exe == "iex" || exe == "invoke-expression" {
					return ruleNetworkPipeExec, true
				}
			}
			if seg.pipedToNext {
				if isNetworkDownloaderExe(exe) {
					sawDownloaderInPipe = true
				}
			} else {
				sawDownloaderInPipe = false
			}

			if rule, ok := matchSingleSegmentRisk(exe, args, toolLevel); ok {
				return rule, true
			}
		}
	}
	return highRiskRule{}, false
}

func matchSingleSegmentRisk(exe string, args []string, toolLevel bool) (highRiskRule, bool) {
	switch exe {
	case "sudo", "doas", "pkexec", "gsudo", "runas":
		_, inner := stripSudoFlags(args)
		if innerExe, innerArgs := stripLeadingCommandModifiers(inner); innerExe != "" {
			if specific, ok := matchSingleSegmentRisk(innerExe, innerArgs, toolLevel); ok {
				return specific, true
			}
		}
		return rulePrivilegedExec, true

	case "iex", "invoke-expression":
		for _, a := range args {
			la := strings.ToLower(a)
			if strings.Contains(la, "irm ") || strings.Contains(la, "invoke-restmethod") ||
				strings.Contains(la, "iwr ") || strings.Contains(la, "invoke-webrequest") ||
				strings.Contains(la, "downloadstring") {
				return ruleNetworkPipeExec, true
			}
		}

	case "rm":
		if toolLevel {
			return ruleDestructiveDelete, true
		}
		hasRec, hasForce, hasRoot := false, false, false
		for _, a := range args {
			if a == "/" || a == "/*" || a == "~" || a == "~/*" {
				hasRoot = true
			}
			if strings.HasPrefix(a, "--") {
				switch strings.ToLower(a) {
				case "--recursive":
					hasRec = true
				case "--force":
					hasForce = true
				case "--no-preserve-root":
					hasRoot = true
				}
				continue
			}
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				for _, ch := range a[1:] {
					switch ch {
					case 'r', 'R':
						hasRec = true
					case 'f':
						hasForce = true
					}
				}
			}
		}
		if (hasRec && hasForce) || (hasRec && hasRoot) || hasRoot {
			return ruleDestructiveDelete, true
		}

	case "remove-item", "ri", "erase", "del", "rmdir", "rd":
		if toolLevel && (exe == "del" || exe == "erase" || exe == "remove-item" || exe == "ri") {
			return ruleDestructiveDelete, true
		}
		hasRec, hasForce := false, false
		for _, a := range args {
			la := strings.ToLower(strings.TrimSpace(a))
			switch {
			case la == "-r" || la == "-recurse" || strings.HasPrefix(la, "-rec") || la == "/s":
				hasRec = true
			case la == "-f" || la == "-fo" || la == "-force" || la == "/f" || la == "/q":
				hasForce = true
			}
		}
		if hasRec && hasForce {
			return ruleDestructiveDelete, true
		}
		if (exe == "rmdir" || exe == "rd") && hasRec {
			return ruleDestructiveDelete, true
		}

	case "git":
		return matchGitRisk(args, toolLevel)

	case "shutdown", "reboot", "poweroff", "halt", "bcdedit", "diskpart", "fdisk", "parted":
		return rulePrivilegedExec, true

	case "launchctl", "systemctl":
		if len(args) > 0 {
			return rulePrivilegedExec, true
		}

	case "dd":
		for _, a := range args {
			la := strings.ToLower(a)
			if strings.HasPrefix(la, "if=") || strings.HasPrefix(la, "of=/dev/") || strings.HasPrefix(la, `of=\\.\`) {
				return rulePrivilegedExec, true
			}
		}

	case "reg":
		if len(args) > 0 {
			switch strings.ToLower(args[0]) {
			case "add", "delete", "import", "restore", "load", "unload":
				return rulePrivilegedExec, true
			}
		}

	case "sc":
		if len(args) > 0 {
			switch strings.ToLower(args[0]) {
			case "stop", "delete", "config", "create", "failure", "sdset":
				return rulePrivilegedExec, true
			}
		}
		if toolLevel {
			return rulePrivilegedExec, true
		}

	case "net":
		if len(args) > 0 {
			switch strings.ToLower(args[0]) {
			case "stop", "user", "localgroup":
				return rulePrivilegedExec, true
			}
		}

	case "taskkill", "kill", "pkill", "killall", "chmod", "chown":
		if toolLevel {
			return rulePrivilegedExec, true
		}

	case "npm":
		if toolLevel && len(args) > 0 && strings.EqualFold(args[0], "publish") {
			return rulePrivilegedExec, true
		}

	case "docker":
		if toolLevel && len(args) > 0 {
			switch strings.ToLower(args[0]) {
			case "rm", "rmi", "prune":
				return rulePrivilegedExec, true
			case "system":
				if len(args) > 1 && strings.EqualFold(args[1], "prune") {
					return rulePrivilegedExec, true
				}
			}
		}
	default:
		if strings.HasPrefix(exe, "mkfs") {
			return rulePrivilegedExec, true
		}
	}
	return highRiskRule{}, false
}

func matchGitRisk(args []string, toolLevel bool) (highRiskRule, bool) {
	// Advance past global git flags (-C <dir>, -c k=v, --git-dir=..., --no-pager).
	i := 0
	for i < len(args) {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			break
		}
		switch a {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix":
			i += 2
			continue
		}
		i++
	}
	if i >= len(args) {
		return highRiskRule{}, false
	}
	sub := strings.ToLower(args[i])
	subArgs := args[i+1:]

	switch sub {
	case "push":
		if toolLevel {
			return ruleForcePush, true
		}
		for _, a := range subArgs {
			la := strings.ToLower(a)
			if la == "-f" || la == "--force" || strings.HasPrefix(la, "--force-with-lease") ||
				strings.HasPrefix(la, "--force-if-includes") || la == "--mirror" || la == "--delete" ||
				(strings.HasPrefix(a, "+") && len(a) > 1) {
				return ruleForcePush, true
			}
		}
	case "reset":
		if toolLevel {
			return ruleHardReset, true
		}
		for _, a := range subArgs {
			if strings.EqualFold(a, "--hard") {
				return ruleHardReset, true
			}
		}
	case "clean":
		hasForce, hasDir := false, false
		for _, a := range subArgs {
			if strings.EqualFold(a, "--force") {
				hasForce = true
				continue
			}
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") {
				for _, ch := range a[1:] {
					switch ch {
					case 'f':
						hasForce = true
					case 'd':
						hasDir = true
					}
				}
			}
		}
		if hasForce && (hasDir || toolLevel) {
			return ruleHardReset, true
		}
	case "checkout":
		for idx, a := range subArgs {
			if a == "--" && idx+1 < len(subArgs) && subArgs[idx+1] == "." {
				return ruleHardReset, true
			}
			if (a == "-f" || strings.EqualFold(a, "--force")) && toolLevel {
				return ruleHardReset, true
			}
		}
	case "restore":
		for _, a := range subArgs {
			if a == "." {
				return ruleHardReset, true
			}
		}
	}
	return highRiskRule{}, false
}

var naturalLanguageQuestionPrefixes = []string{
	"why ", "what ", "how ", "when ", "where ", "who ", "which ",
	"can you explain", "could you explain", "explain ", "help me understand",
	"is it ", "does ", "do i need ", "what does ", "why does ", "why did ",
	"stack trace", "traceback", "panic:", "error:", "exception:", "goroutine ",
}

var imperativeRunPrefixes = []string{
	"run ", "execute ", "please run ", "please execute ", "now run ",
}

func isLikelyStackTraceOrLogLine(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	for _, p := range []string{
		"at ", "goroutine ", "panic:", "fatal:", "error:", "warning:", "warn:", "info:",
		"traceback (most recent call last)", "file \"", "caused by:", "[error]", "[warn]", "[info]",
		"sudo:", "reboot:", "shutdown:",
	} {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	// Timestamped log lines such as "2027-01-02 10:15:00 sudo ..."
	if len(trimmed) >= 10 &&
		trimmed[0] >= '0' && trimmed[0] <= '9' &&
		trimmed[1] >= '0' && trimmed[1] <= '9' &&
		trimmed[2] >= '0' && trimmed[2] <= '9' &&
		trimmed[3] >= '0' && trimmed[3] <= '9' &&
		(trimmed[4] == '-' || trimmed[4] == '/') {
		return true
	}
	return false
}

// matchPromptHighRiskRunCommand inspects a user prompt before spawning an Agent
// CLI run. It triggers on direct destructive shell commands or explicit
// imperative command execution requests, while avoiding false positives when a
// user asks natural-language questions or pastes stack traces / error logs
// mentioning words like `sudo` or `reboot`.
func matchPromptHighRiskRunCommand(prompt string) (highRiskRule, bool) {
	trimmedPrompt := strings.TrimSpace(prompt)
	if trimmedPrompt == "" {
		return highRiskRule{}, false
	}

	inFence := false
	hasQuestionTone := strings.Contains(trimmedPrompt, "?")
	lowerFull := strings.ToLower(trimmedPrompt)
	for _, qp := range naturalLanguageQuestionPrefixes {
		if strings.HasPrefix(lowerFull, qp) {
			hasQuestionTone = true
			break
		}
	}

	for _, rawLine := range strings.Split(strings.ReplaceAll(trimmedPrompt, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			// Pasted code/log blocks inside a diagnostic question should not
			// trigger pre-run blocks unless the user gave a direct command outside.
			if hasQuestionTone || isLikelyStackTraceOrLogLine(line) {
				continue
			}
		}
		if isLikelyStackTraceOrLogLine(line) || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "#") {
			continue
		}
		lowerLine := strings.ToLower(line)
		isQuestionLine := strings.HasSuffix(line, "?")
		if !isQuestionLine {
			for _, qp := range naturalLanguageQuestionPrefixes {
				if strings.HasPrefix(lowerLine, qp) {
					isQuestionLine = true
					break
				}
			}
		}
		if isQuestionLine {
			continue
		}

		candidate := strings.TrimSpace(strings.TrimPrefix(line, "$ "))
		for _, imp := range imperativeRunPrefixes {
			if strings.HasPrefix(lowerLine, imp) {
				candidate = strings.TrimSpace(line[len(imp):])
				candidate = strings.Trim(candidate, "`")
				break
			}
		}
		// Extract inline backticked command only when the line starts with an
		// imperative verb (handled above) or is itself a single backticked command.
		if strings.HasPrefix(candidate, "`") && strings.HasSuffix(candidate, "`") && strings.Count(candidate, "`") == 2 {
			candidate = strings.TrimSpace(candidate[1 : len(candidate)-1])
		}

		// Bare 1-word "reboot"/"shutdown" inside multi-word prose (e.g. "reboot loop on Linux")
		// is prose unless it is actually a standalone command or `reboot -f` / `shutdown -h now`.
		words := splitShellWords(candidate)
		if len(words) >= 2 {
			w0 := normalizeShellCommandExe(words[0])
			if (w0 == "reboot" || w0 == "shutdown") && !strings.HasPrefix(words[1], "-") && !strings.HasPrefix(words[1], "/") && !strings.EqualFold(words[1], "now") {
				continue
			}
		}

		if rule, ok := matchHighRiskShellCommand(candidate, false); ok {
			return rule, true
		}
	}
	return highRiskRule{}, false
}
