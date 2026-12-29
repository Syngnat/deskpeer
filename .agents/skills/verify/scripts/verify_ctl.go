//go:build ignore

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	baselineEmail      = "verify@deskpeer.local"
	baselinePassword   = "VerifyPass!2026"
	baselineDeviceName = "Verify Workstation"
	baselinePublicKey  = "deskpeer-verify-pk-baseline"
)

type runState struct {
	RunID            string `json:"run_id"`
	PID              int    `json:"pid"`
	URL              string `json:"url"`
	ListenAddr       string `json:"listen_addr"`
	Version          string `json:"version"`
	RunDir           string `json:"run_dir"`
	DBPath           string `json:"db_path"`
	BinPath          string `json:"bin_path"`
	LogPath          string `json:"log_path"`
	StatePath        string `json:"state_path"`
	EvidenceDir      string `json:"evidence_dir"`
	SeededEmail      string `json:"seeded_email"`
	SeededPassword   string `json:"seeded_password"`
	SeededUserID     string `json:"seeded_user_id"`
	SeededDeviceID   string `json:"seeded_device_id"`
	SeededDeviceName string `json:"seeded_device_name"`
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	CreatedAt        string `json:"created_at"`
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "launch":
		err = cmdLaunch(args)
	case "doctor":
		err = cmdDoctor(args)
	case "api":
		err = cmdAPI(args)
	case "test-drive":
		err = cmdTestDrive(args)
	case "cleanup":
		err = cmdCleanup(args)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "verify-ctl %s: %v\n", cmd, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage: verify-ctl <command> [flags]

Commands:
  launch      Build and start an isolated deskpeer-server instance with baseline seed data
  doctor      Read-only health, version, auth, and seed check against a running instance
  api         Drive an HTTP endpoint directly (proxy-bypassed) and optionally save proof JSON
  test-drive  Run native Desktop MyGo / WebRTC Go verification suites and capture proof transcript
  cleanup     Stop only the recorded PID and remove scratch run dir while preserving evidence`)
}

func newDirectClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
	}
}

func detectHostGOOS() string {
	out, err := exec.Command("go", "env", "GOHOSTOS").Output()
	if err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	return runtime.GOOS
}

func envWithOverrides(base []string, stripPrefix string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		upperK := strings.ToUpper(k)
		if stripPrefix != "" && strings.HasPrefix(upperK, strings.ToUpper(stripPrefix)) {
			continue
		}
		skip := false
		for okKey := range overrides {
			if strings.EqualFold(k, okKey) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func pickPort(requested int) (int, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", requested)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("unexpected listener address type")
	}
	return tcpAddr.Port, nil
}

func cmdLaunch(args []string) error {
	fs := flag.NewFlagSet("launch", flag.ContinueOnError)
	runID := fs.String("run-id", "", "unique run identifier (default: timestamp-pid)")
	portFlag := fs.Int("port", 0, "TCP port on 127.0.0.1 (0 = auto ephemeral port)")
	runDirFlag := fs.String("run-dir", "", "disposable runtime directory (default: temp dir)")
	evidenceDirFlag := fs.String("evidence-dir", "", "persistent proof directory outside run-dir")
	repoDir := fs.String("repo", ".", "DeskPeer repository root")
	foreground := fs.Bool("foreground", false, "stay attached to deskpeer-server until stopped (use with daemon/job-object runners on Windows)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*runID) == "" {
		*runID = fmt.Sprintf("%s-%d", time.Now().UTC().Format("20060102-150405"), os.Getpid())
	}
	absRepo, err := filepath.Abs(*repoDir)
	if err != nil {
		return fmt.Errorf("resolve repo path: %w", err)
	}

	runDir := strings.TrimSpace(*runDirFlag)
	if runDir == "" {
		runDir = filepath.Join(os.TempDir(), "deskpeer-verify-run-"+*runID)
	}
	runDir, err = filepath.Abs(runDir)
	if err != nil {
		return fmt.Errorf("resolve run-dir: %w", err)
	}

	evidenceDir := strings.TrimSpace(*evidenceDirFlag)
	if evidenceDir == "" {
		evidenceDir = filepath.Join(os.TempDir(), "deskpeer-verify-evidence", *runID)
	}
	evidenceDir, err = filepath.Abs(evidenceDir)
	if err != nil {
		return fmt.Errorf("resolve evidence-dir: %w", err)
	}

	if isSubPath(runDir, evidenceDir) {
		return fmt.Errorf("evidence-dir (%s) must not be inside run-dir (%s)", evidenceDir, runDir)
	}

	statePath := filepath.Join(runDir, "state.json")
	if _, err := os.Stat(statePath); err == nil {
		return fmt.Errorf("state file already exists at %s; refusing to overwrite running/stale instance", statePath)
	}
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return fmt.Errorf("create run-dir: %w", err)
	}
	if err := os.MkdirAll(evidenceDir, 0o755); err != nil {
		return fmt.Errorf("create evidence-dir: %w", err)
	}

	port, err := pickPort(*portFlag)
	if err != nil {
		return fmt.Errorf("allocate port: %w", err)
	}
	listenAddr := fmt.Sprintf("127.0.0.1:%d", port)
	baseURL := "http://" + listenAddr

	hostOS := detectHostGOOS()
	binName := "deskpeer-server"
	if hostOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(runDir, binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/deskpeer-server")
	buildCmd.Dir = absRepo
	buildCmd.Env = envWithOverrides(os.Environ(), "", map[string]string{
		"GOOS": hostOS,
	})
	if out, err := buildCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build deskpeer-server: %w\n%s", err, strings.TrimSpace(string(out)))
	}

	dbPath := filepath.Join(runDir, "deskpeer.db")
	logPath := filepath.Join(runDir, "server.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("open server log: %w", err)
	}

	srvCmd := exec.Command(binPath, "serve")
	srvCmd.Dir = runDir
	srvCmd.Stdin = nil
	srvCmd.Stdout = logFile
	srvCmd.Stderr = logFile
	srvCmd.Env = envWithOverrides(os.Environ(), "DESKPEER_", map[string]string{
		"DESKPEER_DEV":               "1",
		"DESKPEER_LISTEN":            listenAddr,
		"DESKPEER_DB":                dbPath,
		"DESKPEER_PUBLIC_URL":        baseURL,
		"DESKPEER_REGISTRATION_OPEN": "1",
	})
	if err := srvCmd.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start deskpeer-server: %w", err)
	}
	_ = logFile.Close()
	pid := srvCmd.Process.Pid

	client := newDirectClient()
	version, err := waitForReady(client, baseURL, logPath, 20*time.Second)
	if err != nil {
		_ = srvCmd.Process.Kill()
		logTail := readTail(logPath, 2048)
		return fmt.Errorf("server did not become ready: %w\n--- server.log ---\n%s", err, logTail)
	}

	// Seed baseline user and target device through real user HTTP routes.
	regBody, status, err := doJSON(client, http.MethodPost, baseURL+"/api/v1/auth/register", "", map[string]any{
		"email":    baselineEmail,
		"password": baselinePassword,
	})
	if err != nil || status != http.StatusCreated {
		_ = srvCmd.Process.Kill()
		return fmt.Errorf("seed baseline user failed (status=%d, err=%v): %s", status, err, string(regBody))
	}
	var regResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		User         struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(regBody, &regResp); err != nil || regResp.AccessToken == "" {
		_ = srvCmd.Process.Kill()
		return fmt.Errorf("parse register response: %w (%s)", err, string(regBody))
	}

	devBody, status, err := doJSON(client, http.MethodPost, baseURL+"/api/v1/devices", regResp.AccessToken, map[string]any{
		"name":       baselineDeviceName,
		"platform":   hostOS,
		"public_key": baselinePublicKey,
		"role":       "target",
	})
	if err != nil || status != http.StatusCreated {
		_ = srvCmd.Process.Kill()
		return fmt.Errorf("seed baseline device failed (status=%d, err=%v): %s", status, err, string(devBody))
	}
	var devResp struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(devBody, &devResp); err != nil || devResp.ID == "" {
		_ = srvCmd.Process.Kill()
		return fmt.Errorf("parse device response: %w (%s)", err, string(devBody))
	}

	st := runState{
		RunID:            *runID,
		PID:              pid,
		URL:              baseURL,
		ListenAddr:       listenAddr,
		Version:          version,
		RunDir:           runDir,
		DBPath:           dbPath,
		BinPath:          binPath,
		LogPath:          logPath,
		StatePath:        statePath,
		EvidenceDir:      evidenceDir,
		SeededEmail:      baselineEmail,
		SeededPassword:   baselinePassword,
		SeededUserID:     regResp.User.ID,
		SeededDeviceID:   devResp.ID,
		SeededDeviceName: devResp.Name,
		AccessToken:      regResp.AccessToken,
		RefreshToken:     regResp.RefreshToken,
		CreatedAt:        time.Now().UTC().Format(time.RFC3339),
	}
	rawState, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		_ = srvCmd.Process.Kill()
		return err
	}
	if err := os.WriteFile(statePath, rawState, 0o600); err != nil {
		_ = srvCmd.Process.Kill()
		return fmt.Errorf("write state file: %w", err)
	}

	summary := map[string]any{
		"status":             "ready",
		"run_id":             st.RunID,
		"pid":                st.PID,
		"url":                st.URL,
		"version":            st.Version,
		"state_path":         st.StatePath,
		"run_dir":            st.RunDir,
		"evidence_dir":       st.EvidenceDir,
		"seeded_email":       st.SeededEmail,
		"seeded_device_id":   st.SeededDeviceID,
		"seeded_device_name": st.SeededDeviceName,
		"foreground":         *foreground,
	}
	if err := printJSON(summary); err != nil {
		_ = srvCmd.Process.Kill()
		return err
	}
	_ = os.Stdout.Sync()
	if *foreground {
		// Stay alive until cleanup stops state.pid (or process exits).
		_ = srvCmd.Wait()
	}
	return nil
}

func waitForReady(client *http.Client, baseURL, logPath string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		logBytes, _ := os.ReadFile(logPath)
		logReady := strings.Contains(string(logBytes), "READY: control plane listening")
		if logReady {
			resp, err := client.Get(baseURL + "/healthz")
			if err == nil {
				body, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var h struct {
						Status  string `json:"status"`
						Service string `json:"service"`
						Version string `json:"version"`
					}
					if json.Unmarshal(body, &h) == nil && h.Status == "ok" && h.Service == "deskpeer-server" {
						return h.Version, nil
					}
				}
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return "", fmt.Errorf("timed out after %s waiting for READY log and /healthz 200", timeout)
}

func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	statePath := fs.String("state", "", "path to state.json created by launch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, err := loadState(*statePath)
	if err != nil {
		return err
	}

	client := newDirectClient()
	checks := map[string]any{}
	var failures []string

	// 1. DB file exists in disposable run dir.
	if _, err := os.Stat(st.DBPath); err != nil {
		checks["db_exists"] = false
		failures = append(failures, "db missing: "+err.Error())
	} else {
		checks["db_exists"] = true
	}

	// 2. /healthz matches expected service and version.
	hBody, hStatus, hErr := doJSON(client, http.MethodGet, st.URL+"/healthz", "", nil)
	if hErr != nil || hStatus != http.StatusOK {
		checks["healthz"] = false
		failures = append(failures, fmt.Sprintf("healthz failed (status=%d, err=%v)", hStatus, hErr))
	} else {
		var h struct {
			Status  string `json:"status"`
			Service string `json:"service"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal(hBody, &h); err != nil || h.Status != "ok" || h.Service != "deskpeer-server" || h.Version != st.Version {
			checks["healthz"] = false
			failures = append(failures, fmt.Sprintf("healthz mismatch: got %s, expected version %s", string(hBody), st.Version))
		} else {
			checks["healthz"] = true
		}
	}

	// 3. Auth capabilities reachable.
	capBody, capStatus, capErr := doJSON(client, http.MethodGet, st.URL+"/api/v1/auth/capabilities", "", nil)
	if capErr != nil || capStatus != http.StatusOK {
		checks["auth_capabilities"] = false
		failures = append(failures, fmt.Sprintf("auth capabilities failed (status=%d, err=%v)", capStatus, capErr))
	} else {
		var caps struct {
			RegistrationOpen bool `json:"registration_open"`
		}
		if err := json.Unmarshal(capBody, &caps); err != nil || !caps.RegistrationOpen {
			checks["auth_capabilities"] = false
			failures = append(failures, "unexpected auth capabilities: "+string(capBody))
		} else {
			checks["auth_capabilities"] = true
		}
	}

	// 4. Seeded user auth token valid on /api/v1/me.
	meBody, meStatus, meErr := doJSON(client, http.MethodGet, st.URL+"/api/v1/me", st.AccessToken, nil)
	if meErr != nil || meStatus != http.StatusOK {
		checks["seeded_auth"] = false
		failures = append(failures, fmt.Sprintf("/api/v1/me failed (status=%d, err=%v)", meStatus, meErr))
	} else {
		var me struct {
			Email string `json:"email"`
		}
		if err := json.Unmarshal(meBody, &me); err != nil || me.Email != st.SeededEmail {
			checks["seeded_auth"] = false
			failures = append(failures, "unexpected /api/v1/me email: "+string(meBody))
		} else {
			checks["seeded_auth"] = true
		}
	}

	// 5. Seeded baseline device present.
	devBody, devStatus, devErr := doJSON(client, http.MethodGet, st.URL+"/api/v1/devices", st.AccessToken, nil)
	if devErr != nil || devStatus != http.StatusOK {
		checks["seeded_device"] = false
		failures = append(failures, fmt.Sprintf("/api/v1/devices failed (status=%d, err=%v)", devStatus, devErr))
	} else {
		var list struct {
			Devices []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"devices"`
		}
		found := false
		if err := json.Unmarshal(devBody, &list); err == nil {
			for _, d := range list.Devices {
				if d.ID == st.SeededDeviceID && d.Name == st.SeededDeviceName {
					found = true
					break
				}
			}
		}
		checks["seeded_device"] = found
		if !found {
			failures = append(failures, "seeded baseline device not found in /api/v1/devices")
		}
	}

	// 6. Recorded PID alive.
	pidAlive := isPIDAlive(st.PID)
	checks["pid_alive"] = pidAlive
	if !pidAlive {
		failures = append(failures, fmt.Sprintf("recorded pid %d is not running", st.PID))
	}

	report := map[string]any{
		"healthy":      len(failures) == 0,
		"run_id":       st.RunID,
		"pid":          st.PID,
		"url":          st.URL,
		"version":      st.Version,
		"run_dir":      st.RunDir,
		"evidence_dir": st.EvidenceDir,
		"checks":       checks,
		"failures":     failures,
	}
	_ = printJSON(report)
	if len(failures) > 0 {
		return fmt.Errorf("doctor failed: %s", strings.Join(failures, "; "))
	}
	return nil
}

func cmdAPI(args []string) error {
	fs := flag.NewFlagSet("api", flag.ContinueOnError)
	statePath := fs.String("state", "", "path to state.json")
	method := fs.String("method", "GET", "HTTP method")
	pathFlag := fs.String("path", "", "request path starting with /")
	bodyFlag := fs.String("body", "", "raw JSON request body, or '-' to read JSON from stdin (recommended on PowerShell 5.1)")
	bodyFile := fs.String("body-file", "", "path to JSON request body file (overrides --body)")
	authMode := fs.String("auth", "none", "auth mode: none or seeded")
	tokenFlag := fs.String("token", "", "explicit Bearer token (overrides --auth)")
	expectStatus := fs.Int("expect", 0, "expected HTTP status code (0 = accept any 2xx, -1 = accept any status)")
	outPath := fs.String("out", "", "optional proof output path (relative paths resolve under evidence_dir)")
	featureID := fs.String("feature", "", "feature ID recorded in proof artifact")
	entryPoint := fs.String("entry", "", "user entry point recorded in proof artifact")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, err := loadState(*statePath)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(*pathFlag, "/") {
		return errors.New("--path must start with /")
	}

	rawBody := *bodyFlag
	if strings.TrimSpace(*bodyFile) != "" {
		b, err := os.ReadFile(*bodyFile)
		if err != nil {
			return fmt.Errorf("read --body-file: %w", err)
		}
		rawBody = strings.TrimSpace(string(b))
	} else if strings.TrimSpace(rawBody) == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("read --body from stdin: %w", err)
		}
		rawBody = strings.TrimSpace(string(b))
	}

	bearer := strings.TrimSpace(*tokenFlag)
	if bearer == "" && strings.EqualFold(strings.TrimSpace(*authMode), "seeded") {
		bearer = st.AccessToken
	}

	fullURL := st.URL + *pathFlag
	var reqBody io.Reader
	if rawBody != "" {
		reqBody = strings.NewReader(rawBody)
	}
	req, err := http.NewRequest(strings.ToUpper(strings.TrimSpace(*method)), fullURL, reqBody)
	if err != nil {
		return err
	}
	if rawBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	client := newDirectClient()
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	elapsed := time.Since(start)

	var parsedResp any
	if len(bytes.TrimSpace(respBytes)) > 0 {
		if err := json.Unmarshal(respBytes, &parsedResp); err != nil {
			parsedResp = string(respBytes)
		}
	}

	var parsedReq any
	if strings.TrimSpace(rawBody) != "" {
		if err := json.Unmarshal([]byte(rawBody), &parsedReq); err != nil {
			parsedReq = rawBody
		}
	}

	record := map[string]any{
		"timestamp":   time.Now().UTC().Format(time.RFC3339Nano),
		"run_id":      st.RunID,
		"feature":     *featureID,
		"entry_point": *entryPoint,
		"method":      req.Method,
		"path":        *pathFlag,
		"url":         fullURL,
		"auth_mode":   *authMode,
		"status":      resp.StatusCode,
		"duration_ms": elapsed.Milliseconds(),
		"request":     parsedReq,
		"response":    parsedResp,
	}

	if strings.TrimSpace(*outPath) != "" {
		target := resolveEvidencePath(st.EvidenceDir, *outPath)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create proof parent dir: %w", err)
		}
		raw, err := json.MarshalIndent(record, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, raw, 0o644); err != nil {
			return fmt.Errorf("write proof artifact: %w", err)
		}
		record["proof_file"] = target
	}

	_ = printJSON(record)

	if *expectStatus == 0 {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("expected 2xx status, got %d", resp.StatusCode)
		}
	} else if *expectStatus > 0 && resp.StatusCode != *expectStatus {
		return fmt.Errorf("expected HTTP %d, got %d", *expectStatus, resp.StatusCode)
	}
	return nil
}

func cmdTestDrive(args []string) error {
	fs := flag.NewFlagSet("test-drive", flag.ContinueOnError)
	statePath := fs.String("state", "", "optional path to state.json (for default evidence_dir)")
	repoDir := fs.String("repo", ".", "DeskPeer repository root")
	pkgs := fs.String("pkg", "", "space-separated Go package paths (e.g. \"./internal/agentapp ./cmd/deskpeer\")")
	runRegex := fs.String("run", "", "go test -run regular expression")
	outPath := fs.String("out", "", "proof transcript output path (relative resolves under evidence_dir)")
	featureID := fs.String("feature", "", "feature ID recorded in proof header")
	entryPoint := fs.String("entry", "", "user entry point recorded in proof header")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*pkgs) == "" {
		return errors.New("--pkg is required")
	}

	evidenceDir := ""
	runID := ""
	if strings.TrimSpace(*statePath) != "" {
		st, err := loadState(*statePath)
		if err != nil {
			return err
		}
		evidenceDir = st.EvidenceDir
		runID = st.RunID
	}

	absRepo, err := filepath.Abs(*repoDir)
	if err != nil {
		return err
	}
	hostOS := detectHostGOOS()
	cmdArgs := []string{"test", "-v", "-count=1"}
	if strings.TrimSpace(*runRegex) != "" {
		cmdArgs = append(cmdArgs, "-run", *runRegex)
	}
	cmdArgs = append(cmdArgs, strings.Fields(*pkgs)...)

	c := exec.Command("go", cmdArgs...)
	c.Dir = absRepo
	c.Env = envWithOverrides(os.Environ(), "", map[string]string{
		"GOOS": hostOS,
	})
	start := time.Now()
	out, runErr := c.CombinedOutput()
	elapsed := time.Since(start)
	exitCode := 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}

	var transcript strings.Builder
	fmt.Fprintf(&transcript, "timestamp: %s\n", time.Now().UTC().Format(time.RFC3339Nano))
	if runID != "" {
		fmt.Fprintf(&transcript, "run_id: %s\n", runID)
	}
	fmt.Fprintf(&transcript, "feature: %s\n", *featureID)
	fmt.Fprintf(&transcript, "entry_point: %s\n", *entryPoint)
	fmt.Fprintf(&transcript, "goos: %s\n", hostOS)
	fmt.Fprintf(&transcript, "command: go %s\n", strings.Join(cmdArgs, " "))
	fmt.Fprintf(&transcript, "exit_code: %d\n", exitCode)
	fmt.Fprintf(&transcript, "duration_ms: %d\n", elapsed.Milliseconds())
	fmt.Fprintf(&transcript, "--- output ---\n%s\n", string(out))

	proofFile := ""
	if strings.TrimSpace(*outPath) != "" {
		proofFile = resolveEvidencePath(evidenceDir, *outPath)
		if err := os.MkdirAll(filepath.Dir(proofFile), 0o755); err != nil {
			return fmt.Errorf("create proof parent dir: %w", err)
		}
		if err := os.WriteFile(proofFile, []byte(transcript.String()), 0o644); err != nil {
			return fmt.Errorf("write proof transcript: %w", err)
		}
	}

	summary := map[string]any{
		"feature":     *featureID,
		"entry_point": *entryPoint,
		"command":     "go " + strings.Join(cmdArgs, " "),
		"exit_code":   exitCode,
		"duration_ms": elapsed.Milliseconds(),
		"proof_file":  proofFile,
	}
	_ = printJSON(summary)
	if runErr != nil {
		fmt.Fprintln(os.Stderr, string(out))
		return fmt.Errorf("go test failed (exit=%d)", exitCode)
	}
	return nil
}

func cmdCleanup(args []string) error {
	fs := flag.NewFlagSet("cleanup", flag.ContinueOnError)
	statePath := fs.String("state", "", "path to state.json created by launch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, err := loadState(*statePath)
	if err != nil {
		return err
	}

	if isSubPath(st.RunDir, st.EvidenceDir) {
		return fmt.Errorf("refusing cleanup: evidence_dir (%s) is inside run_dir (%s)", st.EvidenceDir, st.RunDir)
	}

	// Stop only the exact PID started by this run.
	if st.PID > 0 {
		if proc, err := os.FindProcess(st.PID); err == nil {
			_ = proc.Kill()
		}
	}

	portReleased := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", st.ListenAddr, 200*time.Millisecond)
		if err != nil {
			portReleased = true
			break
		}
		_ = conn.Close()
		time.Sleep(150 * time.Millisecond)
	}

	// On Windows, a freshly killed binary handle may linger briefly before RemoveAll succeeds.
	var removeErr error
	for i := 0; i < 10; i++ {
		removeErr = os.RemoveAll(st.RunDir)
		if removeErr == nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if removeErr != nil {
		return fmt.Errorf("remove run-dir %s: %w", st.RunDir, removeErr)
	}

	evidenceCount := countFiles(st.EvidenceDir)
	evidenceExists := false
	if _, err := os.Stat(st.EvidenceDir); err == nil {
		evidenceExists = true
	}

	report := map[string]any{
		"run_id":              st.RunID,
		"pid_targeted":        st.PID,
		"port_released":       portReleased,
		"run_dir_removed":     true,
		"evidence_dir":        st.EvidenceDir,
		"evidence_preserved":  evidenceExists,
		"evidence_file_count": evidenceCount,
	}
	_ = printJSON(report)
	if !portReleased {
		return fmt.Errorf("port %s still accepting connections after stopping pid %d", st.ListenAddr, st.PID)
	}
	return nil
}

func loadState(path string) (runState, error) {
	if strings.TrimSpace(path) == "" {
		return runState{}, errors.New("--state is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return runState{}, fmt.Errorf("read state file %s: %w", path, err)
	}
	var st runState
	if err := json.Unmarshal(raw, &st); err != nil {
		return runState{}, fmt.Errorf("parse state file %s: %w", path, err)
	}
	return st, nil
}

func doJSON(client *http.Client, method, url, bearer string, body any) ([]byte, int, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return data, resp.StatusCode, err
}

func resolveEvidencePath(evidenceDir, outPath string) string {
	if filepath.IsAbs(outPath) || evidenceDir == "" {
		return outPath
	}
	return filepath.Join(evidenceDir, outPath)
}

func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

func countFiles(dir string) int {
	n := 0
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func readTail(path string, maxBytes int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(raw) > maxBytes {
		return string(raw[len(raw)-maxBytes:])
	}
	return string(raw)
}

func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH").Output()
		if err != nil {
			return false
		}
		return strings.Contains(string(out), `"`+strconv.Itoa(pid)+`"`)
	}
	err := exec.Command("kill", "-0", strconv.Itoa(pid)).Run()
	return err == nil
}

func printJSON(v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(raw))
	return nil
}
