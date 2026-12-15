//go:build windows

package media

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// mfAsyncDriver manages the Media Foundation async MFT event protocol
// (MF_TRANSFORM_ASYNC / MF_TRANSFORM_ASYNC_UNLOCK / IMFMediaEventGenerator).
// For synchronous MFTs, async is false and all methods are fast no-ops.
type mfAsyncDriver struct {
	async            bool
	evGen            *comObject
	pendingNeedInput int
	pendingHaveOut   int
}

// initAsyncMFT checks MF_TRANSFORM_ASYNC on mft->GetAttributes(). When async,
// it sets MF_TRANSFORM_ASYNC_UNLOCK = 1 and acquires IMFMediaEventGenerator.
func initAsyncMFT(mft *comObject) (mfAsyncDriver, error) {
	var drv mfAsyncDriver
	if mft == nil || mft.vtbl == nil {
		return drv, fmt.Errorf("%w: nil IMFTransform", ErrNativeUnavailable)
	}
	var attrs *comObject
	// IMFTransform::GetAttributes is slot 8.
	hr, _, _ := syscall.SyscallN(mft.vtbl[8], uintptr(unsafe.Pointer(mft)), uintptr(unsafe.Pointer(&attrs)))
	if !hresultOK(hr) || attrs == nil {
		return drv, nil
	}
	defer comRelease(attrs)

	asyncFlag, ok := mfGetAttributeUINT32(attrs, &mfTransformAsync)
	if !ok || asyncFlag == 0 {
		return drv, nil
	}
	if err := mfSetAttributeUINT32(attrs, &mfTransformAsyncUnlock, 1); err != nil {
		return drv, fmt.Errorf("%w: unlock async MFT failed: %v", ErrNativeUnavailable, err)
	}
	evGen, qhr := comQueryInterface(mft, &iidIMFMediaEventGenerator)
	if !hresultOK(qhr) || evGen == nil {
		return drv, fmt.Errorf("%w: async MFT missing IMFMediaEventGenerator: 0x%08x", ErrNativeUnavailable, uint32(qhr))
	}
	drv.async = true
	drv.evGen = evGen
	return drv, nil
}

func (d *mfAsyncDriver) Close() {
	comRelease(d.evGen)
	d.evGen = nil
	d.async = false
	d.pendingNeedInput = 0
	d.pendingHaveOut = 0
}

func (d *mfAsyncDriver) Reset() {
	d.pendingNeedInput = 0
	d.pendingHaveOut = 0
	// Drain any stale queued events without blocking.
	for i := 0; i < 64; i++ {
		_, ok, err := d.pollEventNoWait()
		if err != nil || !ok {
			break
		}
	}
}

func (d *mfAsyncDriver) pollEventNoWait() (uint32, bool, error) {
	if !d.async || d.evGen == nil || d.evGen.vtbl == nil {
		return 0, false, nil
	}
	var ev *comObject
	// IMFMediaEventGenerator::GetEvent is slot 3.
	hr, _, _ := syscall.SyscallN(d.evGen.vtbl[3], uintptr(unsafe.Pointer(d.evGen)), mfEventFlagNoWait, uintptr(unsafe.Pointer(&ev)))
	if uint32(hr) == mfErrNoEventsAvailable {
		return 0, false, nil
	}
	if !hresultOK(hr) || ev == nil {
		comRelease(ev)
		return 0, false, fmt.Errorf("IMFMediaEventGenerator.GetEvent failed: 0x%08x", uint32(hr))
	}
	defer comRelease(ev)

	var evType uint32
	// IMFMediaEvent::GetType is slot 33 (inherits IMFAttributes 0..32).
	hr, _, _ = syscall.SyscallN(ev.vtbl[33], uintptr(unsafe.Pointer(ev)), uintptr(unsafe.Pointer(&evType)))
	if !hresultOK(hr) {
		return 0, false, fmt.Errorf("IMFMediaEvent.GetType failed: 0x%08x", uint32(hr))
	}
	return evType, true, nil
}

// waitNeedInput consumes one METransformNeedInput token before calling ProcessInput.
// If the MFT signals METransformHaveOutput while waiting (e.g. full output queue),
// onHaveOutput is invoked so the MFT can release an input slot without deadlocking.
func (d *mfAsyncDriver) waitNeedInput(ctx context.Context, timeout time.Duration, onHaveOutput func() error, onStreamChange func() error) error {
	if !d.async {
		return nil
	}
	if d.pendingNeedInput > 0 {
		d.pendingNeedInput--
		return nil
	}
	deadline := time.Now().Add(timeout)
	for polls := 0; ; polls++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		evType, ok, err := d.pollEventNoWait()
		if err != nil {
			return err
		}
		if ok {
			polls = 0
			switch evType {
			case meTransformNeedInput:
				return nil
			case meTransformHaveOutput:
				if onHaveOutput != nil {
					if err := onHaveOutput(); err != nil {
						return err
					}
				} else {
					d.pendingHaveOut++
				}
			case meTransformInputStreamChange, meStreamFormatChanged:
				if onStreamChange != nil {
					if err := onStreamChange(); err != nil {
						return err
					}
				}
			}
			continue
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("async MFT timed out waiting for METransformNeedInput")
		}
		if wait := mfAsyncPollBackoff(polls); wait <= 0 {
			runtime.Gosched()
		} else {
			time.Sleep(wait)
		}
	}
}

