package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
)

const (
	managedWinresPrefix = "deskpeer_winres_windows_"

	winresRTIcon      uint16 = 3
	winresRTGroupIcon uint16 = 14
	winresRTVersion   uint16 = 16
	winresRTManifest  uint16 = 24

	winresLangENUS uint16 = 0x0409
	winresLangZHCN uint16 = 0x0804
)

var windowsIconSizes = []int{16, 24, 32, 48, 64, 128, 256}

type winresSpec struct {
	AssemblyName          string
	CompanyName           string
	ProductName           string
	FileDescriptionEN     string
	FileDescriptionZH     string
	Version               string
	InternalName          string
	OriginalFilename      string
	LegalCopyright        string
	MyGoIdentifier        string
	IconPath              string
	IncludeCommonControls bool
}

func desktopWinresSpec(cfg buildConfig) winresSpec {
	spec := buildHelperWinresSpec(cfg, "", "DeskPeer.exe", "DeskPeer", "DeskPeer 远程桌面")
	spec.AssemblyName = strings.TrimSpace(cfg.Identifier)
	if spec.AssemblyName == "" {
		spec.AssemblyName = "top.syngnat.deskpeer"
	}
	spec.MyGoIdentifier = spec.AssemblyName
	spec.IncludeCommonControls = true
	return spec
}

func agentWinresSpec(cfg buildConfig) winresSpec {
	return buildHelperWinresSpec(cfg, "agent", "deskpeer-agent.exe", "DeskPeer Remote Desktop Agent", "DeskPeer 远程桌面代理")
}

func serviceWinresSpec(cfg buildConfig) winresSpec {
	return buildHelperWinresSpec(cfg, "service", "deskpeer-service.exe", "DeskPeer Unattended Access Service", "DeskPeer 无人值守服务")
}

func buildHelperWinresSpec(cfg buildConfig, idSuffix, exeName, descEN, descZH string) winresSpec {
	product := strings.TrimSpace(cfg.Name)
	if product == "" {
		product = "DeskPeer"
	}
	company := strings.TrimSpace(cfg.Publisher)
	if company == "" {
		company = "Syngnat"
	}
	identifier := strings.TrimSpace(cfg.Identifier)
	if identifier == "" {
		identifier = "top.syngnat.deskpeer"
	}
	version := strings.TrimSpace(cfg.Version)
	if version == "" {
		version = "0.0.0"
	}
	copyright := strings.TrimSpace(cfg.Copyright)
	if copyright == "" {
		copyright = "© 2026 " + company
	}
	iconPath := strings.TrimSpace(cfg.Icon)
	if iconPath == "" {
		iconPath = filepath.Join("resources", "icon.png")
	}
	return winresSpec{
		AssemblyName:      identifier + "." + idSuffix,
		CompanyName:       company,
		ProductName:       product,
		FileDescriptionEN: descEN,
		FileDescriptionZH: descZH,
		Version:           version,
		InternalName:      exeName,
		OriginalFilename:  exeName,
		LegalCopyright:    copyright,
		IconPath:          iconPath,
	}
}

// withWindowsResources materializes a temporary COFF .syso inside pkgDir for a
// single `go build` invocation and removes it before returning.
//
// `go build -overlay` does not apply to .syso files, so the Go linker requires
// the COFF resource object to sit inside the target main package directory
// during linking. Any pre-existing unmanaged .syso is preserved untouched.
func withWindowsResources(pkgDir, goarch string, spec winresSpec, buildFn func() error) error {
	existing, err := filepath.Glob(filepath.Join(pkgDir, "*.syso"))
	if err != nil {
		return fmt.Errorf("list .syso files in %s: %w", pkgDir, err)
	}
	for _, path := range existing {
		base := filepath.Base(path)
		if isManagedWinresSyso(base) {
			if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return fmt.Errorf("remove stale resource %s: %w", path, rmErr)
			}
			continue
		}
		// Respect any hand-maintained .syso in the package to avoid duplicate .rsrc sections.
		return buildFn()
	}

	sysoBytes, err := buildWinresCOFF(spec, goarch)
	if err != nil {
		return err
	}
	sysoPath := filepath.Join(pkgDir, managedWinresPrefix+goarch+".syso")
	if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
		return fmt.Errorf("write Windows resource %s: %w", sysoPath, err)
	}
	defer func() { _ = os.Remove(sysoPath) }()
	return buildFn()
}

