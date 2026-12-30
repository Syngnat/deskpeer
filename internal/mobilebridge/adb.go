package mobilebridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/uiauto"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	defaultADBTimeout = 12 * time.Second
	maxADBOutputBytes = 4 << 20
	maxMobileNodes    = 300
)

var (
	ErrADBNotFound    = errors.New("adb executable not found on host PATH")
	ErrInvalidSerial  = errors.New("invalid Android device serial")
	boundsRectPattern = regexp.MustCompile(`\[(\d+),(\d+)\]\[(\d+),(\d+)\]`)
	androidPackageRe  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`)
	androidKeycodeRe  = regexp.MustCompile(`^KEYCODE_[A-Z0-9_]{1,40}$`)
)

// ActionRequest is the JSON payload sent inside ControlMobileActionRequest.MobilePayload.
type ActionRequest struct {
	Action          string `json:"action"` // screenshot | ui_tree | tap | swipe | type | key | launch_app | shell
	X               int    `json:"x,omitempty"`
	Y               int    `json:"y,omitempty"`
	EndX            int    `json:"end_x,omitempty"`
	EndY            int    `json:"end_y,omitempty"`
	DurationMs      int    `json:"duration_ms,omitempty"`
	Text            string `json:"text,omitempty"`
	Key             string `json:"key,omitempty"`
	Package         string `json:"package,omitempty"`
	Command         string `json:"command,omitempty"`
	MaxWidth        int    `json:"max_width,omitempty"`
	Quality         int    `json:"quality,omitempty"`
	MaxNodes        int    `json:"max_nodes,omitempty"`
	InteractiveOnly *bool  `json:"interactive_only,omitempty"`
}

// ActionResponse is the JSON payload returned inside ControlMobileActionResult.MobilePayload.
type ActionResponse struct {
	OK       bool                  `json:"ok"`
	Action   string                `json:"action"`
	Serial   string                `json:"serial,omitempty"`
	Output   string                `json:"output,omitempty"`
	MimeType string                `json:"mime_type,omitempty"`
	Base64   string                `json:"base64,omitempty"`
	Width    int                   `json:"width,omitempty"`
	Height   int                   `json:"height,omitempty"`
	Nodes    []protocol.UITreeNode `json:"nodes,omitempty"`
	Message  string                `json:"message,omitempty"`
}

// Runner abstracts adb command invocation for deterministic unit testing.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// ValidateSerial rejects empty, flag-prefixed, or shell-metacharacter ADB serials.
func ValidateSerial(serial string) (string, error) {
	s := strings.TrimSpace(serial)
	if s == "" || len(s) > 128 || strings.HasPrefix(s, "-") {
		return "", ErrInvalidSerial
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9',
			r == '.', r == '_', r == '-', r == ':', r == '@':
		default:
			return "", ErrInvalidSerial
		}
	}
	return s, nil
}

func defaultRunner(parent context.Context, args ...string) ([]byte, error) {
	if winlock.IsRunningAsSystem() {
		return nil, errors.New("android ADB bridge is disabled while running under Windows LocalSystem service; run DeskPeer in an interactive user session")
	}
	bin, err := exec.LookPath("adb")
	if err != nil {
		return nil, ErrADBNotFound
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, defaultADBTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	mediaexec.ConfigureProcess(cmd)
	cmd.Env = terminal.SanitizeChildEnv(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("adb: %s (%w)", errMsg, err)
		}
		return nil, fmt.Errorf("adb: %w", err)
	}
	if stdout.Len() > maxADBOutputBytes {
		return stdout.Bytes()[:maxADBOutputBytes], nil
	}
	return stdout.Bytes(), nil
}

// ListDevices enumerates USB/Wi-Fi Android devices attached to this host via `adb devices -l`.
func ListDevices(ctx context.Context, run Runner) ([]protocol.MobileDeviceInfo, error) {
	if run == nil {
		run = defaultRunner
	}
	out, err := run(ctx, "devices", "-l")
	if err != nil {
		return nil, err
	}
	return ParseADBDevicesOutput(string(out)), nil
}

// ParseADBDevicesOutput parses `adb devices -l` lines into MobileDeviceInfo records.
func ParseADBDevicesOutput(raw string) []protocol.MobileDeviceInfo {
	var out []protocol.MobileDeviceInfo
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "List of devices") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			continue
		}
		dev := protocol.MobileDeviceInfo{
			Serial: fields[0],
			State:  fields[1],
		}
		for _, tok := range fields[2:] {
			k, v, ok := strings.Cut(tok, ":")
			if !ok {
				continue
			}
			switch k {
			case "model":
				dev.Model = strings.ReplaceAll(v, "_", " ")
			case "product":
				dev.Product = v
			case "device":
				dev.Device = v
			case "transport_id":
				dev.Transport = v
			}
		}
		out = append(out, dev)
	}
	return out
}

// ExecuteAction runs one read-only or interactive action against an ADB-attached Android device.
func ExecuteAction(ctx context.Context, serial string, req ActionRequest, run Runner) (ActionResponse, error) {
	if run == nil {
		run = defaultRunner
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		return ActionResponse{}, errors.New("mobile action is required")
	}
	if strings.TrimSpace(serial) == "" {
		devs, err := ListDevices(ctx, run)
		if err != nil {
			return ActionResponse{}, err
		}
		for _, d := range devs {
			if d.State == "device" {
				serial = d.Serial
				break
			}
		}
		if serial == "" {
			return ActionResponse{}, errors.New("no online Android ADB device found")
		}
	}
	safeSerial, err := ValidateSerial(serial)
	if err != nil {
		return ActionResponse{}, err
	}

	switch action {
	case "screenshot":
		rawPNG, err := run(ctx, "-s", safeSerial, "exec-out", "screencap", "-p")
		if err != nil {
			return ActionResponse{}, err
		}
		img, err := png.Decode(bytes.NewReader(rawPNG))
		if err != nil {
			return ActionResponse{}, fmt.Errorf("decode android screenshot PNG: %w", err)
		}
		maxW := req.MaxWidth
		if maxW <= 0 {
			maxW = 720
		} else if maxW > 1440 {
			maxW = 1440
		}
		qual := req.Quality
		if qual <= 0 {
			qual = 75
		} else if qual < 35 {
			qual = 35
		} else if qual > 95 {
			qual = 95
		}
		scaled := downscaleMobileImage(img, maxW)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: qual}); err != nil {
			return ActionResponse{}, err
		}
		b := scaled.Bounds()
		return ActionResponse{
			OK:       true,
			Action:   action,
			Serial:   safeSerial,
			MimeType: "image/jpeg",
			Base64:   base64.StdEncoding.EncodeToString(buf.Bytes()),
			Width:    b.Dx(),
			Height:   b.Dy(),
		}, nil

	case "ui_tree":
		xmlBytes, err := run(ctx, "-s", safeSerial, "exec-out", "uiautomator", "dump", "/dev/tty")
		if err != nil || !bytes.Contains(xmlBytes, []byte("<hierarchy")) {
			// Fallback to /sdcard dump when /dev/tty is unsupported on older ROMs.
			if _, dErr := run(ctx, "-s", safeSerial, "shell", "uiautomator", "dump", "/sdcard/.deskpeer-ui.xml"); dErr != nil {
				if err != nil {
					return ActionResponse{}, err
				}
				return ActionResponse{}, dErr
			}
			xmlBytes, err = run(ctx, "-s", safeSerial, "exec-out", "cat", "/sdcard/.deskpeer-ui.xml")
			_, _ = run(ctx, "-s", safeSerial, "shell", "rm", "-f", "/sdcard/.deskpeer-ui.xml")
			if err != nil {
				return ActionResponse{}, err
			}
		}
		interactiveOnly := true
		if req.InteractiveOnly != nil {
			interactiveOnly = *req.InteractiveOnly
		}
		nodes := ParseAndroidHierarchyXML(xmlBytes, req.MaxNodes, interactiveOnly)
		return ActionResponse{
			OK:     true,
			Action: action,
			Serial: safeSerial,
			Nodes:  nodes,
		}, nil

	case "tap":
		if _, err := run(ctx, "-s", safeSerial, "shell", "input", "tap", strconv.Itoa(req.X), strconv.Itoa(req.Y)); err != nil {
			return ActionResponse{}, err
		}
		return ActionResponse{OK: true, Action: action, Serial: safeSerial, Message: fmt.Sprintf("Tapped (%d,%d)", req.X, req.Y)}, nil

	case "swipe":
		dur := req.DurationMs
		if dur <= 0 {
			dur = 250
		} else if dur > 5000 {
			dur = 5000
		}
		if _, err := run(ctx, "-s", safeSerial, "shell", "input", "swipe",
			strconv.Itoa(req.X), strconv.Itoa(req.Y),
			strconv.Itoa(req.EndX), strconv.Itoa(req.EndY),
			strconv.Itoa(dur)); err != nil {
			return ActionResponse{}, err
		}
		return ActionResponse{OK: true, Action: action, Serial: safeSerial, Message: "Swiped"}, nil

	case "type":
		if req.Text == "" {
			return ActionResponse{}, errors.New("text is required for mobile type action")
		}
		escaped, escErr := escapeADBInputText(req.Text)
		if escErr != nil {
			return ActionResponse{}, escErr
		}
		if _, err := run(ctx, "-s", safeSerial, "shell", "input", "text", escaped); err != nil {
			return ActionResponse{}, err
		}
		return ActionResponse{OK: true, Action: action, Serial: safeSerial, Message: "Typed text"}, nil

	case "key":
		code := mapAndroidKeyEvent(req.Key)
		if code == "" {
			return ActionResponse{}, fmt.Errorf("unsupported mobile key %q", req.Key)
		}
		if _, err := run(ctx, "-s", safeSerial, "shell", "input", "keyevent", code); err != nil {
			return ActionResponse{}, err
		}
		return ActionResponse{OK: true, Action: action, Serial: safeSerial, Message: "Sent key " + code}, nil

	case "launch_app":
		pkg := strings.TrimSpace(req.Package)
		if len(pkg) == 0 || len(pkg) > 128 || !androidPackageRe.MatchString(pkg) {
			return ActionResponse{}, errors.New("valid Android package name is required")
		}
		out, err := run(ctx, "-s", safeSerial, "shell", "monkey", "-p", pkg, "-c", "android.intent.category.LAUNCHER", "1")
		if err != nil {
			return ActionResponse{}, err
		}
		return ActionResponse{OK: true, Action: action, Serial: safeSerial, Output: strings.TrimSpace(string(out)), Message: "Launched " + pkg}, nil

	case "shell":
		cmdText := strings.TrimSpace(req.Command)
		if cmdText == "" {
			return ActionResponse{}, errors.New("command is required for mobile shell action")
		}
		out, err := run(ctx, "-s", safeSerial, "shell", cmdText)
		if err != nil {
			return ActionResponse{}, err
		}
		txt := string(out)
		if len(txt) > 32*1024 {
			txt = txt[:32*1024] + "\n...[truncated]"
		}
		return ActionResponse{OK: true, Action: action, Serial: safeSerial, Output: txt}, nil

	default:
		return ActionResponse{}, fmt.Errorf("unsupported mobile action %q", req.Action)
	}
}

func escapeADBInputText(s string) (string, error) {
	// Android `input text` passes through /system/bin/sh -c on the device;
	// reject newlines/control characters and shell-escape all metacharacters.
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("mobile type text must not contain newlines or control characters")
		}
		switch r {
		case ' ':
			b.WriteString("%s")
		case '\\', '"', '\'', '&', '|', ';', '<', '>', '(', ')', '$', '`', '!', '*', '?', '{', '}', '[', ']', '~', '#':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), nil
}

