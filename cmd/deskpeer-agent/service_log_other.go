//go:build !windows && !darwin

package main

func defaultServiceAgentLogPath() string { return "" }

func finalizeServiceAgentLogFile(_ string) {}