func writeDesktopWindowsResources(targets []buildTarget) error {
	var arches []string
	seen := make(map[string]bool)
	for _, t := range targets {
		if t.goos != "windows" || seen[t.goarch] {
			continue
		}
		seen[t.goarch] = true
		arches = append(arches, t.goarch)
	}
	if len(arches) == 0 {
		return nil
	}
	cfg, err := projectBuildConfig()
	if err != nil {
		return err
	}
	pkgDir := filepath.Join("cmd", "deskpeer")
	if err := cleanDesktopWindowsResources(); err != nil {
		return err
	}
	spec := desktopWinresSpec(cfg)
	for _, arch := range arches {
		sysoBytes, err := buildWinresCOFF(spec, arch)
		if err != nil {
			_ = cleanDesktopWindowsResources()
			return fmt.Errorf("build desktop Windows resource (%s): %w", arch, err)
		}
		sysoPath := filepath.Join(pkgDir, managedWinresPrefix+arch+".syso")
		if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
			_ = cleanDesktopWindowsResources()
			return fmt.Errorf("write desktop Windows resource %s: %w", sysoPath, err)
		}
		fmt.Println("DeskPeer Desktop Windows resources ready:", sysoPath)
	}
	return nil
}

func cleanDesktopWindowsResources() error {
	pkgDir := filepath.Join("cmd", "deskpeer")
	matches, err := filepath.Glob(filepath.Join(pkgDir, managedWinresPrefix+"*.syso"))
	if err != nil {
		return fmt.Errorf("list desktop Windows resources: %w", err)
	}
	for _, p := range matches {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove desktop Windows resource %s: %w", p, err)
		}
	}
	return nil
}

func isManagedWinresSyso(name string) bool {
	return strings.HasPrefix(name, managedWinresPrefix) && strings.HasSuffix(name, ".syso")
}

// buildWinresCOFF produces a Windows COFF object (.syso) containing an .rsrc
// section with DeskPeer's icon group, VS_VERSION_INFO, and asInvoker manifest.
func buildWinresCOFF(spec winresSpec, goarch string) ([]byte, error) {
	arch, ok := map[string]struct{ machine, relocation uint16 }{
		"amd64": {0x8664, 0x0003}, // IMAGE_FILE_MACHINE_AMD64 + IMAGE_REL_AMD64_ADDR32NB
		"arm64": {0xAA64, 0x0002}, // IMAGE_FILE_MACHINE_ARM64 + IMAGE_REL_ARM64_ADDR32NB
		"386":   {0x014C, 0x0007}, // IMAGE_FILE_MACHINE_I386  + IMAGE_REL_I386_DIR32NB
	}[goarch]
	if !ok {
		return nil, fmt.Errorf("unsupported Windows resource architecture %q", goarch)
	}

	res := map[uint16]map[uint16][]byte{
		winresRTVersion:  {1: buildVersionInfo(spec)},
		winresRTManifest: {1: []byte(buildWindowsManifest(spec))},
	}

	if strings.TrimSpace(spec.IconPath) != "" {
		iconSrc, err := os.ReadFile(spec.IconPath)
		if err != nil {
			return nil, fmt.Errorf("read icon %s: %w", spec.IconPath, err)
		}
		frames, err := renderWindowsIconPNGs(iconSrc)
		if err != nil {
			return nil, fmt.Errorf("render icon %s: %w", spec.IconPath, err)
		}
		res[winresRTIcon] = make(map[uint16][]byte, len(frames))
		var group bytes.Buffer
		_ = binary.Write(&group, binary.LittleEndian, [3]uint16{0, 1, uint16(len(frames))})
		for i, frame := range frames {
			id := uint16(i + 1)
			res[winresRTIcon][id] = frame
			dim := byte(windowsIconSizes[i])
			if windowsIconSizes[i] >= 256 {
				dim = 0
			}
			group.Write([]byte{dim, dim, 0, 0})
			_ = binary.Write(&group, binary.LittleEndian, [2]uint16{1, 32})
			_ = binary.Write(&group, binary.LittleEndian, uint32(len(frame)))
			_ = binary.Write(&group, binary.LittleEndian, id)
		}
		res[winresRTGroupIcon] = map[uint16][]byte{1: group.Bytes()}
	}

	return packResourceCOFF(arch.machine, arch.relocation, winresLangENUS, res), nil
}

