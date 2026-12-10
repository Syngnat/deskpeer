package main

import "github.com/egoist/mygo/ui"

// minimalUIState keeps transient 极简 theme UI state out of app so the theme
// can later move behind a uibridge-style snapshot without touching app fields.
type minimalUIState struct {
	deviceMenuOpen  bool
	moreActionsOpen bool
	accountMenuOpen bool
	cardMenuOpen    bool
	cardMenuDevice  string
	renameOpen      bool
	renameDeviceID  string
	deleteOpen      bool
	deleteDeviceID  string
	optionsOpen     bool
	detailsOpen     bool
	mainScroll      ui.ScrollState
}
