package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/updatecache"
)

const (
	maxRecentDialCodes   = 12
	autoLockScopeGlobal  = "global"
	autoLockScopeSession = "session"
)

// RecentDialEntry records a recently dialed 9-digit guest share code.
type RecentDialEntry struct {
	Code           string `json:"code"`
	TargetName     string `json:"target_name,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	LastUsedUnix   int64  `json:"last_used_unix"`
}

// DefaultDataChannels stores pre-connection DataChannel toggles for outbound sessions.
type DefaultDataChannels struct {
	Clipboard    bool `json:"clipboard"`
	FileTransfer bool `json:"file_transfer"`
	Audio        bool `json:"audio"`
	Input        bool `json:"input"`
}

// AgentLastDeviceSession records the last workspace, agent CLI, and conversation
// viewed on a target remote host so reopening Agent Mode resumes seamlessly.
type AgentLastDeviceSession struct {
	Cwd            string `json:"cwd,omitempty"`
	AgentID        string `json:"agent_id,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	UpdatedAt      int64  `json:"updated_at,omitempty"`
}

const maxSavedAgentDeviceSessions = 64

// LocalUIPrefs persists non-secret client preferences alongside the cached account preset.
type LocalUIPrefs struct {
	ServerURL                 string                    `json:"server_url"`
	Language                  string                    `json:"language"`
	AccountPrefs              client.AccountPreferences `json:"account_prefs"`
	CodecExplicitlySet        bool                      `json:"codec_explicitly_set,omitempty"`
	PendingAccountSync        bool                      `json:"pending_account_sync,omitempty"`
	RecentDialCodes           []RecentDialEntry         `json:"recent_dial_codes,omitempty"`
	ReleaseChannel            string                    `json:"release_channel"`
	AutoLockOnDisconnect      bool                      `json:"auto_lock_on_disconnect"`
	AutoLockScope             string                    `json:"auto_lock_scope,omitempty"`
	CloseBehavior             string                    `json:"close_behavior,omitempty"`
	ShowLocalCursor           *bool                     `json:"show_local_cursor,omitempty"`
	SharpText444              bool                      `json:"sharp_text_444,omitempty"`
	IMEInputMode              string                    `json:"ime_input_mode,omitempty"`
	DecoderMode               string                    `json:"decoder_mode,omitempty"`
	PreferredTURNNode         string                    `json:"preferred_turn_node,omitempty"`
	UpdateProxy               updatecache.ProxyConfig   `json:"update_proxy,omitempty"`
	UpdateSource              string                    `json:"update_source,omitempty"`
	DefaultChannels           DefaultDataChannels       `json:"default_channels"`
	Shortcuts                 ShortcutPrefs             `json:"shortcuts,omitempty"`
	OnboardingDismissed       bool                      `json:"onboarding_dismissed,omitempty"`
	BiometricUnlock           bool                      `json:"biometric_unlock,omitempty"`
	AgentSidebarWidth         int                               `json:"agent_sidebar_width,omitempty"`
	AgentSidebarHideEmpty     bool                              `json:"agent_sidebar_hide_empty"`
	AgentSidebarHideEmptyInit bool                              `json:"agent_sidebar_hide_empty_init,omitempty"`
	AgentSidebarArchiveFilter string                            `json:"agent_sidebar_archive_filter,omitempty"`
	AgentLastSessions         map[string]AgentLastDeviceSession `json:"agent_last_sessions,omitempty"`
	PreferredWakeRelays       map[string]string                 `json:"preferred_wake_relays,omitempty"`
}

func defaultLocalUIPrefs() LocalUIPrefs {
	return LocalUIPrefs{
		ServerURL:      "",
		Language:       "system",
		AccountPrefs:   client.DefaultAccountPreferences(),
		ReleaseChannel: "stable",
		AutoLockScope:  autoLockScopeGlobal,
		IMEInputMode:   imeInputModeRemote,
		DecoderMode:    desktopDecoderModeAuto,
		UpdateProxy:    updatecache.DefaultProxyConfig(),
		DefaultChannels: DefaultDataChannels{
			Clipboard:    true,
			FileTransfer: true,
			Audio:        true,
			Input:        true,
		},
		Shortcuts:                 defaultShortcutPrefs(),
		AgentSidebarHideEmpty:     true,
		AgentSidebarHideEmptyInit: true,
	}
}

