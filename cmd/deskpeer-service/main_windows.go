//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"syngnat.top/deskpeer/internal/agentcfg"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/winlock"
)

const serviceName = "DeskPeerService"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: deskpeer-service check|install|uninstall|stop|status|run|setup-install|setup-uninstall|vdd-install|vdd-uninstall|vdd-status [--agent <path> --config <path>]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "install":
		err = installService(os.Args[2:])
	case "uninstall":
		err = uninstallService()
	case "setup-install":
		err = setupInstall(os.Args[2:])
	case "setup-uninstall":
		err = setupUninstall()
	case "stop":
		err = stopService()
	case "status":
		err = serviceStatus()
	case "check":
		err = checkService(os.Args[2:])
	case "run":
		err = runService(os.Args[2:])
	case "vdd-install":
		err = installVDD(os.Args[2:])
	case "vdd-uninstall":
		err = uninstallVDD()
	case "vdd-status":
		err = statusVDD()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "deskpeer-service:", err)
		os.Exit(1)
	}
}

func checkService(args []string) error {
	cfg, err := parseServiceArgs(args)
	if err != nil {
		return err
	}
	var applyErr error
	if winlock.IsRunningAsSystem() {
		applyErr = agentcfg.ApplySystemSafe(cfg.ConfigPath)
	} else {
		applyErr = agentcfg.Apply(cfg.ConfigPath)
	}
	if applyErr != nil {
		return applyErr
	}
	command, err := buildAgentCommand(cfg)
	if err != nil {
		return err
	}
	credentials := strings.TrimSpace(os.Getenv("DESKPEER_CREDENTIALS_FILE"))
	if credentials != "" {
		if _, err := os.Stat(credentials); err != nil {
			return fmt.Errorf("credentials file: %w", err)
		}
	}
	logFile := strings.TrimSpace(os.Getenv("DESKPEER_LOG_FILE"))
	fmt.Printf("check OK\nAgent: %s\nConfig: %s\nCredentials: %s\nLog: %s\nCommand: %s\n", cfg.AgentPath, cfg.ConfigPath, credentials, logFile, command)
	return nil
}

func installService(args []string) error {
	cfg, err := parseServiceArgsAllowMissingConfig(args)
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	enableSoftwareSASGeneration()
	healSharedServiceDataDir(nil, cfg.OwnerSID)
	cfgDir := filepath.Dir(cfg.ConfigPath)
	if isReparsePoint(cfgDir) {
		return fmt.Errorf("refusing to use reparse point config directory: %s", cfgDir)
	}
	if mkErr := os.MkdirAll(cfgDir, 0o700); mkErr != nil {
		return fmt.Errorf("create config dir: %w", mkErr)
	}
	if isReparsePoint(cfgDir) {
		return fmt.Errorf("refusing to use reparse point config directory: %s", cfgDir)
	}
	if info, lstatErr := os.Lstat(cfg.ConfigPath); lstatErr == nil {
		if info.IsDir() || info.Mode()&os.ModeSymlink != 0 || isReparsePoint(cfg.ConfigPath) {
			return fmt.Errorf("refusing to use unsafe config path: %s", cfg.ConfigPath)
		}
	} else if errors.Is(lstatErr, os.ErrNotExist) {
		if wrErr := os.WriteFile(cfg.ConfigPath, []byte("{}\n"), 0o600); wrErr != nil {
			return fmt.Errorf("create placeholder config: %w", wrErr)
		}
		healSharedServiceDataDir(nil, cfg.OwnerSID)
	} else {
		return fmt.Errorf("stat config path: %w", lstatErr)
	}
	cfg, err = parseServiceArgs(args)
	if err != nil {
		return err
	}

	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager (run as administrator): %w", err)
	}
	defer manager.Disconnect()

	if existing, openErr := manager.OpenService(serviceName); openErr == nil {
		stopExistingService(existing, 10*time.Second)
		_ = existing.Delete()
		_ = existing.Close()
		deleteDeadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deleteDeadline) {
			probe, pErr := manager.OpenService(serviceName)
			if pErr != nil {
				if errors.Is(pErr, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
					break
				}
				break
			}
			_ = probe.Close()
			time.Sleep(250 * time.Millisecond)
		}
	}

	ownerSID := strings.TrimSpace(cfg.OwnerSID)
	if ownerSID == "" {
		ownerSID = activeConsoleUserSID(windows.WTSGetActiveConsoleSessionId())
	}
	runArgs := []string{"run", "--agent", cfg.AgentPath, "--config", cfg.ConfigPath}
	if ownerSID != "" && isValidSIDString(ownerSID) {
		runArgs = append(runArgs, "--owner-sid", ownerSID)
	}
	service, err := manager.CreateService(serviceName, executable, mgr.Config{
		DisplayName: "DeskPeer Agent Service",
		Description: "Launches the DeskPeer Agent in the active user session with lock screen and UAC support.",
		StartType:   mgr.StartAutomatic,
	}, runArgs...)
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer service.Close()
	_ = ensureServiceRecoveryActions(service)
	if err := service.Start(); err != nil {
		return fmt.Errorf("start service: %w", err)
	}
	fmt.Printf("DeskPeer service installed and started.\nAgent: %s\nConfig: %s\n", cfg.AgentPath, cfg.ConfigPath)
	return nil
}