// waitHaveOutput polls for METransformHaveOutput after ProcessInput.
// Returns (true, nil) when one output token is ready to call ProcessOutput,
// or (false, nil) if the MFT instead requests more input or bounded wait elapses.
func (d *mfAsyncDriver) waitHaveOutput(ctx context.Context, timeout time.Duration, onStreamChange func() error) (bool, error) {
	if !d.async {
		return true, nil
	}
	if d.pendingHaveOut > 0 {
		d.pendingHaveOut--
		return true, nil
	}
	effTimeout := mfAsyncHaveOutputWaitTimeout(timeout, d.pendingNeedInput)
	deadline := time.Now().Add(effTimeout)
	for polls := 0; ; polls++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return false, err
			}
		}
		evType, ok, err := d.pollEventNoWait()
		if err != nil {
			return false, err
		}
		if ok {
			polls = 0
			switch evType {
			case meTransformHaveOutput:
				return true, nil
			case meTransformNeedInput:
				d.pendingNeedInput++
				// Keep polling briefly in case output is queued right behind need-input,
				// but stop promptly so 120fps (8.33ms budget) never stalls 4ms per frame.
				if short := time.Now().Add(mfAsyncNeedInputOutputGrace); short.Before(deadline) {
					deadline = short
				}
			case meTransformInputStreamChange, meStreamFormatChanged:
				if onStreamChange != nil {
					if err := onStreamChange(); err != nil {
						return false, err
					}
				}
			case meTransformDrainComplete:
				return false, nil
			}
			continue
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		if wait := mfAsyncPollBackoff(polls); wait <= 0 {
			runtime.Gosched()
		} else {
			time.Sleep(wait)
		}
	}
}

// waitDrainHaveOutput polls for METransformHaveOutput or METransformDrainComplete
// after MFT_MESSAGE_COMMAND_DRAIN. Unlike waitHaveOutput during live streaming,
// stale METransformNeedInput events do NOT shorten the deadline so cold-start
// GPU initialization (10-150ms) has time to emit the drained frame.
func (d *mfAsyncDriver) waitDrainHaveOutput(ctx context.Context, timeout time.Duration, onStreamChange func() error) (ready bool, drainComplete bool, err error) {
	if !d.async {
		return true, false, nil
	}
	if d.pendingHaveOut > 0 {
		d.pendingHaveOut--
		return true, false, nil
	}
	deadline := time.Now().Add(timeout)
	for polls := 0; ; polls++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return false, false, err
			}
		}
		evType, ok, err := d.pollEventNoWait()
		if err != nil {
			return false, false, err
		}
		if ok {
			polls = 0
			switch evType {
			case meTransformHaveOutput:
				return true, false, nil
			case meTransformDrainComplete:
				return false, true, nil
			case meTransformNeedInput:
				d.pendingNeedInput++
			case meTransformInputStreamChange, meStreamFormatChanged:
				if onStreamChange != nil {
					if err := onStreamChange(); err != nil {
						return false, false, err
					}
				}
			}
			continue
		}
		if time.Now().After(deadline) {
			return false, false, nil
		}
		if wait := mfAsyncPollBackoff(polls); wait <= 0 {
			runtime.Gosched()
		} else {
			time.Sleep(wait)
		}
	}
}

// tryConsumeHaveOutput checks non-blockingly if another METransformHaveOutput is already queued.
func (d *mfAsyncDriver) tryConsumeHaveOutput(onStreamChange func() error) (bool, error) {
	if !d.async {
		return true, nil
	}
	if d.pendingHaveOut > 0 {
		d.pendingHaveOut--
		return true, nil
	}
	for i := 0; i < 16; i++ {
		evType, ok, err := d.pollEventNoWait()
		if err != nil || !ok {
			return false, err
		}
		switch evType {
		case meTransformHaveOutput:
			return true, nil
		case meTransformNeedInput:
			d.pendingNeedInput++
		case meTransformInputStreamChange, meStreamFormatChanged:
			if onStreamChange != nil {
				if err := onStreamChange(); err != nil {
					return false, err
				}
			}
		}
	}
	return false, nil
}
