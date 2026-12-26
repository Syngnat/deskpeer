package mcpsrv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/sessionstore"
)

const (
	defaultServerURL  = "https://43.139.148.5"
	tokenExpiryMargin = 30 * time.Second
)

// AuthManager manages an isolated, independent DeskPeer MCP auth session and
// dedicated controller identity/device registration so MCP NEVER rotates or
// invalidates DeskPeer Desktop GUI's single-use refresh token (L-070).
type AuthManager struct {
	mu              sync.Mutex
	client          *client.Client
	sessionPath     string
	desktopSessPath string
	identityPath    string
	deviceStatePath string
	agentConfigPath string
	user            client.User
	identity        *identity.Identity
	localDeviceID   string
	localHostDevID  string
}

type mcpDeviceState struct {
	DeviceID  string `json:"device_id"`
	UserID    string `json:"user_id"`
	PublicKey string `json:"public_key"`
}

func configDir() string {
	if envDir := strings.TrimSpace(os.Getenv("DESKPEER_CONFIG_DIR")); envDir != "" {
		return envDir
	}
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return "."
	}
	return filepath.Join(dir, "DeskPeer")
}

// DefaultMCPSessionPath returns the isolated session file path for DeskPeer MCP.
func DefaultMCPSessionPath() string {
	if p := strings.TrimSpace(os.Getenv("DESKPEER_MCP_SESSION_PATH")); p != "" {
		return p
	}
	return filepath.Join(configDir(), "mcp-session.json")
}

func defaultMCPIdentityPath() string {
	if p := strings.TrimSpace(os.Getenv("DESKPEER_MCP_IDENTITY_PATH")); p != "" {
		return p
	}
	return filepath.Join(configDir(), "mcp-identity.json")
}

func defaultMCPDeviceStatePath() string {
	return filepath.Join(configDir(), "mcp-device.json")
}

func defaultAgentConfigPath() string {
	if p := strings.TrimSpace(os.Getenv("DESKPEER_CONFIG")); p != "" {
		return p
	}
	return filepath.Join(configDir(), "agent.json")
}

// ResolveServerURL resolves the DeskPeer signaling server URL from flag,
// environment, DeskPeer Desktop ui-prefs.json, agent.json, or official default.
func ResolveServerURL(override string) string {
	if u := strings.TrimSpace(override); u != "" {
		return strings.TrimRight(u, "/")
	}
	if u := strings.TrimSpace(os.Getenv("DESKPEER_URL")); u != "" {
		return strings.TrimRight(u, "/")
	}
	if data, err := os.ReadFile(filepath.Join(configDir(), "ui-prefs.json")); err == nil {
		var prefs struct {
			ServerURL string `json:"server_url"`
		}
		if json.Unmarshal(data, &prefs) == nil && strings.TrimSpace(prefs.ServerURL) != "" {
			return strings.TrimRight(strings.TrimSpace(prefs.ServerURL), "/")
		}
	}
	if data, err := os.ReadFile(defaultAgentConfigPath()); err == nil {
		var cfg struct {
			ServerURL string `json:"server_url"`
		}
		if json.Unmarshal(data, &cfg) == nil && strings.TrimSpace(cfg.ServerURL) != "" {
			return strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
		}
	}
	return defaultServerURL
}

// NewAuthManager initializes a new isolated MCP auth & identity manager.
func NewAuthManager(serverURL string) *AuthManager {
	resolvedURL := ResolveServerURL(serverURL)
	return &AuthManager{
		client:          client.New(resolvedURL),
		sessionPath:     DefaultMCPSessionPath(),
		desktopSessPath: sessionstore.DefaultPath(),
		identityPath:    defaultMCPIdentityPath(),
		deviceStatePath: defaultMCPDeviceStatePath(),
		agentConfigPath: defaultAgentConfigPath(),
	}
}

func (a *AuthManager) Client() *client.Client {
	return a.client
}

