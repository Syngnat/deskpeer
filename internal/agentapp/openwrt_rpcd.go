package agentapp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcfg"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/wol"
)

const (
	defaultOpenWrtConfigDir  = "/etc/deskpeer"
	defaultOpenWrtLogFile    = "/tmp/deskpeer-wol.log"
	defaultOpenWrtStatusFile = "/tmp/deskpeer-wol.state"
	defaultOpenWrtInitScript = "/etc/init.d/deskpeer-wol"
)

type agentRuntimeStatus struct {
	PID         int    `json:"pid"`
	Online      bool   `json:"online"`
	AuthExpired bool   `json:"auth_expired,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	DeviceID    string `json:"device_id,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
}

type rpcdEnv struct {
	configDir  string
	logFile    string
	statusFile string
	initScript string
	rcDir      string
	wakeFn     func(wol.WakeOptions) (wol.WakeResult, error)
	runInitFn  func(action string) error
	isProcUpFn func() (bool, int)
	loginFn    func(args []string, configPath string, stdin io.Reader, stdout, stderr io.Writer) error
}

func defaultRPCDEnv() rpcdEnv {
	cfgDir := strings.TrimSpace(os.Getenv("DESKPEER_OPENWRT_CONFIG_DIR"))
	if cfgDir == "" {
		cfgDir = defaultOpenWrtConfigDir
	}
	logFile := strings.TrimSpace(os.Getenv("DESKPEER_OPENWRT_LOG_FILE"))
	if logFile == "" {
		logFile = defaultOpenWrtLogFile
	}
	statusFile := strings.TrimSpace(os.Getenv("DESKPEER_OPENWRT_STATUS_FILE"))
	if statusFile == "" {
		statusFile = defaultOpenWrtStatusFile
	}
	initScript := strings.TrimSpace(os.Getenv("DESKPEER_OPENWRT_INIT_SCRIPT"))
	if initScript == "" {
		initScript = defaultOpenWrtInitScript
	}
	rcDir := strings.TrimSpace(os.Getenv("DESKPEER_OPENWRT_RC_DIR"))
	if rcDir == "" {
		rcDir = "/etc/rc.d"
	}
	return rpcdEnv{
		configDir:  cfgDir,
		logFile:    logFile,
		statusFile: statusFile,
		initScript: initScript,
		rcDir:      rcDir,
		wakeFn:     wol.WakeWithOptions,
		loginFn:    runLoginCommand,
	}
}

func (e rpcdEnv) configPath() string   { return filepath.Join(e.configDir, "agent.json") }
func (e rpcdEnv) sessionPath() string  { return filepath.Join(e.configDir, "session.json") }
func (e rpcdEnv) identityPath() string { return filepath.Join(e.configDir, "identity.json") }

// runRPCDCommand implements OpenWrt rpcd executable plugin protocol:
//   deskpeer-agent rpcd list
//   deskpeer-agent rpcd call <method>  (reads JSON params from stdin, writes JSON to stdout)
func runRPCDCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	return runRPCDCommandWithEnv(defaultRPCDEnv(), args, stdin, stdout)
}

func runRPCDCommandWithEnv(env rpcdEnv, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: deskpeer-agent rpcd <list|call> [method]")
	}
	switch args[0] {
	case "list":
		schema := map[string]any{
			"status":     map[string]any{},
			"logs":       map[string]any{"lines": 100},
			"interfaces": map[string]any{},
			"save_config": map[string]any{
				"url":           "",
				"device_name":   "",
				"wol_interface": "",
				"restart":       true,
			},
			"login": map[string]any{
				"url":           "",
				"email":         "",
				"password":      "",
				"device_name":   "",
				"wol_interface": "",
			},
			"logout": map[string]any{},
			"service": map[string]any{
				"action": "",
			},
			"test_wake": map[string]any{
				"mac":   "",
				"iface": "",
			},
		}
		return json.NewEncoder(stdout).Encode(schema)
	case "call":
		if len(args) < 2 {
			return errors.New("rpcd call requires method name")
		}
		rawParams, _ := io.ReadAll(io.LimitReader(stdin, 64<<10))
		resp := env.dispatch(args[1], rawParams)
		return json.NewEncoder(stdout).Encode(resp)
	default:
		return fmt.Errorf("unknown rpcd action %q", args[0])
	}
}

