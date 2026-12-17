package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/wol"
)

type wakeOutcome struct {
	LocalOK           bool
	LocalErr          error
	RelaysTried       int
	RelaysSucceeded   int
	RelayNames        []string
	FailedRelays      []string
	GatewaySucceeded  bool
	GatewayFailed     bool
	OfflineGateways   []string
	TargetMACWired    *bool
	WiredMACAvailable string
	ServerErr         error
	ServerLegacy      bool
}

func (o wakeOutcome) Succeeded() bool {
	return o.LocalOK || o.RelaysSucceeded > 0
}

type wakeDispatchOptions struct {
	LocalDeviceID        string
	RelayDeviceID        string
	KnownOfflineGateways []string
}

type wakeRelayCaller func(ctx context.Context, deviceID string, req client.WakeDeviceRequest) (client.WakeDeviceResponse, error)

func dispatchDeviceWake(
	ctx context.Context,
	d client.Device,
	localWakeFn func(mac, broadcast string) error,
	relayWakeFn wakeRelayCaller,
) wakeOutcome {
	return dispatchDeviceWakeWithOptions(ctx, d, wakeDispatchOptions{}, localWakeFn, relayWakeFn)
}

func lookupLocalMACWiredStatus(d client.Device) (*bool, string) {
	mac := strings.TrimSpace(d.MACAddress)
	if mac == "" || len(d.MACCandidates) == 0 {
		return nil, ""
	}
	var matched *bool
	wiredAlt := ""
	for _, c := range d.MACCandidates {
		if c.Wired && wiredAlt == "" {
			wiredAlt = strings.TrimSpace(c.MAC)
		}
		if strings.EqualFold(strings.TrimSpace(c.MAC), mac) {
			w := c.Wired
			matched = &w
		}
	}
	if matched != nil && *matched {
		return matched, ""
	}
	return matched, wiredAlt
}

func dispatchDeviceWakeWithOptions(
	ctx context.Context,
	d client.Device,
	opts wakeDispatchOptions,
	localWakeFn func(mac, broadcast string) error,
	relayWakeFn wakeRelayCaller,
) wakeOutcome {
	if localWakeFn == nil {
		localWakeFn = wol.Wake
	}
	var out wakeOutcome
	out.TargetMACWired, out.WiredMACAvailable = lookupLocalMACWiredStatus(d)
	var wg sync.WaitGroup
	var mu sync.Mutex

	wg.Add(1)
	go func() {
		defer wg.Done()
		err := localWakeFn(d.MACAddress, "")
		mu.Lock()
		out.LocalErr = err
		out.LocalOK = err == nil
		mu.Unlock()
	}()

	if relayWakeFn != nil && strings.TrimSpace(d.ID) != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := client.WakeDeviceRequest{
				MACAddress:    d.MACAddress,
				RelayDeviceID: strings.TrimSpace(opts.RelayDeviceID),
			}
			resp, err := relayWakeFn(ctx, d.ID, req)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				// Older signaling servers without /wake return 404; fall back cleanly to local LAN WoL.
				var httpErr *client.HTTPError
				if errors.As(err, &httpErr) && httpErr.Status == http.StatusNotFound {
					out.ServerLegacy = true
					return
				}
				out.ServerErr = err
				return
			}
			if resp.TargetMACWired != nil {
				out.TargetMACWired = resp.TargetMACWired
			}
			if strings.TrimSpace(resp.WiredMACAvailable) != "" {
				out.WiredMACAvailable = strings.TrimSpace(resp.WiredMACAvailable)
			}
			for _, gw := range resp.OfflineGateways {
				gw = strings.TrimSpace(gw)
				if gw != "" && !slices.Contains(out.OfflineGateways, gw) {
					out.OfflineGateways = append(out.OfflineGateways, gw)
				}
			}

			localID := strings.TrimSpace(opts.LocalDeviceID)
			if len(resp.Results) == 0 {
				out.RelaysTried = resp.RelaysTried
				out.RelaysSucceeded = resp.RelaysSucceeded
				return
			}
			for _, r := range resp.Results {
				// Older servers ignore X-DeskPeer-Local-Device-ID and may echo back
				// this controller's own same-machine agent; never count self-echo as
				// a remote gateway success.
				if localID != "" && strings.TrimSpace(r.RelayDeviceID) == localID && strings.TrimSpace(opts.RelayDeviceID) == "" {
					continue
				}
				out.RelaysTried++
				name := strings.TrimSpace(r.RelayDeviceName)
				if name == "" {
					name = shortID(r.RelayDeviceID)
				}
				isGateway := strings.EqualFold(strings.TrimSpace(r.RelayRole), "wol_relay")
				if r.OK {
					out.RelaysSucceeded++
					out.RelayNames = append(out.RelayNames, name)
					if isGateway {
						out.GatewaySucceeded = true
					}
				} else {
					if isGateway {
						out.GatewayFailed = true
					}
					detail := strings.TrimSpace(r.Error)
					if detail == "" {
						detail = "timeout"
					}
					out.FailedRelays = append(out.FailedRelays, fmt.Sprintf("%s: %s", name, detail))
				}
			}
		}()
	}

	wg.Wait()
	if !out.ServerLegacy && out.RelaysTried == 0 && len(out.OfflineGateways) == 0 && len(opts.KnownOfflineGateways) > 0 {
		out.OfflineGateways = append(out.OfflineGateways, opts.KnownOfflineGateways...)
	}
	return out
}

