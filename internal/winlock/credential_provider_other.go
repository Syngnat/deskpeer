//go:build !windows

package winlock

// PrepareTextInputTileForManualUnlock is a no-op outside Windows.
func PrepareTextInputTileForManualUnlock() (switched bool, refreshedViaSAS bool) {
	return false, false
}
