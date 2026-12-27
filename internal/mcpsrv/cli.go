package mcpsrv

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
	"os/signal"
	"strings"
	"syscall"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
)

// DetectedCLIsFromAgents maps detected host Agent CLIs into MCP ClientID presence hints.
func DetectedCLIsFromAgents(detected []agentcli.DetectedAgent) map[ClientID]bool {
	out := make(map[ClientID]bool)
	for _, ag := range detected {
		if !ag.Available {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(ag.ID)) {
		case agentcli.KindClaude:
			out[ClientClaudeCode] = true
		case agentcli.KindCodex:
			out[ClientCodex] = true
		case agentcli.KindAgy:
			out[ClientAntigravity] = true
		case agentcli.KindCursor:
			out[ClientCursor] = true
		case agentcli.KindGemini:
			out[ClientGeminiCLI] = true
		case agentcli.KindOpenCode:
			out[ClientOpenCode] = true
		case agentcli.KindKiro:
			out[ClientKiro] = true
		}
	}
	return out
}

// DetectHostCLIs discovers locally installed AI Agent CLIs using the cached
// agentcli detector so CLI and Desktop MCP client detection stay in sync.
func DetectHostCLIs(ctx context.Context) map[ClientID]bool {
	if ctx == nil {
		ctx = context.Background()
	}
	pol := agentcli.DefaultPolicy()
	if loaded, err := agentcli.LoadPolicy(agentcli.PolicyPath()); err == nil {
		pol = loaded
	}
	detectCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return DetectedCLIsFromAgents(agentcli.DetectCached(detectCtx, pol, false))
}

