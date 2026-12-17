package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/autostart"
)

const devManagedAgentDirPrefix = "deskpeer-dev-agent-"

var cleanupDevAgentStagesOnce sync.Once

// stageManagedAgentExecutable copies a development Agent to a private temporary
// directory. Windows keeps a running executable locked, so launching the dev
// output directly makes mygo dev unable to replace it on the next rebuild.
func stageManagedAgentExecutable(source string) (string, error) {
	cleanupDevAgentStagesOnce.Do(cleanupStaleDevAgentStages)
	dir, err := os.MkdirTemp("", devManagedAgentDirPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("create development agent directory: %w", err)
	}
	destination := filepath.Join(dir, filepath.Base(source))
	if err := copyAgentExecutable(source, destination); err != nil {
		_ = os.Remove(destination)
		_ = os.Remove(dir)
		return "", err
	}
	return destination, nil
}

func stageBuiltManagedAgent(repoRoot string) (string, error) {
	cleanupDevAgentStagesOnce.Do(cleanupStaleDevAgentStages)
	dir, err := os.MkdirTemp("", devManagedAgentDirPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("create development agent directory: %w", err)
	}
	destination := filepath.Join(dir, devAgentBinaryName())
	if err := buildDevManagedAgent(repoRoot, destination); err != nil {
		_ = os.Remove(destination)
		_ = os.Remove(dir)
		return "", err
	}
	return destination, nil
}

func devAgentBinaryName() string {
	if runtime.GOOS == "windows" {
		return "deskpeer-agent.exe"
	}
	return "deskpeer-agent"
}

func devAgentRepoRoot() (string, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	dir := cwd
	for {
		agentMain := filepath.Join(dir, "cmd", "deskpeer-agent", "main.go")
		goModPath := filepath.Join(dir, "go.mod")
		if info, err := os.Stat(agentMain); err == nil && !info.IsDir() {
			if modData, modErr := os.ReadFile(goModPath); modErr == nil && bytes.Contains(modData, []byte("syngnat.top/deskpeer")) {
				return dir, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func devAgentNewestSourceTime(repoRoot string) (time.Time, error) {
	var newest time.Time
	roots := []string{
		filepath.Join(repoRoot, "cmd", "deskpeer-agent"),
		filepath.Join(repoRoot, "internal"),
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
			return nil
		})
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return time.Time{}, err
		}
	}
	return newest, nil
}

func devAgentStale(repoRoot, binaryPath string) (bool, error) {
	if strings.TrimSpace(binaryPath) == "" {
		return true, nil
	}
	info, err := os.Stat(binaryPath)
	if err != nil || info.IsDir() {
		return true, nil
	}
	newest, err := devAgentNewestSourceTime(repoRoot)
	if err != nil {
		return false, err
	}
	if newest.IsZero() {
		return false, nil
	}
	return info.ModTime().Before(newest), nil
}

func buildDevManagedAgent(repoRoot, destination string) error {
	cmd := exec.Command("go", "build", "-o", destination, "./cmd/deskpeer-agent")
	cmd.Dir = repoRoot
	output, err := cmd.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message != "" {
			return fmt.Errorf("build development agent: %w (%s)", err, message)
		}
		return fmt.Errorf("build development agent: %w", err)
	}
	return nil
}

func macDevAgentResourcePath(repoRoot string) string {
	return filepath.Join(repoRoot, "resources", "darwin-"+runtime.GOARCH, "DeskPeerAgent.app", "Contents", "MacOS", "deskpeer-agent")
}

func staleDevMacAgentWarning() string {
	if runtime.GOOS != "darwin" || !appIsDev() {
		return ""
	}
	if exe, err := managedAgentExecutable(); err == nil && autostart.IsEmbeddedAgentExecutable(exe) {
		return ""
	}
	repoRoot, ok := devAgentRepoRoot()
	if !ok {
		return ""
	}
	stale, err := devAgentStale(repoRoot, macDevAgentResourcePath(repoRoot))
	if err != nil || !stale {
		return ""
	}
	return "The embedded DeskPeer Agent is outdated. Run go run ./cmd/deskpeer-buildprep or make mac-dev-run before testing."
}

func copyAgentExecutable(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open agent executable: %w", err)
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return fmt.Errorf("create staged agent executable: %w", err)
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return fmt.Errorf("copy agent executable: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close staged agent executable: %w", closeErr)
	}
	return nil
}

func cleanupStagedAgentCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	dir, ok := stagedDevAgentDir(cmd.Path)
	if !ok {
		return
	}
	_ = os.Remove(cmd.Path)
	_ = os.Remove(dir)
}

func stagedDevAgentDir(path string) (string, bool) {
	dir := filepath.Dir(path)
	base := filepath.Base(dir)
	return dir, strings.HasPrefix(base, devManagedAgentDirPrefix)
}

func cleanupStaleDevAgentStages() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), devManagedAgentDirPrefix) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(os.TempDir(), entry.Name()))
	}
}
