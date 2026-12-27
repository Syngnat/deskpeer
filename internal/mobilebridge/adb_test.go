package mobilebridge

import (
	"context"
	"strings"
	"testing"
)

func TestParseADBDevicesOutputAndValidateSerial(t *testing.T) {
	raw := "List of devices attached\n" +
		"R5CT123456A            device usb:1-2 product:b0qzcx model:SM_S9080 device:b0q transport_id:3\n" +
		"192.168.1.55:5555      offline transport_id:4\n"
	devs := ParseADBDevicesOutput(raw)
	if len(devs) != 2 {
		t.Fatalf("expected 2 devices, got %+v", devs)
	}
	if devs[0].Serial != "R5CT123456A" || devs[0].Model != "SM S9080" || devs[0].State != "device" {
		t.Fatalf("unexpected dev 0: %+v", devs[0])
	}
	if devs[1].Serial != "192.168.1.55:5555" || devs[1].State != "offline" {
		t.Fatalf("unexpected dev 1: %+v", devs[1])
	}
	if _, err := ValidateSerial("192.168.1.55:5555"); err != nil {
		t.Fatalf("expected valid tcp serial: %v", err)
	}
	for _, bad := range []string{"", "-exec", "abc;rm -rf /", "a b"} {
		if _, err := ValidateSerial(bad); err == nil {
			t.Fatalf("expected invalid serial %q rejected", bad)
		}
	}
}

func TestParseAndroidHierarchyXMLRedactsPasswordsAndComputesCenters(t *testing.T) {
	xmlData := `UI hierchary dumped to: /dev/tty
<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" text="" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]" enabled="true">
    <node index="0" text="Sign In" resource-id="com.app:id/btn_login" class="android.widget.Button" clickable="true" enabled="true" bounds="[100,400][500,520]" />
    <node index="1" text="super-secret-pass" resource-id="com.app:id/et_pass" class="android.widget.EditText" clickable="true" focused="true" password="true" enabled="true" bounds="[100,200][900,320]" />
  </node>
</hierarchy>`
	nodes := ParseAndroidHierarchyXML([]byte(xmlData), 50, true)
	if len(nodes) < 3 {
		t.Fatalf("expected root + 2 interactive nodes, got %+v", nodes)
	}
	var foundBtn, foundPass bool
	for _, n := range nodes {
		if n.ID == "com.app:id/btn_login" {
			foundBtn = true
			if n.CenterX != 300 || n.CenterY != 460 || n.Role != "button" {
				t.Fatalf("unexpected button node: %+v", n)
			}
		}
		if n.ID == "com.app:id/et_pass" {
			foundPass = true
			if strings.Contains(n.Value, "secret") || strings.Contains(n.Name, "secret") {
				t.Fatalf("password field leaked secret: %+v", n)
			}
		}
	}
	if !foundBtn || !foundPass {
		t.Fatalf("missing expected nodes: btn=%v pass=%v nodes=%+v", foundBtn, foundPass, nodes)
	}
}

func TestExecuteActionDispatchesTapAndAutoSelectsOnlineSerial(t *testing.T) {
	var seen [][]string
	fakeRun := func(_ context.Context, args ...string) ([]byte, error) {
		seen = append(seen, append([]string(nil), args...))
		if len(args) >= 1 && args[0] == "devices" {
			return []byte("List of devices attached\nEMU-5554 device model:Pixel_9\n"), nil
		}
		return []byte("ok"), nil
	}
	resp, err := ExecuteAction(context.Background(), "", ActionRequest{Action: "tap", X: 320, Y: 640}, fakeRun)
	if err != nil || !resp.OK || resp.Serial != "EMU-5554" {
		t.Fatalf("ExecuteAction tap failed: resp=%+v err=%v", resp, err)
	}
	if len(seen) != 2 || strings.Join(seen[1], " ") != "-s EMU-5554 shell input tap 320 640" {
		t.Fatalf("unexpected adb args: %+v", seen)
	}
}

func TestExecuteActionBlocksADBShellInjection(t *testing.T) {
	noopRun := func(_ context.Context, args ...string) ([]byte, error) {
		t.Fatalf("runner must not be called on rejected injection input: %v", args)
		return nil, nil
	}
	if _, err := ExecuteAction(context.Background(), "EMU-5554", ActionRequest{Action: "type", Text: "hello\nid"}, noopRun); err == nil {
		t.Fatal("expected newline in mobile type rejected")
	}
	for _, badPkg := range []string{"com.app$(id)", "com.app`id`", "com.app;rm", "notapkg", "com.app>out"} {
		if _, err := ExecuteAction(context.Background(), "EMU-5554", ActionRequest{Action: "launch_app", Package: badPkg}, noopRun); err == nil {
			t.Fatalf("expected malicious package %q rejected", badPkg)
		}
	}
	for _, badKey := range []string{"KEYCODE_HOME;id", "KEYCODE_$(id)", "KEYCODE_HOME && id", "99999"} {
		if _, err := ExecuteAction(context.Background(), "EMU-5554", ActionRequest{Action: "key", Key: badKey}, noopRun); err == nil {
			t.Fatalf("expected malicious key %q rejected", badKey)
		}
	}
}
