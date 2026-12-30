package uibridge

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func AuthPolicyLabelKey(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "pin", "unattended":
		return "Unattended"
	case "attended":
		return "Approval"
	default:
		return "Trusted"
	}
}

type TopTab uint8

const (
	TabPrimary TopTab = iota
	TabRemoteCode
	TabSettings
)

type DevicesViewMode uint8

const (
	DevicesViewCarousel DevicesViewMode = iota
	DevicesViewList
)

type AuthTab uint8

const (
	AuthTabSignIn AuthTab = iota
	AuthTabRegister
	AuthTabQR
)

type PresetOption struct {
	ID          string
	Name        string
	Description string
	Active      bool
}

type SignalTelemetry struct {
	ServerLabel    string
	Online         bool
	RTTMs          int
	TransportLabel string
	ForceTURN      bool
}

type DeviceMACCandidate struct {
	MAC       string
	Interface string
	IPv4      string
	Wired     bool
	Primary   bool
}

type DeviceSummary struct {
	ID                  string
	Name                string
	Platform            string
	DeviceCode          string
	Fingerprint         string
	Online              bool
	Controllable        bool
	IsLocal             bool
	IsWoLRelay          bool
	Selected            bool
	Favorite            bool
	Group               string
	AuthPolicy          string
	WakeMAC             string
	MACCandidates       []DeviceMACCandidate
	LastIP              string
	PreferredCodec      string
	LastSeenLabel       string
	Preview             *ui.Bitmap
	ActiveSessionCount  int
	ActivePortForwards  int
	AppVersion          string
	RemoteUpdateCapable bool
	Outdated            bool
	UpdatePhase         string
	UpdateProgress      int
	UpdateTargetVersion string
	UpdateError         string
	UpdateBusy          bool
	IsExternal          bool
	GrantMode           string
	GrantID             string
}

type RemoteUpdateFleetSummary struct {
	TargetVersion        string
	OutdatedCount        int
	UpdatableOnlineCount int
	UpdatingCount        int
	Busy                 bool
}

type AddExternalModalState struct {
	Open      bool
	Code      string
	Alias     string
	PIN       string
	ShowPIN   bool
	Busy      bool
	ErrorText string
}

type PostGuestPromptState struct {
	Visible    bool
	TargetID   string
	TargetName string
	Requesting bool
	StatusText string
}

type IncomingGrantItem struct {
	ID               string
	ControllerUserID string
	ControllerEmail  string
	TargetDeviceID   string
	TargetName       string
	GrantMode        string
}

type AuthState struct {
	Mode                 AuthTab
	Email                string
	Password             string
	ConfirmPassword         string
	RegisterCode            string
	RegisterCodeSending     bool
	RegisterCodeCooldownSec int
	RegisterCodeInfo        string
	RegisterCodeRequired    bool
	ShowPassword            bool
	Busy                 bool
	ErrorText            string
	NoticeText           string
	ResetOpen            bool
	ResetCode            string
	ResetNewPassword     string
	ResetConfirmPassword string
	ResetSendingCode     bool
	ResetBusy            bool
	ResetCooldownSec     int
	ResetError           string
	ResetInfo            string
	QRURL                string
	QRCode               string
	QRMatrix             [][]bool
	QRBusy               bool
	QRError              string
	QRExpireLabel        string
	QRScanned            bool
	ShowMacPermsBtn      bool
}

type BiometricLockState struct {
	Locked    bool
	Busy      bool
	Email     string
	HasFace   bool
	ErrorText string
}

type LocalShareSummary struct {
	HostName          string
	FixedDeviceCode   string
	TempGuestCode     string
	TempCodeActive    bool
	TempRemainingStr  string
	TempProgress      float64
	TTLMinutes        int
	UnattendedEnabled bool
	AllowExternal     bool
	Fingerprint       string
	AllowInput        bool
	AllowAudio        bool
	AllowClipboard    bool
	AllowFiles        bool
	LockOnJoin        bool
	FixedCopied       bool
	TempCopied        bool
}

type RemoteDialState struct {
	Mode              int // 0=manual approval, 1=unattended PIN
	SessionKind       int // 0=desktop, 1=agent
	PermissionPreset  int // 0=full, 1=view, 2=files
	CodeInput         string
	PINInput          string
	ShowPIN           bool
	Busy              bool
	ErrorText         string
	RecentTargetLabel string
}

type WoLGatewayOption struct {
	ID     string
	Name   string
	Online bool
}

type DeviceConnectState struct {
	SessionKind         int // 0=desktop, 1=agent
	UnattendedMode      bool
	UnattendedPIN       string
	ShowPIN             bool
	AuthError           string
	SortByName          bool
	ConfirmDeleteID     string
	InspectorEditing    bool
	InspectorSaving     bool
	InspectorName       string
	InspectorGroup      string
	InspectorMAC        string
	InspectorMACMode    int // 0=auto, 1=manual
	InspectorPolicy     string
	InspectorCodec      string
	WoLGateways         []WoLGatewayOption
	SelectedWakeRelayID string
}

type ToastTone uint8

const (
	ToastNeutral ToastTone = iota
	ToastSuccess
	ToastWarning
	ToastDanger
)

// AppState carries an immutable frame snapshot from the core app to UI renderers.
type AppState struct {
	Locale         string
	Version        string
	Dark           bool
	HighContrast   bool
	ReduceMotion   bool
	ActivePresetID string
	Presets        []PresetOption
	AppearanceMode int
	LanguageIdx    int

	SignedIn      bool
	UserID        string
	UserEmail     string
	Auth          AuthState
	BiometricLock BiometricLockState

	ActiveTab   TopTab
	DevicesMode DevicesViewMode

	Signal            SignalTelemetry
	Devices           []DeviceSummary
	RemoteUpdateFleet RemoteUpdateFleetSummary
	TotalDeviceCount  int
	OnlineDeviceCount int
	SelectedDeviceID  string
	DeviceQuery       string
	StatusFilter      int // 0=all, 1=online, 2=favorite
	Connect           DeviceConnectState

	LocalShare          LocalShareSummary
	RemoteDial          RemoteDialState
	Settings            SettingsState
	Host                HostState
	HostHealth          HostHealthState
	Update              UpdateState
	MacInstall          MacInstallState
	OnboardingOpen      bool
	AddExternal         AddExternalModalState
	PostGuestPrompt     PostGuestPromptState
	ClosePromptOpen     bool
	ActiveSessionsCount int
	PortForward         PortForwardState
	LANShare            LANShareState

	Busy       bool
	StatusText string
	ErrorText  string
	ToastText  string
	ToastTone  ToastTone
}