func (e rpcdEnv) dispatch(method string, rawParams []byte) map[string]any {
	switch method {
	case "status":
		return e.handleStatus()
	case "logs":
		return e.handleLogs(rawParams)
	case "interfaces":
		return e.handleInterfaces()
	case "save_config":
		return e.handleSaveConfig(rawParams)
	case "login":
		return e.handleLogin(rawParams)
	case "logout":
		return e.handleLogout()
	case "service":
		return e.handleService(rawParams)
	case "test_wake":
		return e.handleTestWake(rawParams)
	default:
		return map[string]any{"ok": false, "error": "unknown method: " + method}
	}
}

func (e rpcdEnv) loadConfigFile() agentcfg.Config {
	var cfg agentcfg.Config
	if data, err := os.ReadFile(e.configPath()); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	return cfg
}

func (e rpcdEnv) saveConfigFile(cfg agentcfg.Config) error {
	if err := os.MkdirAll(e.configDir, 0o700); err != nil {
		return err
	}
	cfg.WoLRelay = true
	if isOfficialOrLegacyDefaultURL(cfg.URL) {
		cfg.URL = ""
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(e.configPath(), append(data, '\n'), 0o600)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".deskpeer-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func isOfficialOrLegacyDefaultURL(raw string) bool {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	return u == "" || strings.EqualFold(u, defaultServerURL) || isLegacyDefaultServerURL(u)
}

func writeAgentRuntimeStatus(online bool, deviceID string) {
	writeAgentRuntimeStatusState(agentRuntimeStatus{
		PID:       os.Getpid(),
		Online:    online,
		DeviceID:  deviceID,
		UpdatedAt: time.Now().Unix(),
	})
}

func writeAgentRuntimeAuthExpired(deviceID string, err error) {
	msg := ""
	if err != nil {
		msg = redactDefaultSignalURLs(strings.TrimSpace(err.Error()))
	}
	writeAgentRuntimeStatusState(agentRuntimeStatus{
		PID:         os.Getpid(),
		Online:      false,
		AuthExpired: true,
		LastError:   msg,
		DeviceID:    deviceID,
		UpdatedAt:   time.Now().Unix(),
	})
}

func writeAgentRuntimeStatusState(st agentRuntimeStatus) {
	path := strings.TrimSpace(os.Getenv("DESKPEER_STATUS_FILE"))
	if path == "" {
		return
	}
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = writeFileAtomic(path, append(data, '\n'), 0o644)
}

func (e rpcdEnv) detectRunning() (bool, int) {
	if e.isProcUpFn != nil {
		return e.isProcUpFn()
	}
	return detectRunningWoLAgentProcess()
}

func detectRunningWoLAgentProcess() (bool, int) {
	selfPID := os.Getpid()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, 0
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		var pid int
		if _, err := fmt.Sscanf(entry.Name(), "%d", &pid); err != nil || pid <= 0 || pid == selfPID {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		cmd := strings.ReplaceAll(string(raw), "\x00", " ")
		if strings.Contains(cmd, "deskpeer-agent") && !strings.Contains(cmd, " rpcd") && strings.Contains(cmd, "--wol-relay") {
			return true, pid
		}
	}
	return false, 0
}

func (e rpcdEnv) detectEnabled() bool {
	matches, err := filepath.Glob(filepath.Join(e.rcDir, "S*deskpeer-wol"))
	return err == nil && len(matches) > 0
}

func (e rpcdEnv) readRuntimeStatus(running bool, pid int) (st agentRuntimeStatus, ok bool) {
	if strings.TrimSpace(e.statusFile) == "" {
		return agentRuntimeStatus{}, false
	}
	raw, err := os.ReadFile(e.statusFile)
	if err != nil {
		return agentRuntimeStatus{}, false
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return agentRuntimeStatus{}, false
	}
	if !running {
		st.Online = false
		return st, st.AuthExpired
	}
	if pid > 0 && st.PID > 0 && st.PID != pid {
		if st.AuthExpired {
			st.Online = false
			return st, true
		}
		return agentRuntimeStatus{}, false
	}
	return st, true
}

func (e rpcdEnv) parseOnlineStateFromLog(running bool) (online bool, authExpired bool, lastEvent string) {
	lines := tailFileLines(e.logFile, 300)
	if len(lines) == 0 {
		return false, false, ""
	}
	lastEvent = lines[len(lines)-1]
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if strings.Contains(line, `msg="agent online"`) {
			return running, false, line
		}
		if strings.Contains(line, `agent authentication permanently expired`) ||
			strings.Contains(line, `wol relay authentication permanently expired`) ||
			strings.Contains(line, `invalid_refresh_token`) ||
			strings.Contains(line, `agent session permanently unauthorized`) {
			return false, true, line
		}
		if strings.Contains(line, `msg="signal disconnected`) ||
			strings.Contains(line, `msg="signal connection rejected`) ||
			strings.Contains(line, `msg="connect signal failed"`) ||
			strings.Contains(line, `msg="register signal connection failed"`) ||
			strings.Contains(line, `msg="restore session failed"`) ||
			strings.Contains(line, `msg="token refresh failed"`) ||
			strings.Contains(line, `msg="authentication failed"`) ||
			strings.Contains(line, `msg="starting agent"`) ||
			strings.Contains(line, `msg="shutdown signal received`) ||
			strings.Contains(line, `msg="agent exited"`) {
			return false, false, line
		}
	}
	return false, false, lastEvent
}

