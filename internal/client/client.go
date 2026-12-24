package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

type Client struct {
	baseURL   string
	http      *http.Client
	refreshMu sync.Mutex

	mu              sync.RWMutex
	accessToken     string
	refreshToken    string
	accessExpiresAt time.Time
	guestSignal     bool
	shareSignal     bool
}

type User struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	CreatedAt string `json:"created_at"`
}

type DeviceMACCandidate struct {
	MAC       string `json:"mac"`
	Interface string `json:"interface,omitempty"`
	IPv4      string `json:"ipv4,omitempty"`
	Wired     bool   `json:"wired,omitempty"`
	Primary   bool   `json:"primary,omitempty"`
}

type Device struct {
	ID                  string                              `json:"id"`
	Name                string                              `json:"name"`
	Platform            string                              `json:"platform"`
	PublicKey           string                              `json:"public_key,omitempty"`
	Role                string                              `json:"role"`
	DeviceCode          string                              `json:"device_code,omitempty"`
	GroupName           string                              `json:"group_name,omitempty"`
	Favorite            bool                                `json:"favorite,omitempty"`
	AuthPolicy          string                              `json:"auth_policy,omitempty"`
	MACAddress          string                              `json:"mac_address,omitempty"`
	MACCandidates       []DeviceMACCandidate                `json:"mac_candidates,omitempty"`
	LastIP              string                              `json:"last_ip,omitempty"`
	PreferredCodec      string                              `json:"preferred_codec,omitempty"`
	Tags                string                              `json:"tags,omitempty"`
	AppVersion          string                              `json:"app_version,omitempty"`
	RemoteUpdateCapable bool                                `json:"remote_update_capable,omitempty"`
	UpdateStatus        *protocol.DeviceUpdateStatusPayload `json:"update_status,omitempty"`
	AccessScope         string                              `json:"access_scope,omitempty"`
	GrantMode           string                              `json:"grant_mode,omitempty"`
	GrantID             string                              `json:"grant_id,omitempty"`
	Online              bool                                `json:"online"`
	CreatedAt           string                              `json:"created_at"`
	LastSeenAt          string                              `json:"last_seen_at,omitempty"`
}

// Fingerprint returns an abbreviated SHA-256 hex digest of PublicKey formatted in 4-hex blocks.
func (d Device) Fingerprint() string {
	return FormatPublicKeyFingerprint(d.PublicKey)
}

// FormatPublicKeyFingerprint formats a public key's SHA-256 digest as XXXX·XXXX·XXXX·XXXX.
func FormatPublicKeyFingerprint(pubKey string) string {
	trimmed := strings.TrimSpace(pubKey)
	if trimmed == "" {
		return "UNVERIFIED"
	}
	sum := sha256.Sum256([]byte(trimmed))
	h := strings.ToUpper(hex.EncodeToString(sum[:8]))
	return h[0:4] + "·" + h[4:8] + "·" + h[8:12] + "·" + h[12:16]
}

type AccountPreferences struct {
	ThemePreset           string `json:"theme_preset"`
	ColorMode             string `json:"color_mode"`
	Language              string `json:"language,omitempty"`
	DefaultCodec          string `json:"default_codec"`
	BitrateCapMbps        int    `json:"bitrate_cap_mbps"`
	DefaultTurn           bool   `json:"default_turn"`
	AutoLockOnDisconnect  bool   `json:"auto_lock_on_disconnect"`
	AutoLockKnown         bool   `json:"-"`
	DefaultAllowClipboard bool   `json:"default_allow_clipboard"`
	DefaultAllowFiles     bool   `json:"default_allow_files"`
	UpdatedAt             string `json:"updated_at,omitempty"`
}

