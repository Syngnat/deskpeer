package consent

import (
	"context"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestPromptTextAndAutoApproval(t *testing.T) {
	text := promptText(Request{SessionID: "session-12345678", ControllerID: "controller-12345678"})
	for _, want := range []string{"允许这台设备控制本机吗？", "控制方设备", "会话标识", "查看屏幕", "剪贴板、声音和文件"} {
		if !strings.Contains(text, want) {
			t.Fatalf("prompt = %q, missing %q", text, want)
		}
	}
	t.Setenv("DESKPEER_CONSENT_LANGUAGE", "en")
	english := promptText(Request{SessionID: "session-12345678", ControllerID: "controller-12345678"})
	if !strings.Contains(english, "Allow this device to control this PC?") {
		t.Fatalf("english prompt = %q", english)
	}
	t.Setenv("DESKPEER_AUTO_APPROVE_ATTENDED", "1")
	decision, err := New().Ask(context.Background(), Request{})
	if err != nil || !decision.Allowed || !decision.Permissions.Screen {
		t.Fatalf("auto approval = %#v %v", decision, err)
	}
}

func TestAgentSessionConsentDoesNotEscalateToScreenOrTrust(t *testing.T) {
	req := Request{
		SessionID:    "session-agent-1",
		SessionKind:  protocol.SessionKindAgent,
		ControllerID: "ctrl-12345678",
		Permissions:  protocol.AllPermissions(),
	}
	perms := req.NormalizedPermissions()
	if !perms.AgentCLI || perms.Screen || perms.Mouse || perms.Keyboard || perms.Terminal || perms.Files || perms.Clipboard {
		t.Fatalf("NormalizedPermissions() for agent session leaked non-agent perms: %+v", perms)
	}

	dec := Decision{
		Allowed:         true,
		Permissions:     protocol.AgentOnlyPermissions(),
		TrustController: true,
	}.Normalized()
	if !dec.Permissions.AgentCLI || dec.Permissions.Screen || dec.TrustController {
		t.Fatalf("Decision.Normalized() for agent session escalated: %+v", dec)
	}

	zh := promptText(req)
	for _, want := range []string{"AI Agent", "无屏幕画面", "无自由终端"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("zh agent prompt missing %q: %q", want, zh)
		}
	}
	if strings.Contains(zh, "实时查看屏幕并操作鼠标、键盘") {
		t.Fatalf("zh agent prompt leaked desktop control wording: %q", zh)
	}

	t.Setenv("DESKPEER_CONSENT_LANGUAGE", "en")
	en := promptText(req)
	for _, want := range []string{"AI Agent only", "no screen", "no free shell"} {
		if !strings.Contains(en, want) {
			t.Fatalf("en agent prompt missing %q: %q", want, en)
		}
	}

	t.Setenv("DESKPEER_AUTO_APPROVE_ATTENDED", "1")
	autoDec, err := New().Ask(context.Background(), req)
	if err != nil || !autoDec.Allowed || !autoDec.Permissions.AgentCLI || autoDec.Permissions.Screen {
		t.Fatalf("auto approval for agent session = %+v err=%v", autoDec, err)
	}
}