func localPrefsPath() string {
	if custom := strings.TrimSpace(os.Getenv("DESKPEER_UI_PREFS_PATH")); custom != "" {
		return custom
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "ui-prefs.json")
}

func loadLocalPrefs() LocalUIPrefs {
	return loadLocalPrefsFromPath(localPrefsPath())
}

func loadLocalPrefsFromPath(path string) LocalUIPrefs {
	def := defaultLocalUIPrefs()
	data, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	loaded := def
	loaded.AgentSidebarHideEmptyInit = false
	if err := json.Unmarshal(data, &loaded); err != nil {
		return def
	}
	migrated := isLegacyDefaultServerURL(loaded.ServerURL)
	normalized := normalizeLocalPrefs(loaded)
	if migrated {
		_ = saveLocalPrefsToPath(path, normalized)
	}
	return normalized
}

func saveLocalPrefs(prefs LocalUIPrefs) error {
	return saveLocalPrefsToPath(localPrefsPath(), prefs)
}

func saveLocalPrefsToPath(path string, prefs LocalUIPrefs) error {
	prefs = normalizeLocalPrefs(prefs)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ui-prefs-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpName, path)
		if renameErr == nil {
			return nil
		}
		if attempt < 4 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	return renameErr
}

func normalizeAutoLockScope(val string) string {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case autoLockScopeSession:
		return autoLockScopeSession
	default:
		return autoLockScopeGlobal
	}
}

func normalizeCloseBehaviorPref(val string) string {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "tray":
		return "tray"
	case "exit":
		return "exit"
	default:
		return ""
	}
}

func normalizeAgentSidebarArchiveFilter(val string) string {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "archived":
		return "archived"
	case "all":
		return "all"
	default:
		return "active"
	}
}

func normalizeLangTag(val string) string {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "zh-hans", "zh", "zh-cn":
		return "zh-Hans"
	case "en", "en-us":
		return "en"
	default:
		return "system"
	}
}

