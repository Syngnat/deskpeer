package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/autostart"
)

type serviceConfig struct {
	AgentPath  string
	ConfigPath string
	OwnerSID   string
}

func parseServiceArgs(args []string) (serviceConfig, error) {
	cfg, err := parseServiceArgsRaw(args)
	if err != nil {
		return serviceConfig{}, err
	}
	if err := autostart.ValidatePaths(cfg.AgentPath, cfg.ConfigPath); err != nil {
		return serviceConfig{}, err
	}
	return cfg, nil
}

// resolveLegacyAgentBinaryFallback upgrades a legacy deskpeer-agent.exe path
// (from pre-v0.1.36 SCM registrations after an online or headless remote update)
// to the unified sibling DeskPeer.exe binary in the same install directory —
// even if a stale v0.1.35 deskpeer-agent.exe file still lingers on disk.
func resolveLegacyAgentBinaryFallback(agentPath, serviceExe string) (resolved string, migrated bool) {
	agentPath = strings.TrimSpace(agentPath)
	if agentPath == "" {
		return "", false
	}
	if strings.EqualFold(filepath.Base(agentPath), "deskpeer-agent.exe") {
		candidates := []string{
			filepath.Join(filepath.Dir(agentPath), "DeskPeer.exe"),
		}
		if svc := strings.TrimSpace(serviceExe); svc != "" {
			candidates = append(candidates, filepath.Join(filepath.Dir(svc), "DeskPeer.exe"))
		}
		for _, cand := range candidates {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand, true
			}
		}
	}
	return agentPath, false
}

func parseServiceArgsWithLegacyFallback(args []string, serviceExe string) (serviceConfig, bool, error) {
	cfg, err := parseServiceArgsRaw(args)
	if err != nil {
		return serviceConfig{}, false, err
	}
	resolved, migrated := resolveLegacyAgentBinaryFallback(cfg.AgentPath, serviceExe)
	cfg.AgentPath = resolved
	if err := autostart.ValidatePaths(cfg.AgentPath, cfg.ConfigPath); err != nil {
		return serviceConfig{}, false, err
	}
	return cfg, migrated, nil
}

func parseServiceArgsAllowMissingConfig(args []string) (serviceConfig, error) {
	cfg, err := parseServiceArgsRaw(args)
	if err != nil {
		return serviceConfig{}, err
	}
	if _, err := os.Stat(cfg.AgentPath); err != nil {
		return serviceConfig{}, fmt.Errorf("executable: %w", err)
	}
	return cfg, nil
}

func parseServiceArgsRaw(args []string) (serviceConfig, error) {
	var cfg serviceConfig
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--agent" || arg == "-agent":
			if i+1 >= len(args) {
				return serviceConfig{}, errors.New("--agent requires a path")
			}
			cfg.AgentPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--agent="):
			cfg.AgentPath = strings.TrimPrefix(arg, "--agent=")
		case arg == "--config" || arg == "-config":
			if i+1 >= len(args) {
				return serviceConfig{}, errors.New("--config requires a path")
			}
			cfg.ConfigPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--config="):
			cfg.ConfigPath = strings.TrimPrefix(arg, "--config=")
		case arg == "--owner-sid":
			if i+1 >= len(args) {
				return serviceConfig{}, errors.New("--owner-sid requires a SID")
			}
			cfg.OwnerSID = args[i+1]
			i++
		case strings.HasPrefix(arg, "--owner-sid="):
			cfg.OwnerSID = strings.TrimPrefix(arg, "--owner-sid=")
		default:
			return serviceConfig{}, fmt.Errorf("unknown argument %q", arg)
		}
	}
	cfg.AgentPath = strings.TrimSpace(cfg.AgentPath)
	cfg.ConfigPath = strings.TrimSpace(cfg.ConfigPath)
	cfg.OwnerSID = strings.TrimSpace(cfg.OwnerSID)
	if cfg.AgentPath == "" || cfg.ConfigPath == "" {
		return serviceConfig{}, errors.New("--agent and --config are required")
	}
	if cfg.OwnerSID != "" && !isValidSIDString(cfg.OwnerSID) {
		return serviceConfig{}, fmt.Errorf("invalid --owner-sid %q", cfg.OwnerSID)
	}
	var err error
	if cfg.AgentPath, err = filepath.Abs(cfg.AgentPath); err != nil {
		return serviceConfig{}, err
	}
	if cfg.ConfigPath, err = filepath.Abs(cfg.ConfigPath); err != nil {
		return serviceConfig{}, err
	}
	return cfg, nil
}

func buildAgentCommand(cfg serviceConfig) (string, error) {
	return autostart.BuildCommand(cfg.AgentPath, cfg.ConfigPath)
}

func resolveSetupInstallArgs(args []string, defaultAgent, defaultConfig string) (serviceArgs []string, skipVDD bool, err error) {
	var agentPath, configPath, ownerSID string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--agent" || arg == "-agent":
			if i+1 >= len(args) {
				return nil, false, errors.New("--agent requires a path")
			}
			agentPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--agent="):
			agentPath = strings.TrimPrefix(arg, "--agent=")
		case arg == "--config" || arg == "-config":
			if i+1 >= len(args) {
				return nil, false, errors.New("--config requires a path")
			}
			configPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--config="):
			configPath = strings.TrimPrefix(arg, "--config=")
		case arg == "--owner-sid":
			if i+1 >= len(args) {
				return nil, false, errors.New("--owner-sid requires a SID")
			}
			ownerSID = args[i+1]
			i++
		case strings.HasPrefix(arg, "--owner-sid="):
			ownerSID = strings.TrimPrefix(arg, "--owner-sid=")
		case arg == "--skip-vdd":
			skipVDD = true
		default:
			return nil, false, fmt.Errorf("unknown setup-install argument %q", arg)
		}
	}
	if strings.TrimSpace(agentPath) == "" {
		agentPath = strings.TrimSpace(defaultAgent)
	}
	if strings.TrimSpace(configPath) == "" {
		configPath = strings.TrimSpace(defaultConfig)
	}
	if agentPath == "" || configPath == "" {
		return nil, false, errors.New("--agent and --config are required")
	}
	serviceArgs = []string{"--agent", agentPath, "--config", configPath}
	if strings.TrimSpace(ownerSID) != "" {
		serviceArgs = append(serviceArgs, "--owner-sid", strings.TrimSpace(ownerSID))
	}
	return serviceArgs, skipVDD, nil
}