// LocalHostDeviceID returns the local machine's host agent device ID (if present
// in agent.json) so MCP can guard against unintended self-control feedback loops.
func (a *AuthManager) LocalHostDeviceID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.localHostDevID != "" {
		return a.localHostDevID
	}
	data, err := os.ReadFile(a.agentConfigPath)
	if err != nil {
		return ""
	}
	var cfg struct {
		DeviceID string `json:"device_id"`
	}
	if json.Unmarshal(data, &cfg) == nil {
		a.localHostDevID = strings.TrimSpace(cfg.DeviceID)
	}
	return a.localHostDevID
}

// EnsureAuthenticated guarantees the MCP client holds a valid access token
// without ever mutating or consuming DeskPeer Desktop GUI's refresh token.
func (a *AuthManager) EnsureAuthenticated(ctx context.Context) (client.User, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.client.AccessValid(time.Now(), tokenExpiryMargin) && a.user.ID != "" {
		return a.user, nil
	}

	// 1. Explicit environment token overrides (CI / headless scripts).
	envAccess := strings.TrimSpace(os.Getenv("DESKPEER_MCP_ACCESS_TOKEN"))
	envRefresh := strings.TrimSpace(os.Getenv("DESKPEER_MCP_REFRESH_TOKEN"))
	if envAccess != "" || envRefresh != "" {
		a.client.SetTokens(envAccess, envRefresh)
		if envAccess != "" {
			if user, err := a.client.Me(ctx); err == nil {
				a.user = user
				return user, nil
			}
		}
		if envRefresh != "" {
			if err := a.client.Refresh(ctx); err == nil {
				if user, err := a.client.Me(ctx); err == nil {
					a.user = user
					return user, nil
				}
			}
		}
	}

	// 2. Dedicated isolated MCP session (mcp-session.json).
	if saved, err := sessionstore.LoadSession(a.sessionPath); err == nil && (saved.AccessToken != "" || saved.RefreshToken != "") {
		if saved.AccessToken != "" && saved.AccessExpiresAt.After(time.Now().Add(tokenExpiryMargin)) {
			a.client.SetSession(saved.AccessToken, saved.RefreshToken, saved.AccessExpiresAt)
			if user, meErr := a.client.Me(ctx); meErr == nil {
				a.user = user
				return user, nil
			}
		}
		if saved.RefreshToken != "" {
			a.client.SetSession("", saved.RefreshToken, time.Time{})
			if refErr := a.client.Refresh(ctx); refErr == nil {
				a.saveMCPSessionLocked()
				if user, meErr := a.client.Me(ctx); meErr == nil {
					a.user = user
					return user, nil
				}
			}
		}
	}

	// 3. Zero-config bootstrap: read Desktop GUI's session.json READ-ONLY and
	// mint an Independent MCP session via POST /api/v1/auth/agent-session using
	// Desktop's still-valid access token. NEVER touch or rotate Desktop's refresh token (L-070)!
	if desktopSess, err := sessionstore.LoadSession(a.desktopSessPath); err == nil {
		if desktopSess.AccessToken != "" && desktopSess.AccessExpiresAt.After(time.Now().Add(15*time.Second)) {
			if minted, mintErr := a.client.IssueAgentSessionWithToken(ctx, desktopSess.AccessToken); mintErr == nil && minted.RefreshToken != "" {
				a.client.SetSession(minted.AccessToken, minted.RefreshToken, minted.AccessExpiresAt.UTC())
				a.saveMCPSessionLocked()
				if user, meErr := a.client.Me(ctx); meErr == nil {
					a.user = user
					return user, nil
				}
			}
		}
	}

	// 4. Optional environment email/password fallback.
	envEmail := strings.TrimSpace(os.Getenv("DESKPEER_MCP_EMAIL"))
	envPass := os.Getenv("DESKPEER_MCP_PASSWORD")
	if envEmail != "" && envPass != "" {
		user, err := a.client.Login(ctx, envEmail, envPass)
		if err != nil {
			return client.User{}, fmt.Errorf("deskpeer mcp login via env failed: %w", err)
		}
		a.saveMCPSessionLocked()
		a.user = user
		return user, nil
	}

	return client.User{}, errors.New("DeskPeer MCP is not authenticated yet. Open DeskPeer Desktop (signed in) once so MCP can mint an independent token automatically, or run `DeskPeer --mcp-login` (or `deskpeer-agent mcp-login`).")
}

