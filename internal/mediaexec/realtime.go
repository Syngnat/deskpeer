package mediaexec

import (
	"os/exec"
	"sync"
)

// Windows process power throttling (EcoQoS) and timer-resolution throttling.
//
// Windows 10 1709+ throttles the execution speed of processes it considers
// "background" (no foreground window, nothing audible), and Windows 11 22H2+
// both schedules such processes on efficiency cores (EcoQoS) and stops
// honoring their timeBeginPeriod(1) requests while their windows are hidden,
// minimized or occluded. Every realtime remote-desktop worker is exactly such
// a process: the agent and its windowless ffmpeg.exe encoder child on the
// host, and the ffmpeg.exe decoder child (plus the controller while its window
// is unfocused or covered) on the viewer. Throttled, a 120 fps VP9 4:4:4 or
// SVT-AV1 pipeline that needs ~8 ms per frame drops to ~90 fps (~11 ms), and
// keepalive / pacing timers quantize to the 15.6 ms system tick.
//
// The documented opt-out is SetProcessInformation(ProcessPowerThrottling)
// with the flag in ControlMask and cleared in StateMask (OBS Studio and
// Sunshine do the same for their encoders).
const (
	processPowerThrottlingCurrentVersion   = 1
	processPowerThrottlingExecutionSpeed   = 0x1
	processPowerThrottlingIgnoreTimerRes   = 0x4
	realtimeOptOutControlMask              = processPowerThrottlingExecutionSpeed | processPowerThrottlingIgnoreTimerRes
	realtimeOptOutLegacyControlMask        = processPowerThrottlingExecutionSpeed
	realtimeOptOutStateMask                = 0
	realtimeReleaseControlMask             = 0
	realtimeReleaseStateMask               = 0
	processPowerThrottlingStateStructBytes = 12
)

// powerThrottlingState mirrors PROCESS_POWER_THROTTLING_STATE.
type powerThrottlingState struct {
	Version     uint32
	ControlMask uint32
	StateMask   uint32
}

// realtimeOptOutStates returns the states to try, newest first: Windows 10
// rejects PROCESS_POWER_THROTTLING_IGNORE_TIMER_RESOLUTION (Windows 11 only)
// with ERROR_INVALID_PARAMETER, so the EcoQoS-only state is the fallback.
func realtimeOptOutStates() []powerThrottlingState {
	return []powerThrottlingState{
		{Version: processPowerThrottlingCurrentVersion, ControlMask: realtimeOptOutControlMask, StateMask: realtimeOptOutStateMask},
		{Version: processPowerThrottlingCurrentVersion, ControlMask: realtimeOptOutLegacyControlMask, StateMask: realtimeOptOutStateMask},
	}
}

// realtimeReleaseState hands throttling decisions back to the system.
func realtimeReleaseState() powerThrottlingState {
	return powerThrottlingState{Version: processPowerThrottlingCurrentVersion, ControlMask: realtimeReleaseControlMask, StateMask: realtimeReleaseStateMask}
}

// applyStates tries each state until one is accepted.
func applyStates(states []powerThrottlingState, set func(powerThrottlingState) error) error {
	var firstErr error
	for _, st := range states {
		err := set(st)
		if err == nil {
			return nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// realtimeRefcount keeps the current process opted out while at least one
// realtime media loop (encoder run, decoder run) is active; several sessions
// or decoder generations may overlap.
type realtimeRefcount struct {
	mu     sync.Mutex
	active int
	set    func(powerThrottlingState) error
}

func (r *realtimeRefcount) begin() func() {
	r.mu.Lock()
	r.active++
	if r.active == 1 && r.set != nil {
		_ = applyStates(realtimeOptOutStates(), r.set)
	}
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.active <= 0 {
				return
			}
			r.active--
			if r.active == 0 && r.set != nil {
				_ = r.set(realtimeReleaseState())
			}
		})
	}
}

var currentProcessRealtime = &realtimeRefcount{set: setCurrentProcessPowerThrottling}

// BeginRealtimeMedia opts the current process out of OS background throttling
// (Windows EcoQoS / timer-resolution throttling and macOS App Nap / timer
// coalescing / E-core QoS demotion) while a realtime video loop runs. The
// returned release function is idempotent; the process returns to
// system-managed throttling once the last active loop releases. It is a no-op
// on platforms without realtime activity controls.
func BeginRealtimeMedia() func() {
	return currentProcessRealtime.begin()
}

// MarkRealtimeChild opts a started media child process (ffmpeg.exe encoder or
// decoder) out of EcoQoS: being windowless it is always "background" to the
// Windows scheduler, even while the parent session window is in front. It is
// a no-op off Windows or before the process started.
func MarkRealtimeChild(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return MarkRealtimeProcessID(cmd.Process.Pid)
}

// MarkRealtimeProcessID is MarkRealtimeChild for children started without
// os/exec (e.g. CreateProcess on the Winlogon desktop under LocalSystem).
func MarkRealtimeProcessID(pid int) error {
	if pid <= 0 {
		return nil
	}
	return applyStates(realtimeOptOutStates(), func(st powerThrottlingState) error {
		return setChildProcessPowerThrottling(pid, st)
	})
}
