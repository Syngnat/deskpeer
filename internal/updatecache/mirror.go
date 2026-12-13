package updatecache

import (
	"net/url"
	"strings"
)

// mirrorBaseDefault is the download mirror base URL, generated at build time by
// `deskpeer-buildprep` from the DESKPEER_MIRROR_BASE environment variable into
// the git-ignored mirror_base_build.go. It is deliberately not a constant here:
// the public source tree must never carry a mirror address (the mirror is an
// IP-only host without a filed domain).
//
// Empty means "no mirror configured": SourceAuto then behaves exactly like
// SourceGitHub, so a plain `go build` from a fresh clone still updates.
var mirrorBaseDefault string

// DefaultMirrorBase returns the build-time configured download mirror base URL
// (empty when built without DESKPEER_MIRROR_BASE).
func DefaultMirrorBase() string {
	return strings.TrimRight(strings.TrimSpace(mirrorBaseDefault), "/")
}

// Update source preference values persisted in client preferences.
const (
	// SourceAuto tries the mirror first and falls back to GitHub. Default.
	SourceAuto = "auto"
	// SourceMirror uses the mirror only.
	SourceMirror = "mirror"
	// SourceGitHub uses GitHub only.
	SourceGitHub = "github"
)

// NormalizeSourceMode maps arbitrary user input to one of the Source* values.
func NormalizeSourceMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SourceMirror:
		return SourceMirror
	case SourceGitHub:
		return SourceGitHub
	default:
		return SourceAuto
	}
}

// MirrorURL maps a GitHub release URL to the equivalent mirror URL. It returns
// ("", false) for anything that is not a DeskPeer GitHub release path so callers
// can keep the original URL untouched.
func MirrorURL(rawURL, mirrorBase string) (string, bool) {
	mirrorBase = strings.TrimRight(strings.TrimSpace(mirrorBase), "/")
	if mirrorBase == "" {
		return "", false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") {
		return "", false
	}
	segments := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(segments) < 4 || !strings.EqualFold(segments[0], "Syngnat") {
		return "", false
	}
	repo := strings.ToLower(segments[1])
	if repo != "deskpeer" && repo != "deskpeer-updates" {
		return "", false
	}
	if segments[2] != "releases" {
		return "", false
	}
	return mirrorBase + u.Path, true
}

// sourceCandidates returns the URLs to try, in order, for rawURL under mode.
func sourceCandidates(rawURL, mirrorBase, mode string) []string {
	rawURL = strings.TrimSpace(rawURL)
	switch NormalizeSourceMode(mode) {
	case SourceGitHub:
		return []string{rawURL}
	case SourceMirror:
		if mirrored, ok := MirrorURL(rawURL, mirrorBase); ok {
			return []string{mirrored}
		}
		return []string{rawURL}
	default:
		mirrored, ok := MirrorURL(rawURL, mirrorBase)
		if !ok || mirrored == rawURL {
			return []string{rawURL}
		}
		return []string{mirrored, rawURL}
	}
}