func packResourceCOFF(machine, relocation, langID uint16, res map[uint16]map[uint16][]byte) []byte {
	types := sortedUint16Keys(res)
	dirSize := func(n int) int { return 16 + 8*n }

	size := dirSize(len(types))
	leafCount := 0
	for _, rt := range types {
		ids := res[rt]
		size += dirSize(len(ids)) + len(ids)*dirSize(1)
		leafCount += len(ids)
	}
	entriesAt := size
	dataAt := entriesAt + 16*leafCount

	raw := make([]byte, dataAt)
	le := binary.LittleEndian
	writeDirCount := func(at, n int) {
		le.PutUint16(raw[at+14:], uint16(n)) // NumberOfIdEntries
	}

	var relocs []uint32
	var data bytes.Buffer
	writeDirCount(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt

	for i, rt := range types {
		le.PutUint32(raw[16+8*i:], uint32(rt))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := sortedUint16Keys(res[rt])
		idDir := next
		writeDirCount(idDir, len(ids))
		next += dirSize(len(ids))

		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			writeDirCount(next, 1)
			le.PutUint32(raw[next+16:], uint32(langID))
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)

			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			payload := res[rt][id]
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len())) // OffsetToData (RVA after relocation)
			le.PutUint32(raw[entry+4:], uint32(len(payload)))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(payload)
		}
	}

	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}

	var out bytes.Buffer
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)

	_ = binary.Write(&out, le, struct {
		Machine, Sections                   uint16
		Time, Symbols, SymbolCount          uint32
		OptionalHeaderSize, Characteristics uint16
	}{machine, 1, 0, uint32(symbolsAt), 1, 0, 0})

	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt), uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})

	out.Write(raw)
	for _, offset := range relocs {
		_ = binary.Write(&out, le, offset)    // VirtualAddress within .rsrc
		_ = binary.Write(&out, le, uint32(0)) // SymbolTableIndex 0 (the .rsrc section)
		_ = binary.Write(&out, le, relocation)
	}

	// Single static section symbol for .rsrc, followed by an empty string table.
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0)) // Value
	_ = binary.Write(&out, le, uint16(1)) // SectionNumber (1-based)
	_ = binary.Write(&out, le, uint16(0)) // Type
	out.Write([]byte{3, 0})               // IMAGE_SYM_CLASS_STATIC, NumberOfAuxSymbols=0
	_ = binary.Write(&out, le, uint32(4)) // Empty string table size
	return out.Bytes()
}