func enableSoftwareSASGeneration() {
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	_ = key.SetDWordValue("SoftwareSASGeneration", 3)
}

func ensureSharedServiceDataDir(ownerSID string) {
	healSharedServiceDataDir(nil, ownerSID)
}

func stopExistingService(service *mgr.Service, timeout time.Duration) {
	if service == nil {
		return
	}
	_, _ = service.Control(svc.Stop)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		status, err := service.Query()
		if err == nil && status.State == svc.Stopped {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func stopService() error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager (run as administrator): %w", err)
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return fmt.Errorf("open service: %w", err)
	}
	defer service.Close()
	stopExistingService(service, 15*time.Second)
	status, qErr := service.Query()
	if qErr == nil && status.State != svc.Stopped {
		return fmt.Errorf("DeskPeer service did not stop within timeout (state=%v)", status.State)
	}
	fmt.Println("DeskPeer service stopped.")
	return nil
}

func uninstallService() error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager (run as administrator): %w", err)
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("open service: %w", err)
	}
	defer service.Close()
	stopExistingService(service, 15*time.Second)
	if err := service.Delete(); err != nil {
		return fmt.Errorf("delete service: %w", err)
	}
	fmt.Println("DeskPeer service removed.")
	return nil
}

func serviceStatus() error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager: %w", err)
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("open service: %w", err)
	}
	defer service.Close()
	status, err := service.Query()
	if err != nil {
		return fmt.Errorf("query service: %w", err)
	}
	fmt.Printf("state=%v pid=%d\n", status.State, status.ProcessId)
	return nil
}

func runService(args []string) error {
	exePath, _ := os.Executable()
	rawCfg, _ := parseServiceArgsRaw(args)
	cfg, migrated, err := parseServiceArgsWithLegacyFallback(args, exePath)
	if err != nil {
		return err
	}
	enableSoftwareSASGeneration()
	logger := newServiceLogger()
	ownerSID := strings.TrimSpace(cfg.OwnerSID)
	if ownerSID == "" {
		ownerSID = activeConsoleUserSID(windows.WTSGetActiveConsoleSessionId())
	}
	healSharedServiceDataDir(logger, resolveServiceDataOwnerSID(cfg.OwnerSID, ownerSID))
	retiredLegacy := ""
	if migrated {
		retiredLegacy = rawCfg.AgentPath
	}
	return svc.Run(serviceName, &serviceHandler{
		config:            cfg,
		log:               logger,
		migratedAgentPath: migrated,
		retiredLegacyExe:  retiredLegacy,
	})
}

