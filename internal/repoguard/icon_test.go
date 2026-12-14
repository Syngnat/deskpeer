package repoguard

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopAppIconFullBleed(t *testing.T) {
	path := repoPath("resources", "icon.png")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()

	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}

	b := img.Bounds()
	if b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatalf("icon dimensions = %dx%d, want 1024x1024", b.Dx(), b.Dy())
	}

	edges := [][2]int{
		{b.Min.X, b.Min.Y + 512},
		{b.Max.X - 1, b.Min.Y + 512},
		{b.Min.X + 512, b.Min.Y},
		{b.Min.X + 512, b.Max.Y - 1},
	}
	for _, pt := range edges {
		a := color.NRGBAModel.Convert(img.At(pt[0], pt[1])).(color.NRGBA).A
		if a < 240 {
			t.Errorf("edge midpoint (%d,%d) alpha = %d, want >= 240 for full-bleed taskbar sizing", pt[0], pt[1], a)
		}
	}

	corners := [][2]int{
		{b.Min.X, b.Min.Y},
		{b.Max.X - 1, b.Min.Y},
		{b.Min.X, b.Max.Y - 1},
		{b.Max.X - 1, b.Max.Y - 1},
	}
	for _, pt := range corners {
		a := color.NRGBAModel.Convert(img.At(pt[0], pt[1])).(color.NRGBA).A
		if a != 0 {
			t.Errorf("corner (%d,%d) alpha = %d, want 0 to preserve rounded corners", pt[0], pt[1], a)
		}
	}
}

func TestMacOSAppIconHIGPadding(t *testing.T) {
	mygoRaw := readRepoFile(t, "mygo.json")
	var cfg struct {
		MacOS struct {
			Icon string `json:"icon"`
		} `json:"macos"`
	}
	if err := json.Unmarshal([]byte(mygoRaw), &cfg); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if cfg.MacOS.Icon == "" {
		t.Fatal("mygo.json macos.icon must point to an Apple HIG padded .icns so the macOS Dock icon is not oversized")
	}
	if !strings.EqualFold(filepath.Ext(cfg.MacOS.Icon), ".icns") {
		t.Fatalf("mygo.json macos.icon = %q, want .icns file", cfg.MacOS.Icon)
	}
	if strings.HasPrefix(filepath.ToSlash(cfg.MacOS.Icon), "resources/") {
		t.Fatalf("mygo.json macos.icon = %q must live outside resources/ so Windows/Linux bundles do not ship it", cfg.MacOS.Icon)
	}

	icnsPath := repoPath(filepath.FromSlash(cfg.MacOS.Icon))
	raw, err := os.ReadFile(icnsPath)
	if err != nil {
		t.Fatalf("read %s: %v", icnsPath, err)
	}
	if len(raw) < 16 || string(raw[:4]) != "icns" {
		t.Fatalf("%s is not a valid Apple .icns file", icnsPath)
	}

	var ic10 []byte
	for pos := 8; pos+8 <= len(raw); {
		tag := string(raw[pos : pos+4])
		size := int(binary.BigEndian.Uint32(raw[pos+4 : pos+8]))
		if size < 8 || pos+size > len(raw) {
			t.Fatalf("%s has malformed chunk %q (size=%d at offset=%d)", icnsPath, tag, size, pos)
		}
		if tag == "ic10" {
			ic10 = raw[pos+8 : pos+size]
			break
		}
		pos += size
	}
	if len(ic10) == 0 {
		t.Fatalf("%s is missing required ic10 (1024x1024 PNG) chunk", icnsPath)
	}

	img, err := png.Decode(bytes.NewReader(ic10))
	if err != nil {
		t.Fatalf("decode ic10 PNG from %s: %v", icnsPath, err)
	}
	b := img.Bounds()
	if b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatalf("ic10 dimensions = %dx%d, want 1024x1024", b.Dx(), b.Dy())
	}

	outerMargins := [][2]int{
		{0, 512}, {1023, 512}, {512, 0}, {512, 1023},
		{40, 512}, {983, 512}, {512, 40}, {512, 983},
	}
	for _, pt := range outerMargins {
		if a := color.NRGBAModel.Convert(img.At(b.Min.X+pt[0], b.Min.Y+pt[1])).(color.NRGBA).A; a != 0 {
			t.Errorf("ic10 outer margin (%d,%d) alpha = %d, want 0 (Apple HIG ~100px inset)", pt[0], pt[1], a)
		}
	}

	innerSafe := [][2]int{
		{120, 512}, {904, 512}, {512, 120}, {512, 904},
	}
	for _, pt := range innerSafe {
		if a := color.NRGBAModel.Convert(img.At(b.Min.X+pt[0], b.Min.Y+pt[1])).(color.NRGBA).A; a < 240 {
			t.Errorf("ic10 inner tile (%d,%d) alpha = %d, want >= 240", pt[0], pt[1], a)
		}
	}

	minX, maxX, minY, maxY := 1024, -1, 1024, -1
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			if color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA).A >= 200 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	tileW := maxX - minX + 1
	tileH := maxY - minY + 1
	if tileW < 810 || tileW > 840 || tileH < 810 || tileH > 840 {
		t.Fatalf("ic10 opaque tile bbox = %dx%d (x=[%d,%d] y=[%d,%d]), want Apple HIG ~824x824 [810..840]", tileW, tileH, minX, maxX, minY, maxY)
	}
}
