//go:build darwin

package main

import (
	"time"

	"github.com/egoist/mygo"
)

const (
	presenterHideNeedsCompositionBarrier = true
	presenterHideComposeMinWait          = 24 * time.Millisecond
	presenterHideComposeMaxWait          = 120 * time.Millisecond
	darwinComposeVSyncStep               = 18 * time.Millisecond
)

// awaitPresenterHideComposition waits off the main thread until MyGo's
// metal.Renderer drains any deferred pendingFrame (r.stash -> finishPending
// when !r.pre.ready() during hover/press animations) on the main queue and
// WindowServer scans out the freshly presented fallback CAMetalLayer before
// hiding DeskPeer's overlay CAMetalLayer.
func awaitPresenterHideComposition() {
	awaitPresenterHideCompositionWithDrain(darwinVSyncWaitOnce, drainMyGoMainOnce, presenterHideComposeMinWait, presenterHideComposeMaxWait)
}

func drainMyGoMainOnce() {
	mygo.RunOnMain(func() {})
}

func darwinVSyncWaitOnce() {
	time.Sleep(darwinComposeVSyncStep)
}