func migrateServiceAgentPathInSCM(logger *slog.Logger, cfg serviceConfig, retiredLegacyExe string) {
	svcExe := resolveInstalledServiceExePath()
	if strings.TrimSpace(svcExe) == "" {
		return
	}
	cmdLine := fmt.Sprintf(`"%s" run --agent "%s" --config "%s"`, svcExe, cfg.AgentPath, cfg.ConfigPath)
	if ownerSID := strings.TrimSpace(cfg.OwnerSID); ownerSID != "" && isValidSIDString(ownerSID) {
		cmdLine += fmt.Sprintf(` --owner-sid "%s"`, ownerSID)
	}
	manager, err := mgr.Connect()
	if err != nil {
		if logger != nil {
			logger.Warn("connect SCM for agent path migration failed", "err", err)
		}
		return
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(serviceName)
	if err != nil {
		if logger != nil {
			logger.Warn("open service for agent path migration failed", "err", err)
		}
		return
	}
	defer service.Close()
	if curCfg, cerr := service.Config(); cerr == nil && strings.EqualFold(strings.TrimSpace(curCfg.BinaryPathName), cmdLine) {
		if retiredLegacyExe != "" {
			_ = os.Remove(retiredLegacyExe)
		}
		return
	}
	binPtr, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		return
	}
	if err := windows.ChangeServiceConfig(
		service.Handle,
		windows.SERVICE_NO_CHANGE,
		windows.SERVICE_NO_CHANGE,
		windows.SERVICE_NO_CHANGE,
		binPtr,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
	); err != nil {
		if logger != nil {
			logger.Warn("ChangeServiceConfig to unified DeskPeer.exe failed", "err", err)
		}
		return
	}
	if logger != nil {
		logger.Info("updated SCM BinaryPathName to unified DeskPeer.exe", "binary_path", cmdLine)
	}
	if retiredLegacyExe != "" && !strings.EqualFold(filepath.Clean(retiredLegacyExe), filepath.Clean(cfg.AgentPath)) {
		_ = os.Remove(retiredLegacyExe)
	}
}

type serviceHandler struct {
	config            serviceConfig
	log               *slog.Logger
	migratedAgentPath bool
	retiredLegacyExe  string
}

func ensureServiceRecoveryActions(service *mgr.Service) error {
	actions := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 1 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 2 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
	}
	if err := service.SetRecoveryActions(actions, 60); err != nil {
		return err
	}
	if err := service.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	return nil
}

func configureAndVerifyServiceRecovery(logger *slog.Logger) bool {
	manager, err := mgr.Connect()
	if err != nil {
		if logger != nil {
			logger.Warn("connect SCM for recovery actions failed", "err", err)
		}
		return false
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(serviceName)
	if err != nil {
		if logger != nil {
			logger.Warn("open service for recovery actions failed", "err", err)
		}
		return false
	}
	defer service.Close()
	if err := ensureServiceRecoveryActions(service); err != nil {
		if logger != nil {
			logger.Warn("configure service recovery actions failed", "err", err)
		}
		return false
	}
	nonCrash, err := service.RecoveryActionsOnNonCrashFailures()
	if err != nil || !nonCrash {
		return false
	}
	actions, err := service.RecoveryActions()
	if err != nil {
		return false
	}
	for _, a := range actions {
		if a.Type == mgr.ServiceRestart {
			return true
		}
	}
	return false
}

func resolveInstalledServiceExePath() string {
	if cfg, err := winlock.QueryServiceBinaryConfig(); err == nil && strings.TrimSpace(cfg.ServiceExe) != "" {
		return strings.TrimSpace(cfg.ServiceExe)
	}
	if exe, err := os.Executable(); err == nil {
		return strings.TrimSpace(exe)
	}
	return ""
}

func isServiceHostSessionActive(configPath string) bool {
	if strings.TrimSpace(configPath) == "" {
		return false
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}
	var cfg agentcfg.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false
	}
	safe := agentcfg.SanitizeSystemConfig(cfg)
	statePath := strings.TrimSpace(safe.Env["DESKPEER_HOST_SESSION_PATH"])
	if statePath == "" {
		return false
	}
	active := false
	_ = winlock.WithActiveConsoleUserFS(func() error {
		if err := winlock.RejectReparsePointPath(statePath); err != nil {
			return err
		}
		state, loadErr := hostsession.LoadState(statePath)
		if loadErr != nil {
			return loadErr
		}
		active = state.Live(time.Now())
		return nil
	})
	return active
}

