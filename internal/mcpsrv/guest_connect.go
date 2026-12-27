package mcpsrv

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/unattended"
)

const (
	defaultAttendedTimeout = 60 * time.Second
	guestJoinTimeout       = 20 * time.Second
)

var errDeviceNotFound = errors.New("device not found")

type deviceNotFoundError struct {
	key  string
	kind string
}

func (e deviceNotFoundError) Error() string {
	if e.kind == "name" {
		return fmt.Sprintf("no device matching %q found", e.key)
	}
	return fmt.Sprintf("device %q not found", e.key)
}

func (e deviceNotFoundError) Unwrap() error {
	return errDeviceNotFound
}

// normalizeRemoteCodeDigits extracts exactly 9 ASCII digits from a remote
// permanent device code or temporary guest code (allowing spaces or hyphens as
// visual separators). Any non-digit/non-separator rune or length != 9 returns "".
func normalizeRemoteCodeDigits(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(9)
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-':
			continue
		default:
			return ""
		}
	}
	if b.Len() != 9 {
		return ""
	}
	return b.String()
}

// normalizeDeviceCodeKey strips spaces and hyphens and uppercases a code for
// flexible comparison across device IDs, device codes, and --allow-devices entries.
func normalizeDeviceCodeKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return strings.ToUpper(s)
}

func remoteCodeFromTarget(deviceID, deviceName string) string {
	if code := normalizeRemoteCodeDigits(deviceID); code != "" {
		return code
	}
	if strings.TrimSpace(deviceID) == "" {
		return normalizeRemoteCodeDigits(deviceName)
	}
	return ""
}

type resolvedConnectTarget struct {
	device          client.Device
	dialCode        string
	guestMode       bool
	allowUnattended bool
	localID         string
	identity        *identity.Identity
	signalClient    *client.Client
	controllerEmail string
}

func (b *LiveBackend) guestCodeAllowed(dialCode string) bool {
	if len(b.allowDevices) == 0 {
		return true
	}
	normDial := strings.ToLower(normalizeDeviceCodeKey(dialCode))
	return normDial != "" && b.allowDevices[normDial]
}

func (b *LiveBackend) deviceAllowedWithCode(dev client.Device, dialCode string, guestMode bool) bool {
	if len(b.allowDevices) == 0 {
		return true
	}
	if b.allowDevices[strings.ToLower(dev.ID)] {
		return true
	}
	// Never trust a remote host's self-reported display name for cross-account
	// guest targets; only owned/granted account devices may match by dev.Name.
	if !guestMode && b.allowDevices[strings.ToLower(dev.Name)] {
		return true
	}
	if dev.DeviceCode != "" {
		if b.allowDevices[strings.ToLower(dev.DeviceCode)] {
			return true
		}
		if norm := strings.ToLower(normalizeDeviceCodeKey(dev.DeviceCode)); norm != "" && b.allowDevices[norm] {
			return true
		}
	}
	if normDial := strings.ToLower(normalizeDeviceCodeKey(dialCode)); normDial != "" && b.allowDevices[normDial] {
		return true
	}
	return false
}

// resolveConnectTarget resolves a target device either from the authenticated
// DeskPeer account device list (owned + external grants) or, when given a
// 9-digit permanent device code / temporary guest code not in that list, via
// the isolated /api/v1/guest/join signaling flow.
func (b *LiveBackend) resolveConnectTarget(ctx context.Context, req ConnectRequest) (resolvedConnectTarget, error) {
	idKey := strings.TrimSpace(req.DeviceID)
	nameKey := strings.TrimSpace(req.DeviceName)
	if idKey == "" && nameKey == "" {
		return resolvedConnectTarget{}, errors.New("either device_id or device_name is required")
	}
	if b.auth == nil {
		return resolvedConnectTarget{}, errors.New("authentication manager is not initialized")
	}
	codeDigits := remoteCodeFromTarget(idKey, nameKey)

	user, authErr := b.auth.EnsureAuthenticated(ctx)
	if authErr == nil {
		dev, resolveErr := b.resolveTargetDevice(ctx, idKey, nameKey)
		if resolveErr == nil {
			baseClient := b.auth.Client()
			if baseClient == nil {
				return resolvedConnectTarget{}, errors.New("signaling client is not initialized")
			}
			localID, id, err := b.auth.EnsureControllerDevice(ctx)
			if err != nil {
				return resolvedConnectTarget{}, err
			}
			dialCode := codeDigits
			if dialCode == "" {
				dialCode = normalizeRemoteCodeDigits(dev.DeviceCode)
			}
			return resolvedConnectTarget{
				device:          dev,
				dialCode:        dialCode,
				guestMode:       false,
				allowUnattended: true,
				localID:         localID,
				identity:        id,
				signalClient:    baseClient,
				controllerEmail: user.Email,
			}, nil
		}
		if codeDigits == "" || !errors.Is(resolveErr, errDeviceNotFound) {
			return resolvedConnectTarget{}, resolveErr
		}
	} else if codeDigits == "" {
		return resolvedConnectTarget{}, authErr
	}

	// Cross-account 9-digit permanent device code or temporary guest code fallback.
	// Enforce --allow-devices BEFORE hitting /api/v1/guest/join so unauthorized
	// codes cannot mint guest tokens, probe code validity, or spoof dev.Name.
	if !b.guestCodeAllowed(codeDigits) {
		return resolvedConnectTarget{}, fmt.Errorf("remote code %q is blocked by --allow-devices policy", codeDigits)
	}
	if rawPIN := strings.TrimSpace(req.PIN); rawPIN != "" {
		pin := unattended.NormalizePIN(rawPIN)
		if err := unattended.ValidatePIN(pin); err != nil {
			return resolvedConnectTarget{}, fmt.Errorf("invalid unattended PIN: %w", err)
		}
	}
	baseClient := b.auth.Client()
	if baseClient == nil {
		return resolvedConnectTarget{}, errors.New("signaling client is not initialized")
	}
	id, err := b.auth.Identity()
	if err != nil {
		return resolvedConnectTarget{}, err
	}

	joinCtx, joinCancel := context.WithTimeout(ctx, guestJoinTimeout)
	defer joinCancel()
	guestClient := client.New(baseClient.BaseURL())
	joined, err := guestClient.JoinGuest(joinCtx, codeDigits)
	if err != nil {
		return resolvedConnectTarget{}, fmt.Errorf("join remote code %q failed: %w", codeDigits, err)
	}
	if unattended.NormalizePIN(req.PIN) != "" && !joined.AllowUnattended {
		guestClient.SetTokens("", "")
		return resolvedConnectTarget{}, errors.New("that is a temporary guest code and does not support unattended PIN; use the target's permanent 9-digit device code or omit pin for manual approval")
	}

	dev := joined.Target
	if dev.DeviceCode == "" && joined.AllowUnattended {
		dev.DeviceCode = codeDigits
	}
	return resolvedConnectTarget{
		device:          dev,
		dialCode:        codeDigits,
		guestMode:       true,
		allowUnattended: joined.AllowUnattended,
		localID:         joined.DeviceID,
		identity:        id,
		signalClient:    guestClient,
		controllerEmail: user.Email,
	}, nil
}
