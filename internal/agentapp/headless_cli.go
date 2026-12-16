package agentapp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcfg"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/unattended"
	"syngnat.top/deskpeer/internal/winlock"
	"syngnat.top/deskpeer/internal/wol"
)

func applyAgentConfigPath(configPath string, allowMissing bool) error {
	if strings.TrimSpace(configPath) == "" {
		return nil
	}
	var err error
	if winlock.IsRunningAsSystem() {
		err = agentcfg.ApplySystemSafe(configPath)
	} else {
		err = agentcfg.Apply(configPath)
	}
	if err != nil && allowMissing && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func intersectHeadlessPermissions(perms protocol.Permissions) protocol.Permissions {
	return protocol.Permissions{
		Clipboard: perms.Clipboard,
		Files:     perms.Files,
		Terminal:  perms.Terminal,
	}
}

// detectDisplayMode reports the active display backend ("windows", "darwin",
// "wayland", "x11", or "headless"). On Linux without DISPLAY or WAYLAND_DISPLAY,
// it automatically selects "headless" (CLI terminal + file transfer mode).
func detectDisplayMode() string {
	return detectDisplayModeFor(
		runtime.GOOS,
		os.Getenv("DESKPEER_HEADLESS"),
		os.Getenv("DISPLAY"),
		os.Getenv("WAYLAND_DISPLAY"),
	)
}

func detectDisplayModeFor(goos, headlessEnv, displayEnv, waylandEnv string) string {
	switch strings.ToLower(strings.TrimSpace(headlessEnv)) {
	case "1", "true", "yes", "on":
		return "headless"
	case "0", "false", "no", "off":
		if goos == "linux" {
			if strings.TrimSpace(waylandEnv) != "" {
				return "wayland"
			}
			return "x11"
		}
		return goos
	}
	if goos == "linux" {
		if strings.TrimSpace(waylandEnv) != "" {
			return "wayland"
		}
		if strings.TrimSpace(displayEnv) != "" {
			return "x11"
		}
		return "headless"
	}
	return goos
}

func isHeadlessAgentMode() bool {
	return detectDisplayMode() == "headless"
}

func formatDeviceCodeDigits(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if len(digits) != 9 {
		return strings.TrimSpace(raw)
	}
	return digits[0:3] + "-" + digits[3:6] + "-" + digits[6:9]
}

type agentStatusReport struct {
	ServerURL         string `json:"server_url"`
	Platform          string `json:"platform"`
	DisplayMode       string `json:"display_mode"`
	Headless          bool   `json:"headless"`
	DeviceID          string `json:"device_id,omitempty"`
	DeviceName        string `json:"device_name"`
	DeviceCode        string `json:"device_code,omitempty"`
	SessionSaved      bool   `json:"session_saved"`
	UnattendedEnabled bool   `json:"unattended_enabled"`
	AllowExternal     bool   `json:"allow_external"`
	AgentCLIEnabled   bool   `json:"agent_cli_enabled"`
	WoLRelay          bool   `json:"wol_relay"`
	WoLInterface      string `json:"wol_interface,omitempty"`
	DetectedMAC       string `json:"detected_mac,omitempty"`
}

func collectAgentStatus() agentStatusReport {
	mode := detectDisplayMode()
	wolOnly := isWoLRelayMode()
	rep := agentStatusReport{
		ServerURL:    resolveAgentServerURL(os.Getenv("DESKPEER_URL")),
		Platform:     runtime.GOOS,
		DisplayMode:  mode,
		Headless:     mode == "headless" || wolOnly,
		DeviceName:   deviceName(),
		WoLRelay:     wolOnly,
		WoLInterface: agentWoLInterface(),
	}
	if !wolOnly {
		rep.DetectedMAC = wol.DetectPrimaryMAC()
	}
	if id, err := identity.Load(identityPath()); err == nil {
		rep.DeviceID = id.DeviceID
	}
	if st, err := guestcode.Load(guestcode.Path()); err == nil {
		rep.DeviceCode = strings.TrimSpace(st.DeviceCode)
		if rep.DeviceID == "" {
			rep.DeviceID = strings.TrimSpace(st.TargetID)
		}
		if strings.TrimSpace(st.TargetName) != "" {
			rep.DeviceName = strings.TrimSpace(st.TargetName)
		}
	}
	if sess, err := sessionstore.LoadSession(sessionstore.DefaultPath()); err == nil && strings.TrimSpace(sess.RefreshToken) != "" {
		rep.SessionSaved = true
	}
	if st, err := unattended.Load(unattendedPath()); err == nil {
		rep.UnattendedEnabled = st.Enabled
		rep.AllowExternal = st.ExternalAllowed()
	}
	if p, err := agentcli.LoadPolicy(agentcli.EffectivePolicyPath()); err == nil {
		rep.AgentCLIEnabled = p.Enabled
	}
	return rep
}

func runStatusCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("usage: deskpeer-agent status [--json] [--config <path>]: %w", err)
	}
	rep := collectAgentStatus()
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	codeText := "(sign in with `deskpeer-agent login` to assign)"
	if rep.DeviceCode != "" {
		codeText = formatDeviceCodeDigits(rep.DeviceCode)
	}
	modeDesc := rep.DisplayMode
	if rep.WoLRelay {
		modeDesc = "wol-relay (Wake-on-LAN relay only)"
	} else if rep.Headless {
		modeDesc = "headless (CLI terminal + file transfer)"
	}
	fmt.Fprintf(out, "Server:       %s\n", rep.ServerURL)
	fmt.Fprintf(out, "Device Name:  %s\n", rep.DeviceName)
	if rep.DeviceID != "" {
		fmt.Fprintf(out, "Device ID:    %s\n", rep.DeviceID)
	}
	if !rep.WoLRelay {
		fmt.Fprintf(out, "Device Code:  %s\n", codeText)
	}
	fmt.Fprintf(out, "Session:      %s\n", boolLabel(rep.SessionSaved, "signed in (saved)", "not signed in"))
	if !rep.WoLRelay {
		fmt.Fprintf(out, "Unattended:   %s (allow_external=%t)\n", boolLabel(rep.UnattendedEnabled, "enabled", "disabled"), rep.AllowExternal)
		fmt.Fprintf(out, "Agent CLI:    %s\n", boolLabel(rep.AgentCLIEnabled, "enabled", "disabled"))
	}
	fmt.Fprintf(out, "Display Mode: %s\n", modeDesc)
	if rep.WoLInterface != "" {
		fmt.Fprintf(out, "WoL Iface:    %s\n", rep.WoLInterface)
	}
	if rep.DetectedMAC != "" {
		fmt.Fprintf(out, "Detected MAC: %s\n", rep.DetectedMAC)
	}
	return nil
}