// RunCLI executes DeskPeer MCP subcommands for both `DeskPeer --mcp*` and
// `deskpeer-agent mcp*`.
// Supported commands: "mcp", "mcp-login", "mcp-install", "mcp-uninstall", "mcp-status".
func RunCLI(command string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if stdin == nil {
		stdin = os.Stdin
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	switch strings.TrimPrefix(strings.ToLower(strings.TrimSpace(command)), "--") {
	case "mcp":
		return runServe(args, stdin, stdout, stderr)
	case "mcp-login":
		return runLogin(args, stdin, stdout, stderr)
	case "mcp-install":
		return runInstall(args, stdout, stderr, true)
	case "mcp-uninstall":
		return runInstall(args, stdout, stderr, false)
	case "mcp-status":
		return runStatus(args, stdout)
	default:
		return fmt.Errorf("unknown mcp command %q", command)
	}
}

func runServe(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("deskpeer-mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	serverURL := fs.String("server", "", "DeskPeer signaling server URL override")
	readOnly := fs.Bool("readonly", false, "Read-only inspection mode (blocks input/shell/upload/WoL/agent-run)")
	allowDevices := fs.String("allow-devices", "", "Comma-separated allowlist of device IDs, names, or codes")
	allowSelf := fs.Bool("allow-self", false, "Allow connecting to the local host machine")
	idleTimeout := fs.Duration("idle-timeout", defaultIdleTimeout, "Auto-disconnect idle WebRTC sessions after duration")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var allowList []string
	for _, item := range strings.Split(*allowDevices, ",") {
		if t := strings.TrimSpace(item); t != "" {
			allowList = append(allowList, t)
		}
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := ServerConfig{
		ServerURL:    *serverURL,
		ReadOnly:     *readOnly,
		AllowDevices: allowList,
		AllowSelf:    *allowSelf,
		Logger:       logger,
	}
	backend := NewLiveBackend(cfg, *idleTimeout)
	srv := NewServer(cfg, backend)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("deskpeer mcp server started (stdio)", "readonly", cfg.ReadOnly)
	return srv.Serve(ctx, stdin, stdout)
}

func runLogin(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("deskpeer-mcp-login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	serverURL := fs.String("server", "", "DeskPeer signaling server URL override")
	email := fs.String("email", "", "DeskPeer account email")
	passwordStdin := fs.Bool("password-stdin", false, "Read password from stdin")
	if err := fs.Parse(args); err != nil {
		return err
	}

	auth := NewAuthManager(*serverURL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Try zero-config independent token mint from active DeskPeer Desktop session first when email is omitted.
	if strings.TrimSpace(*email) == "" && !*passwordStdin {
		if user, err := auth.EnsureAuthenticated(ctx); err == nil {
			fmt.Fprintf(stdout, "DeskPeer MCP authenticated as %s (isolated session saved to %s).\n", user.Email, DefaultMCPSessionPath())
			return nil
		}
	}

	reader := bufio.NewReader(stdin)
	e := strings.TrimSpace(*email)
	if e == "" {
		fmt.Fprint(stderr, "DeskPeer Email: ")
		line, _ := reader.ReadString('\n')
		e = strings.TrimSpace(line)
	}
	if e == "" {
		return errors.New("email is required")
	}

	var pw string
	if *passwordStdin {
		line, _ := reader.ReadString('\n')
		pw = strings.TrimRight(line, "\r\n")
	} else {
		fmt.Fprint(stderr, "Password: ")
		line, _ := reader.ReadString('\n')
		pw = strings.TrimRight(line, "\r\n")
	}
	if pw == "" {
		return errors.New("password is required")
	}

	user, err := auth.LoginWithPassword(ctx, e, pw)
	if err != nil {
		return fmt.Errorf("mcp login failed: %w", err)
	}
	fmt.Fprintf(stdout, "DeskPeer MCP signed in as %s.\nIsolated session saved to: %s\n", user.Email, DefaultMCPSessionPath())
	return nil
}

func runInstall(args []string, stdout, stderr io.Writer, install bool) error {
	fs := flag.NewFlagSet("deskpeer-mcp-install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	clientArg := fs.String("client", "detected", "Target client: detected, all, claude, codex, antigravity, cursor, gemini, opencode, claude-desktop, windsurf, vscode, cline, roocode, kiro, zed")
	withSkill := fs.Bool("with-skill", true, "Also install/remove the official DeskPeer Agent Skill (SKILL.md)")
	readOnly := fs.Bool("readonly", false, "Configure MCP server in --readonly mode")
	if err := fs.Parse(args); err != nil {
		return err
	}

	opts := InstallOptions{
		ReadOnly:     *readOnly,
		WithSkill:    *withSkill,
		DetectedCLIs: DetectHostCLIs(context.Background()),
	}
	targets := AllClientTargets(opts)
	selected := make([]ClientID, 0, len(targets))
	arg := strings.ToLower(strings.TrimSpace(*clientArg))
	switch arg {
	case "all":
		for _, t := range targets {
			selected = append(selected, t.ID)
		}
	case "detected", "":
		for _, t := range targets {
			if t.ClientPresent || (!install && (t.MCPInstalled || t.SkillInstalled)) {
				selected = append(selected, t.ID)
			}
		}
		if len(selected) == 0 {
			if install {
				fmt.Fprintln(stdout, "No supported AI clients detected on this device. Use --client=<name> or --client=all to install explicitly.")
			} else {
				fmt.Fprintln(stdout, "No installed DeskPeer MCP clients found on this device.")
			}
			return nil
		}
	default:
		for _, p := range strings.Split(arg, ",") {
			if c := strings.TrimSpace(p); c != "" {
				selected = append(selected, ClientID(c))
			}
		}
	}

	for _, id := range selected {
		var (
			res ClientTarget
			err error
		)
		if install {
			res, err = InstallClient(id, opts)
		} else {
			res, err = UninstallClient(id, opts)
		}
		if err != nil {
			fmt.Fprintf(stderr, "[ERROR] %s: %v\n", id, err)
			continue
		}
		verb := "Installed"
		if !install {
			verb = "Removed"
		}
		fmt.Fprintf(stdout, "[OK] %s DeskPeer MCP for %s (%s)", verb, res.Name, res.ConfigPath)
		if *withSkill && res.SkillPath != "" {
			fmt.Fprintf(stdout, " + Skill (%s)", res.SkillPath)
		}
		fmt.Fprintln(stdout)
	}
	return nil
}

func runStatus(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("deskpeer-mcp-status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Output status as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	exe, mcpArgs := DefaultExecutableAndArgs(false)
	mcpReady, desktopMintable := HasActiveSessionFile()
	targets := AllClientTargets(InstallOptions{
		DetectedCLIs: DetectHostCLIs(context.Background()),
	})
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"executable":       exe,
			"args":             mcpArgs,
			"server_url":       ResolveServerURL(""),
			"mcp_session_ready": mcpReady,
			"desktop_mintable": desktopMintable,
			"clients":          targets,
		})
	}
	fmt.Fprintf(stdout, "DeskPeer MCP Server\n")
	fmt.Fprintf(stdout, "  Command:  %s %s\n", exe, strings.Join(mcpArgs, " "))
	fmt.Fprintf(stdout, "  Server:   %s\n", ResolveServerURL(""))
	authLabel := "not signed in (open DeskPeer Desktop or run --mcp-login)"
	if mcpReady {
		authLabel = "ready (" + DefaultMCPSessionPath() + ")"
	} else if desktopMintable {
		authLabel = "auto-mint ready from DeskPeer Desktop session"
	}
	fmt.Fprintf(stdout, "  Auth:     %s\n\n", authLabel)
	fmt.Fprintf(stdout, "Clients:\n")
	for _, t := range targets {
		clientState := "not detected"
		if t.ClientPresent || t.MCPInstalled {
			clientState = "detected"
		}
		mcpState := "not configured"
		if t.MCPInstalled {
			mcpState = "installed"
		}
		skillState := "n/a"
		if strings.TrimSpace(t.SkillPath) != "" {
			skillState = "not installed"
			if t.SkillInstalled {
				skillState = "installed"
			}
		}
		fmt.Fprintf(stdout, "  %-22s Client: %-12s  MCP: %-14s  Skill: %-13s  (%s)\n", t.Name, clientState, mcpState, skillState, t.ConfigPath)
	}
	return nil
}
