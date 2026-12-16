//go:build !windows && !darwin

package agentapp

func defaultServiceAgentLogPath() string { return "" }

func finalizeServiceAgentLogFile(_ string) {}
