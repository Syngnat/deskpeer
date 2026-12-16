package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
)

// runAgentsCommand implements `deskpeer-agent agents list|detect|enable|disable|allow-dir|remove-dir|allow-external`.
func runAgentsCommand(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: deskpeer-agent agents list|detect|enable|disable|allow-dir|remove-dir|allow-external [--json]")
	}
	policyPath := agentcli.EffectivePolicyPath()
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch sub {
	case "list", "detect":
		fs := flag.NewFlagSet(sub, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := fs.Parse(rest); err != nil {
			return fmt.Errorf("usage: deskpeer-agent agents %s [--json]: %w", sub, err)
		}
		policy, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			return err
		}
		if sub == "detect" {
			agentcli.ClearDetectionCache()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		detected := agentcli.DetectWithPolicy(ctx, policy)
		cancel()
		if *asJSON {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			return enc.Encode(struct {
				PolicyPath string                   `json:"policy_path"`
				Policy     agentcli.Policy          `json:"policy"`
				Agents     []agentcli.DetectedAgent `json:"agents"`
			}{
				PolicyPath: policyPath,
				Policy:     policy,
				Agents:     detected,
			})
		}
		fmt.Fprintf(out, "Agent CLI Mode: %s (allow_external_guest=%t)\n", boolLabel(policy.Enabled, "enabled", "disabled"), policy.AllowExternalGuest)
		fmt.Fprintf(out, "Policy Path:    %s\n", policyPath)
		if len(policy.AllowedRoots) == 0 {
			fmt.Fprintln(out, "Allowed Roots:  (none; add with `deskpeer-agent agents allow-dir <path>`)")
		} else {
			fmt.Fprintln(out, "Allowed Roots:")
			for _, r := range policy.AllowedRoots {
				fmt.Fprintf(out, "  - %s\n", r)
			}
		}
		fmt.Fprintln(out, "Agents:")
		for _, a := range detected {
			status := "not installed"
			if a.Available {
				if a.Version != "" {
					status = fmt.Sprintf("installed (%s)", a.Version)
				} else {
					status = "installed"
				}
			}
			en := "disabled"
			if a.Enabled {
				en = "enabled"
			}
			fmt.Fprintf(out, "  - %-10s [%s] %s", a.ID, en, status)
			if a.BinaryPath != "" {
				fmt.Fprintf(out, " -> %s", a.BinaryPath)
			}
			fmt.Fprintln(out)
		}
		return nil

	case "enable", "disable":
		enable := sub == "enable"
		policy, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			return err
		}
		if len(rest) == 0 {
			policy.Enabled = enable
			if err := agentcli.SavePolicy(policyPath, policy); err != nil {
				return err
			}
			fmt.Fprintf(out, "Agent CLI mode %s.\n", boolLabel(enable, "enabled", "disabled"))
			return nil
		}
		agentID := strings.ToLower(strings.TrimSpace(rest[0]))
		if err := policy.SetAgentEnabled(agentID, enable); err != nil {
			return err
		}
		if err := agentcli.SavePolicy(policyPath, policy); err != nil {
			return err
		}
		fmt.Fprintf(out, "Agent %q %s.\n", agentID, boolLabel(enable, "enabled", "disabled"))
		return nil

	case "allow-dir":
		if len(rest) == 0 {
			return errors.New("usage: deskpeer-agent agents allow-dir <directory>")
		}
		policy, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			return err
		}
		added, err := policy.AddAllowedRoot(rest[0])
		if err != nil {
			return err
		}
		if err := agentcli.SavePolicy(policyPath, policy); err != nil {
			return err
		}
		fmt.Fprintf(out, "Allowed workspace directory added: %s\n", added)
		return nil

	case "remove-dir":
		if len(rest) == 0 {
			return errors.New("usage: deskpeer-agent agents remove-dir <directory>")
		}
		policy, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			return err
		}
		if !policy.RemoveAllowedRoot(rest[0]) {
			return fmt.Errorf("directory %q is not in allowed roots", rest[0])
		}
		if err := agentcli.SavePolicy(policyPath, policy); err != nil {
			return err
		}
		fmt.Fprintf(out, "Allowed workspace directory removed: %s\n", rest[0])
		return nil

	case "allow-external":
		if len(rest) == 0 {
			return errors.New("usage: deskpeer-agent agents allow-external on|off")
		}
		var allow bool
		switch strings.ToLower(strings.TrimSpace(rest[0])) {
		case "on", "true", "1":
			allow = true
		case "off", "false", "0":
			allow = false
		default:
			return errors.New("usage: deskpeer-agent agents allow-external on|off")
		}
		policy, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			return err
		}
		policy.AllowExternalGuest = allow
		if err := agentcli.SavePolicy(policyPath, policy); err != nil {
			return err
		}
		fmt.Fprintf(out, "External guest Agent CLI access %s.\n", boolLabel(allow, "enabled", "disabled"))
		return nil

	default:
		return fmt.Errorf("unknown agents command %q (want list|detect|enable|disable|allow-dir|remove-dir|allow-external)", sub)
	}
}
