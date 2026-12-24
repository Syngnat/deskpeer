//go:build !windows

package main

const presenterHideNeedsCompositionBarrier = false

func awaitPresenterHideComposition() {}