func (e rpcdEnv) handleStatus() map[string]any {
	cfg := e.loadConfigFile()
	running, pid := e.detectRunning()
	enabled := e.detectEnabled()
	online, authExpired, lastLog := e.parseOnlineStateFromLog(running)
	lastErr := ""
	if st, ok := e.readRuntimeStatus(running, pid); ok {
		online = st.Online
		if st.AuthExpired {
			authExpired = true
			online = false
		}
		if strings.TrimSpace(st.LastError) != "" {
			lastErr = st.LastError
		}
	}

	loggedIn := false
	if sess, err := sessionstore.LoadSession(e.sessionPath()); err == nil && strings.TrimSpace(sess.RefreshToken) != "" {
		loggedIn = true
	}
	if !loggedIn {
		authExpired = false
	}
	deviceID := ""
	if id, err := identity.Load(e.identityPath()); err == nil {
		deviceID = id.DeviceID
	}
	customURL := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	if customURL == "" || strings.EqualFold(customURL, defaultServerURL) || isLegacyDefaultServerURL(customURL) {
		customURL = ""
	}
	devName := strings.TrimSpace(cfg.DeviceName)
	if devName == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			devName = strings.TrimSpace(h)
		} else {
			devName = "iStoreOS"
		}
	}

	return map[string]any{
		"ok":               true,
		"running":          running,
		"pid":              pid,
		"enabled":          enabled,
		"online":           online,
		"logged_in":        loggedIn,
		"auth_expired":     authExpired,
		"last_error":       redactDefaultSignalURLs(lastErr),
		"device_id":        deviceID,
		"device_name":      devName,
		"url":              customURL,
		"using_custom_url": customURL != "",
		"wol_interface":    cfg.WoLInterface,
		"last_log":         redactDefaultSignalURLs(lastLog),
	}
}

func (e rpcdEnv) handleLogs(rawParams []byte) map[string]any {
	var p struct {
		Lines int `json:"lines"`
	}
	_ = json.Unmarshal(rawParams, &p)
	if p.Lines <= 0 || p.Lines > 500 {
		p.Lines = 100
	}
	rawLines := tailFileLines(e.logFile, p.Lines)
	lines := make([]string, len(rawLines))
	for i, line := range rawLines {
		lines[i] = redactDefaultSignalURLs(line)
	}
	return map[string]any{
		"ok":    true,
		"lines": lines,
		"text":  strings.Join(lines, "\n"),
	}
}

var defaultSignalRedactors = buildDefaultSignalRedactors()

func buildDefaultSignalRedactors() []*regexp.Regexp {
	urls := make([]string, 0, len(legacyDefaultServerURLs)+1)
	urls = append(urls, defaultServerURL)
	urls = append(urls, legacyDefaultServerURLs...)
	hosts := map[string]struct{}{}
	var out []*regexp.Regexp
	for _, raw := range urls {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			continue
		}
		hostOnly := parsed.Hostname()
		if hostOnly == "" {
			hostOnly = parsed.Host
		}
		hosts[strings.ToLower(hostOnly)] = struct{}{}
		hosts[strings.ToLower(parsed.Host)] = struct{}{}
	}
	for h := range hosts {
		esc := regexp.QuoteMeta(h)
		out = append(out, regexp.MustCompile(`(?i)(?:https?|wss?)://`+esc+`(?::\d+)?`))
	}
	for h := range hosts {
		esc := regexp.QuoteMeta(h)
		out = append(out, regexp.MustCompile(`(?i)`+esc+`(?::\d+)?`))
	}
	return out
}

func redactDefaultSignalURLs(line string) string {
	if line == "" {
		return line
	}
	out := line
	for _, re := range defaultSignalRedactors {
		out = re.ReplaceAllString(out, "<official>")
	}
	return out
}

