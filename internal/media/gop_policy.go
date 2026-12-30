package media

const (
	// gopOnlyNormalSeconds aligns GOP-only hardware encoders (macOS VideoToolbox
	// MaxKeyFrameInterval, Windows MFT CODECAPI_AVEncMPVGOPSize) with DeskPeer's
	// 20-second periodic GOP. desiredNativeIntraRefreshFrames() requests a 2-4s
	// rolling intra-refresh cycle (120 frames @ 60fps) for NVENC/VA-API, which
	// spread intra macroblocks without IDR spikes; mapping that directly onto
	// MaxKeyFrameInterval caused macOS VideoToolbox to blast full-frame 37 Mbps
	// IDRs every 2.0 seconds across residential WAN uplinks. Recovery on packet
	// loss still triggers immediately via PLI -> ForceIDR().
	gopOnlyNormalSeconds   = 20
	gopOnlyHighLossSeconds = 5
)

// gopSizeForPeriodicIntraRefresh translates an IntraRefreshFrames period into a
// safe full-IDR GOP interval for hardware encoders that lack rolling intra-refresh.
func gopSizeForPeriodicIntraRefresh(fps, intraRefreshFrames int, zeroMeansUnlimited bool) int {
	if fps <= 0 {
		fps = 60
	}
	if intraRefreshFrames <= 0 {
		if zeroMeansUnlimited {
			return 0
		}
		return fps * gopOnlyNormalSeconds
	}
	minSeconds := gopOnlyNormalSeconds
	if intraRefreshFrames <= fps+fps/2 {
		minSeconds = gopOnlyHighLossSeconds
	}
	if minFrames := fps * minSeconds; intraRefreshFrames < minFrames {
		return minFrames
	}
	return intraRefreshFrames
}