func (h *serviceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	pipeFinished := make(chan struct{})
	selfRestartCh := make(chan struct{}, 1)
	recoveryReady := configureAndVerifyServiceRecovery(h.log)
	serviceExePath := resolveInstalledServiceExePath()
	go func() {
		defer close(pipeFinished)
		runServiceControlPipeServer(ctx, h.config, h.log)
	}()
	go func() {
		var healedSessionID uint32
		var healedUserSID string
		runner := &sessionRunner{
			source:      windowsSessionSource{},
			launcher:    windowsLauncher{config: h.config},
			log:         h.log,
			configPath:  h.config.ConfigPath,
			agentPath:   h.config.AgentPath,
			servicePath: serviceExePath,
			canSelfRestart: func() bool {
				return recoveryReady
			},
			isHostSessionActive: func() bool {
				return isServiceHostSessionActive(h.config.ConfigPath)
			},
			onSelfBinaryChanged: func() {
				select {
				case selfRestartCh <- struct{}{}:
				default:
				}
			},
			onActiveSession: func(sid uint32) {
				targetSID := strings.TrimSpace(h.config.OwnerSID)
				if targetSID == "" {
					targetSID = activeConsoleUserSID(sid)
				}
				targetSID = resolveServiceDataOwnerSID(h.config.OwnerSID, targetSID)
				if sid == healedSessionID && targetSID == healedUserSID {
					return
				}
				healedSessionID = sid
				healedUserSID = targetSID
				healSharedServiceDataDir(h.log, targetSID)
			},
			onSessionChanged: func() {
				targetSID := strings.TrimSpace(h.config.OwnerSID)
				if targetSID == "" {
					targetSID = healedUserSID
				}
				if targetSID == "" {
					targetSID = activeConsoleUserSID(windows.WTSGetActiveConsoleSessionId())
				}
				targetSID = resolveServiceDataOwnerSID(h.config.OwnerSID, targetSID)
				healSharedServiceDataDir(h.log, targetSID)
			},
		}
		runner.Run(ctx)
		close(finished)
	}()
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	if h.migratedAgentPath {
		go migrateServiceAgentPathInSCM(h.log, h.config, h.retiredLegacyExe)
	}
	stopAndWait := func() {
		changes <- svc.Status{State: svc.StopPending}
		cancel()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			if h.log != nil {
				h.log.Warn("session runner did not stop before service deadline")
			}
		}
		select {
		case <-pipeFinished:
		case <-time.After(1 * time.Second):
		}
	}
	for {
		select {
		case <-selfRestartCh:
			stopAndWait()
			// Returning a non-zero service-specific exit code with
			// RecoveryActionsOnNonCrashFailures=true makes Windows SCM
			// automatically restart DeskPeerService using the updated binary.
			return true, 1
		case request, ok := <-requests:
			if !ok {
				cancel()
				return false, 0
			}
			switch request.Cmd {
			case svc.Interrogate:
				changes <- request.CurrentStatus
			case svc.Stop, svc.Shutdown:
				if h.log != nil {
					h.log.Info("service stopping", "cmd", request.Cmd)
				}
				stopAndWait()
				if h.log != nil {
					h.log.Info("service stopped", "cmd", request.Cmd)
				}
				return false, 0
			}
		}
	}
}

func applyServiceDACL(path string) error {
	return applySDDLToPath(path, buildPrivateServiceLogSDDL())
}

func isReparsePoint(path string) bool {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return true
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func newServiceLogger() *slog.Logger {
	fallback := slog.New(slog.NewTextHandler(os.Stderr, nil))
	programData := strings.TrimSpace(os.Getenv("ProgramData"))
	if programData == "" {
		return fallback
	}
	dir := filepath.Join(programData, "DeskPeer")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fallback
	}
	if isReparsePoint(dir) {
		return fallback
	}
	logPath := filepath.Join(dir, "service.log")
	if info, err := os.Lstat(logPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || isReparsePoint(logPath) {
			return fallback
		}
	} else if !os.IsNotExist(err) {
		return fallback
	}
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fallback
	}
	_ = applyServiceDACL(logPath)
	return slog.New(slog.NewTextHandler(file, nil))
}