func appendWirelessMACHint(msg string, out wakeOutcome) string {
	if out.TargetMACWired != nil && !*out.TargetMACWired {
		return msg + " · " + tr("Wireless MAC may not wake powered-off PCs; switch to Wired NIC")
	}
	return msg
}

func formatWakeOutcomeToast(d client.Device, out wakeOutcome) (string, badgeTone) {
	if out.RelaysSucceeded > 0 {
		relayList := strings.Join(out.RelayNames, ", ")
		if relayList == "" {
			relayList = fmt.Sprintf("%d", out.RelaysSucceeded)
		}
		var base string
		if out.LocalOK {
			base = fmt.Sprintf("%s (%s · %s)", tr("Wake-on-LAN sent (local + relay)"), d.Name, relayList)
		} else {
			base = fmt.Sprintf("%s (%s · %s)", tr("Wake-on-LAN sent via relay"), d.Name, relayList)
		}
		tone := badgeSuccess
		if len(out.FailedRelays) > 0 {
			base += " · " + fmt.Sprintf("%s (%s)", tr("Relay failed"), strings.Join(out.FailedRelays, "; "))
			if out.GatewayFailed && !out.GatewaySucceeded {
				tone = badgeAccent
			}
		} else if len(out.OfflineGateways) > 0 && !out.GatewaySucceeded {
			base += " · " + fmt.Sprintf("%s (%s)", tr("WoL gateway offline"), strings.Join(out.OfflineGateways, ", "))
			tone = badgeAccent
		}
		if out.TargetMACWired != nil && !*out.TargetMACWired && tone == badgeSuccess {
			tone = badgeAccent
		}
		return appendWirelessMACHint(base, out), tone
	}
	if out.LocalOK {
		if len(out.FailedRelays) > 0 {
			msg := fmt.Sprintf("%s (%s · %s)", tr("Sent local LAN wake only (remote relay failed)"), d.Name, strings.Join(out.FailedRelays, "; "))
			return appendWirelessMACHint(msg, out), badgeAccent
		}
		if out.ServerErr != nil || (out.RelaysTried > 0 && out.RelaysSucceeded == 0) {
			msg := fmt.Sprintf("%s (%s)", tr("Sent local LAN wake only (remote relay failed)"), d.Name)
			if out.ServerErr != nil {
				msg += ": " + readableError(out.ServerErr)
			}
			return appendWirelessMACHint(msg, out), badgeAccent
		}
		if len(out.OfflineGateways) > 0 {
			msg := fmt.Sprintf("%s (%s · %s: %s)", tr("Sent local LAN wake only (WoL gateway offline)"), d.Name, tr("Offline"), strings.Join(out.OfflineGateways, ", "))
			return appendWirelessMACHint(msg, out), badgeAccent
		}
		tone := badgeSuccess
		if out.TargetMACWired != nil && !*out.TargetMACWired {
			tone = badgeAccent
		}
		return appendWirelessMACHint(fmt.Sprintf("%s (%s)", tr("Wake-on-LAN sent (local LAN)"), d.Name), out), tone
	}
	if len(out.FailedRelays) > 0 {
		return fmt.Sprintf("%s (%s)", tr("Wake-on-LAN relay failed"), strings.Join(out.FailedRelays, "; ")), badgeDanger
	}
	if len(out.OfflineGateways) > 0 {
		return fmt.Sprintf("%s (%s)", tr("WoL gateway offline"), strings.Join(out.OfflineGateways, ", ")), badgeDanger
	}
	if out.ServerErr != nil {
		return readableError(out.ServerErr), badgeDanger
	}
	if out.LocalErr != nil {
		return readableError(out.LocalErr), badgeDanger
	}
	return tr("Wake-on-LAN failed"), badgeDanger
}

func (a *app) wolGatewayDevices() []client.Device {
	var gateways []client.Device
	for _, d := range a.devices {
		if isWoLRelayDevice(d) {
			gateways = append(gateways, d)
		}
	}
	sort.Slice(gateways, func(i, j int) bool {
		if gateways[i].Online != gateways[j].Online {
			return gateways[i].Online
		}
		return strings.ToLower(gateways[i].Name) < strings.ToLower(gateways[j].Name)
	})
	return gateways
}

func (a *app) offlineWoLGatewayNames() []string {
	var names []string
	for _, d := range a.wolGatewayDevices() {
		if !d.Online {
			name := strings.TrimSpace(d.Name)
			if name == "" {
				name = shortID(d.ID)
			}
			names = append(names, name)
		}
	}
	return names
}

