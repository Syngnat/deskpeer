package media

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeProbeSurface struct {
	w, h     int
	tex      uintptr
	released int
}

func (f *fakeProbeSurface) Size() (int, int)                   { return f.w, f.h }
func (f *fakeProbeSurface) Format() PixelFormat                { return PixelFormatNV12 }
func (f *fakeProbeSurface) Timestamp() time.Duration           { return 0 }
func (f *fakeProbeSurface) DirtyRects() []DirtyRect            { return nil }
func (f *fakeProbeSurface) NativeHandle() uintptr              { return f.tex }
func (f *fakeProbeSurface) TextureHandle() uintptr             { return f.tex }
func (f *fakeProbeSurface) CPUPlanes() ([][]byte, []int, bool) { return nil, nil, false }
func (f *fakeProbeSurface) Release()                           { f.released++ }

type fakeProbeDecoder struct {
	calls int
	fn    func(call int) ([]DecodedSurface, error)
}

func (d *fakeProbeDecoder) Backend() string { return "fake" }
func (d *fakeProbeDecoder) Reset() error    { return nil }
func (d *fakeProbeDecoder) Close() error    { return nil }
func (d *fakeProbeDecoder) Decode(_ context.Context, _ []byte, _ time.Duration, _ bool) ([]DecodedSurface, error) {
	d.calls++
	return d.fn(d.calls)
}

func TestMFTOutputStreamSelfAllocatesIncludesCanProvideSamples(t *testing.T) {
	cases := []struct {
		name  string
		flags uint32
		want  bool
	}{
		{"zero", 0, false},
		{"unrelated flag", 0x00000004, false},
		{"PROVIDES_SAMPLES only (0x100)", mftOutputStreamProvidesSamples, true},
		{"CAN_PROVIDE_SAMPLES only (0x200)", mftOutputStreamCanProvideSamples, true},
		{"both 0x100 and 0x200", mftOutputStreamProvidesSamples | mftOutputStreamCanProvideSamples, true},
	}
	for _, tc := range cases {
		if got := mftOutputStreamSelfAllocates(tc.flags); got != tc.want {
			t.Fatalf("%s (flags=0x%x): got %v, want %v", tc.name, tc.flags, got, tc.want)
		}
	}
}

