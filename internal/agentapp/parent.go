package agentapp

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

func startParentWatch(logger *slog.Logger) {
	raw := strings.TrimSpace(os.Getenv("DESKPEER_PARENT_PID"))
	if raw == "" {
		return
	}
	pid, err := strconv.Atoi(raw)
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return
	}
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if parentProcessAlive(pid) {
				continue
			}
			logger.Info("parent process exited; stopping managed agent", "parent_pid", pid)
			time.Sleep(100 * time.Millisecond)
			os.Exit(0)
		}
	}()
}
