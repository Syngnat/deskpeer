//go:build !darwin

package main

func (a *app) relaunchMacAfterUpdate() bool {
	return false
}