func tailFileLines(path string, maxLines int) []string {
	f, err := os.Open(path)
	if err != nil {
		return []string{}
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > 128<<10 {
		_, _ = f.Seek(-128<<10, io.SeekEnd)
	}
	var out []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 16<<10), 256<<10)
	for scanner.Scan() {
		out = append(out, scanner.Text())
	}
	if len(out) > maxLines {
		out = out[len(out)-maxLines:]
	}
	return out
}

func (e rpcdEnv) handleInterfaces() map[string]any {
	ifaces, err := net.Interfaces()
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	type ifaceItem struct {
		Name string `json:"name"`
		IPv4 string `json:"ipv4,omitempty"`
		MAC  string `json:"mac,omitempty"`
		Up   bool   `json:"up"`
	}
	items := make([]ifaceItem, 0, len(ifaces))
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		var ipStr string
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok {
					if ip4 := ipNet.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
						ipStr = ip4.String()
						break
					}
				}
			}
		}
		items = append(items, ifaceItem{
			Name: iface.Name,
			IPv4: ipStr,
			MAC:  strings.ToUpper(iface.HardwareAddr.String()),
			Up:   iface.Flags&net.FlagUp != 0,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		// Float br-lan to top for OpenWrt/iStoreOS ergonomics.
		if items[i].Name == "br-lan" && items[j].Name != "br-lan" {
			return true
		}
		if items[j].Name == "br-lan" && items[i].Name != "br-lan" {
			return false
		}
		if items[i].Up != items[j].Up {
			return items[i].Up
		}
		return items[i].Name < items[j].Name
	})
	return map[string]any{
		"ok":         true,
		"interfaces": items,
	}
}

func (e rpcdEnv) handleSaveConfig(rawParams []byte) map[string]any {
	var p struct {
		URL          string `json:"url"`
		DeviceName   string `json:"device_name"`
		WoLInterface string `json:"wol_interface"`
		Restart      *bool  `json:"restart"`
	}
	if err := json.Unmarshal(rawParams, &p); err != nil {
		return map[string]any{"ok": false, "error": "invalid JSON parameters"}
	}
	cfg := e.loadConfigFile()
	cfg.URL = strings.TrimSpace(p.URL)
	if name := strings.TrimSpace(p.DeviceName); name != "" {
		cfg.DeviceName = name
	}
	cfg.WoLInterface = strings.TrimSpace(p.WoLInterface)
	cfg.WoLRelay = true
	if err := e.saveConfigFile(cfg); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	restarted := false
	shouldRestart := p.Restart == nil || *p.Restart
	if shouldRestart {
		if running, _ := e.detectRunning(); running {
			if err := e.runInitAction("restart"); err != nil {
				return map[string]any{"ok": false, "error": "saved config, but service restart failed: " + err.Error()}
			}
			restarted = true
		} else if sess, err := sessionstore.LoadSession(e.sessionPath()); err == nil && strings.TrimSpace(sess.RefreshToken) != "" {
			if err := e.runInitAction("start"); err != nil {
				return map[string]any{"ok": false, "error": "saved config, but service start failed: " + err.Error()}
			}
			restarted = true
		}
	}
	return map[string]any{"ok": true, "restarted": restarted}
}

