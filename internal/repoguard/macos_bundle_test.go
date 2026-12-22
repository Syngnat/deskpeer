package repoguard

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestMacOSBundleDeclaresLSUIElementForUnifiedAgent guards against DeskPeer
// --agent subprocesses birthing as Foreground macOS apps (causing Dock icon
// bounce storms and duplicate Recent Apps tiles) while the GUI promotes itself
// to NSApplicationActivationPolicyRegular on startup.
func TestMacOSBundleDeclaresLSUIElementForUnifiedAgent(t *testing.T) {
	mygoRaw := readRepoFile(t, "mygo.json")
	var cfg struct {
		MacOS struct {
			InfoPlist map[string]any `json:"infoPlist"`
		} `json:"macos"`
	}
	if err := json.Unmarshal([]byte(mygoRaw), &cfg); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if lsui, ok := cfg.MacOS.InfoPlist["LSUIElement"].(bool); !ok || !lsui {
		t.Fatalf("mygo.json macos.infoPlist.LSUIElement = %v, want true so DeskPeer --agent never births as a Foreground Dock app", cfg.MacOS.InfoPlist["LSUIElement"])
	}
	if noSleep, ok := cfg.MacOS.InfoPlist["NSAppSleepDisabled"].(bool); !ok || !noSleep {
		t.Fatalf("mygo.json macos.infoPlist.NSAppSleepDisabled = %v, want true", cfg.MacOS.InfoPlist["NSAppSleepDisabled"])
	}

	releaseYML := readRepoFile(t, ".github", "workflows", "release.yml")
	if !strings.Contains(releaseYML, `plutil -extract LSUIElement raw "$app/Contents/Info.plist" | grep -Fx "true"`) {
		t.Fatal(".github/workflows/release.yml must verify LSUIElement=true in built DeskPeer.app/Contents/Info.plist")
	}

	agentMain := readRepoFile(t, "internal", "agentapp", "main.go")
	runIdx := strings.Index(agentMain, "func Run(")
	runEnd := strings.Index(agentMain[runIdx:], "\nfunc ")
	if runIdx < 0 || runEnd < 0 {
		t.Fatal("could not locate agentapp.Run in internal/agentapp/main.go")
	}
	runBody := agentMain[runIdx : runIdx+runEnd]
	if strings.Contains(runBody, "configureAgentBackgroundPolicy") {
		t.Fatal("internal/agentapp/main.go Run() must not call configureAgentBackgroundPolicy before instance-lock acquisition")
	}
}
