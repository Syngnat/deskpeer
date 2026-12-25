//go:build !windows && !darwin

package main

const presenterHideNeedsCompositionBarrier = false

func awaitPresenterHideComposition() {}
