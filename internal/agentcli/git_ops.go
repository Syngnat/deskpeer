package agentcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	maxGitCommandTimeout = 15 * time.Second
	maxGitOutputBytes    = 2 * 1024 * 1024
	maxGitDiffPayload    = 36 * 1024
	maxGitDiffFiles      = 80
	maxGitHunkLines      = 120
)

var (
	ErrNotGitRepo         = errors.New("workspace is not a git repository")
	ErrCheckpointNotFound = errors.New("git checkpoint not found")
)

func resolveGitBinary() (string, error) {
	var resolved string
	err := WithActiveConsoleUserFS(func() error {
		if p, err := exec.LookPath("git"); err == nil && strings.TrimSpace(p) != "" {
			if abs, aErr := filepath.Abs(p); aErr == nil {
				if rErr := winlock.RejectReparsePointPath(abs); rErr == nil {
					resolved = abs
					return nil
				}
			}
		}
		for _, dir := range candidateSearchDirs() {
			for _, name := range []string{"git", "git.exe"} {
				cand := filepath.Join(dir, name)
				if rErr := winlock.RejectReparsePointPath(cand); rErr != nil {
					continue
				}
				if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() {
					resolved = cand
					return nil
				}
			}
		}
		return errors.New("git executable not found on host")
	})
	if err != nil {
		return "", err
	}
	return resolved, nil
}

func shouldStripGitOverrideEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if strings.HasPrefix(upper, "GIT_CONFIG") {
		return true
	}
	switch upper {
	case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_PREFIX", "GIT_SUPER_PREFIX", "GIT_TERMINAL_PROMPT", "LC_ALL":
		return true
	default:
		return false
	}
}