func (p *AccountPreferences) UnmarshalJSON(data []byte) error {
	type alias AccountPreferences
	var raw struct {
		alias
		RawAutoLock *bool `json:"auto_lock_on_disconnect"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*p = AccountPreferences(raw.alias)
	if raw.RawAutoLock != nil {
		p.AutoLockOnDisconnect = *raw.RawAutoLock
		p.AutoLockKnown = true
	}
	return nil
}

func DefaultAccountPreferences() AccountPreferences {
	return AccountPreferences{
		ThemePreset:           "12t",
		ColorMode:             "system",
		Language:              "system",
		DefaultCodec:          "hevc",
		BitrateCapMbps:        0,
		DefaultTurn:           false,
		AutoLockOnDisconnect:  false,
		DefaultAllowClipboard: true,
		DefaultAllowFiles:     true,
	}
}

type ThemePresetDescriptor struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Layout  string `json:"layout"`
	Default bool   `json:"default"`
}

type PreferencesResponse struct {
	Preferences      AccountPreferences      `json:"preferences"`
	AvailablePresets []ThemePresetDescriptor `json:"available_presets"`
}

type DevicePatch struct {
	Name           *string               `json:"name,omitempty"`
	GroupName      *string               `json:"group_name,omitempty"`
	Favorite       *bool                 `json:"favorite,omitempty"`
	AuthPolicy     *string               `json:"auth_policy,omitempty"`
	MACAddress     *string               `json:"mac_address,omitempty"`
	MACCandidates  *[]DeviceMACCandidate `json:"mac_candidates,omitempty"`
	LastIP         *string               `json:"last_ip,omitempty"`
	PreferredCodec *string               `json:"preferred_codec,omitempty"`
	Tags           *string               `json:"tags,omitempty"`
}

type QRAuthStart struct {
	QRID      string `json:"qr_id"`
	Challenge string `json:"challenge"`
	Status    string `json:"status"`
	ExpiresAt string `json:"expires_at"`
}

type QRAuthPoll struct {
	Status       string `json:"status"`
	ExpiresAt    string `json:"expires_at,omitempty"`
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresIn    int64  `json:"expires_in,omitempty"`
	User         User   `json:"user,omitempty"`
}

type TURNNode struct {
	Host       string   `json:"host"`
	Label      string   `json:"label,omitempty"`
	URLs       []string `json:"urls"`
	MaxKbps    int      `json:"max_kbps,omitempty"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
	Custom     bool     `json:"custom,omitempty"`
}

const (
	CustomICEModeOff        = "off"
	CustomICEModeCustomOnly = "custom_only"
	CustomICEModeMerge      = "merge"

	CustomTURNAuthSecret = "secret"
	CustomTURNAuthStatic = "static"
)

type CustomTURNNodeInput struct {
	Host       string   `json:"host,omitempty"`
	Label      string   `json:"label,omitempty"`
	URLs       []string `json:"urls,omitempty"`
	MaxKbps    int      `json:"max_kbps,omitempty"`
	AuthType   string   `json:"auth_type,omitempty"`
	AuthSecret string   `json:"auth_secret,omitempty"`
	Username   string   `json:"username,omitempty"`
	Password   string   `json:"password,omitempty"`
}

type CustomICERequest struct {
	Mode      string                `json:"mode"`
	STUNURLs  []string              `json:"stun_urls,omitempty"`
	TurnNodes []CustomTURNNodeInput `json:"turn_nodes,omitempty"`
}

type CustomTURNNodeView struct {
	Host        string   `json:"host"`
	Label       string   `json:"label,omitempty"`
	URLs        []string `json:"urls"`
	MaxKbps     int      `json:"max_kbps,omitempty"`
	AuthType    string   `json:"auth_type"`
	HasSecret   bool     `json:"has_secret,omitempty"`
	Username    string   `json:"username,omitempty"`
	HasPassword bool     `json:"has_password,omitempty"`
}

type CustomICEResponse struct {
	Mode      string               `json:"mode"`
	STUNURLs  []string             `json:"stun_urls,omitempty"`
	TurnNodes []CustomTURNNodeView `json:"turn_nodes,omitempty"`
	UpdatedAt string               `json:"updated_at,omitempty"`
}

// DisplayName returns the configured label when set, falling back to Host.
func (n TURNNode) DisplayName() string {
	if label := strings.TrimSpace(n.Label); label != "" {
		return label
	}
	return strings.TrimSpace(n.Host)
}

type ICECredentials struct {
	URLs       []string   `json:"urls"`
	TurnNodes  []TURNNode `json:"turn_nodes,omitempty"`
	Username   string     `json:"username"`
	Credential string     `json:"credential"`
	ExpiresAt  int64      `json:"expires_at"`
}

type HTTPError struct {
	Status  int
	Code    string
	Message string
}

func (e *HTTPError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("http %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("http %d (%s): %s", e.Status, e.Code, e.Message)
}

func New(baseURL string) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.IdleConnTimeout = 45 * time.Second
	transport.ResponseHeaderTimeout = 8 * time.Second
	transport.MaxIdleConnsPerHost = 4
	transport.HTTP2 = &http.HTTP2Config{
		SendPingTimeout:  15 * time.Second,
		PingTimeout:      5 * time.Second,
		WriteByteTimeout: 10 * time.Second,
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout:   20 * time.Second,
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("stopped after 5 redirects")
				}
				origin := via[0].URL
				if !strings.EqualFold(req.URL.Scheme, origin.Scheme) || !strings.EqualFold(req.URL.Host, origin.Host) {
					return errors.New("cross-origin redirect blocked")
				}
				return nil
			},
		},
	}
}

func (c *Client) SetHTTPClient(httpClient *http.Client) {
	if httpClient != nil {
		c.http = httpClient
	}
}

func (c *Client) BaseURL() string {
	return c.baseURL
}
func (c *Client) AccessToken() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.accessToken
}

func (c *Client) Tokens() (string, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.accessToken, c.refreshToken
}

func (c *Client) SetTokens(access, refresh string) {
	c.SetSession(access, refresh, time.Time{})
}

func (c *Client) SetSession(access, refresh string, accessExpiresAt time.Time) {
	c.mu.Lock()
	c.accessToken = access
	c.refreshToken = refresh
	c.accessExpiresAt = accessExpiresAt
	c.mu.Unlock()
}

func (c *Client) Session() (string, string, time.Time) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.accessToken, c.refreshToken, c.accessExpiresAt
}

func (c *Client) AccessValid(now time.Time, margin time.Duration) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.accessToken != "" && !c.accessExpiresAt.IsZero() && c.accessExpiresAt.After(now.Add(margin))
}

func (c *Client) SetGuestSignal(guest bool) {
	c.mu.Lock()
	c.guestSignal = guest
	if guest {
		c.shareSignal = false
	}
	c.mu.Unlock()
}

func (c *Client) SetShareSignal(share bool) {
	c.mu.Lock()
	c.shareSignal = share
	if share {
		c.guestSignal = false
	}
	c.mu.Unlock()
}

func (c *Client) ShareSignal() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.shareSignal
}

func (c *Client) GuestSignal() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.guestSignal
}

func (c *Client) clearSignalMode() {
	c.mu.Lock()
	c.guestSignal = false
	c.shareSignal = false
	c.mu.Unlock()
}

