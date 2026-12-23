package consent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const PromptTimeout = 30 * time.Second

var ErrDialogUnavailable = errors.New("local approval dialog is unavailable")

type Decision struct {
	Allowed         bool
	Permissions     protocol.Permissions
	TrustController bool
}

func (d Decision) Normalized() Decision {
	if !d.Allowed {
		d.Permissions = protocol.Permissions{}
		d.TrustController = false
		return d
	}
	if d.Permissions.AgentCLI && !d.Permissions.Screen {
		d.Permissions = protocol.AgentOnlyPermissions()
		d.TrustController = false
		return d
	}
	if d.Permissions.Terminal && !d.Permissions.Screen && !d.Permissions.Mouse && !d.Permissions.Keyboard && !d.Permissions.Files && !d.Permissions.AgentCLI {
		d.Permissions = protocol.ShellOnlyPermissions()
		d.TrustController = false
		return d
	}
	if d.Permissions.Files && !d.Permissions.Screen && !d.Permissions.Mouse && !d.Permissions.Keyboard && !d.Permissions.Terminal && !d.Permissions.AgentCLI {
		d.Permissions = protocol.FilesOnlyPermissions()
		d.TrustController = false
		return d
	}
	if d.Permissions.PortForward && !d.Permissions.Screen && !d.Permissions.Mouse && !d.Permissions.Keyboard && !d.Permissions.Terminal && !d.Permissions.Files && !d.Permissions.AgentCLI {
		d.Permissions = protocol.PortForwardOnlyPermissions()
		d.TrustController = false
		return d
	}
	d.Permissions = d.Permissions.OrAllWhenEmpty()
	return d
}

type Request struct {
	SessionID             string
	SessionKind           string
	ControllerID          string
	ControllerName        string
	ControllerOS          string
	ControllerEmail       string
	ControllerFingerprint string
	TransportHint         string
	TargetID              string
	Permissions           protocol.Permissions
}

func (r Request) IsAgentCLI() bool {
	return protocol.NormalizeSessionKind(r.SessionKind) == protocol.SessionKindAgent
}

func (r Request) IsShell() bool {
	return protocol.NormalizeSessionKind(r.SessionKind) == protocol.SessionKindShell
}

func (r Request) IsFiles() bool {
	return protocol.NormalizeSessionKind(r.SessionKind) == protocol.SessionKindFiles
}

func (r Request) IsPortForward() bool {
	return protocol.NormalizeSessionKind(r.SessionKind) == protocol.SessionKindPortForward
}

func (r Request) NormalizedPermissions() protocol.Permissions {
	if r.IsAgentCLI() {
		return protocol.AgentOnlyPermissions()
	}
	if r.IsShell() {
		return protocol.ShellOnlyPermissions()
	}
	if r.IsFiles() {
		return protocol.FilesOnlyPermissions()
	}
	if r.IsPortForward() {
		return protocol.PortForwardOnlyPermissions()
	}
	return r.Permissions.OrAllWhenEmpty()
}

type Prompter interface {
	Ask(ctx context.Context, request Request) (Decision, error)
}

type dialogText struct {
	Caption          string
	Heading          string
	Subheading       string
	Question         string
	Body             string
	DeviceLabel      string
	SessionLabel     string
	PermissionTitle  string
	PermissionScreen string
	PermissionInput  string
	PermissionOther  string
	Countdown        string
	Reject           string
	Allow            string
	Unknown          string
}

var chineseDialogText = dialogText{
	Caption:          "DeskPeer 安全确认",
	Heading:          "远程控制请求",
	Subheading:       "来自另一台 DeskPeer 设备",
	Question:         "允许这台设备控制本机吗？",
	Body:             "只在你本人发起连接时允许。同意后，对方可以实时查看屏幕并操作鼠标、键盘。",
	DeviceLabel:      "控制方设备",
	SessionLabel:     "会话标识",
	PermissionTitle:  "允许范围",
	PermissionScreen: "查看屏幕",
	PermissionInput:  "使用鼠标与键盘",
	PermissionOther:  "剪贴板、声音和文件（如已开启）",
	Countdown:        "%d 秒后自动拒绝",
	Reject:           "拒绝",
	Allow:            "允许本次控制",
	Unknown:          "未知",
}

var englishDialogText = dialogText{
	Caption:          "DeskPeer security check",
	Heading:          "Remote control request",
	Subheading:       "From another DeskPeer device",
	Question:         "Allow this device to control this PC?",
	Body:             "Allow only if you initiated this connection. The controller will be able to view this screen and use the mouse and keyboard.",
	DeviceLabel:      "Controller",
	SessionLabel:     "Session",
	PermissionTitle:  "Allowed scope",
	PermissionScreen: "View the screen",
	PermissionInput:  "Use the mouse and keyboard",
	PermissionOther:  "Clipboard, audio, and files (when enabled)",
	Countdown:        "Automatically declines in %d seconds",
	Reject:           "Decline",
	Allow:            "Allow this session",
	Unknown:          "unknown",
}