func (e rpcdEnv) handleLogin(rawParams []byte) map[string]any {
	var p struct {
		URL          string `json:"url"`
		Email        string `json:"email"`
		Password     string `json:"password"`
		DeviceName   string `json:"device_name"`
		WoLInterface string `json:"wol_interface"`
	}
	if err := json.Unmarshal(rawParams, &p); err != nil {
		return map[string]any{"ok": false, "error": "invalid JSON parameters"}
	}
	email := strings.TrimSpace(p.Email)
	if email == "" || p.Password == "" {
		return map[string]any{"ok": false, "error": "email and password are required"}
	}
	if err := os.MkdirAll(e.configDir, 0o700); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}

	devName := strings.TrimSpace(p.DeviceName)
	if devName == "" {
		devName = strings.TrimSpace(e.loadConfigFile().DeviceName)
	}
	if devName == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			devName = strings.TrimSpace(h)
		} else {
			devName = "iStoreOS"
		}
	}
	iface := strings.TrimSpace(p.WoLInterface)

	// Configure environment for runLoginCommand and restore afterwards.
	restoreEnv := setScopedEnv(map[string]string{
		"HOME":                   e.configDir,
		"XDG_CONFIG_HOME":        e.configDir,
		"DESKPEER_URL":           strings.TrimSpace(p.URL),
		"DESKPEER_SESSION_PATH":  e.sessionPath(),
		"DESKPEER_IDENTITY_PATH": e.identityPath(),
		"DESKPEER_WOL_RELAY":     "1",
		"DESKPEER_WOL_IFACE":     iface,
		"DESKPEER_DEVICE_NAME":   devName,
	})
	defer restoreEnv()

	loginArgs := []string{"--email", email, "--password-stdin", "--device-name", devName, "--write-config", e.configPath()}
	if u := strings.TrimSpace(p.URL); u != "" {
		loginArgs = append(loginArgs, "--url", u)
	}
	loginFn := e.loginFn
	if loginFn == nil {
		loginFn = runLoginCommand
	}
	var outBuf strings.Builder
	var errBuf strings.Builder
	if err := loginFn(loginArgs, e.configPath(), strings.NewReader(p.Password+"\n"), &outBuf, &errBuf); err != nil {
		return map[string]any{"ok": false, "error": redactDefaultSignalURLs(err.Error())}
	}

	// Ensure explicit empty iface clears previous value if user selected auto.
	cfg := e.loadConfigFile()
	cfg.WoLRelay = true
	cfg.WoLInterface = iface
	if u := strings.TrimSpace(p.URL); !isOfficialOrLegacyDefaultURL(u) {
		cfg.URL = u
	} else {
		cfg.URL = ""
	}
	if err := e.saveConfigFile(cfg); err != nil {
		return map[string]any{"ok": false, "error": "signed in, but failed to save config: " + err.Error()}
	}
	if strings.TrimSpace(e.statusFile) != "" {
		_ = os.Remove(e.statusFile)
	}

	_ = e.runInitAction("enable")
	if err := e.runInitAction("restart"); err != nil {
		if startErr := e.runInitAction("start"); startErr != nil {
			return map[string]any{"ok": false, "error": "signed in, but failed to start service: " + startErr.Error()}
		}
	}
	return map[string]any{
		"ok":          true,
		"device_name": devName,
	}
}

func (e rpcdEnv) handleLogout() map[string]any {
	_ = e.runInitAction("stop")
	_ = os.Remove(e.sessionPath())
	if strings.TrimSpace(e.statusFile) != "" {
		_ = os.Remove(e.statusFile)
	}
	return map[string]any{"ok": true}
}

func (e rpcdEnv) handleService(rawParams []byte) map[string]any {
	var p struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(rawParams, &p); err != nil {
		return map[string]any{"ok": false, "error": "invalid JSON parameters"}
	}
	action := strings.ToLower(strings.TrimSpace(p.Action))
	switch action {
	case "start", "stop", "restart", "enable", "disable":
	default:
		return map[string]any{"ok": false, "error": "unsupported service action"}
	}
	if err := e.runInitAction(action); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	return map[string]any{"ok": true, "action": action}
}

func (e rpcdEnv) runInitAction(action string) error {
	if e.runInitFn != nil {
		return e.runInitFn(action)
	}
	if _, err := os.Stat(e.initScript); err != nil {
		return fmt.Errorf("init script %s not found", e.initScript)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.initScript, action)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s: %s", err, msg)
		}
		return err
	}
	return nil
}

func (e rpcdEnv) handleTestWake(rawParams []byte) map[string]any {
	var p struct {
		MAC   string  `json:"mac"`
		Iface *string `json:"iface"`
	}
	if err := json.Unmarshal(rawParams, &p); err != nil {
		return map[string]any{"ok": false, "error": "invalid JSON parameters"}
	}
	var iface string
	if p.Iface != nil {
		iface = strings.TrimSpace(*p.Iface)
	} else {
		iface = strings.TrimSpace(e.loadConfigFile().WoLInterface)
	}
	wakeFn := e.wakeFn
	if wakeFn == nil {
		wakeFn = wol.WakeWithOptions
	}
	res, err := wakeFn(wol.WakeOptions{
		MACAddress: p.MAC,
		Interface:  iface,
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	return map[string]any{
		"ok":         true,
		"mac":        res.MACAddress,
		"method":     res.Method,
		"sent_udp":   res.SentUDP,
		"sent_l2":    res.SentL2,
		"iface":      iface,
		"interfaces": res.Interfaces,
		"targets":    res.Targets,
		"warnings":   res.Warnings,
	}
}

func setScopedEnv(values map[string]string) func() {
	type prev struct {
		val string
		ok  bool
	}
	saved := make(map[string]prev, len(values))
	for k, v := range values {
		old, ok := os.LookupEnv(k)
		saved[k] = prev{val: old, ok: ok}
		_ = os.Setenv(k, v)
	}
	return func() {
		for k, p := range saved {
			if p.ok {
				_ = os.Setenv(k, p.val)
			} else {
				_ = os.Unsetenv(k)
			}
		}
	}
}
