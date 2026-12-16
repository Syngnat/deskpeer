package winlock

import "strings"

// IsEmbeddedAgentCommandLine reports whether a Windows process command line
// invokes the unified DeskPeer executable in host-agent mode ("--agent").
func IsEmbeddedAgentCommandLine(commandLine string) bool {
	tokens := splitWindowsServiceArgs(commandLine)
	for i := 1; i < len(tokens); i++ {
		if strings.EqualFold(strings.TrimSpace(tokens[i]), "--agent") {
			return true
		}
	}
	return false
}
