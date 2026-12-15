package buildinfo

import (
	"strconv"
	"strings"
)

// Version is the current DeskPeer release version shared by the Go binaries
// (deskpeer-agent, deskpeer-server, etc.) and kept in lockstep with mygo.json
// by TestReleaseVersionSyncContract.
const Version = "0.1.28"

// versionOverride can be set via -ldflags "-X syngnat.top/deskpeer/internal/buildinfo.versionOverride=..."
// or in tests.
var versionOverride string

// AppVersion returns the normalized application version string (without leading "v").
func AppVersion() string {
	v := NormalizeVersion(versionOverride)
	if v != "" {
		return v
	}
	return NormalizeVersion(Version)
}

// NormalizeVersion trims whitespace and a leading "v"/"V", returning "" if invalid
// or longer than 32 characters.
func NormalizeVersion(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" || len(s) > 32 {
		return ""
	}
	hasDigit := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '+' || r == '_':
		default:
			return ""
		}
	}
	if !hasDigit {
		return ""
	}
	return s
}

// CompareVersions compares two semver-like version strings (e.g. "0.1.18" vs "v0.1.19").
// Returns -1 if a < b, 0 if equal, +1 if a > b. Prerelease tags sort before final releases.
func CompareVersions(a, b string) int {
	a = NormalizeVersion(a)
	b = NormalizeVersion(b)
	if a == b {
		return 0
	}
	if a == "" {
		return -1
	}
	if b == "" {
		return 1
	}
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	aCore, aPre, aHasPre := strings.Cut(a, "-")
	bCore, bPre, bHasPre := strings.Cut(b, "-")

	aParts := strings.Split(aCore, ".")
	bParts := strings.Split(bCore, ".")
	n := len(aParts)
	if len(bParts) > n {
		n = len(bParts)
	}
	for i := 0; i < n; i++ {
		var ai, bi int
		if i < len(aParts) {
			ai, _ = strconv.Atoi(aParts[i])
		}
		if i < len(bParts) {
			bi, _ = strconv.Atoi(bParts[i])
		}
		if ai < bi {
			return -1
		}
		if ai > bi {
			return 1
		}
	}
	if !aHasPre && !bHasPre {
		return 0
	}
	if aHasPre && !bHasPre {
		return -1
	}
	if !aHasPre && bHasPre {
		return 1
	}
	return strings.Compare(aPre, bPre)
}

// IsOutdated reports whether hostVersion is a known, strictly older version than latestVersion.
func IsOutdated(hostVersion, latestVersion string) bool {
	h := NormalizeVersion(hostVersion)
	l := NormalizeVersion(latestVersion)
	if h == "" || l == "" {
		return false
	}
	return CompareVersions(h, l) < 0
}

// MaxVersion returns the newer of a and b (normalized, without leading "v").
func MaxVersion(a, b string) string {
	na := NormalizeVersion(a)
	nb := NormalizeVersion(b)
	if na == "" {
		return nb
	}
	if nb == "" {
		return na
	}
	if CompareVersions(na, nb) >= 0 {
		return na
	}
	return nb
}
