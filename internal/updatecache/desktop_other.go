//go:build !linux

package updatecache

// RefreshLinuxDesktopEntry is a no-op outside Linux.
func RefreshLinuxDesktopEntry(_, _ string) error { return nil }