func mapAndroidKeyEvent(key string) string {
	k := strings.ToUpper(strings.TrimSpace(key))
	switch k {
	case "HOME":
		return "KEYCODE_HOME"
	case "BACK":
		return "KEYCODE_BACK"
	case "ENTER", "RETURN":
		return "KEYCODE_ENTER"
	case "DEL", "BACKSPACE":
		return "KEYCODE_DEL"
	case "TAB":
		return "KEYCODE_TAB"
	case "ESC", "ESCAPE":
		return "KEYCODE_ESCAPE"
	case "RECENTS", "APP_SWITCH":
		return "KEYCODE_APP_SWITCH"
	case "POWER":
		return "KEYCODE_POWER"
	case "VOLUME_UP":
		return "KEYCODE_VOLUME_UP"
	case "VOLUME_DOWN":
		return "KEYCODE_VOLUME_DOWN"
	default:
		if androidKeycodeRe.MatchString(k) {
			return k
		}
		if n, err := strconv.Atoi(k); err == nil && n >= 0 && n <= 400 {
			return strconv.Itoa(n)
		}
		return ""
	}
}

type androidXMLNode struct {
	Index       string           `xml:"index,attr"`
	Text        string           `xml:"text,attr"`
	ResourceID  string           `xml:"resource-id,attr"`
	Class       string           `xml:"class,attr"`
	ContentDesc string           `xml:"content-desc,attr"`
	Clickable   string           `xml:"clickable,attr"`
	Enabled     string           `xml:"enabled,attr"`
	Focused     string           `xml:"focused,attr"`
	Scrollable  string           `xml:"scrollable,attr"`
	Password    string           `xml:"password,attr"`
	Bounds      string           `xml:"bounds,attr"`
	Children    []androidXMLNode `xml:"node"`
}