// LoginWithPassword authenticates MCP independently and persists mcp-session.json.
func (a *AuthManager) LoginWithPassword(ctx context.Context, email, password string) (client.User, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	user, err := a.client.Login(ctx, strings.TrimSpace(email), password)
	if err != nil {
		return client.User{}, err
	}
	a.saveMCPSessionLocked()
	a.user = user
	return user, nil
}

func (a *AuthManager) saveMCPSessionLocked() {
	access, refresh, exp := a.client.Session()
	if refresh == "" {
		return
	}
	_ = sessionstore.SaveSession(a.sessionPath, sessionstore.Session{
		AccessToken:     access,
		RefreshToken:    refresh,
		AccessExpiresAt: exp.UTC(),
		Independent:     true,
	})
}

// Identity loads or creates the isolated MCP controller Ed25519/X25519 identity.
func (a *AuthManager) Identity() (*identity.Identity, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.identity != nil {
		return a.identity, nil
	}
	id, _, err := identity.LoadOrRecover(a.identityPath)
	if err != nil {
		return nil, fmt.Errorf("load mcp identity: %w", err)
	}
	a.identity = id
	return id, nil
}

// EnsureControllerDevice ensures this MCP server has a registered controller
// device ID tied to its own Ed25519/X25519 keypair.
func (a *AuthManager) EnsureControllerDevice(ctx context.Context) (string, *identity.Identity, error) {
	user, err := a.EnsureAuthenticated(ctx)
	if err != nil {
		return "", nil, err
	}
	id, err := a.Identity()
	if err != nil {
		return "", nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.localDeviceID != "" {
		return a.localDeviceID, id, nil
	}

	pubKey, err := id.PublicBundle()
	if err != nil {
		return "", nil, fmt.Errorf("encode mcp public key bundle: %w", err)
	}
	if raw, readErr := os.ReadFile(a.deviceStatePath); readErr == nil {
		var st mcpDeviceState
		if json.Unmarshal(raw, &st) == nil && st.DeviceID != "" && st.UserID == user.ID && st.PublicKey == pubKey {
			if _, getErr := a.client.GetDevice(ctx, st.DeviceID); getErr == nil {
				a.localDeviceID = st.DeviceID
				return a.localDeviceID, id, nil
			}
		}
	}

	host, _ := os.Hostname()
	host = strings.TrimSpace(host)
	if host == "" {
		host = runtime.GOOS
	}
	devName := "DeskPeer MCP (" + host + ")"
	dev, err := a.client.CreateDevice(ctx, devName, runtime.GOOS, pubKey, "controller")
	if err != nil {
		return "", nil, fmt.Errorf("register mcp controller device: %w", err)
	}
	a.localDeviceID = dev.ID
	if encoded, mErr := json.MarshalIndent(mcpDeviceState{
		DeviceID:  dev.ID,
		UserID:    user.ID,
		PublicKey: pubKey,
	}, "", "  "); mErr == nil {
		_ = os.MkdirAll(filepath.Dir(a.deviceStatePath), 0o700)
		_ = os.WriteFile(a.deviceStatePath, encoded, 0o600)
	}
	return a.localDeviceID, id, nil
}

// HasActiveSessionFile reports whether an isolated MCP session or valid desktop
// session is present on disk (used by --mcp-status and Desktop Settings UI).
func HasActiveSessionFile() (mcpReady bool, desktopMintable bool) {
	if saved, err := sessionstore.LoadSession(DefaultMCPSessionPath()); err == nil && saved.RefreshToken != "" {
		mcpReady = true
	}
	if desktop, err := sessionstore.LoadSession(sessionstore.DefaultPath()); err == nil && desktop.AccessToken != "" && desktop.AccessExpiresAt.After(time.Now().Add(15*time.Second)) {
		desktopMintable = true
	}
	return mcpReady, desktopMintable
}