func stripGitRepoOverrideEnv(env []string) []string {
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if shouldStripGitOverrideEnvKey(key) {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
}

func isHiddenDeskPeerGitRelPath(relSlash string) bool {
	norm := strings.Trim(strings.ReplaceAll(strings.TrimSpace(relSlash), `\`, "/"), "/")
	if norm == "" {
		return false
	}
	for _, seg := range strings.Split(norm, "/") {
		if strings.EqualFold(seg, AttachmentsDirName) || strings.EqualFold(seg, WorktreesDirName) {
			return true
		}
	}
	return false
}

func gitShowPrefixSlash(ctx context.Context, realCwd string) string {
	prefixOut, _, code, err := runGitCommand(ctx, realCwd, "rev-parse", "--show-prefix")
	if err != nil || code != 0 {
		return ""
	}
	return strings.Trim(filepath.ToSlash(strings.TrimSpace(prefixOut)), "/")
}

func trimGitRepoPrefix(repoRelPath, prefixSlash string) (string, bool) {
	p := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(repoRelPath)), "./")
	if p == "" {
		return "", false
	}
	if prefixSlash == "" {
		return p, true
	}
	if strings.HasPrefix(p, prefixSlash+"/") {
		rel := strings.TrimPrefix(p, prefixSlash+"/")
		return rel, rel != ""
	}
	return "", false
}

func unquoteGitPorcelainToken(tok string) string {
	s := strings.TrimSpace(tok)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if unq, err := strconv.Unquote(s); err == nil {
			return unq
		}
	}
	return s
}

func parseGitPorcelainPaths(rawField string) (oldPath, newPath string) {
	trimmed := strings.TrimSpace(rawField)
	if trimmed == "" {
		return "", ""
	}
	if idx := strings.Index(trimmed, " -> "); idx >= 0 {
		oldRaw := unquoteGitPorcelainToken(trimmed[:idx])
		newRaw := unquoteGitPorcelainToken(trimmed[idx+4:])
		return filepath.ToSlash(oldRaw), filepath.ToSlash(newRaw)
	}
	return "", filepath.ToSlash(unquoteGitPorcelainToken(trimmed))
}

func validateGitWorkspaceAndToplevelInRoots(ctx context.Context, realCwd string, allowedRoots []string, requireToplevel bool) (string, error) {
	validCwd := stripWindowsVerbatimPrefix(strings.TrimSpace(realCwd))
	if len(allowedRoots) > 0 {
		var err error
		validCwd, err = ValidateWorkspaceDir(validCwd, allowedRoots)
		if err != nil {
			return "", err
		}
	}
	if !isGitRepo(ctx, validCwd) {
		return "", ErrNotGitRepo
	}
	if requireToplevel && len(allowedRoots) > 0 {
		topOut, _, code, err := runGitCommand(ctx, validCwd, "rev-parse", "--show-toplevel")
		if err != nil || code != 0 || strings.TrimSpace(topOut) == "" {
			return "", ErrNotGitRepo
		}
		topPath := filepath.Clean(filepath.FromSlash(strings.TrimSpace(topOut)))
		if _, vErr := ValidateWorkspaceDir(topPath, allowedRoots); vErr != nil {
			return "", vErr
		}
	}
	return validCwd, nil
}

func runGitCommand(ctx context.Context, realCwd string, args ...string) (string, string, int, error) {
	cleanCwd := stripWindowsVerbatimPrefix(strings.TrimSpace(realCwd))
	if cleanCwd == "" || isWindowsUNCPath(cleanCwd) || !filepath.IsAbs(cleanCwd) {
		return "", "", -1, ErrWorkspaceInvalid
	}
	if err := WithActiveConsoleUserFS(func() error {
		return winlock.RejectReparsePointPath(cleanCwd)
	}); err != nil {
		return "", "", -1, ErrWorkspaceNotAllowed
	}
	gitBin, err := resolveGitBinary()
	if err != nil {
		return "", "", -1, err
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), maxGitCommandTimeout)
		defer cancel()
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, maxGitCommandTimeout)
		defer cancel()
	}
	fullArgs := append([]string{"-C", cleanCwd}, args...)
	baseEnv := terminal.SanitizeChildEnv(os.Environ())
	proc, err := startStreamProcessWithEnvTransform(gitBin, fullArgs, cleanCwd, baseEnv, stripGitRepoOverrideEnv)
	if err != nil {
		return "", "", -1, err
	}

	doneCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			proc.Terminate()
		case <-doneCh:
		}
	}()

	var stdoutBuf, stderrBuf bytes.Buffer
	outDone := make(chan struct{})
	errDone := make(chan struct{})
	go func() {
		defer close(outDone)
		_, _ = io.Copy(&stdoutBuf, io.LimitReader(proc.Stdout(), maxGitOutputBytes))
		_, _ = io.Copy(io.Discard, proc.Stdout())
	}()
	go func() {
		defer close(errDone)
		_, _ = io.Copy(&stderrBuf, io.LimitReader(proc.Stderr(), 64*1024))
		_, _ = io.Copy(io.Discard, proc.Stderr())
	}()
	<-outDone
	<-errDone
	code, waitErr := proc.Wait()
	close(doneCh)
	if ctx.Err() != nil {
		return stdoutBuf.String(), stderrBuf.String(), code, ctx.Err()
	}
	return stdoutBuf.String(), stderrBuf.String(), code, waitErr
}

func isGitRepo(ctx context.Context, realCwd string) bool {
	out, _, code, err := runGitCommand(ctx, realCwd, "rev-parse", "--is-inside-work-tree")
	return err == nil && code == 0 && strings.TrimSpace(out) == "true"
}

// GitDiffInRoots validates realCwd against allowedRoots (when non-empty) and
// returns a structured Git diff strictly scoped to realCwd.
func GitDiffInRoots(ctx context.Context, realCwd, filterRelPath string, allowedRoots []string) (protocol.AgentGitDiff, error) {
	validCwd, err := validateGitWorkspaceAndToplevelInRoots(ctx, realCwd, allowedRoots, false)
	if err != nil {
		if errors.Is(err, ErrNotGitRepo) {
			return protocol.AgentGitDiff{IsGitRepo: false}, ErrNotGitRepo
		}
		return protocol.AgentGitDiff{}, err
	}
	return GitDiff(ctx, validCwd, filterRelPath)
}

// GitDiff returns a structured, bounded Git diff strictly scoped to realCwd
// (optionally filtered to a single validated workspace-relative path).
func GitDiff(ctx context.Context, realCwd, filterRelPath string) (protocol.AgentGitDiff, error) {
	if !isGitRepo(ctx, realCwd) {
		return protocol.AgentGitDiff{IsGitRepo: false}, ErrNotGitRepo
	}
	var relFilter string
	if strings.TrimSpace(filterRelPath) != "" {
		if isHiddenDeskPeerGitRelPath(filterRelPath) {
			return protocol.AgentGitDiff{}, ErrInvalidRelPath
		}
		_, rel, err := ResolveWorkspaceFile(realCwd, filterRelPath)
		if err != nil && !errors.Is(err, ErrFileNotFound) {
			return protocol.AgentGitDiff{}, err
		}
		if isHiddenDeskPeerGitRelPath(rel) {
			return protocol.AgentGitDiff{}, ErrInvalidRelPath
		}
		relFilter = rel
	}

	prefixSlash := gitShowPrefixSlash(ctx, realCwd)
	branchOut, _, _, _ := runGitCommand(ctx, realCwd, "rev-parse", "--abbrev-ref", "HEAD")
	headOut, _, headCode, _ := runGitCommand(ctx, realCwd, "rev-parse", "--short", "HEAD")
	hasHead := headCode == 0 && strings.TrimSpace(headOut) != ""

	statusArgs := []string{"status", "--porcelain=v1", "-uall", "--"}
	if relFilter != "" {
		statusArgs = append(statusArgs, relFilter)
	} else {
		statusArgs = append(statusArgs, ".")
	}
	statusOut, _, _, err := runGitCommand(ctx, realCwd, statusArgs...)
	if err != nil {
		return protocol.AgentGitDiff{}, err
	}

	statusByPath := make(map[string]protocol.AgentGitFileDiff)
	var orderedPaths []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(statusOut, "\r\n", "\n"), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		xy := rawLine[:2]
		rawOld, rawNew := parseGitPorcelainPaths(rawLine[3:])
		pathPart, ok := trimGitRepoPrefix(rawNew, prefixSlash)
		if !ok || isHiddenDeskPeerGitRelPath(pathPart) {
			continue
		}
		oldPath := ""
		if rawOld != "" {
			if trimmedOld, oldOK := trimGitRepoPrefix(rawOld, prefixSlash); oldOK && !isHiddenDeskPeerGitRelPath(trimmedOld) {
				oldPath = trimmedOld
			}
		}
		st := normalizePorcelainStatus(xy)
		if _, exists := statusByPath[pathPart]; !exists {
			orderedPaths = append(orderedPaths, pathPart)
		}
		statusByPath[pathPart] = protocol.AgentGitFileDiff{
			Path:    pathPart,
			OldPath: oldPath,
			Status:  st,
		}
	}

	diffArgs := []string{"diff", "--no-color", "--unified=3", "--relative"}
	if hasHead {
		diffArgs = append(diffArgs, "HEAD")
	}
	diffArgs = append(diffArgs, "--")
	if relFilter != "" {
		diffArgs = append(diffArgs, relFilter)
	} else {
		diffArgs = append(diffArgs, ".")
	}
	diffOut, _, _, _ := runGitCommand(ctx, realCwd, diffArgs...)
	parsedDiffs := parseUnifiedGitDiff(diffOut)
	for _, pf := range parsedDiffs {
		if pf.Path == "" || isHiddenDeskPeerGitRelPath(pf.Path) {
			continue
		}
		if isHiddenDeskPeerGitRelPath(pf.OldPath) {
			pf.OldPath = ""
		}
		existing, ok := statusByPath[pf.Path]
		if !ok {
			orderedPaths = append(orderedPaths, pf.Path)
			statusByPath[pf.Path] = pf
		} else {
			existing.Additions = pf.Additions
			existing.Deletions = pf.Deletions
			existing.Binary = pf.Binary
			existing.Truncated = pf.Truncated
			existing.Hunks = pf.Hunks
			if pf.OldPath != "" && existing.OldPath == "" {
				existing.OldPath = pf.OldPath
			}
			statusByPath[pf.Path] = existing
		}
	}

	result := protocol.AgentGitDiff{
		IsGitRepo: true,
		Branch:    strings.TrimSpace(branchOut),
		HeadSHA:   strings.TrimSpace(headOut),
	}
	usedBytes := 0
	for _, p := range orderedPaths {
		f := statusByPath[p]
		if f.Status == "?" && len(f.Hunks) == 0 && !f.Binary && len(result.Files) < maxGitDiffFiles {
			add, bin, trunc, hunks := synthesizeUntrackedFileDiff(realCwd, f.Path)
			f.Additions = add
			f.Binary = bin
			if trunc {
				f.Truncated = true
			}
			f.Hunks = hunks
		}
		result.TotalFiles++
		result.TotalAdditions += f.Additions
		result.TotalDeletions += f.Deletions
		if len(result.Files) >= maxGitDiffFiles {
			result.Truncated = true
			continue
		}
		f, usedBytes, _ = clampFileDiffToBudget(f, usedBytes, maxGitDiffPayload)
		if f.Truncated {
			result.Truncated = true
		}
		result.Files = append(result.Files, f)
	}
	return result, nil
}

const (
	maxUntrackedDiffBytes     = 128 * 1024
	maxUntrackedDiffLineBytes = 1024
)

func synthesizeUntrackedFileDiff(realCwd, relSlash string) (additions int, binary, truncated bool, hunks []protocol.AgentGitDiffHunk) {
	if isHiddenDeskPeerGitRelPath(relSlash) {
		return 0, false, false, nil
	}
	_ = WithActiveConsoleUserFS(func() error {
		safePath, info, ok := verifySafeWorkspaceRegularFile(realCwd, relSlash)
		if !ok || info.Size() == 0 {
			return nil
		}
		f, err := os.Open(safePath)
		if err != nil {
			return nil
		}
		defer f.Close()
		fst, err := f.Stat()
		if err != nil || !fst.Mode().IsRegular() || !os.SameFile(info, fst) {
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(f, maxUntrackedDiffBytes+1))
		if err != nil || len(data) == 0 {
			return nil
		}
		if len(data) > maxUntrackedDiffBytes {
			truncated = true
			data = data[:maxUntrackedDiffBytes]
		}
		probeLen := min(len(data), 8192)
		if bytes.IndexByte(data[:probeLen], 0) >= 0 {
			binary = true
			return nil
		}
		norm := strings.ReplaceAll(string(data), "\r\n", "\n")
		norm = strings.TrimSuffix(norm, "\n")
		if norm == "" {
			return nil
		}
		rawLines := strings.Split(norm, "\n")
		additions = len(rawLines)
		limit := len(rawLines)
		if limit > maxGitHunkLines {
			limit = maxGitHunkLines
			truncated = true
		}
		plusLines := make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			line := rawLines[i]
			if len(line) > maxUntrackedDiffLineBytes {
				line = truncateUTF8Transcript(line, maxUntrackedDiffLineBytes)
				truncated = true
			}
			plusLines = append(plusLines, "+"+line)
		}
		if len(plusLines) > 0 {
			hunks = []protocol.AgentGitDiffHunk{{
				Header:   fmt.Sprintf("@@ -0,0 +1,%d @@", len(plusLines)),
				OldStart: 0,
				OldLines: 0,
				NewStart: 1,
				NewLines: len(plusLines),
				Lines:    plusLines,
			}}
		}
		return nil
	})
	return additions, binary, truncated, hunks
}

func clampFileDiffToBudget(f protocol.AgentGitFileDiff, usedBytes, budget int) (protocol.AgentGitFileDiff, int, bool) {
	baseBytes := len(f.Path) + len(f.OldPath) + 64
	if usedBytes+baseBytes > budget {
		f.Hunks = nil
		f.Truncated = true
		return f, usedBytes + baseBytes, true
	}
	usedBytes += baseBytes
	var kept []protocol.AgentGitDiffHunk
	for _, h := range f.Hunks {
		hCost := len(h.Header) + 32
		var keptLines []string
		for _, l := range h.Lines {
			lCost := len(l) + 4
			if usedBytes+hCost+lCost > budget {
				f.Truncated = true
				break
			}
			hCost += lCost
			keptLines = append(keptLines, l)
		}
		if len(keptLines) > 0 {
			h.Lines = keptLines
			kept = append(kept, h)
			usedBytes += hCost
		}
		if f.Truncated {
			break
		}
	}
	f.Hunks = kept
	return f, usedBytes, f.Truncated
}

// GitRevertFileInRoots validates realCwd against allowedRoots (when non-empty)
// and reverts rawRelPath inside realCwd.
func GitRevertFileInRoots(ctx context.Context, realCwd, rawRelPath string, allowedRoots []string) error {
	validCwd, err := validateGitWorkspaceAndToplevelInRoots(ctx, realCwd, allowedRoots, false)
	if err != nil {
		return err
	}
	return GitRevertFile(ctx, validCwd, rawRelPath)
}

// GitRevertFile reverts a single validated workspace file back to HEAD (or
// removes it if it is an untracked newly created file).
func GitRevertFile(ctx context.Context, realCwd, rawRelPath string) error {
	if !isGitRepo(ctx, realCwd) {
		return ErrNotGitRepo
	}
	if isHiddenDeskPeerGitRelPath(rawRelPath) {
		return ErrWorkspaceNotAllowed
	}
	absPath, relSlash, err := ResolveWorkspaceFile(realCwd, rawRelPath)
	if err != nil && !errors.Is(err, ErrFileNotFound) {
		return err
	}
	if isHiddenDeskPeerGitRelPath(relSlash) {
		return ErrWorkspaceNotAllowed
	}
	// Check if file is tracked in HEAD/index.
	_, _, lsCode, _ := runGitCommand(ctx, realCwd, "ls-files", "--error-unmatch", "--", relSlash)
	if lsCode == 0 {
		_, errOut, code, cErr := runGitCommand(ctx, realCwd, "checkout", "HEAD", "--", relSlash)
		if cErr != nil || code != 0 {
			// Fallback to index checkout if HEAD does not exist yet.
			_, errOut2, code2, cErr2 := runGitCommand(ctx, realCwd, "checkout", "--", relSlash)
			if cErr2 != nil || code2 != 0 {
				msg := strings.TrimSpace(errOut2)
				if msg == "" {
					msg = strings.TrimSpace(errOut)
				}
				return fmt.Errorf("git checkout failed: %s", msg)
			}
		}
		return nil
	}
	// Untracked file: remove safely under console user FS.
	return WithActiveConsoleUserFS(func() error {
		if rErr := winlock.RejectReparsePointPath(absPath); rErr != nil {
			return ErrWorkspaceNotAllowed
		}
		if err := os.Remove(absPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
}

func normalizePorcelainStatus(xy string) string {
	switch {
	case xy == "??":
		return "?"
	case strings.Contains(xy, "R"):
		return "R"
	case strings.Contains(xy, "A"):
		return "A"
	case strings.Contains(xy, "D"):
		return "D"
	default:
		return "M"
	}
}

func parseUnifiedGitDiff(raw string) []protocol.AgentGitFileDiff {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var files []protocol.AgentGitFileDiff
	var cur *protocol.AgentGitFileDiff
	var curHunk *protocol.AgentGitDiffHunk

	flushHunk := func() {
		if cur != nil && curHunk != nil {
			cur.Hunks = append(cur.Hunks, *curHunk)
			curHunk = nil
		}
	}
	flushFile := func() {
		flushHunk()
		if cur != nil {
			files = append(files, *cur)
			cur = nil
		}
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			aPath, bPath := parseDiffGitHeader(line)
			cur = &protocol.AgentGitFileDiff{
				Path:   bPath,
				Status: "M",
			}
			if aPath != "" && aPath != bPath {
				cur.OldPath = aPath
				cur.Status = "R"
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "new file mode "):
			cur.Status = "A"
		case strings.HasPrefix(line, "deleted file mode "):
			cur.Status = "D"
		case strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch":
			cur.Binary = true
		case strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "index "):
			continue
		case strings.HasPrefix(line, "@@ "):
			flushHunk()
			os, ol, ns, nl := parseHunkHeader(line)
			curHunk = &protocol.AgentGitDiffHunk{
				Header:   line,
				OldStart: os,
				OldLines: ol,
				NewStart: ns,
				NewLines: nl,
			}
		default:
			if curHunk != nil {
				if strings.HasPrefix(line, "+") {
					cur.Additions++
				} else if strings.HasPrefix(line, "-") {
					cur.Deletions++
				}
				if len(curHunk.Lines) < maxGitHunkLines {
					curHunk.Lines = append(curHunk.Lines, line)
				} else {
					cur.Truncated = true
				}
			}
		}
	}
	flushFile()
	return files
}

func parseDiffGitHeader(line string) (string, string) {
	rest := strings.TrimPrefix(line, "diff --git ")
	idx := strings.Index(rest, " b/")
	if idx < 0 {
		fields := strings.Fields(rest)
		if len(fields) >= 2 {
			return strings.TrimPrefix(fields[0], "a/"), strings.TrimPrefix(fields[1], "b/")
		}
		return "", ""
	}
	aPath := strings.TrimPrefix(rest[:idx], "a/")
	bPath := rest[idx+3:]
	return filepath.ToSlash(aPath), filepath.ToSlash(bPath)
}

func parseHunkHeader(header string) (oldStart, oldLines, newStart, newLines int) {
	end := strings.Index(header[3:], " @@")
	if end < 0 {
		return 0, 0, 0, 0
	}
	body := header[3 : 3+end]
	parts := strings.Fields(body)
	if len(parts) < 2 {
		return 0, 0, 0, 0
	}
	oldStart, oldLines = parseHunkRange(strings.TrimPrefix(parts[0], "-"))
	newStart, newLines = parseHunkRange(strings.TrimPrefix(parts[1], "+"))
	return oldStart, oldLines, newStart, newLines
}

func parseHunkRange(r string) (int, int) {
	if idx := strings.IndexByte(r, ','); idx >= 0 {
		s, _ := strconv.Atoi(r[:idx])
		l, _ := strconv.Atoi(r[idx+1:])
		return s, l
	}
	s, _ := strconv.Atoi(r)
	return s, 1
}

func estimateFileDiffBytes(f protocol.AgentGitFileDiff) int {
	total := len(f.Path) + len(f.OldPath) + 64
	for _, h := range f.Hunks {
		total += len(h.Header) + 32
		for _, l := range h.Lines {
			total += len(l) + 4
		}
	}
	return total
}