type androidHierarchyXML struct {
	Nodes []androidXMLNode `xml:"node"`
}

// ParseAndroidHierarchyXML parses `uiautomator dump` XML into DeskPeer's
// standard UITreeNode slice with password redaction and exact CenterX/CenterY.
func ParseAndroidHierarchyXML(raw []byte, maxNodes int, interactiveOnly bool) []protocol.UITreeNode {
	if maxNodes <= 0 {
		maxNodes = uiauto.DefaultMaxNodes
	} else if maxNodes > maxMobileNodes {
		maxNodes = maxMobileNodes
	}
	idx := bytes.Index(raw, []byte("<hierarchy"))
	if idx >= 0 {
		raw = raw[idx:]
	}
	var doc androidHierarchyXML
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	var out []protocol.UITreeNode
	var walk func(n androidXMLNode, pathID string, depth int)
	walk = func(n androidXMLNode, pathID string, depth int) {
		if len(out) >= maxNodes {
			return
		}
		x, y, w, h, okBounds := parseAndroidBounds(n.Bounds)
		clickable := strings.EqualFold(n.Clickable, "true")
		scrollable := strings.EqualFold(n.Scrollable, "true")
		focused := strings.EqualFold(n.Focused, "true")
		enabled := !strings.EqualFold(n.Enabled, "false")
		isPassword := strings.EqualFold(n.Password, "true")
		role := classifyAndroidClass(n.Class)
		name := strings.TrimSpace(n.ContentDesc)
		val := strings.TrimSpace(n.Text)
		if isPassword {
			val = ""
		}
		if name == "" {
			name = val
		}
		if name == "" {
			name = strings.TrimSpace(n.ResourceID)
		}
		interactive := clickable || scrollable || focused || uiauto.IsInteractiveRole(role)
		if okBounds && w > 0 && h > 0 && (!interactiveOnly || interactive || depth == 0) {
			id := strings.TrimSpace(n.ResourceID)
			if id == "" {
				id = pathID
			}
			out = append(out, uiauto.SanitizeNode(protocol.UITreeNode{
				ID:      id,
				Role:    role,
				Name:    name,
				Value:   val,
				X:       x,
				Y:       y,
				Width:   w,
				Height:  h,
				Enabled: enabled,
				Focused: focused,
				Depth:   depth,
			}))
		}
		for i, ch := range n.Children {
			walk(ch, fmt.Sprintf("%s.%d", pathID, i), depth+1)
		}
	}
	for i, root := range doc.Nodes {
		walk(root, strconv.Itoa(i), 0)
	}
	return out
}