func (c *Client) Login(ctx context.Context, email, password string) (User, error) {
	var response struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		User         User   `json:"user"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": email, "password": password,
	}, &response)
	if err != nil {
		return User{}, err
	}
	c.clearSignalMode()
	c.setAuthTokens(response.AccessToken, response.RefreshToken, response.ExpiresIn)
	return response.User, nil
}

func (c *Client) Register(ctx context.Context, email, password string) (User, error) {
	return c.RegisterWithCode(ctx, email, password, "")
}

func (c *Client) RegisterWithCode(ctx context.Context, email, password, code string) (User, error) {
	var response struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		User         User   `json:"user"`
	}
	payload := map[string]string{
		"email":    email,
		"password": password,
	}
	if trimmed := strings.TrimSpace(code); trimmed != "" {
		payload["code"] = trimmed
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/register", "", payload, &response)
	if err != nil {
		return User{}, err
	}
	c.clearSignalMode()
	c.setAuthTokens(response.AccessToken, response.RefreshToken, response.ExpiresIn)
	return response.User, nil
}

type AuthCapabilities struct {
	PasswordResetEnabled              bool `json:"password_reset_enabled"`
	RegisterEmailVerificationRequired bool `json:"register_email_verification_required"`
	RegistrationOpen                  bool `json:"registration_open"`
}

func (c *Client) AuthCapabilities(ctx context.Context) (AuthCapabilities, error) {
	var response AuthCapabilities
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/auth/capabilities", "", nil, &response); err != nil {
		return AuthCapabilities{}, err
	}
	return response, nil
}

type PasswordResetRequestResult struct {
	OK           bool `json:"ok"`
	CooldownSec  int  `json:"cooldown_sec"`
	ExpiresInSec int  `json:"expires_in_sec"`
}

func (c *Client) RequestRegistrationCode(ctx context.Context, email, locale string) (PasswordResetRequestResult, error) {
	var response PasswordResetRequestResult
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/register/request-code", "", map[string]string{
		"email":  email,
		"locale": locale,
	}, &response)
	if err != nil {
		return PasswordResetRequestResult{}, err
	}
	return response, nil
}

func (c *Client) RequestPasswordReset(ctx context.Context, email, locale string) (PasswordResetRequestResult, error) {
	var response PasswordResetRequestResult
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/password-reset/request", "", map[string]string{
		"email":  email,
		"locale": locale,
	}, &response)
	if err != nil {
		return PasswordResetRequestResult{}, err
	}
	return response, nil
}

func (c *Client) ConfirmPasswordReset(ctx context.Context, email, code, newPassword string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/v1/auth/password-reset/confirm", "", map[string]string{
		"email":        email,
		"code":         code,
		"new_password": newPassword,
	}, nil)
}

func (c *Client) ChangePassword(ctx context.Context, currentPassword, newPassword string) (User, error) {
	var response struct {
		OK           bool   `json:"ok"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		User         User   `json:"user"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/change-password", c.AccessToken(), map[string]string{
		"current_password": currentPassword,
		"new_password":     newPassword,
	}, &response)
	if err != nil {
		return User{}, err
	}
	if response.AccessToken != "" && response.RefreshToken != "" {
		c.setAuthTokens(response.AccessToken, response.RefreshToken, response.ExpiresIn)
	}
	return response.User, nil
}
func (c *Client) setAuthTokens(access, refresh string, expiresIn int64) {
	var expiresAt time.Time
	if expiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(expiresIn) * time.Second)
	}
	c.SetSession(access, refresh, expiresAt)
}

func (c *Client) Refresh(ctx context.Context) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	_, refresh := c.Tokens()
	if refresh == "" {
		return errors.New("no refresh token")
	}
	var response struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		User         User   `json:"user"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": refresh,
	}, &response); err != nil {
		return err
	}
	c.clearSignalMode()
	c.setAuthTokens(response.AccessToken, response.RefreshToken, response.ExpiresIn)
	return nil
}

// AgentSession represents an independent access/refresh token pair issued for
// a background host agent without rotating or revoking the desktop session.
type AgentSession struct {
	AccessToken     string    `json:"access_token"`
	RefreshToken    string    `json:"refresh_token"`
	TokenType       string    `json:"token_type,omitempty"`
	ExpiresIn       int64     `json:"expires_in,omitempty"`
	AccessExpiresAt time.Time `json:"access_expires_at,omitempty"`
	User            User      `json:"user,omitempty"`
}

// IssueAgentSession requests a separate, independently rotating session chain
// for the background host agent using the caller's current Bearer access token.
// It does not mutate this Client's in-memory tokens.
func (c *Client) IssueAgentSession(ctx context.Context) (AgentSession, error) {
	return c.IssueAgentSessionWithToken(ctx, c.AccessToken())
}

// IssueAgentSessionWithToken requests an independent agent session using an
// explicit Bearer access token without reading or mutating this Client's
// in-memory tokens.
func (c *Client) IssueAgentSessionWithToken(ctx context.Context, accessToken string) (AgentSession, error) {
	var resp AgentSession
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/agent-session", accessToken, map[string]string{}, &resp)
	if err != nil {
		return AgentSession{}, err
	}
	if resp.AccessExpiresAt.IsZero() && resp.ExpiresIn > 0 {
		resp.AccessExpiresAt = time.Now().UTC().Add(time.Duration(resp.ExpiresIn) * time.Second)
	}
	return resp, nil
}

