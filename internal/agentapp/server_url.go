package agentapp

import "strings"

var legacyDefaultServerURLs = []string{
	"https://signal.syngnat.top:8443",
	"https://signal.syngnat.top",
	"https://signal-direct.syngnat.top:8443",
	"https://signal-direct.syngnat.top",
}

func isLegacyDefaultServerURL(raw string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, legacy := range legacyDefaultServerURLs {
		if strings.EqualFold(trimmed, legacy) {
			return true
		}
	}
	return false
}

// resolveAgentServerURL normalizes blank and retired default signaling URLs
// to defaultServerURL while preserving user-configured custom endpoints.
func resolveAgentServerURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" || isLegacyDefaultServerURL(trimmed) {
		return defaultServerURL
	}
	return trimmed
}