func parseAndroidBounds(s string) (x, y, w, h int, ok bool) {
	m := boundsRectPattern.FindStringSubmatch(s)
	if len(m) != 5 {
		return 0, 0, 0, 0, false
	}
	x1, _ := strconv.Atoi(m[1])
	y1, _ := strconv.Atoi(m[2])
	x2, _ := strconv.Atoi(m[3])
	y2, _ := strconv.Atoi(m[4])
	if x2 <= x1 || y2 <= y1 {
		return 0, 0, 0, 0, false
	}
	return x1, y1, x2 - x1, y2 - y1, true
}

func classifyAndroidClass(cls string) string {
	lower := strings.ToLower(strings.TrimSpace(cls))
	switch {
	case strings.Contains(lower, "edittext"):
		return "edit"
	case strings.Contains(lower, "button"):
		return "button"
	case strings.Contains(lower, "checkbox"):
		return "checkbox"
	case strings.Contains(lower, "switch"):
		return "switch"
	case strings.Contains(lower, "recyclerview"), strings.Contains(lower, "listview"):
		return "list"
	case strings.Contains(lower, "textview"):
		return "text"
	case strings.Contains(lower, "imageview"):
		return "image"
	default:
		return "control"
	}
}

func downscaleMobileImage(src image.Image, maxW int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || sw <= maxW {
		return src
	}
	dw := maxW
	dh := sh * dw / sw
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + y*sh/dh
		for x := 0; x < dw; x++ {
			sx := b.Min.X + x*sw/dw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}
