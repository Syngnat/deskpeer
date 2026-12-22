package autostart

import (
	"fmt"
	"html"
	"path/filepath"
	"strings"
)

const (
	SystemdUnitName = "deskpeer-agent.service"
	LaunchdLabel    = "top.syngnat.deskpeer.agent"
)

func RenderSystemdUnit(executable, configPath string) (string, error) {
	command, err := BuildCommand(executable, configPath)
	if err != nil {
		return "", err
	}
	command = strings.ReplaceAll(command, "%", "%%")
	return fmt.Sprintf(`[Unit]
Description=DeskPeer Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s
Restart=on-failure
RestartSec=5
RestartPreventExitStatus=3 4

[Install]
WantedBy=default.target
`, command), nil
}

func RenderLaunchdPlist(executable, configPath, logDir string) (string, error) {
	args, err := CommandArgs(executable, configPath)
	if err != nil {
		return "", err
	}
	var progArgs strings.Builder
	for _, a := range args {
		progArgs.WriteString("    <string>")
		progArgs.WriteString(html.EscapeString(a))
		progArgs.WriteString("</string>\n")
	}
	outPath := html.EscapeString(filepath.Join(logDir, "agent.out.log"))
	errPath := html.EscapeString(filepath.Join(logDir, "agent.err.log"))
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array>
%s  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>DESKPEER_LAUNCHD_AGENT</key><string>1</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>LimitLoadToSessionType</key><string>Aqua</string>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, LaunchdLabel, progArgs.String(), outPath, errPath), nil
}