var chineseAgentDialogText = dialogText{
	Caption:          "DeskPeer 安全确认",
	Heading:          "远程 Agent CLI 请求",
	Subheading:       "来自另一台 DeskPeer 设备",
	Question:         "允许这台设备通过远程 Agent CLI 连接本机吗？",
	Body:             "仅限 Agent CLI 模式（无屏幕画面、无键鼠控制、无自由终端）。只在你本人发起连接时允许。",
	DeviceLabel:      "控制方设备",
	SessionLabel:     "会话标识",
	PermissionTitle:  "允许范围",
	PermissionScreen: "仅运行本机白名单 Agent CLI（无屏幕画面）",
	PermissionInput:  "仅限允许的工作目录（无键鼠、无剪贴板/文件）",
	PermissionOther:  "不包含自由登录 Shell",
	Countdown:        "%d 秒后自动拒绝",
	Reject:           "拒绝",
	Allow:            "允许本次 Agent 会话",
	Unknown:          "未知",
}

var englishAgentDialogText = dialogText{
	Caption:          "DeskPeer security check",
	Heading:          "Remote Agent CLI request",
	Subheading:       "From another DeskPeer device",
	Question:         "Allow this device to start a remote Agent CLI session?",
	Body:             "Agent CLI only (no screen, no mouse/keyboard, no free shell). Allow only if you initiated this connection.",
	DeviceLabel:      "Controller",
	SessionLabel:     "Session",
	PermissionTitle:  "Allowed scope",
	PermissionScreen: "Whitelisted Agent CLIs only (no screen access)",
	PermissionInput:  "Allowed workspace directories only (no input, clipboard, or files)",
	PermissionOther:  "No free login shell",
	Countdown:        "Automatically declines in %d seconds",
	Reject:           "Decline",
	Allow:            "Allow Agent session",
	Unknown:          "unknown",
}

var chineseShellDialogText = dialogText{
	Caption:          "DeskPeer 安全确认",
	Heading:          "远程 Shell 终端请求",
	Subheading:       "来自另一台 DeskPeer 设备",
	Question:         "允许这台设备在本机打开交互式远程 Shell 吗？",
	Body:             "仅限命令行 Shell 模式（可执行任意命令；无屏幕画面、无键鼠控制、无文件传输）。只在你本人信任并确认时允许。",
	DeviceLabel:      "控制方设备",
	SessionLabel:     "会话标识",
	PermissionTitle:  "允许范围",
	PermissionScreen: "交互式命令行 Shell（高权限命令执行）",
	PermissionInput:  "支持剪贴板文本粘贴（无屏幕/键鼠控制）",
	PermissionOther:  "不包含文件传输与音频",
	Countdown:        "%d 秒后自动拒绝",
	Reject:           "拒绝",
	Allow:            "允许远程 Shell",
	Unknown:          "未知",
}

var englishShellDialogText = dialogText{
	Caption:          "DeskPeer security check",
	Heading:          "Remote Shell request",
	Subheading:       "From another DeskPeer device",
	Question:         "Allow this device to open an interactive Remote Shell?",
	Body:             "Interactive command-line shell only (can execute arbitrary commands; no screen, input, or files). Allow only if you initiated and trust this connection.",
	DeviceLabel:      "Controller",
	SessionLabel:     "Session",
	PermissionTitle:  "Allowed scope",
	PermissionScreen: "Interactive OS command-line shell (command execution)",
	PermissionInput:  "Clipboard text only (no screen, mouse, or keyboard)",
	PermissionOther:  "No file transfer or audio",
	Countdown:        "Automatically declines in %d seconds",
	Reject:           "Decline",
	Allow:            "Allow Remote Shell",
	Unknown:          "unknown",
}

var chineseFilesDialogText = dialogText{
	Caption:          "DeskPeer 安全确认",
	Heading:          "远程文件传输请求",
	Subheading:       "来自另一台 DeskPeer 设备",
	Question:         "允许这台设备浏览并传输本机文件吗？",
	Body:             "仅限文件传输模式（无屏幕画面、无键鼠控制、无远程终端）。只在你本人发起连接时允许。",
	DeviceLabel:      "控制方设备",
	SessionLabel:     "会话标识",
	PermissionTitle:  "允许范围",
	PermissionScreen: "浏览、上传、下载与管理本机文件",
	PermissionInput:  "不包含屏幕共享与键鼠控制",
	PermissionOther:  "不包含远程 Shell 与音频",
	Countdown:        "%d 秒后自动拒绝",
	Reject:           "拒绝",
	Allow:            "允许文件传输",
	Unknown:          "未知",
}

