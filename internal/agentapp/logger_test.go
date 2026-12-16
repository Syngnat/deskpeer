package agentapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentLoggerWritesConfiguredFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "agent.log")
	t.Setenv("DESKPEER_LOG_FILE", path)
	logger, closeLog, err := newAgentLogger()
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hello from agent")
	closeLog()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hello from agent") {
		t.Fatalf("log = %q", data)
	}
}