func (a *app) preferredWakeRelayFor(deviceID string) string {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" || len(a.localPrefs.PreferredWakeRelays) == 0 {
		return ""
	}
	relayID := strings.TrimSpace(a.localPrefs.PreferredWakeRelays[deviceID])
	if relayID == "" {
		return ""
	}
	// Verify the selected gateway still exists on the account; otherwise fall back to Auto.
	for _, d := range a.devices {
		if d.ID == relayID && isWoLRelayDevice(d) {
			return relayID
		}
	}
	return ""
}

func (a *app) setPreferredWakeRelay(deviceID, relayID string) {
	deviceID = strings.TrimSpace(deviceID)
	relayID = strings.TrimSpace(relayID)
	if deviceID == "" {
		return
	}
	if a.localPrefs.PreferredWakeRelays == nil {
		a.localPrefs.PreferredWakeRelays = make(map[string]string)
	}
	if relayID == "" {
		delete(a.localPrefs.PreferredWakeRelays, deviceID)
	} else {
		a.localPrefs.PreferredWakeRelays[deviceID] = relayID
	}
	_ = saveLocalPrefs(a.localPrefs)
}

func (a *app) callServerWakeDevice(ctx context.Context, deviceID string, req client.WakeDeviceRequest) (client.WakeDeviceResponse, error) {
	c := a.apiClient()
	if c == nil || c.AccessToken() == "" {
		return client.WakeDeviceResponse{}, nil
	}
	localID := a.localDeviceID()
	resp, err := c.WakeDeviceWithLocalID(ctx, deviceID, localID, req)
	if err != nil && sessionInvalid(err) {
		if refErr := a.refreshAccessToken(ctx); refErr == nil {
			resp, err = c.WakeDeviceWithLocalID(ctx, deviceID, localID, req)
		}
	}
	return resp, err
}

func (a *app) wakeSingleDevice(d client.Device) {
	signedIn := a.user.ID != ""
	opts := wakeDispatchOptions{
		LocalDeviceID:        a.localDeviceID(),
		RelayDeviceID:        a.preferredWakeRelayFor(d.ID),
		KnownOfflineGateways: a.offlineWoLGatewayNames(),
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var relayFn wakeRelayCaller
		if signedIn {
			relayFn = a.callServerWakeDevice
		}
		out := dispatchDeviceWakeWithOptions(ctx, d, opts, wol.Wake, relayFn)
		msg, tone := formatWakeOutcomeToast(d, out)
		a.update(func() { a.showToast(msg, tone) })
	}()
}

func (a *app) batchWakeOnLAN(devices []client.Device) {
	targets := make([]client.Device, 0)
	for _, d := range devices {
		if !d.Online && strings.TrimSpace(d.MACAddress) != "" && !isWoLRelayDevice(d) {
			targets = append(targets, d)
		}
	}
	if len(targets) == 0 {
		a.showToast(tr("No offline devices with configured MAC address"), badgeNeutral)
		return
	}
	signedIn := a.user.ID != ""
	localID := a.localDeviceID()
	offlineGWs := a.offlineWoLGatewayNames()
	relayByTarget := make(map[string]string, len(targets))
	for _, d := range targets {
		relayByTarget[d.ID] = a.preferredWakeRelayFor(d.ID)
	}
	go func() {
		var relayFn wakeRelayCaller
		if signedIn {
			relayFn = a.callServerWakeDevice
		}
		var (
			wg        sync.WaitGroup
			mu        sync.Mutex
			sem       = make(chan struct{}, 4)
			sent      int
			localOK   int
			relayed   int
			relayFail int
		)
		for _, target := range targets {
			d := target
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				out := dispatchDeviceWakeWithOptions(ctx, d, wakeDispatchOptions{
					LocalDeviceID:        localID,
					RelayDeviceID:        relayByTarget[d.ID],
					KnownOfflineGateways: offlineGWs,
				}, wol.Wake, relayFn)
				mu.Lock()
				if out.Succeeded() {
					sent++
				}
				if out.LocalOK {
					localOK++
				}
				if out.RelaysSucceeded > 0 && !(out.GatewayFailed && !out.GatewaySucceeded) {
					relayed++
				} else if out.ServerErr != nil || out.RelaysTried > 0 || len(out.OfflineGateways) > 0 {
					relayFail++
				}
				mu.Unlock()
			}()
		}
		wg.Wait()
		a.update(func() {
			if sent == 0 {
				a.showToast(tr("Wake-on-LAN failed"), badgeDanger)
				return
			}
			if relayed > 0 && localOK > 0 {
				a.showToast(fmt.Sprintf("%s (%d)", tr("Wake-on-LAN sent (local + relay)"), sent), badgeSuccess)
				return
			}
			if relayed > 0 {
				a.showToast(fmt.Sprintf("%s (%d)", tr("Wake-on-LAN sent via relay"), sent), badgeSuccess)
				return
			}
			if relayFail > 0 {
				a.showToast(fmt.Sprintf("%s (%d)", tr("Sent local LAN wake only (remote relay failed)"), sent), badgeAccent)
				return
			}
			a.showToast(fmt.Sprintf("%s (%d)", tr("Wake-on-LAN sent (local LAN)"), sent), badgeSuccess)
		})
	}()
}