var englishFilesDialogText = dialogText{
	Caption:          "DeskPeer security check",
	Heading:          "Remote File Transfer request",
	Subheading:       "From another DeskPeer device",
	Question:         "Allow this device to browse and transfer files?",
	Body:             "File transfer only (no screen sharing, no mouse/keyboard, no shell). Allow only if you initiated this connection.",
	DeviceLabel:      "Controller",
	SessionLabel:     "Session",
	PermissionTitle:  "Allowed scope",
	PermissionScreen: "Browse, upload, download, and manage files",
	PermissionInput:  "No screen sharing or mouse/keyboard control",
	PermissionOther:  "No remote shell or audio",
	Countdown:        "Automatically declines in %d seconds",
	Reject:           "Decline",
	Allow:            "Allow File Transfer",
	Unknown:          "unknown",
}

var chinesePortForwardDialogText = dialogText{
	Caption:          "DeskPeer 安全确认",
	Heading:          "端口转发请求",
	Subheading:       "来自另一台 DeskPeer 设备",
	Question:         "允许这台设备通过本机建立 TCP 端口转发隧道吗？",
	Body:             "仅限端口映射模式（可转发本机或可达内网的 TCP 端口；无屏幕画面、无键鼠控制、无文件访问）。只在你信任并确认时允许。",
	DeviceLabel:      "控制方设备",
	SessionLabel:     "会话标识",
	PermissionTitle:  "允许范围",
	PermissionScreen: "建立双向 TCP 端口转发隧道（受本机安全策略约束）",
	PermissionInput:  "不包含屏幕共享与键鼠控制",
	PermissionOther:  "不包含文件传输、远程 Shell 与音频",
	Countdown:        "%d 秒后自动拒绝",
	Reject:           "拒绝",
	Allow:            "允许端口转发",
	Unknown:          "未知",
}

var englishPortForwardDialogText = dialogText{
	Caption:          "DeskPeer security check",
	Heading:          "Port Forwarding request",
	Subheading:       "From another DeskPeer device",
	Question:         "Allow this device to establish TCP port forwarding tunnels?",
	Body:             "Port forwarding only (forwards reachable TCP ports under host policy; no screen sharing, input, or file access). Allow only if you trust this request.",
	DeviceLabel:      "Controller",
	SessionLabel:     "Session",
	PermissionTitle:  "Allowed scope",
	PermissionScreen: "Bidirectional TCP port forwarding (governed by host policy)",
	PermissionInput:  "No screen sharing or mouse/keyboard control",
	PermissionOther:  "No file transfer, remote shell, or audio",
	Countdown:        "Automatically declines in %d seconds",
	Reject:           "Decline",
	Allow:            "Allow Port Forwarding",
	Unknown:          "unknown",
}

func New() Prompter {
	if envFlag("DESKPEER_AUTO_APPROVE_ATTENDED") {
		return autoPrompter{}
	}
	return newPlatformPrompter()
}

type autoPrompter struct{}

func (autoPrompter) Ask(ctx context.Context, request Request) (Decision, error) {
	if err := ctx.Err(); err != nil {
		return Decision{}, err
	}
	return Decision{Allowed: true, Permissions: request.NormalizedPermissions()}.Normalized(), nil
}

func dialogTexts() dialogText {
	return dialogTextsFor(Request{})
}

func dialogTextsFor(request Request) dialogText {
	isEnglish := false
	switch strings.ToLower(strings.TrimSpace(os.Getenv("DESKPEER_CONSENT_LANGUAGE"))) {
	case "en", "en-us", "en-gb", "english":
		isEnglish = true
	}
	if request.IsAgentCLI() {
		if isEnglish {
			return englishAgentDialogText
		}
		return chineseAgentDialogText
	}
	if request.IsShell() {
		if isEnglish {
			return englishShellDialogText
		}
		return chineseShellDialogText
	}
	if request.IsFiles() {
		if isEnglish {
			return englishFilesDialogText
		}
		return chineseFilesDialogText
	}
	if request.IsPortForward() {
		if isEnglish {
			return englishPortForwardDialogText
		}
		return chinesePortForwardDialogText
	}
	if isEnglish {
		return englishDialogText
	}
	return chineseDialogText
}

func promptText(request Request) string {
	text := dialogTextsFor(request)
	return fmt.Sprintf("%s\n\n%s: %s\n%s: %s\n\n%s\n\n%s\n• %s\n• %s\n• %s", text.Question, text.DeviceLabel, shortID(request.ControllerID, text.Unknown), text.SessionLabel, shortID(request.SessionID, text.Unknown), text.Body, text.PermissionTitle, text.PermissionScreen, text.PermissionInput, text.PermissionOther)
}

func shortID(value, unknown string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return unknown
	}
	if len(value) <= 8 {
		return value
	}
	return value[:8] + "…"
}

func envFlag(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