func TestDrainAsyncMFTOutputStepHandlesStreamChangeVariants(t *testing.T) {
	t.Run("immediate retry recovers first IDR without second event", func(t *testing.T) {
		idr := &fakeProbeSurface{w: 256, h: 256, tex: 0x1001}
		calls := 0
		surfs, err := drainAsyncMFTOutputStep(
			func(allowBenign bool) (mftOutputStep, error) {
				calls++
				if calls == 1 {
					return mftOutputStep{streamChanged: true, more: true}, nil
				}
				if !allowBenign {
					t.Fatalf("second call expected allowBenign=true when no second event queued")
				}
				return mftOutputStep{surface: idr, more: true}, nil
			},
			func() (bool, error) { return false, nil },
			func() (bool, error) {
				t.Fatal("waitHaveOutput should not be called when immediate retry produced the IDR")
				return false, nil
			},
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(surfs) != 1 || surfs[0] != idr {
			t.Fatalf("surfs = %v, want [idr]", surfs)
		}
	})

	t.Run("queued second METransformHaveOutput consumed cleanly", func(t *testing.T) {
		idr := &fakeProbeSurface{w: 256, h: 256, tex: 0x1002}
		calls := 0
		consumed := false
		surfs, err := drainAsyncMFTOutputStep(
			func(allowBenign bool) (mftOutputStep, error) {
				calls++
				if calls == 1 {
					return mftOutputStep{streamChanged: true, more: true}, nil
				}
				if allowBenign {
					t.Fatalf("expected allowBenign=false when second event was consumed")
				}
				return mftOutputStep{surface: idr, more: true}, nil
			},
			func() (bool, error) {
				if !consumed {
					consumed = true
					return true, nil
				}
				return false, nil
			},
			nil,
		)
		if err != nil || len(surfs) != 1 || surfs[0] != idr {
			t.Fatalf("got (%v, %v), want ([idr], nil)", surfs, err)
		}
	})

	t.Run("strict async MFT benign E_UNEXPECTED falls through to waitHaveOutput", func(t *testing.T) {
		idr := &fakeProbeSurface{w: 256, h: 256, tex: 0x1003}
		calls := 0
		waited := false
		surfs, err := drainAsyncMFTOutputStep(
			func(allowBenign bool) (mftOutputStep, error) {
				calls++
				switch calls {
				case 1:
					return mftOutputStep{streamChanged: true, more: true}, nil
				case 2:
					// Strict async MFT returns E_UNEXPECTED / NEED_MORE_INPUT until 2nd event arrives.
					return mftOutputStep{}, nil
				case 3:
					return mftOutputStep{surface: idr, more: true}, nil
				default:
					t.Fatalf("unexpected processOne call %d", calls)
					return mftOutputStep{}, nil
				}
			},
			func() (bool, error) { return false, nil },
			func() (bool, error) {
				waited = true
				return true, nil
			},
		)
		if err != nil || !waited || len(surfs) != 1 || surfs[0] != idr {
			t.Fatalf("got (surfs=%v, waited=%v, err=%v), want ([idr], true, nil)", surfs, waited, err)
		}
	})

	t.Run("repeated stream changes are bounded", func(t *testing.T) {
		calls := 0
		surfs, err := drainAsyncMFTOutputStep(
			func(bool) (mftOutputStep, error) {
				calls++
				return mftOutputStep{streamChanged: true, more: true}, nil
			},
			func() (bool, error) { return false, nil },
			nil,
		)
		if err != nil || len(surfs) != 0 {
			t.Fatalf("got (%v, %v), want (nil, nil)", surfs, err)
		}
		if calls != 1+maxAsyncMFTStreamChangeRetries {
			t.Fatalf("calls = %d, want %d", calls, 1+maxAsyncMFTStreamChangeRetries)
		}
	})
}

type fakeDrainableProbeDecoder struct {
	fakeProbeDecoder
	drainCalls int
	drainFn    func() ([]DecodedSurface, error)
}

func (d *fakeDrainableProbeDecoder) Drain(_ context.Context) ([]DecodedSurface, error) {
	d.drainCalls++
	return d.drainFn()
}

func TestDrainAsyncMFTUntilCompleteRecoversBufferedSurface(t *testing.T) {
	idr := &fakeProbeSurface{w: 256, h: 256, tex: 0x2001}
	waitCalls := 0
	var sawHasSurface []bool
	surfs, err := drainAsyncMFTUntilComplete(
		func(hasSurface bool) (bool, bool, error) {
			waitCalls++
			sawHasSurface = append(sawHasSurface, hasSurface)
			if waitCalls == 1 {
				return true, false, nil
			}
			return false, true, nil // METransformDrainComplete
		},
		func() ([]DecodedSurface, error) {
			return []DecodedSurface{idr}, nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(surfs) != 1 || surfs[0] != idr {
		t.Fatalf("surfs = %v, want [idr]", surfs)
	}
	if len(sawHasSurface) != 2 || sawHasSurface[0] || !sawHasSurface[1] {
		t.Fatalf("waitDrain hasSurface sequence = %v, want [false, true]", sawHasSurface)
	}
}

func TestSmokeTestNativeDecoderDrainsBufferedOrColdStartHardwareMFT(t *testing.T) {
	t.Run("buffered MFT emits valid GPU surface on Drain", func(t *testing.T) {
		gpuSurf := &fakeProbeSurface{w: 256, h: 256, tex: 0xfeedface}
		dec := &fakeDrainableProbeDecoder{
			fakeProbeDecoder: fakeProbeDecoder{
				fn: func(int) ([]DecodedSurface, error) { return nil, nil },
			},
			drainFn: func() ([]DecodedSurface, error) { return []DecodedSurface{gpuSurf}, nil },
		}
		if err := smokeTestNativeDecoder(dec, CodecHEVC, true); err != nil {
			t.Fatalf("expected smoke test to succeed via Drain, got %v", err)
		}
		if dec.calls != 3 || dec.drainCalls != 1 {
			t.Fatalf("calls=%d drainCalls=%d, want (3, 1)", dec.calls, dec.drainCalls)
		}
		if gpuSurf.released != 1 {
			t.Fatalf("gpuSurf.released = %d, want 1", gpuSurf.released)
		}
	})

	t.Run("buffered MFT returning CPU surface on Drain is rejected", func(t *testing.T) {
		cpuSurf := &fakeProbeSurface{w: 256, h: 256, tex: 0}
		dec := &fakeDrainableProbeDecoder{
			fakeProbeDecoder: fakeProbeDecoder{
				fn: func(int) ([]DecodedSurface, error) { return nil, nil },
			},
			drainFn: func() ([]DecodedSurface, error) { return []DecodedSurface{cpuSurf}, nil },
		}
		if err := smokeTestNativeDecoder(dec, CodecHEVC, false); err == nil {
			t.Fatal("expected error when Drain returned surface without TextureHandle")
		}
		if cpuSurf.released != 1 {
			t.Fatalf("cpuSurf.released = %d, want 1", cpuSurf.released)
		}
	})

	t.Run("Drain error propagates", func(t *testing.T) {
		dec := &fakeDrainableProbeDecoder{
			fakeProbeDecoder: fakeProbeDecoder{
				fn: func(int) ([]DecodedSurface, error) { return nil, nil },
			},
			drainFn: func() ([]DecodedSurface, error) { return nil, errors.New("drain failed") },
		}
		if err := smokeTestNativeDecoder(dec, CodecAV1, false); err == nil {
			t.Fatal("expected Drain error to propagate")
		}
	})
}

func TestSmokeTestNativeDecoderRejectsBrokenOrCPUDecoders(t *testing.T) {
	t.Run("rejects silent zero-surface decoder", func(t *testing.T) {
		dec := &fakeProbeDecoder{
			fn: func(int) ([]DecodedSurface, error) { return nil, nil },
		}
		if err := smokeTestNativeDecoder(dec, CodecHEVC, false); err == nil {
			t.Fatal("expected error when decoder silently drops every frame")
		}
		if dec.calls != 3 {
			t.Fatalf("expected 3 attempts before failing, got %d", dec.calls)
		}
	})

	t.Run("rejects surface without hardware TextureHandle", func(t *testing.T) {
		cpuSurf := &fakeProbeSurface{w: 256, h: 256, tex: 0}
		dec := &fakeProbeDecoder{
			fn: func(int) ([]DecodedSurface, error) { return []DecodedSurface{cpuSurf}, nil },
		}
		if err := smokeTestNativeDecoder(dec, CodecHEVC, false); err == nil {
			t.Fatal("expected error when surface has TextureHandle == 0")
		}
		if cpuSurf.released != 1 {
			t.Fatalf("surface release count = %d, want 1", cpuSurf.released)
		}
	})

	t.Run("rejects decode error", func(t *testing.T) {
		dec := &fakeProbeDecoder{
			fn: func(int) ([]DecodedSurface, error) { return nil, errors.New("MFT failed") },
		}
		if err := smokeTestNativeDecoder(dec, CodecH264, false); err == nil {
			t.Fatal("expected decode error to propagate")
		}
	})

	t.Run("succeeds on second keyframe attempt and releases surface", func(t *testing.T) {
		gpuSurf := &fakeProbeSurface{w: 256, h: 256, tex: 0xdeadbeef}
		dec := &fakeProbeDecoder{
			fn: func(call int) ([]DecodedSurface, error) {
				if call == 1 {
					return nil, nil
				}
				return []DecodedSurface{gpuSurf}, nil
			},
		}
		if err := smokeTestNativeDecoder(dec, CodecHEVC, false); err != nil {
			t.Fatalf("expected smoke test success, got %v", err)
		}
		if gpuSurf.released != 1 {
			t.Fatalf("surface release count = %d, want 1", gpuSurf.released)
		}
	})
}

func TestMFTTransformCLSIDAttributeGUID(t *testing.T) {
	const want = "6821c42b-65a4-4e82-99bc-9a88205ecd0c"
	if got := mftTransformCLSIDAttrSpec.String(); got != want {
		t.Fatalf("MFT_TRANSFORM_CLSID_Attribute = %q, want %q", got, want)
	}
}

type fakeSharedD3D11Resources struct {
	deviceRefs int
	devCtxRefs int
	devMgrRefs int
}

type fakeMultiMFTCandidate struct {
	clsid          string
	setupErr       error
	decodeFn       func(call int) ([]DecodedSurface, error)
	localCleanedUp int
	closed         int
	shared         *fakeSharedD3D11Resources
}

func (c *fakeMultiMFTCandidate) Backend() string { return "d3d11va:" + c.clsid }
func (c *fakeMultiMFTCandidate) Reset() error    { return nil }
func (c *fakeMultiMFTCandidate) Close() error {
	c.closed++
	c.localCleanedUp++
	if c.shared != nil {
		c.shared.deviceRefs--
		c.shared.devCtxRefs--
		c.shared.devMgrRefs--
	}
	return nil
}
func (c *fakeMultiMFTCandidate) releaseLocalOnly() {
	c.localCleanedUp++
}

func TestMultiMFTProbeFallbackAndCLSIDCaching(t *testing.T) {
	const (
		brokenCLSID  = "11111111-2222-3333-4444-555555555555"
		workingCLSID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		extraCLSID   = "99999999-8888-7777-6666-555555555555"
	)

	policy := newMFDecoderCLSIDPolicy()
	shared := &fakeSharedD3D11Resources{deviceRefs: 1, devCtxRefs: 1, devMgrRefs: 1}

	var probeActivated []string
	var probeReleasedMFT []string
	brokenCand := &fakeMultiMFTCandidate{
		clsid: brokenCLSID,
		decodeFn: func(int) ([]DecodedSurface, error) {
			// Passes configureTypes, but emits a non-DXGI CPU surface (TextureHandle == 0).
			return []DecodedSurface{&fakeProbeSurface{w: 256, h: 256, tex: 0}}, nil
		},
		shared: shared,
	}
	workingSurf := &fakeProbeSurface{w: 256, h: 256, tex: 0xbeef01}
	workingCand := &fakeMultiMFTCandidate{
		clsid: workingCLSID,
		decodeFn: func(int) ([]DecodedSurface, error) {
			return []DecodedSurface{workingSurf}, nil
		},
		shared: shared,
	}
	candidates := []*fakeMultiMFTCandidate{brokenCand, workingCand}
	clsids := []string{brokenCLSID, workingCLSID}

	dec, err := tryMFTCandidatesWithCLSIDPolicy(
		policy,
		CodecHEVC,
		false,
		clsids,
		func(idx int) (*fakeMultiMFTCandidate, error) {
			probeActivated = append(probeActivated, candidates[idx].clsid)
			return candidates[idx], nil
		},
		func(_ int, clsid string, cand *fakeMultiMFTCandidate) (VideoDecoder, error) {
			return runMFTDecoderCandidateWithPolicy(
				policy,
				CodecHEVC,
				false,
				clsid,
				func() (VideoDecoder, error) {
					if cand.setupErr != nil {
						return nil, cand.setupErr
					}
					return &fakeProbeDecoder{
						fn: cand.decodeFn,
					}, nil
				},
				func(d VideoDecoder) error {
					return smokeTestNativeDecoder(d, CodecHEVC, false)
				},
				func(_ VideoDecoder) {
					cand.releaseLocalOnly()
				},
			)
		},
		func(_ int, cand *fakeMultiMFTCandidate) {
			probeReleasedMFT = append(probeReleasedMFT, cand.clsid)
		},
	)
	if err != nil || dec == nil {
		t.Fatalf("probe expected candidate #1 to win, got (dec=%v, err=%v)", dec, err)
	}
	if !slices.Equal(probeActivated, []string{brokenCLSID, workingCLSID}) {
		t.Fatalf("probe activated = %v, want [%s %s]", probeActivated, brokenCLSID, workingCLSID)
	}
	if !slices.Equal(probeReleasedMFT, []string{brokenCLSID}) {
		t.Fatalf("probe released MFTs = %v, want [%s]", probeReleasedMFT, brokenCLSID)
	}
	if brokenCand.localCleanedUp != 1 || brokenCand.closed != 0 {
		t.Fatalf("broken candidate cleanup = (local=%d, closed=%d), want (1, 0)", brokenCand.localCleanedUp, brokenCand.closed)
	}
	if shared.deviceRefs != 1 || shared.devCtxRefs != 1 || shared.devMgrRefs != 1 {
		t.Fatalf("shared D3D11 refcounts mutated on candidate #0 smoke failure: %+v", *shared)
	}
	if !policy.isRejected(CodecHEVC, false, brokenCLSID) {
		t.Fatal("broken CLSID was not cached as rejected")
	}
	if got := policy.preferredCLSID(CodecHEVC, false); got != workingCLSID {
		t.Fatalf("preferred CLSID = %q, want %q", got, workingCLSID)
	}
	// Per-(codec, chroma444) isolation: HEVC 4:4:4 and AV1 4:2:0 must remain unaffected.
	if policy.isRejected(CodecHEVC, true, brokenCLSID) || policy.isRejected(CodecAV1, false, brokenCLSID) {
		t.Fatal("rejected CLSID leaked across (codec, chroma444) keys")
	}
	if policy.preferredCLSID(CodecHEVC, true) != "" || policy.preferredCLSID(CodecAV1, false) != "" {
		t.Fatal("preferred CLSID leaked across (codec, chroma444) keys")
	}

	// Subsequent live creation (validate == nil) with [broken, extra, working]:
	// must skip broken without activating it, and activate working BEFORE extra.
	liveCLSIDs := []string{strings.ToUpper(brokenCLSID), extraCLSID, strings.ToUpper(workingCLSID)}
	var liveActivated []string
	liveWinner, err := tryMFTCandidatesWithCLSIDPolicy(
		policy,
		CodecHEVC,
		false,
		liveCLSIDs,
		func(idx int) (string, error) {
			id := normalizeMFTCLSID(liveCLSIDs[idx])
			liveActivated = append(liveActivated, id)
			return id, nil
		},
		func(_ int, clsid string, cand string) (string, error) {
			return runMFTDecoderCandidateWithPolicy(
				policy,
				CodecHEVC,
				false,
				clsid,
				func() (string, error) { return cand, nil },
				nil,
				nil,
			)
		},
		nil,
	)
	if err != nil || liveWinner != workingCLSID {
		t.Fatalf("live creation = (%q, %v), want (%q, nil)", liveWinner, err, workingCLSID)
	}
	if !slices.Equal(liveActivated, []string{workingCLSID}) {
		t.Fatalf("live creation activated %v, want ONLY preferred [%s] (broken skipped, extra untouched)", liveActivated, workingCLSID)
	}
}

func TestMultiMFTTwoPassPrefilterFallbackSkipsRejectedInPass2AndLive(t *testing.T) {
	const (
		storeBrokenCLSID = "22222222-0000-0000-0000-000000000001"
		gpuVendorCLSID   = "22222222-0000-0000-0000-000000000002"
	)
	policy := newMFDecoderCLSIDPolicy()

	// Pass 1 (outInfoPtr != nil) only sees storeBrokenCLSID (which fails smoke decode).
	// Pass 2 (outInfoPtr == nil) sees [storeBrokenCLSID, gpuVendorCLSID]; storeBrokenCLSID
	// must NOT be re-activated in Pass 2, and gpuVendorCLSID wins.
	var probePass1Activations, probePass2Activations []string
	runPass := func(passCLSIDs []string, record *[]string, validate bool, unfiltered bool) (string, error) {
		return tryMFTCandidatesWithCLSIDPolicy(
			policy,
			CodecAV1,
			false,
			passCLSIDs,
			func(idx int) (string, error) {
				*record = append(*record, passCLSIDs[idx])
				return passCLSIDs[idx], nil
			},
			func(_ int, clsid string, cand string) (string, error) {
				var vfn func(string) error
				if validate {
					vfn = func(c string) error {
						if c == storeBrokenCLSID {
							return errors.New("smoke decode failed")
						}
						return nil
					}
				}
				return runMFTDecoderCandidateForPass(
					policy,
					CodecAV1,
					false,
					clsid,
					unfiltered,
					func() (string, error) { return cand, nil },
					vfn,
					nil,
				)
			},
			nil,
		)
	}

	winner, err := tryMFTDecoderPasses(
		policy.shouldPreferUnfiltered(CodecAV1, false),
		func() (string, error) {
			return runPass([]string{storeBrokenCLSID}, &probePass1Activations, true, false)
		},
		func() (string, error) {
			return runPass([]string{storeBrokenCLSID, gpuVendorCLSID}, &probePass2Activations, true, true)
		},
	)
	if err != nil || winner != gpuVendorCLSID {
		t.Fatalf("two-pass probe = (%q, %v), want (%q, nil)", winner, err, gpuVendorCLSID)
	}
	if !slices.Equal(probePass1Activations, []string{storeBrokenCLSID}) {
		t.Fatalf("probe pass 1 activations = %v, want [%s]", probePass1Activations, storeBrokenCLSID)
	}
	if !slices.Equal(probePass2Activations, []string{gpuVendorCLSID}) {
		t.Fatalf("probe pass 2 activations = %v, want [%s] (rejected CLSID must be skipped)", probePass2Activations, gpuVendorCLSID)
	}
	if !policy.shouldPreferUnfiltered(CodecAV1, false) {
		t.Fatal("policy did not remember that the smoke-verified winner came from the unfiltered pass")
	}

	// Subsequent live creation: runs unfiltered pass FIRST so Pass 1 is not even
	// entered (and an unidentifiable "" candidate in Pass 1 cannot preempt the
	// smoke-verified gpuVendorCLSID winner).
	var livePass1Activations, livePass2Activations []string
	liveWinner, err := tryMFTDecoderPasses(
		policy.shouldPreferUnfiltered(CodecAV1, false),
		func() (string, error) {
			return runPass([]string{storeBrokenCLSID, ""}, &livePass1Activations, false, false)
		},
		func() (string, error) {
			return runPass([]string{"", storeBrokenCLSID, gpuVendorCLSID}, &livePass2Activations, false, true)
		},
	)
	if err != nil || liveWinner != gpuVendorCLSID {
		t.Fatalf("two-pass live = (%q, %v), want (%q, nil)", liveWinner, err, gpuVendorCLSID)
	}
	if len(livePass1Activations) != 0 {
		t.Fatalf("live pass 1 activated %v, want empty (unfiltered pass runs first)", livePass1Activations)
	}
	if !slices.Equal(livePass2Activations, []string{gpuVendorCLSID}) {
		t.Fatalf("live pass 2 activations = %v, want [%s]", livePass2Activations, gpuVendorCLSID)
	}
}

func TestMFDecoderCLSIDPolicyConcurrentAccessHasNoRace(t *testing.T) {
	policy := newMFDecoderCLSIDPolicy()
	clsids := []string{
		"11111111-1111-1111-1111-111111111111",
		"22222222-2222-2222-2222-222222222222",
		"",
	}
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			policy.recordPreferredPass(CodecHEVC, false, clsids[i%2], i%2 == 1)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			policy.recordRejected(CodecHEVC, false, clsids[(i+1)%2])
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_, _ = policy.orderCandidateIndices(CodecHEVC, false, clsids)
			_ = policy.shouldPreferUnfiltered(CodecHEVC, false)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = policy.preferredCLSID(CodecHEVC, false)
			_ = policy.isRejected(CodecHEVC, false, clsids[0])
		}
	}()
	wg.Wait()
}

func TestMultiMFTMissingCLSIDFallsBackGracefully(t *testing.T) {
	const knownWorkingCLSID = "33333333-0000-0000-0000-000000000002"
	policy := newMFDecoderCLSIDPolicy()

	// Candidate #0 has no CLSID attribute ("") and fails smoke test; candidate #1 has a CLSID and succeeds.
	clsids := []string{"", knownWorkingCLSID}
	winner, err := tryMFTCandidatesWithCLSIDPolicy(
		policy,
		CodecH264,
		false,
		clsids,
		func(idx int) (int, error) { return idx, nil },
		func(idx int, clsid string, _ int) (int, error) {
			return runMFTDecoderCandidateWithPolicy(
				policy,
				CodecH264,
				false,
				clsid,
				func() (int, error) { return idx, nil },
				func(i int) error {
					if i == 0 {
						return errors.New("broken unidentifiable MFT")
					}
					return nil
				},
				nil,
			)
		},
		nil,
	)
	if err != nil || winner != 1 {
		t.Fatalf("probe with missing CLSID = (%d, %v), want (1, nil)", winner, err)
	}
	if policy.isRejected(CodecH264, false, "") {
		t.Fatal("empty CLSID must never be recorded as rejected")
	}

	// On subsequent live creation, preferred candidate #1 is tried BEFORE unidentifiable candidate #0.
	var liveOrder []int
	liveWinner, err := tryMFTCandidatesWithCLSIDPolicy(
		policy,
		CodecH264,
		false,
		clsids,
		func(idx int) (int, error) {
			liveOrder = append(liveOrder, idx)
			return idx, nil
		},
		func(_ int, clsid string, idx int) (int, error) {
			return runMFTDecoderCandidateWithPolicy(policy, CodecH264, false, clsid, func() (int, error) { return idx, nil }, nil, nil)
		},
		nil,
	)
	if err != nil || liveWinner != 1 || !slices.Equal(liveOrder, []int{1}) {
		t.Fatalf("live with missing CLSID = (winner=%d, order=%v, err=%v), want (1, [1], nil)", liveWinner, liveOrder, err)
	}
}

func TestWindowsD3D11VAMFTCLSIDAndOwnershipGuards(t *testing.T) {
	// Guard 1: mfGetAttributeGUID must call IMFAttributes::GetGUID at vtbl[10].
	helpersSrc, err := os.ReadFile("mf_helpers_windows.go")
	if err != nil {
		t.Fatalf("read mf_helpers_windows.go: %v", err)
	}
	fset := token.NewFileSet()
	helpersFile, err := parser.ParseFile(fset, "mf_helpers_windows.go", helpersSrc, 0)
	if err != nil {
		t.Fatalf("parse mf_helpers_windows.go: %v", err)
	}
	sawGetGUIDSlot10 := false
	for _, decl := range helpersFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "mfGetAttributeGUID" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			idx, ok := n.(*ast.IndexExpr)
			if !ok {
				return true
			}
			lit, ok := idx.Index.(*ast.BasicLit)
			if ok && lit.Value == "10" {
				sawGetGUIDSlot10 = true
			}
			return true
		})
	}
	if !sawGetGUIDSlot10 {
		t.Fatal("mfGetAttributeGUID must index IMFAttributes::GetGUID at vtbl[10]")
	}

	// Guard 2: newD3D11VADecoderWithPolicy must NEVER call cand.Close() / dec.Close()
	// on candidate failure (would double-release shared device/devCtx/devMgr); it must
	// call releaseLocalState() instead.
	decSrc, err := os.ReadFile("decoder_d3d11va_windows.go")
	if err != nil {
		t.Fatalf("read decoder_d3d11va_windows.go: %v", err)
	}
	decFile, err := parser.ParseFile(fset, "decoder_d3d11va_windows.go", decSrc, 0)
	if err != nil {
		t.Fatalf("parse decoder_d3d11va_windows.go: %v", err)
	}
	sawReleaseLocal := false
	for _, decl := range decFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "newD3D11VADecoderWithPolicy" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if sel.Sel.Name == "releaseLocalState" {
				sawReleaseLocal = true
			}
			if sel.Sel.Name == "Close" {
				if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "cand" || id.Name == "dec" || id.Name == "d") {
					t.Fatalf("newD3D11VADecoderWithPolicy must not call %s.Close() (shared COM ownership violation)", id.Name)
				}
			}
			return true
		})
	}
	if !sawReleaseLocal {
		t.Fatal("newD3D11VADecoderWithPolicy must release candidate-local state via releaseLocalState()")
	}

	// Guard 3: releaseLocalState must NEVER call comRelease on shared device/devCtx/devMgr or mft.
	for _, decl := range decFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "releaseLocalState" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok || id.Name != "comRelease" {
				return true
			}
			t.Fatal("releaseLocalState must not call comRelease directly (shared device/devCtx/devMgr and caller-owned mft)")
			return false
		})
	}
}
