package agentapp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/autostart"
)

func parseAgentArgs(args []string) ([]string, string, error) {
	out := make([]string, 0, len(args))
	configPath := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--config" || arg == "-config":
			if i+1 >= len(args) {
				return nil, "", errors.New("--config requires a path")
			}
			configPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--config="):
			configPath = strings.TrimPrefix(arg, "--config=")
		case strings.HasPrefix(arg, "-config="):
			configPath = strings.TrimPrefix(arg, "-config=")
		default:
			out = append(out, arg)
		}
	}
	return out, strings.TrimSpace(configPath), nil
}

func runAutostart(args []string, configPath string) error {
	if len(args) == 0 {
		return errors.New("usage: deskpeer-agent autostart install|uninstall|status [--config <path>]")
	}
	if strings.TrimSpace(configPath) == "" {
		configPath = defaultAgentConfigPath()
	}
	switch args[0] {
	case "install":
		executable, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve executable: %w", err)
		}
		if err := autostart.Install(executable, configPath); err != nil {
			return err
		}
		fmt.Printf("DeskPeer Agent autostart installed for the current user.\nExecutable: %s\nConfig: %s\n", executable, configPath)
	case "uninstall":
		if err := autostart.Uninstall(); err != nil {
			return err
		}
		fmt.Println("DeskPeer Agent autostart removed.")
	case "status":
		command, err := autostart.Status()
		if err != nil {
			return err
		}
		fmt.Printf("DeskPeer Agent autostart: %s\n", command)
	default:
		return fmt.Errorf("unknown autostart command %q", args[0])
	}
	return nil
}

func defaultAgentConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "agent.json"
	}
	return filepath.Join(dir, "DeskPeer", "agent.json")
}