func boolLabel(v bool, yes, no string) string {
	if v {
		return yes
	}
	return no
}

func runLoginCommand(args []string, configPath string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	serverURL := fs.String("url", "", "DeskPeer signal server URL")
	emailFlag := fs.String("email", "", "account email")
	passwordFlag := fs.String("password", "", "account password (prefer --password-stdin or prompt)")
	passwordStdin := fs.Bool("password-stdin", false, "read password from stdin")
	devName := fs.String("device-name", "", "device display name")
	writeCfg := fs.String("write-config", "", "optional agent.json path to save url and device_name (no password)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	resolvedURL := resolveAgentServerURL(*serverURL)
	if strings.TrimSpace(*serverURL) == "" {
		resolvedURL = resolveAgentServerURL(os.Getenv("DESKPEER_URL"))
	}
	email := strings.TrimSpace(*emailFlag)
	if email == "" {
		email = strings.TrimSpace(os.Getenv("DESKPEER_EMAIL"))
	}
	password := *passwordFlag
	if password == "" {
		password = os.Getenv("DESKPEER_PASSWORD")
	}

	reader := bufio.NewReader(stdin)
	if email == "" {
		fmt.Fprint(stderr, "Email: ")
		line, err := reader.ReadString('\n')
		if err != nil && len(line) == 0 {
			return fmt.Errorf("read email: %w", err)
		}
		email = strings.TrimSpace(line)
	}
	if email == "" {
		return errors.New("email is required")
	}
	if *passwordStdin {
		line, err := reader.ReadString('\n')
		if err != nil && len(line) == 0 {
			return fmt.Errorf("read password from stdin: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	} else if password == "" {
		fmt.Fprint(stderr, "Password: ")
		var err error
		password, err = readPasswordPrompt(stdin, reader, stderr)
		if err != nil {
			return fmt.Errorf("read password: %w", err)
		}
	}
	if password == "" {
		return errors.New("password is required")
	}
	if strings.TrimSpace(*devName) != "" {
		_ = os.Setenv("DESKPEER_DEVICE_NAME", strings.TrimSpace(*devName))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	c := client.New(resolvedURL)
	user, err := c.Login(ctx, email, password)
	if err != nil {
		return fmt.Errorf("login failed: %w", err)
	}
	access, refresh, expiresAt := c.Session()
	if refresh == "" {
		return errors.New("server did not return a refresh token")
	}
	saved := sessionstore.Session{RefreshToken: refresh}
	if access != "" && expiresAt.After(time.Now().Add(30*time.Second)) {
		saved.AccessToken = access
		saved.AccessExpiresAt = expiresAt.UTC()
	}
	if err := sessionstore.SaveSession(sessionstore.DefaultPath(), saved); err != nil {
		return fmt.Errorf("save protected session: %w", err)
	}

	id, _, err := identity.LoadOrRecover(identityPath())
	if err != nil {
		return fmt.Errorf("load identity: %w", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{client: c, identity: id, log: logger}
	deviceID, err := a.ensureDevice(ctx)
	if err != nil {
		return fmt.Errorf("enroll device: %w", err)
	}

	var deviceCode string
	if devices, listErr := c.ListDevices(ctx); listErr == nil {
		for _, d := range devices {
			if d.ID == deviceID && strings.TrimSpace(d.DeviceCode) != "" {
				deviceCode = strings.TrimSpace(d.DeviceCode)
				break
			}
		}
	}
	if deviceCode != "" && !isWoLRelayMode() {
		codePath := guestcode.Path()
		st, _ := guestcode.Load(codePath)
		st.DeviceCode = deviceCode
		st.TargetID = deviceID
		st.TargetName = deviceName()
		st.TargetPlatform = runtime.GOOS
		st.UpdatedAt = time.Now().UTC().Unix()
		_ = guestcode.Save(codePath, st)
	}

	cfgTarget := strings.TrimSpace(*writeCfg)
	if cfgTarget == "" {
		cfgTarget = strings.TrimSpace(configPath)
	}
	if cfgTarget != "" {
		if err := writeNonSecretAgentConfig(cfgTarget, resolvedURL, deviceName()); err != nil {
			return fmt.Errorf("write config %s: %w", cfgTarget, err)
		}
	}

	fmt.Fprintf(stdout, "Signed in as: %s\n", user.Email)
	if isOfficialOrLegacyDefaultURL(resolvedURL) {
		fmt.Fprintf(stdout, "Server:       official default\n")
	} else {
		fmt.Fprintf(stdout, "Server:       %s\n", resolvedURL)
	}
	fmt.Fprintf(stdout, "Device Name:  %s\n", deviceName())
	fmt.Fprintf(stdout, "Device ID:    %s\n", deviceID)
	if deviceCode != "" && !isWoLRelayMode() {
		fmt.Fprintf(stdout, "Device Code:  %s\n", formatDeviceCodeDigits(deviceCode))
	}
	if isWoLRelayMode() {
		fmt.Fprintf(stdout, "Mode:         wol-relay\n")
		if iface := agentWoLInterface(); iface != "" {
			fmt.Fprintf(stdout, "WoL Iface:    %s\n", iface)
		}
	} else {
		fmt.Fprintf(stdout, "Display Mode: %s\n", detectDisplayMode())
	}
	if cfgTarget != "" {
		fmt.Fprintf(stdout, "Config saved: %s\n", cfgTarget)
	}
	return nil
}

func writeNonSecretAgentConfig(path, serverURL, devName string) error {
	persistedURL := strings.TrimSpace(serverURL)
	if isOfficialOrLegacyDefaultURL(persistedURL) {
		persistedURL = ""
	}
	cfg := agentcfg.Config{
		URL:          persistedURL,
		DeviceName:   strings.TrimSpace(devName),
		WoLRelay:     isWoLRelayMode(),
		WoLInterface: agentWoLInterface(),
	}
	if existing, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(existing, &cfg)
		cfg.URL = persistedURL
		if strings.TrimSpace(devName) != "" {
			cfg.DeviceName = strings.TrimSpace(devName)
		}
		if isWoLRelayMode() {
			cfg.WoLRelay = true
		}
		if iface := agentWoLInterface(); iface != "" {
			cfg.WoLInterface = iface
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}
