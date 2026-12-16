package autostart

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	ErrUnsupported  = errors.New("autostart is not supported on this platform")
	ErrNotInstalled = errors.New("DeskPeer autostart is not installed")
)

const ValueName = "DeskPeer Agent"

// IsEmbeddedAgentExecutable reports whether executable is the main DeskPeer
// desktop binary running in multi-mode (e.g. DeskPeer.exe) rather than a
// standalone deskpeer-agent binary, and therefore needs a leading "--agent"
// argument when launched as a host agent.
func IsEmbeddedAgentExecutable(executable string) bool {
	trimmed := strings.TrimSpace(executable)
	if trimmed == "" {
		return false
	}
	base := strings.ToLower(path.Base(strings.ReplaceAll(trimmed, `\`, "/")))
	return base == "deskpeer.exe" || base == "deskpeer"
}

func CommandArgs(executable, configPath string) ([]string, error) {
	executable = strings.TrimSpace(executable)
	configPath = strings.TrimSpace(configPath)
	if executable == "" || configPath == "" {
		return nil, errors.New("executable and config path are required")
	}
	if strings.ContainsAny(executable, "\"") || strings.ContainsAny(configPath, "\"") {
		return nil, errors.New("paths must not contain double quotes")
	}
	if IsEmbeddedAgentExecutable(executable) {
		return []string{executable, "--agent", "--config", configPath}, nil
	}
	return []string{executable, "--config", configPath}, nil
}

func BuildCommand(executable, configPath string) (string, error) {
	args, err := CommandArgs(executable, configPath)
	if err != nil {
		return "", err
	}
	if len(args) == 4 && args[1] == "--agent" {
		return fmt.Sprintf("\"%s\" --agent --config \"%s\"", args[0], args[3]), nil
	}
	return fmt.Sprintf("\"%s\" --config \"%s\"", args[0], args[2]), nil
}

// BuildSubcommand formats a Windows command line invoking an agent subcommand
// (such as "lock-screen"), automatically prepending "--agent" when executable
// is the unified DeskPeer desktop binary.
func BuildSubcommand(executable, subcommand string) string {
	executable = strings.TrimSpace(executable)
	subcommand = strings.TrimSpace(subcommand)
	if IsEmbeddedAgentExecutable(executable) {
		return fmt.Sprintf("\"%s\" --agent %s", executable, subcommand)
	}
	return fmt.Sprintf("\"%s\" %s", executable, subcommand)
}

func ValidatePaths(executable, configPath string) error {
	for label, path := range map[string]string{"executable": executable, "config": configPath} {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("%s path is required", label)
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	return nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".deskpeer-autostart-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
