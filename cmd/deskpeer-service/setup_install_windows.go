//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/vdd"
	"syngnat.top/deskpeer/internal/vdd/vddsetup"
	"syngnat.top/deskpeer/internal/winlock"
)

func setupInstall(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	installDir := filepath.Dir(exe)
	desktopExe := filepath.Join(installDir, "DeskPeer.exe")
	defaultAgent := desktopExe
	if _, statErr := os.Stat(desktopExe); statErr != nil {
		defaultAgent = filepath.Join(installDir, "deskpeer-agent.exe")
	}
	defaultConfig := winlock.ServiceConfigPath()

	svcArgs, skipVDD, err := resolveSetupInstallArgs(args, defaultAgent, defaultConfig)
	if err != nil {
		return err
	}

	if _, statErr := os.Stat(desktopExe); statErr == nil {
		configureFirewallRule("DeskPeer", desktopExe)
	}
	cfg, cfgErr := parseServiceArgsAllowMissingConfig(svcArgs)
	if cfgErr == nil {
		if strings.EqualFold(filepath.Clean(cfg.AgentPath), filepath.Clean(desktopExe)) {
			deleteFirewallRule("DeskPeer Agent")
		} else {
			configureFirewallRule("DeskPeer Agent", cfg.AgentPath)
		}
	}

	if err := installService(svcArgs); err != nil {
		return err
	}

	if !skipVDD && vdd.SupportsHostOS() {
		if vdd.IsDriverInstalled() {
			fmt.Println("DeskPeer Virtual Display Driver already installed.")
		} else if trustedDir, dirErr := vddsetup.ValidateTrustedDriverDir(""); dirErr == nil {
			if vddErr := vddsetup.InstallDriver(trustedDir); vddErr != nil {
				fmt.Fprintf(os.Stderr, "deskpeer-service: warning: install virtual display driver failed: %v\n", vddErr)
			} else {
				fmt.Println("DeskPeer Virtual Display Driver installed.")
			}
		} else {
			fmt.Fprintf(os.Stderr, "deskpeer-service: warning: virtual display driver bundle unavailable: %v\n", dirErr)
		}
	}
	return nil
}

func setupUninstall() error {
	deleteFirewallRule("DeskPeer")
	deleteFirewallRule("DeskPeer Agent")

	if err := uninstallService(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		fmt.Fprintf(os.Stderr, "deskpeer-service: warning: uninstall service: %v\n", err)
	}
	if vdd.SupportsHostOS() && vdd.IsDriverInstalled() {
		if err := vddsetup.UninstallDriver(); err != nil {
			fmt.Fprintf(os.Stderr, "deskpeer-service: warning: uninstall virtual display driver: %v\n", err)
		}
	}
	return nil
}

func configureFirewallRule(name, program string) {
	deleteFirewallRule(name)
	runHiddenNetsh(
		"advfirewall", "firewall", "add", "rule",
		"name="+name,
		"dir=in",
		"action=allow",
		"program="+program,
		"enable=yes",
		"profile=any",
	)
}

func deleteFirewallRule(name string) {
	runHiddenNetsh("advfirewall", "firewall", "delete", "rule", "name="+name)
}

func runHiddenNetsh(args ...string) {
	cmd := exec.Command("netsh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	_ = cmd.Run()
}