func normalizeLocalPrefs(p LocalUIPrefs) LocalUIPrefs {
	p.ServerURL = editableServerURL(p.ServerURL)
	if strings.TrimSpace(p.Language) == "" {
		if strings.TrimSpace(p.AccountPrefs.Language) != "" {
			p.Language = p.AccountPrefs.Language
		} else {
			p.Language = "system"
		}
	}
	p.Language = normalizeLangTag(p.Language)
	if strings.TrimSpace(p.AccountPrefs.Language) == "" {
		p.AccountPrefs.Language = p.Language
	} else {
		p.AccountPrefs.Language = normalizeLangTag(p.AccountPrefs.Language)
	}
	p.AccountPrefs.ThemePreset = ResolveThemePreset(p.AccountPrefs.ThemePreset).ID
	p.UpdateProxy = p.UpdateProxy.Normalize()
	if strings.TrimSpace(p.AccountPrefs.ColorMode) == "" {
		p.AccountPrefs.ColorMode = ResolveThemePreset(p.AccountPrefs.ThemePreset).DefaultAppearance
	}
	p.AccountPrefs.DefaultCodec = normalizePreferredCodecName(p.AccountPrefs.DefaultCodec)
	if p.AccountPrefs.BitrateCapMbps <= 0 {
		p.AccountPrefs.BitrateCapMbps = 0
	} else if p.AccountPrefs.BitrateCapMbps < 4 {
		p.AccountPrefs.BitrateCapMbps = 4
	} else if p.AccountPrefs.BitrateCapMbps > 10000 {
		p.AccountPrefs.BitrateCapMbps = 10000
	}
	if strings.ToLower(strings.TrimSpace(p.ReleaseChannel)) != "canary" {
		p.ReleaseChannel = "stable"
	} else {
		p.ReleaseChannel = "canary"
	}
	if len(p.RecentDialCodes) > maxRecentDialCodes {
		p.RecentDialCodes = p.RecentDialCodes[:maxRecentDialCodes]
	}
	if p.AutoLockOnDisconnect && !p.AccountPrefs.AutoLockOnDisconnect {
		p.AccountPrefs.AutoLockOnDisconnect = true
	}
	p.AutoLockScope = normalizeAutoLockScope(p.AutoLockScope)
	p.Shortcuts = normalizeShortcutPrefs(p.Shortcuts)
	p.CloseBehavior = normalizeCloseBehaviorPref(p.CloseBehavior)
	p.IMEInputMode = normalizeIMEInputMode(p.IMEInputMode)
	p.DecoderMode = normalizeDesktopDecoderMode(p.DecoderMode)
	p.PreferredTURNNode = protocol.NormalizeTURNHost(p.PreferredTURNNode)
	if !p.AgentSidebarHideEmptyInit {
		p.AgentSidebarHideEmpty = true
		p.AgentSidebarHideEmptyInit = true
	}
	if p.AgentSidebarWidth != 0 {
		p.AgentSidebarWidth = int(uibridge.ClampAgentSidebarWidth(float32(p.AgentSidebarWidth)))
	}
	if strings.TrimSpace(p.AgentSidebarArchiveFilter) != "" {
		p.AgentSidebarArchiveFilter = normalizeAgentSidebarArchiveFilter(p.AgentSidebarArchiveFilter)
	}
	if len(p.AgentLastSessions) > 0 {
		cleaned := make(map[string]AgentLastDeviceSession, len(p.AgentLastSessions))
		for k, v := range p.AgentLastSessions {
			tk := strings.TrimSpace(k)
			entry := AgentLastDeviceSession{
				Cwd:            strings.TrimSpace(v.Cwd),
				AgentID:        strings.TrimSpace(v.AgentID),
				ConversationID: strings.TrimSpace(v.ConversationID),
				UpdatedAt:      v.UpdatedAt,
			}
			if tk != "" && (entry.Cwd != "" || entry.AgentID != "" || entry.ConversationID != "") {
				cleaned[tk] = entry
			}
		}
		for len(cleaned) > maxSavedAgentDeviceSessions {
			var oldestKey string
			var oldestTS int64
			first := true
			for k, v := range cleaned {
				if first || v.UpdatedAt < oldestTS {
					oldestKey = k
					oldestTS = v.UpdatedAt
					first = false
				}
			}
			if oldestKey == "" {
				break
			}
			delete(cleaned, oldestKey)
		}
		if len(cleaned) > 0 {
			p.AgentLastSessions = cleaned
		} else {
			p.AgentLastSessions = nil
		}
	}
	if len(p.PreferredWakeRelays) > 0 {
		cleaned := make(map[string]string, len(p.PreferredWakeRelays))
		for k, v := range p.PreferredWakeRelays {
			tk := strings.TrimSpace(k)
			tv := strings.TrimSpace(v)
			if tk != "" && tv != "" {
				cleaned[tk] = tv
			}
		}
		if len(cleaned) > 0 {
			p.PreferredWakeRelays = cleaned
		} else {
			p.PreferredWakeRelays = nil
		}
	}
	return p
}

func (p LocalUIPrefs) effectiveShowLocalCursor() bool {
	return p.ShowLocalCursor == nil || *p.ShowLocalCursor
}

func (a *app) effectiveShowLocalCursor() bool {
	if a == nil {
		return true
	}
	return a.localPrefs.effectiveShowLocalCursor()
}

func recordRecentDial(list []RecentDialEntry, code, targetName, permMode string) []RecentDialEntry {
	digits := guestCodeDigits(code)
	if len(digits) != 9 {
		return list
	}
	out := make([]RecentDialEntry, 0, maxRecentDialCodes)
	out = append(out, RecentDialEntry{
		Code:           digits,
		TargetName:     strings.TrimSpace(targetName),
		PermissionMode: strings.TrimSpace(permMode),
		LastUsedUnix:   time.Now().Unix(),
	})
	for _, entry := range list {
		if entry.Code == digits {
			continue
		}
		out = append(out, entry)
		if len(out) >= maxRecentDialCodes {
			break
		}
	}
	return out
}