// RevokeSessionTokens revokes an explicit access/refresh token pair on the
// server without altering this Client's in-memory tokens.
func (c *Client) RevokeSessionTokens(ctx context.Context, access, refresh string) error {
	return c.logoutRequest(ctx, access, refresh)
}

func (c *Client) Logout(ctx context.Context) error {
	access, refresh := c.Tokens()
	c.SetTokens("", "")
	c.clearSignalMode()
	return c.logoutRequest(ctx, access, refresh)
}

func (c *Client) LogoutWithToken(ctx context.Context, refresh string) error {
	access := c.AccessToken()
	c.SetTokens("", "")
	c.clearSignalMode()
	return c.logoutRequest(ctx, access, refresh)
}

func (c *Client) logoutRequest(ctx context.Context, access, refresh string) error {
	if refresh == "" && access == "" {
		return nil
	}
	var body map[string]string
	if refresh != "" {
		body = map[string]string{"refresh_token": refresh}
	} else {
		body = map[string]string{}
	}
	return c.doJSON(ctx, http.MethodPost, "/api/v1/auth/logout", access, body, nil)
}

func (c *Client) Me(ctx context.Context) (User, error) {
	var user User
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/me", c.AccessToken(), nil, &user)
	return user, err
}

func (c *Client) ListDevices(ctx context.Context) ([]Device, error) {
	var response struct {
		Devices []Device `json:"devices"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/devices", c.AccessToken(), nil, &response)
	return response.Devices, err
}

func (c *Client) GetDevice(ctx context.Context, id string) (Device, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Device{}, errors.New("device id is required")
	}
	var device Device
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/devices/"+url.PathEscape(id), c.AccessToken(), nil, &device)
	return device, err
}

func (c *Client) CreateDevice(ctx context.Context, name, platform, publicKey, role string) (Device, error) {
	var device Device
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/devices", c.AccessToken(), map[string]string{
		"name": name, "platform": platform, "public_key": publicKey, "role": role,
	}, &device)
	return device, err
}

func (c *Client) DeleteDevice(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("device id is required")
	}
	return c.doJSON(ctx, http.MethodDelete, "/api/v1/devices/"+url.PathEscape(id), c.AccessToken(), nil, nil)
}

func (c *Client) UpdateDevice(ctx context.Context, id string, patch DevicePatch) (Device, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Device{}, errors.New("device id is required")
	}
	var dev Device
	err := c.doJSON(ctx, http.MethodPatch, "/api/v1/devices/"+url.PathEscape(id), c.AccessToken(), patch, &dev)
	return dev, err
}

type WakeDeviceRequest struct {
	MACAddress    string `json:"mac_address,omitempty"`
	BroadcastAddr string `json:"broadcast_addr,omitempty"`
	RelayDeviceID string `json:"relay_device_id,omitempty"`
}

type WakeRelayResult struct {
	RelayDeviceID   string `json:"relay_device_id"`
	RelayDeviceName string `json:"relay_device_name,omitempty"`
	RelayRole       string `json:"relay_role,omitempty"`
	OK              bool   `json:"ok"`
	Method          string `json:"method,omitempty"`
	Error           string `json:"error,omitempty"`
}

type WakeDeviceResponse struct {
	TargetDeviceID    string            `json:"target_device_id"`
	MACAddress        string            `json:"mac_address"`
	RelaysTried       int               `json:"relays_tried"`
	RelaysSucceeded   int               `json:"relays_succeeded"`
	Results           []WakeRelayResult `json:"results"`
	OfflineGateways   []string          `json:"offline_gateways,omitempty"`
	TargetMACWired    *bool             `json:"target_mac_wired,omitempty"`
	WiredMACAvailable string            `json:"wired_mac_available,omitempty"`
}

func (c *Client) WakeDevice(ctx context.Context, id string, req WakeDeviceRequest) (WakeDeviceResponse, error) {
	return c.WakeDeviceWithLocalID(ctx, id, "", req)
}

func (c *Client) WakeDeviceWithLocalID(ctx context.Context, id, localDeviceID string, req WakeDeviceRequest) (WakeDeviceResponse, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return WakeDeviceResponse{}, errors.New("device id is required")
	}
	var headers map[string]string
	if localID := strings.TrimSpace(localDeviceID); localID != "" {
		headers = map[string]string{"X-DeskPeer-Local-Device-ID": localID}
	}
	var resp WakeDeviceResponse
	err := c.doJSONWithHeaders(ctx, http.MethodPost, "/api/v1/devices/"+url.PathEscape(id)+"/wake", c.AccessToken(), headers, req, &resp)
	return resp, err
}

type RemoteUpdateDeviceRequest struct {
	TargetVersion string `json:"target_version,omitempty"`
}

type RemoteUpdateDeviceResult struct {
	RequestID      string `json:"request_id,omitempty"`
	DeviceID       string `json:"device_id"`
	DeviceName     string `json:"device_name,omitempty"`
	CurrentVersion string `json:"current_version,omitempty"`
	Accepted       bool   `json:"accepted"`
	Reason         string `json:"reason,omitempty"`
}

type RemoteUpdateAllRequest struct {
	TargetVersion   string   `json:"target_version,omitempty"`
	ExcludeDeviceID string   `json:"exclude_device_id,omitempty"`
	DeviceIDs       []string `json:"device_ids,omitempty"`
}

type RemoteUpdateAllResponse struct {
	RequestID  string                     `json:"request_id"`
	Dispatched int                        `json:"dispatched"`
	Skipped    int                        `json:"skipped"`
	Results    []RemoteUpdateDeviceResult `json:"results"`
}

func (c *Client) TriggerDeviceUpdate(ctx context.Context, id string, req RemoteUpdateDeviceRequest) (RemoteUpdateDeviceResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return RemoteUpdateDeviceResult{}, errors.New("device id is required")
	}
	var resp RemoteUpdateDeviceResult
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/devices/"+url.PathEscape(id)+"/update", c.AccessToken(), req, &resp)
	return resp, err
}

func (c *Client) TriggerUpdateAllDevices(ctx context.Context, req RemoteUpdateAllRequest) (RemoteUpdateAllResponse, error) {
	var resp RemoteUpdateAllResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/devices/update-all", c.AccessToken(), req, &resp)
	return resp, err
}

func (c *Client) GetPreferences(ctx context.Context) (PreferencesResponse, error) {
	var resp PreferencesResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/account/preferences", c.AccessToken(), nil, &resp)
	return resp, err
}

type updatePreferencesBody struct {
	ThemePreset           string `json:"theme_preset"`
	ColorMode             string `json:"color_mode"`
	Language              string `json:"language,omitempty"`
	DefaultCodec          string `json:"default_codec"`
	BitrateCapMbps        int    `json:"bitrate_cap_mbps"`
	DefaultTurn           bool   `json:"default_turn"`
	AutoLockOnDisconnect  bool   `json:"auto_lock_on_disconnect"`
	DefaultAllowClipboard bool   `json:"default_allow_clipboard"`
	DefaultAllowFiles     bool   `json:"default_allow_files"`
}

type legacyUpdatePreferencesBody struct {
	ThemePreset           string `json:"theme_preset"`
	ColorMode             string `json:"color_mode"`
	DefaultCodec          string `json:"default_codec"`
	BitrateCapMbps        int    `json:"bitrate_cap_mbps"`
	DefaultTurn           bool   `json:"default_turn"`
	DefaultAllowClipboard bool   `json:"default_allow_clipboard"`
	DefaultAllowFiles     bool   `json:"default_allow_files"`
}

func (c *Client) UpdatePreferences(ctx context.Context, prefs AccountPreferences) (PreferencesResponse, error) {
	body := updatePreferencesBody{
		ThemePreset:           prefs.ThemePreset,
		ColorMode:             prefs.ColorMode,
		Language:              prefs.Language,
		DefaultCodec:          prefs.DefaultCodec,
		BitrateCapMbps:        prefs.BitrateCapMbps,
		DefaultTurn:           prefs.DefaultTurn,
		AutoLockOnDisconnect:  prefs.AutoLockOnDisconnect,
		DefaultAllowClipboard: prefs.DefaultAllowClipboard,
		DefaultAllowFiles:     prefs.DefaultAllowFiles,
	}
	var resp PreferencesResponse
	err := c.doJSON(ctx, http.MethodPut, "/api/v1/account/preferences", c.AccessToken(), body, &resp)
	if err == nil {
		if !resp.Preferences.AutoLockKnown {
			resp.Preferences.AutoLockOnDisconnect = prefs.AutoLockOnDisconnect
		}
		return resp, nil
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) && httpErr.Status == http.StatusBadRequest &&
		(httpErr.Code == "invalid_request" || httpErr.Code == "invalid_bitrate_cap" || httpErr.Code == "invalid_theme_preset" || httpErr.Code == "invalid_default_codec") {
		legacyCap := prefs.BitrateCapMbps
		if legacyCap <= 0 {
			legacyCap = 24
		} else if legacyCap > 50 {
			legacyCap = 50
		} else if legacyCap < 4 {
			legacyCap = 4
		}
		legacyPreset := prefs.ThemePreset
		if httpErr.Code == "invalid_theme_preset" || (legacyPreset != "12t" && legacyPreset != "classic") {
			legacyPreset = "12t"
		}
		legacyCodec := prefs.DefaultCodec
		if httpErr.Code == "invalid_default_codec" || (legacyCodec != "av1" && legacyCodec != "vp9" && legacyCodec != "vp8" && legacyCodec != "auto") {
			legacyCodec = "av1"
		}
		legacyBody := legacyUpdatePreferencesBody{
			ThemePreset:           legacyPreset,
			ColorMode:             prefs.ColorMode,
			DefaultCodec:          legacyCodec,
			BitrateCapMbps:        legacyCap,
			DefaultTurn:           prefs.DefaultTurn,
			DefaultAllowClipboard: prefs.DefaultAllowClipboard,
			DefaultAllowFiles:     prefs.DefaultAllowFiles,
		}
		if retryErr := c.doJSON(ctx, http.MethodPut, "/api/v1/account/preferences", c.AccessToken(), legacyBody, &resp); retryErr == nil {
			if strings.TrimSpace(prefs.ThemePreset) != "" && legacyPreset != prefs.ThemePreset {
				resp.Preferences.ThemePreset = prefs.ThemePreset
			}
			if strings.TrimSpace(prefs.DefaultCodec) != "" && legacyCodec != prefs.DefaultCodec {
				resp.Preferences.DefaultCodec = prefs.DefaultCodec
			}
			if strings.TrimSpace(prefs.Language) != "" {
				resp.Preferences.Language = prefs.Language
			}
			if prefs.BitrateCapMbps <= 0 || prefs.BitrateCapMbps > 50 {
				resp.Preferences.BitrateCapMbps = prefs.BitrateCapMbps
			}
			resp.Preferences.AutoLockOnDisconnect = prefs.AutoLockOnDisconnect
			return resp, nil
		}
	}
	return resp, err
}

type HealthPing struct {
	RTT     time.Duration
	EdgePOP string
}

// ParseCloudflareRayPOP extracts the 3-letter Cloudflare edge POP code from a CF-Ray header (e.g. "a64218703bd29afc-AMS" -> "AMS").
func ParseCloudflareRayPOP(cfRay string) string {
	trimmed := strings.TrimSpace(cfRay)
	if trimmed == "" {
		return ""
	}
	idx := strings.LastIndexByte(trimmed, '-')
	if idx < 0 || idx+1 >= len(trimmed) {
		return ""
	}
	pop := strings.ToUpper(strings.TrimSpace(trimmed[idx+1:]))
	if len(pop) != 3 {
		return ""
	}
	for i := 0; i < 3; i++ {
		if pop[i] < 'A' || pop[i] > 'Z' {
			return ""
		}
	}
	return pop
}

func (c *Client) PingHealthOnce(ctx context.Context) (HealthPing, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/healthz", nil)
	if err != nil {
		return HealthPing{}, err
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return HealthPing{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return HealthPing{}, decodeHTTPError(resp)
	}
	var out struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return HealthPing{}, err
	}
	return HealthPing{
		RTT:     time.Since(start),
		EdgePOP: ParseCloudflareRayPOP(resp.Header.Get("CF-Ray")),
	}, nil
}

func (c *Client) PingHealthInfo(ctx context.Context, warmUp bool, warmSamples int) (HealthPing, error) {
	first, err := c.PingHealthOnce(ctx)
	if err != nil {
		return HealthPing{}, err
	}
	if !warmUp || warmSamples <= 0 || first.RTT >= 3*time.Second {
		return first, nil
	}
	best := HealthPing{EdgePOP: first.EdgePOP}
	haveWarm := false
	for i := 0; i < warmSamples; i++ {
		if ctx.Err() != nil {
			break
		}
		sampleCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		sample, sampleErr := c.PingHealthOnce(sampleCtx)
		cancel()
		if sampleErr != nil {
			continue
		}
		if sample.EdgePOP != "" {
			best.EdgePOP = sample.EdgePOP
		}
		if !haveWarm || sample.RTT < best.RTT {
			best.RTT = sample.RTT
			haveWarm = true
		}
	}
	if !haveWarm {
		return first, nil
	}
	return best, nil
}

func (c *Client) PingHealth(ctx context.Context) (time.Duration, error) {
	info, err := c.PingHealthOnce(ctx)
	if err != nil {
		return 0, err
	}
	return info.RTT, nil
}

func (c *Client) StartQRAuth(ctx context.Context) (QRAuthStart, error) {
	var out QRAuthStart
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/qr/start", "", map[string]string{}, &out)
	return out, err
}

func (c *Client) PollQRAuth(ctx context.Context, qrID, challenge string) (QRAuthPoll, error) {
	qrID = strings.TrimSpace(qrID)
	challenge = strings.TrimSpace(challenge)
	if qrID == "" {
		return QRAuthPoll{}, errors.New("qr id is required")
	}
	if challenge == "" {
		return QRAuthPoll{}, errors.New("qr challenge is required")
	}
	var out QRAuthPoll
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/auth/qr/"+url.PathEscape(qrID)+"/poll", "", map[string]string{
		"challenge": challenge,
	}, &out)
	if err == nil && out.Status == "approved" && out.AccessToken != "" {
		c.clearSignalMode()
		c.setAuthTokens(out.AccessToken, out.RefreshToken, out.ExpiresIn)
	}
	return out, err
}

func (c *Client) ApproveQRAuth(ctx context.Context, qrID string) error {
	qrID = strings.TrimSpace(qrID)
	if qrID == "" {
		return errors.New("qr id is required")
	}
	return c.doJSON(ctx, http.MethodPost, "/api/v1/auth/qr/"+url.PathEscape(qrID)+"/approve", c.AccessToken(), map[string]string{}, nil)
}

func (c *Client) ICE(ctx context.Context) (ICECredentials, error) {
	path := "/api/v1/ice"
	if c.ShareSignal() {
		path = "/api/v1/share/ice"
	} else if c.GuestSignal() {
		path = "/api/v1/guest/ice"
	}
	var creds ICECredentials
	err := c.doJSON(ctx, http.MethodGet, path, c.AccessToken(), nil, &creds)
	return creds, err
}

func (c *Client) GetCustomICE(ctx context.Context) (CustomICEResponse, error) {
	var resp CustomICEResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/ice/custom", c.AccessToken(), nil, &resp)
	return resp, err
}

func (c *Client) UpdateCustomICE(ctx context.Context, req CustomICERequest) (CustomICEResponse, error) {
	var resp CustomICEResponse
	err := c.doJSON(ctx, http.MethodPut, "/api/v1/ice/custom", c.AccessToken(), req, &resp)
	return resp, err
}

func (c *Client) DeleteCustomICE(ctx context.Context) (CustomICEResponse, error) {
	var resp CustomICEResponse
	err := c.doJSON(ctx, http.MethodDelete, "/api/v1/ice/custom", c.AccessToken(), nil, &resp)
	return resp, err
}

type GuestCode struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	Target    Device `json:"target"`
}

type GuestJoin struct {
	DeviceID        string `json:"device_id"`
	Token           string `json:"token"`
	ExpiresAt       int64  `json:"expires_at"`
	AllowUnattended bool   `json:"allow_unattended,omitempty"`
	Target          Device `json:"target"`
}

func (c *Client) CreateGuestCode(ctx context.Context, deviceID string) (GuestCode, error) {
	var result GuestCode
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/guest/codes", c.AccessToken(), map[string]string{
		"device_id": deviceID,
	}, &result)
	return result, err
}

type ShareRegistration struct {
	DeviceID   string `json:"device_id"`
	DeviceCode string `json:"device_code,omitempty"`
	Token      string `json:"token"`
	ExpiresAt  int64  `json:"expires_at"`
	Target     Device `json:"target"`
}

func (c *Client) RegisterShare(ctx context.Context, name, platform, publicKey string) (ShareRegistration, error) {
	return c.RegisterShareWithResume(ctx, name, platform, publicKey, "", "")
}

func (c *Client) RegisterShareWithResume(ctx context.Context, name, platform, publicKey, deviceID, token string) (ShareRegistration, error) {
	var result ShareRegistration
	body := map[string]string{
		"name":       name,
		"platform":   platform,
		"public_key": publicKey,
	}
	if deviceID != "" {
		body["device_id"] = deviceID
	}
	if token != "" {
		body["token"] = token
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/share/register", "", body, &result)
	return result, err
}

func (c *Client) CreateShareCode(ctx context.Context) (GuestCode, error) {
	var result GuestCode
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/share/codes", c.AccessToken(), nil, &result)
	return result, err
}

func (c *Client) JoinGuest(ctx context.Context, code string) (GuestJoin, error) {
	var result GuestJoin
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/guest/join", "", map[string]string{
		"code": code,
	}, &result)
	if err != nil {
		return GuestJoin{}, err
	}
	c.SetTokens(result.Token, "")
	c.SetGuestSignal(true)
	return result, nil
}

func (c *Client) doJSON(ctx context.Context, method, path, token string, body any, out any) error {
	return c.doJSONWithHeaders(ctx, method, path, token, nil, body, out)
}

func (c *Client) doJSONWithHeaders(ctx context.Context, method, path, token string, headers map[string]string, body any, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	attempts := 1
	if method == http.MethodGet {
		attempts = 2
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
		if err != nil {
			return err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range headers {
			if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
				req.Header.Set(k, v)
			}
		}
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
			if attempt+1 < attempts && ctx.Err() == nil {
				c.http.CloseIdleConnections()
				continue
			}
			return err
		}
		if resp.StatusCode >= 500 && resp.StatusCode <= 504 && attempt+1 < attempts && ctx.Err() == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			lastErr = &HTTPError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
			c.http.CloseIdleConnections()
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return decodeHTTPError(resp)
		}
		if out == nil || resp.StatusCode == http.StatusNoContent {
			return nil
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
	}
	return lastErr
}
func decodeHTTPError(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &body) == nil && (body.Error.Code != "" || body.Error.Message != "") {
		return &HTTPError{Status: resp.StatusCode, Code: body.Error.Code, Message: body.Error.Message}
	}
	return &HTTPError{Status: resp.StatusCode, Message: strings.TrimSpace(string(data))}
}

// OverrideTurnIP replaces the hostname of non-TLS TURN and STUN URLs with an explicit
// IP for diagnostics on networks where DNS is intercepted. TLS-secured turns:/stuns:
// URLs are left unchanged because their certificate is bound to the hostname.
func OverrideTurnIP(creds ICECredentials, ip string) ICECredentials {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return creds
	}
	return rewritePlainICEHosts(creds, func(string) string { return ip })
}

// RepairFakeTurnDNS replaces TURN and STUN hostnames that resolve into the common
// 198.18.0.0/15 fake-IP range with a non-fake sibling host address. This keeps
// ICE media and STUN traffic from being routed through a local proxy TUN.
func RepairFakeTurnDNS(creds ICECredentials) ICECredentials {
	return repairFakeTurnDNS(creds, func(host string) ([]net.IP, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		addrs, err := (&net.Resolver{}).LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		ips := make([]net.IP, 0, len(addrs))
		for _, addr := range addrs {
			ips = append(ips, addr.IP)
		}
		return ips, nil
	})
}

func repairFakeTurnDNS(creds ICECredentials, lookup func(string) ([]net.IP, error)) ICECredentials {
	var hosts []string
	seen := make(map[string]bool)
	for _, raw := range creds.URLs {
		_, host, _, _, ok := parsePlainICEURL(raw)
		if !ok || net.ParseIP(host) != nil || seen[host] {
			continue
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	if len(hosts) == 0 {
		return creds
	}
	replacements := make(map[string]string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, host := range hosts {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			addresses, err := lookup(h)
			if err != nil || !containsFakeIP(addresses) {
				return
			}
			if resolved := resolveSiblingRealIP(h, lookup); resolved != "" {
				mu.Lock()
				replacements[h] = resolved
				mu.Unlock()
			}
		}(host)
	}
	wg.Wait()
	if len(replacements) == 0 {
		return creds
	}
	return rewritePlainICEHosts(creds, func(host string) string { return replacements[host] })
}

func resolveSiblingRealIP(host string, lookup func(string) ([]net.IP, error)) string {
	domain := strings.ToLower(strings.TrimSpace(host))
	for _, prefix := range []string{"turn.", "stun.", "signal."} {
		if strings.HasPrefix(domain, prefix) {
			domain = strings.TrimPrefix(domain, prefix)
			break
		}
	}
	if domain == "" {
		return ""
	}
	// Only probe stun./turn. siblings (which must stay DNS-only), never signal. which may be Cloudflare-proxied.
	for _, sibling := range []string{"stun." + domain, "turn." + domain} {
		if strings.EqualFold(sibling, host) {
			continue
		}
		addresses, err := lookup(sibling)
		if err != nil {
			continue
		}
		for _, address := range addresses {
			if address != nil && !isFakeIP(address) && !isCloudflareProxyIP(address) {
				return address.String()
			}
		}
	}
	return ""
}

func parsePlainICEURL(raw string) (scheme, host, port, query string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	var rest string
	switch {
	case strings.HasPrefix(lower, "turn:") && !strings.HasPrefix(lower, "turns:"):
		scheme = "turn:"
		rest = trimmed[len("turn:"):]
	case strings.HasPrefix(lower, "stun:") && !strings.HasPrefix(lower, "stuns:"):
		scheme = "stun:"
		rest = trimmed[len("stun:"):]
	default:
		return "", "", "", "", false
	}
	hostPort, rawQuery, hasQuery := strings.Cut(rest, "?")
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		cleanHost := strings.TrimSpace(strings.Trim(hostPort, "[]"))
		if cleanHost == "" || strings.ContainsAny(cleanHost, ":/") {
			return "", "", "", "", false
		}
		host = cleanHost
		port = "3478"
	}
	if host == "" || port == "" {
		return "", "", "", "", false
	}
	if hasQuery {
		query = "?" + rawQuery
	}
	return scheme, host, port, query, true
}

func rewritePlainICEHosts(creds ICECredentials, mapHost func(string) string) ICECredentials {
	out := creds
	out.URLs = make([]string, 0, len(creds.URLs))
	for _, raw := range creds.URLs {
		out.URLs = append(out.URLs, rewritePlainICEURL(raw, mapHost))
	}
	if len(creds.TurnNodes) > 0 {
		out.TurnNodes = make([]TURNNode, 0, len(creds.TurnNodes))
		for _, node := range creds.TurnNodes {
			rewrittenNode := node
			rewrittenNode.URLs = make([]string, 0, len(node.URLs))
			mappedHost := strings.TrimSpace(mapHost(node.Host))
			if mappedHost != "" {
				rewrittenNode.Host = strings.ToLower(strings.Trim(mappedHost, "[]"))
			}
			for _, raw := range node.URLs {
				rewrittenNode.URLs = append(rewrittenNode.URLs, rewritePlainICEURL(raw, mapHost))
			}
			out.TurnNodes = append(out.TurnNodes, rewrittenNode)
		}
	}
	return out
}

func rewritePlainICEURL(raw string, mapHost func(string) string) string {
	scheme, host, port, query, ok := parsePlainICEURL(raw)
	if !ok {
		return raw
	}
	replacement := strings.TrimSpace(mapHost(host))
	if replacement == "" {
		return raw
	}
	return scheme + net.JoinHostPort(replacement, port) + query
}

func containsFakeIP(addresses []net.IP) bool {
	for _, address := range addresses {
		if isFakeIP(address) {
			return true
		}
	}
	return false
}

func isFakeIP(address net.IP) bool {
	ip4 := address.To4()
	return ip4 != nil && ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19)
}

var cloudflareProxyPrefixes = []netip.Prefix{
	// IPv4
	netip.MustParsePrefix("173.245.48.0/20"),
	netip.MustParsePrefix("103.21.244.0/22"),
	netip.MustParsePrefix("103.22.200.0/22"),
	netip.MustParsePrefix("103.31.4.0/22"),
	netip.MustParsePrefix("141.101.64.0/18"),
	netip.MustParsePrefix("108.162.192.0/18"),
	netip.MustParsePrefix("190.93.240.0/20"),
	netip.MustParsePrefix("188.114.96.0/20"),
	netip.MustParsePrefix("197.234.240.0/22"),
	netip.MustParsePrefix("198.41.128.0/17"),
	netip.MustParsePrefix("162.158.0.0/15"),
	netip.MustParsePrefix("104.16.0.0/13"),
	netip.MustParsePrefix("104.24.0.0/14"),
	netip.MustParsePrefix("172.64.0.0/13"),
	netip.MustParsePrefix("131.0.72.0/22"),
	// IPv6
	netip.MustParsePrefix("2400:cb00::/32"),
	netip.MustParsePrefix("2606:4700::/32"),
	netip.MustParsePrefix("2803:f800::/32"),
	netip.MustParsePrefix("2405:b500::/32"),
	netip.MustParsePrefix("2405:8100::/32"),
	netip.MustParsePrefix("2a06:98c0::/29"),
	netip.MustParsePrefix("2c0f:f248::/32"),
}

func isCloudflareProxyIP(address net.IP) bool {
	if address == nil {
		return false
	}
	if ip4 := address.To4(); ip4 != nil {
		address = ip4
	}
	addr, ok := netip.AddrFromSlice(address)
	if !ok {
		return false
	}
	unmapped := addr.Unmap()
	for _, prefix := range cloudflareProxyPrefixes {
		if prefix.Contains(unmapped) {
			return true
		}
	}
	return false
}
func (c *Client) signalURL() (string, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	u.Path = "/ws"
	if c.ShareSignal() {
		u.Path = "/ws/share"
	} else if c.GuestSignal() {
		u.Path = "/ws/guest"
	}
	u.RawQuery = ""
	return u.String(), nil
}
