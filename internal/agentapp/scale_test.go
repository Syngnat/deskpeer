package agentapp

import (
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestVideoFrameSizeDoesNotCapRelayTo720p(t *testing.T) {
	width, height := videoFrameSize(protocol.VideoSettings{Width: 2560, Height: 1440}, true)
	if width != 2560 || height != 1440 {
		t.Fatalf("relay native size = %dx%d, want 2560x1440", width, height)
	}

	width, height = videoFrameSize(protocol.VideoSettings{Width: 1920, Height: 1080}, true)
	if width != 1920 || height != 1080 {
		t.Fatalf("relay 1080p size = %dx%d, want 1920x1080", width, height)
	}

	width, height = videoFrameSize(protocol.VideoSettings{Width: 1920, Height: 1080}, false)
	if width != 1920 || height != 1080 {
		t.Fatalf("p2p size = %dx%d, want 1920x1080", width, height)
	}

	width, height = videoFrameSize(protocol.VideoSettings{Width: 1024, Height: 600}, true)
	if width != 1024 || height != 600 {
		t.Fatalf("small relay size = %dx%d, want 1024x600", width, height)
	}

	// Default narrow TURN (3.2 Mbps <= 4 Mbps) caps 4K to 1920x1080; medium
	// TURN (< 20 Mbps) caps at 2560x1440; P2P & wide TURN (>= 20 Mbps) stream
	// true 4K (3840x2160) unscaled.
	width, height = videoFrameSizeForCodec(protocol.VideoSettings{Width: 3840, Height: 2160}, true, protocol.VideoCodecVP9)
	if width != 1920 || height != 1080 {
		t.Fatalf("narrow relay 4K codec cap = %dx%d, want 1920x1080", width, height)
	}
	width, height = videoFrameSizeForCodec(protocol.VideoSettings{Width: 3840, Height: 2160}, false, protocol.VideoCodecVP9)
	if width != 3840 || height != 2160 {
		t.Fatalf("p2p 4K codec size = %dx%d, want 3840x2160", width, height)
	}
	width, height = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 3840, Height: 2160}, true, protocol.VideoCodecVP9, 16_000)
	if width != 2560 || height != 1440 {
		t.Fatalf("medium relay 4K codec cap = %dx%d, want 2560x1440", width, height)
	}
	width, height = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 3840, Height: 2160}, true, protocol.VideoCodecVP9, 200_000)
	if width != 3840 || height != 2160 {
		t.Fatalf("wide relay 4K codec size = %dx%d, want 3840x2160", width, height)
	}
}
