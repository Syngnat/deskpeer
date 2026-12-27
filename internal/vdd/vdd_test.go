package vdd

import (
	"encoding/binary"
	"testing"
)

func TestSupportsOSIncludesWin10LTSC2019AndExcludesOlder(t *testing.T) {
	cases := []struct {
		major uint32
		build uint32
		want  bool
	}{
		{6, 3, false},      // Windows 8.1
		{10, 14393, false}, // Win10 1607 (IddCx 1.0)
		{10, 15063, false}, // Win10 1703 (IddCx 1.1)
		{10, 16299, false}, // Win10 1709 (UMDF 2.23 < 2.25)
		{10, 17134, true},  // Win10 1803 (UMDF 2.25 + IddCx 1.2)
		{10, 17763, true},  // Win10 1809 / Enterprise LTSC 2019
		{10, 19041, true},  // Win10 2004
		{10, 22631, true},  // Win11 23H2
		{11, 26100, true},  // Future major
	}
	for _, tc := range cases {
		if got := SupportsOS(tc.major, tc.build); got != tc.want {
			t.Fatalf("SupportsOS(%d, %d) = %v, want %v", tc.major, tc.build, got, tc.want)
		}
	}
	if !SupportsArch("amd64") || SupportsArch("arm64") || SupportsArch("386") {
		t.Fatal("SupportsArch must allow only amd64")
	}
}

func TestIOCTLEncodingMatchesPublicHContract(t *testing.T) {
	if IOCTLPlugIn != 0x0030E004 {
		t.Fatalf("IOCTLPlugIn = 0x%08x, want 0x0030E004", IOCTLPlugIn)
	}
	if IOCTLPlugOut != 0x0030E008 {
		t.Fatalf("IOCTLPlugOut = 0x%08x, want 0x0030E008", IOCTLPlugOut)
	}
	if IOCTLUpdateModes != 0x0030E00C {
		t.Fatalf("IOCTLUpdateModes = 0x%08x, want 0x0030E00C", IOCTLUpdateModes)
	}

	var guid [16]byte
	for i := range guid {
		guid[i] = byte(i + 1)
	}
	in := EncodePlugIn(2, EDIDStandardQHD, guid)
	if len(in) != 24 {
		t.Fatalf("EncodePlugIn len = %d, want 24", len(in))
	}
	if binary.LittleEndian.Uint32(in[0:4]) != 2 || binary.LittleEndian.Uint32(in[4:8]) != EDIDStandardQHD {
		t.Fatalf("unexpected PlugIn header: %x", in[:8])
	}
	for i := 0; i < 16; i++ {
		if in[8+i] != byte(i+1) {
			t.Fatalf("PlugIn container GUID byte %d = %d, want %d", i, in[8+i], i+1)
		}
	}

	out := EncodePlugOut(3)
	if len(out) != 4 || binary.LittleEndian.Uint32(out) != 3 {
		t.Fatalf("unexpected PlugOut payload: %x", out)
	}

	modesPayload, err := EncodeUpdateModes(0, []Mode{
		{Width: 2560, Height: 1440, Sync: 120},
		{Width: 1920, Height: 1080, Sync: 60},
	})
	if err != nil {
		t.Fatalf("EncodeUpdateModes: %v", err)
	}
	if len(modesPayload) != 8+24 {
		t.Fatalf("EncodeUpdateModes len = %d, want 32", len(modesPayload))
	}
	if binary.LittleEndian.Uint32(modesPayload[4:8]) != 2 {
		t.Fatalf("mode count = %d, want 2", binary.LittleEndian.Uint32(modesPayload[4:8]))
	}
	if binary.LittleEndian.Uint32(modesPayload[8:12]) != 2560 ||
		binary.LittleEndian.Uint32(modesPayload[12:16]) != 1440 ||
		binary.LittleEndian.Uint32(modesPayload[16:20]) != 120 {
		t.Fatalf("unexpected first mode encoding: %x", modesPayload[8:20])
	}

	if _, err := EncodeUpdateModes(0, nil); err == nil {
		t.Fatal("expected error for empty mode list")
	}
}

func TestNormalizeDesiredModesClampsAndDeduplicates(t *testing.T) {
	got := NormalizeDesiredModes(Mode{Width: 1921, Height: 1081, Sync: 59})
	if len(got) < 3 {
		t.Fatalf("expected fallback modes, got %v", got)
	}
	if got[0] != (Mode{Width: 1920, Height: 1080, Sync: 60}) {
		t.Fatalf("first mode = %+v, want 1920x1080@60", got[0])
	}
	seen := make(map[Mode]bool)
	for _, m := range got {
		if seen[m] {
			t.Fatalf("duplicate mode in normalized list: %+v", m)
		}
		seen[m] = true
	}
}

func TestAdapterAndDriverPackageMatching(t *testing.T) {
	if !IsDriverPackageKey("deskpeeridddriver.inf_amd64_1234567890abcdef") {
		t.Fatal("expected DeskPeer driver package key to match")
	}
	if IsDriverPackageKey("rustdeskidddriver.inf_amd64_abcdef") {
		t.Fatal("must not match third-party driver package key")
	}
	if !IsVirtualAdapterDevicePath(`\\?\SWD#DeskPeerIdd#DeskPeerIddDriver#{1ca05180-a699-450a-9a0c-de4fbe3ddd89}`) {
		t.Fatal("expected DeskPeer SWD adapter path to match")
	}
	if IsVirtualAdapterDevicePath(`\\?\PCI#VEN_1002&DEV_1638#...`) {
		t.Fatal("physical AMD GPU path must not match virtual adapter")
	}
}