func sortedUint16Keys[V any](m map[uint16]V) []uint16 {
	keys := make([]uint16, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func parseWindowsVersion(v string) [4]uint16 {
	var out [4]uint16
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
	v, _, _ = strings.Cut(v, "-")
	v, _, _ = strings.Cut(v, "+")
	for i, part := range strings.SplitN(v, ".", 4) {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 0 {
			continue
		}
		if n > 0xFFFF {
			n = 0xFFFF
		}
		out[i] = uint16(n)
	}
	return out
}

func buildWindowsManifest(spec winresSpec) string {
	v := parseWindowsVersion(spec.Version)
	assemblyName := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			return r
		}
		return -1
	}, spec.AssemblyName)
	if assemblyName == "" {
		assemblyName = "top.syngnat.deskpeer"
	}
	var descBuf bytes.Buffer
	_ = xml.EscapeText(&descBuf, []byte(spec.FileDescriptionEN))

	commonControls := ""
	if spec.IncludeCommonControls {
		commonControls = `  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
`
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="%s" version="%d.%d.%d.%d" processorArchitecture="*"/>
  <description>%s</description>
%s  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
      <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
    </windowsSettings>
  </application>
</assembly>
`, assemblyName, v[0], v[1], v[2], v[3], descBuf.String(), commonControls)
}

func buildVersionInfo(spec winresSpec) []byte {
	v := parseWindowsVersion(spec.Version)
	fixed := make([]byte, 52)
	le := binary.LittleEndian
	le.PutUint32(fixed[0:], 0xFEEF04BD)                    // dwSignature
	le.PutUint32(fixed[4:], 0x00010000)                    // dwStrucVersion
	le.PutUint32(fixed[8:], uint32(v[0])<<16|uint32(v[1])) // dwFileVersionMS
	le.PutUint32(fixed[12:], uint32(v[2])<<16|uint32(v[3]))
	copy(fixed[16:24], fixed[8:16])      // dwProductVersionMS/LS
	le.PutUint32(fixed[24:], 0x0000003F) // dwFileFlagsMask
	le.PutUint32(fixed[32:], 0x00040004) // dwFileOS: VOS_NT_WINDOWS32
	le.PutUint32(fixed[36:], 1)          // dwFileType: VFT_APP

	type langEntry struct {
		id   uint16
		desc string
	}
	langs := []langEntry{{id: winresLangENUS, desc: spec.FileDescriptionEN}}
	if strings.TrimSpace(spec.FileDescriptionZH) != "" {
		langs = append(langs, langEntry{id: winresLangZHCN, desc: spec.FileDescriptionZH})
	}

	var tables []verNode
	var translation []byte
	for _, lang := range langs {
		var entries []verNode
		for _, pair := range [][2]string{
			{"CompanyName", spec.CompanyName},
			{"FileDescription", lang.desc},
			{"FileVersion", spec.Version},
			{"InternalName", spec.InternalName},
			{"LegalCopyright", spec.LegalCopyright},
			{"OriginalFilename", spec.OriginalFilename},
			{"ProductName", spec.ProductName},
			{"ProductVersion", spec.Version},
			{"MyGoIdentifier", spec.MyGoIdentifier},
		} {
			if pair[1] == "" {
				continue
			}
			text := utf16.Encode([]rune(pair[1] + "\x00"))
			val := make([]byte, 2*len(text))
			for i, u := range text {
				le.PutUint16(val[2*i:], u)
			}
			entries = append(entries, verNode{key: pair[0], text: true, value: val, valueLen: len(text)})
		}
		tables = append(tables, verNode{
			key:      fmt.Sprintf("%04x%04x", lang.id, 1200),
			text:     true,
			children: entries,
		})
		translation = append(translation, byte(lang.id), byte(lang.id>>8), 0xB0, 0x04)
	}

	root := verNode{
		key:      "VS_VERSION_INFO",
		value:    fixed,
		valueLen: len(fixed),
		children: []verNode{
			{key: "StringFileInfo", text: true, children: tables},
			{key: "VarFileInfo", text: true, children: []verNode{
				{key: "Translation", value: translation, valueLen: len(translation)},
			}},
		},
	}
	return root.encode()
}

type verNode struct {
	key      string
	text     bool
	value    []byte
	valueLen int // bytes for binary values, UTF-16 code units (including NUL) for text
	children []verNode
}

func (n verNode) encode() []byte {
	b := make([]byte, 6)
	for _, u := range utf16.Encode([]rune(n.key + "\x00")) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	pad4 := func() {
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	pad4()
	b = append(b, n.value...)
	for _, child := range n.children {
		pad4()
		b = append(b, child.encode()...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], uint16(n.valueLen))
	if n.text {
		binary.LittleEndian.PutUint16(b[4:], 1)
	}
	return b
}

var iconPNGCache struct {
	sync.Mutex
	sum    [32]byte
	frames [][]byte
}

func renderWindowsIconPNGs(src []byte) ([][]byte, error) {
	sum := sha256.Sum256(src)
	iconPNGCache.Lock()
	defer iconPNGCache.Unlock()
	if iconPNGCache.frames != nil && iconPNGCache.sum == sum {
		return iconPNGCache.frames, nil
	}
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("decode PNG icon: %w", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, fmt.Errorf("invalid icon dimensions %dx%d", bounds.Dx(), bounds.Dy())
	}
	frames := make([][]byte, len(windowsIconSizes))
	for i, size := range windowsIconSizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, resizeSquareIcon(img, size)); err != nil {
			return nil, fmt.Errorf("encode %dx%d PNG icon: %w", size, size, err)
		}
		frames[i] = buf.Bytes()
	}
	iconPNGCache.sum = sum
	iconPNGCache.frames = frames
	return frames, nil
}

func resizeSquareIcon(img image.Image, size int) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	if w == 0 || h == 0 {
		return dst
	}
	sx, sy := float64(w)/float64(size), float64(h)/float64(size)
	at := func(x, y int) (float64, float64, float64, float64) {
		cx := b.Min.X + min(max(x, 0), w-1)
		cy := b.Min.Y + min(max(y, 0), h-1)
		c := color.NRGBAModel.Convert(img.At(cx, cy)).(color.NRGBA)
		a := float64(c.A)
		return float64(c.R) * a, float64(c.G) * a, float64(c.B) * a, a
	}
	for y := range size {
		for x := range size {
			var r, g, bl, a, n float64
			if sx >= 1 && sy >= 1 {
				x0, x1 := int(float64(x)*sx), max(int(float64(x+1)*sx), int(float64(x)*sx)+1)
				y0, y1 := int(float64(y)*sy), max(int(float64(y+1)*sy), int(float64(y)*sy)+1)
				for yy := y0; yy < y1; yy++ {
					for xx := x0; xx < x1; xx++ {
						cr, cg, cb, ca := at(xx, yy)
						r, g, bl, a, n = r+cr, g+cg, bl+cb, a+ca, n+1
					}
				}
			} else {
				fx, fy := (float64(x)+0.5)*sx-0.5, (float64(y)+0.5)*sy-0.5
				x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
				dx, dy := fx-float64(x0), fy-float64(y0)
				for _, s := range [4]struct {
					x, y int
					wt   float64
				}{
					{x0, y0, (1 - dx) * (1 - dy)},
					{x0 + 1, y0, dx * (1 - dy)},
					{x0, y0 + 1, (1 - dx) * dy},
					{x0 + 1, y0 + 1, dx * dy},
				} {
					cr, cg, cb, ca := at(s.x, s.y)
					r, g, bl, a, n = r+cr*s.wt, g+cg*s.wt, bl+cb*s.wt, a+ca*s.wt, n+s.wt
				}
			}
			if a == 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(min(max(int(r/a+0.5), 0), 255)),
				G: uint8(min(max(int(g/a+0.5), 0), 255)),
				B: uint8(min(max(int(bl/a+0.5), 0), 255)),
				A: uint8(min(max(int(a/n+0.5), 0), 255)),
			})
		}
	}
	return dst
}
