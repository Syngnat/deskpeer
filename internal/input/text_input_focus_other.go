//go:build !windows && !(darwin && cgo)

package input

// FocusedTextInputSupported reports whether the host OS can natively inspect
// whether keyboard focus sits inside an editable text field.
func FocusedTextInputSupported() bool {
	return false
}

// IsFocusedTextInput returns (false, false) on platforms without native focused
// text-input probing; mobile controllers continue falling back to cursor.shape.
func IsFocusedTextInput() (bool, bool) {
	return false, false
}

// IsFocusedTextInputAt returns (false, false) on platforms without native
// focused text-input probing.
func IsFocusedTextInputAt(TextInputFocusQuery) (bool, bool) {
	return false, false
}
