package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestParseWindowsVersion(t *testing.T) {
	tests := []struct {
		in   string
		want [4]uint16
	}{
		{in: "0.1.22", want: [4]uint16{0, 1, 22, 0}},
		{in: "v1.2.3.4", want: [4]uint16{1, 2, 3, 4}},
		{in: "0.1.22-rc.1+abc", want: [4]uint16{0, 1, 22, 0}},
		{in: "", want: [4]uint16{0, 0, 0, 0}},
		{in: "99999.2.3", want: [4]uint16{65535, 2, 3, 0}},
	}
	for _, tc := range tests {
		if got := parseWindowsVersion(tc.in); got != tc.want {
			t.Fatalf("parseWindowsVersion(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestBuildWinresCOFFRejectsUnsupportedArch(t *testing.T) {
	spec := agentWinresSpec(buildConfig{Version: "0.1.22"})
	spec.IconPath = ""
	if _, err := buildWinresCOFF(spec, "mips64"); err == nil {
		t.Fatal("expected error for unsupported architecture mips64")
	}
}

func TestWithWindowsResourcesLifecycleAndUnmanagedPreservation(t *testing.T) {
	pkgDir := t.TempDir()
	spec := agentWinresSpec(buildConfig{Version: "0.1.22"})
	spec.IconPath = ""

	stalePath := filepath.Join(pkgDir, managedWinresPrefix+"amd64.syso")
	if err := os.WriteFile(stalePath, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	var seenDuringBuild []byte
	err := withWindowsResources(pkgDir, "amd64", spec, func() error {
		var readErr error
		seenDuringBuild, readErr = os.ReadFile(stalePath)
		return readErr
	})
	if err != nil {
		t.Fatalf("withWindowsResources: %v", err)
	}
	if len(seenDuringBuild) < 60 || binary.LittleEndian.Uint16(seenDuringBuild[0:2]) != 0x8664 {
		t.Fatalf("expected valid amd64 COFF header during build, got %d bytes", len(seenDuringBuild))
	}
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatalf("expected managed .syso to be removed after build, stat err=%v", err)
	}

	// An unmanaged .syso must be preserved untouched and prevent writing a duplicate resource.
	customPath := filepath.Join(pkgDir, "custom.syso")
	if err := os.WriteFile(customPath, []byte("user-custom"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = withWindowsResources(pkgDir, "amd64", spec, func() error {
		if _, statErr := os.Stat(stalePath); !os.IsNotExist(statErr) {
			return fmt.Errorf("unexpected managed .syso alongside custom.syso")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("withWindowsResources with custom .syso: %v", err)
	}
	got, err := os.ReadFile(customPath)
	if err != nil || string(got) != "user-custom" {
		t.Fatalf("custom.syso modified: got=%q err=%v", got, err)
	}
}

func TestBuildWindowsHelpersEmbedsPEResources(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	mygoJSON, err := os.ReadFile(filepath.Join(repoRoot, "mygo.json"))
	if err != nil {
		t.Fatalf("read repo mygo.json: %v", err)
	}
	iconPNG, err := os.ReadFile(filepath.Join(repoRoot, "resources", "icon.png"))
	if err != nil {
		t.Fatalf("read repo resources/icon.png: %v", err)
	}

	workspace := t.TempDir()
	for _, dir := range []string{
		filepath.Join(workspace, "resources"),
		filepath.Join(workspace, "cmd", "deskpeer"),
		filepath.Join(workspace, "cmd", "deskpeer-agent"),
		filepath.Join(workspace, "cmd", "deskpeer-service"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module deskpeer.winres.test\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "mygo.json"), mygoJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "resources", "icon.png"), iconPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	const stubMain = "package main\n\nfunc main() {}\n"
	if err := os.WriteFile(filepath.Join(workspace, "cmd", "deskpeer", "main.go"), []byte(stubMain), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "cmd", "deskpeer-agent", "main.go"), []byte(stubMain), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "cmd", "deskpeer-service", "main.go"), []byte(stubMain), 0o644); err != nil {
		t.Fatal(err)
	}

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalDir) })

	cfg, err := projectBuildConfig()
	if err != nil {
		t.Fatalf("projectBuildConfig: %v", err)
	}
	wantVersionParts := parseWindowsVersion(cfg.Version)

	for _, tc := range []struct {
		arch    string
		machine uint16
	}{
		{arch: "amd64", machine: pe.IMAGE_FILE_MACHINE_AMD64},
		{arch: "arm64", machine: pe.IMAGE_FILE_MACHINE_ARM64},
	} {
		t.Run(tc.arch, func(t *testing.T) {
			if err := buildAgent("windows", tc.arch); err != nil {
				t.Fatalf("buildAgent(windows, %s): %v", tc.arch, err)
			}
			if err := buildWindowsService(tc.arch); err != nil {
				t.Fatalf("buildWindowsService(%s): %v", tc.arch, err)
			}

			for _, pkg := range []string{"cmd/deskpeer-agent", "cmd/deskpeer-service"} {
				leftovers, err := filepath.Glob(filepath.Join(pkg, "*.syso"))
				if err != nil {
					t.Fatal(err)
				}
				if len(leftovers) != 0 {
					t.Fatalf("%s left behind .syso files: %v", pkg, leftovers)
				}
			}

			verifyLinkedPE(t, filepath.Join("resources", "windows-"+tc.arch, "deskpeer-agent.exe"), tc.machine, cfg, wantVersionParts, agentWinresSpec(cfg))
			verifyLinkedPE(t, filepath.Join("resources", "windows-"+tc.arch, "deskpeer-service.exe"), tc.machine, cfg, wantVersionParts, serviceWinresSpec(cfg))

			if err := writeDesktopWindowsResources([]buildTarget{{goos: "windows", goarch: tc.arch}}); err != nil {
				t.Fatalf("writeDesktopWindowsResources(%s): %v", tc.arch, err)
			}
			desktopOut := filepath.Join("build", "windows-"+tc.arch, "DeskPeer.exe")
			if err := os.MkdirAll(filepath.Dir(desktopOut), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -H=windowsgui -s=false -w=false", "-o", desktopOut, "./cmd/deskpeer")
			cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH="+tc.arch, "CGO_ENABLED=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("build stub DeskPeer.exe (%s): %v\n%s", tc.arch, err, string(out))
			}
			if err := cleanDesktopWindowsResources(); err != nil {
				t.Fatalf("cleanDesktopWindowsResources: %v", err)
			}
			if leftovers, err := filepath.Glob(filepath.Join("cmd", "deskpeer", "*.syso")); err != nil || len(leftovers) != 0 {
				t.Fatalf("cmd/deskpeer left behind .syso files: %v (err=%v)", leftovers, err)
			}
			verifyLinkedPE(t, desktopOut, tc.machine, cfg, wantVersionParts, desktopWinresSpec(cfg))
		})
	}
}

func verifyLinkedPE(t *testing.T, exePath string, wantMachine uint16, cfg buildConfig, wantVer [4]uint16, spec winresSpec) {
	t.Helper()

	f, err := pe.Open(exePath)
	if err != nil {
		t.Fatalf("pe.Open(%s): %v", exePath, err)
	}
	defer f.Close()

	if f.Machine != wantMachine {
		t.Fatalf("%s Machine = 0x%x, want 0x%x", exePath, f.Machine, wantMachine)
	}
	opt64, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		t.Fatalf("%s expected PE32+ OptionalHeader64, got %T", exePath, f.OptionalHeader)
	}
	if opt64.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		t.Fatalf("%s PE Subsystem = %d, want %d (IMAGE_SUBSYSTEM_WINDOWS_GUI to prevent Windows 11 terminal popups on boot/install)", exePath, opt64.Subsystem, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	}

	resources := extractPEResources(t, f, exePath)

	// 1. Verify RT_VERSION (VS_VERSION_INFO)
	verBytes := resources[winresRTVersion][1]
	if len(verBytes) == 0 {
		t.Fatalf("%s missing RT_VERSION resource", exePath)
	}
	root := parseVerNode(t, verBytes)
	if root.key != "VS_VERSION_INFO" {
		t.Fatalf("%s version root key = %q, want VS_VERSION_INFO", exePath, root.key)
	}
	if len(root.value) != 52 {
		t.Fatalf("%s VS_FIXEDFILEINFO len = %d, want 52", exePath, len(root.value))
	}
	le := binary.LittleEndian
	if sig := le.Uint32(root.value[0:4]); sig != 0xFEEF04BD {
		t.Fatalf("%s VS_FIXEDFILEINFO signature = 0x%x, want 0xfeef04bd", exePath, sig)
	}
	wantMS := uint32(wantVer[0])<<16 | uint32(wantVer[1])
	wantLS := uint32(wantVer[2])<<16 | uint32(wantVer[3])
	if gotMS, gotLS := le.Uint32(root.value[8:12]), le.Uint32(root.value[12:16]); gotMS != wantMS || gotLS != wantLS {
		t.Fatalf("%s fixed FileVersion = (%08x,%08x), want (%08x,%08x)", exePath, gotMS, gotLS, wantMS, wantLS)
	}
	if gotOS := le.Uint32(root.value[32:36]); gotOS != 0x00040004 {
		t.Fatalf("%s dwFileOS = 0x%x, want 0x40004", exePath, gotOS)
	}
	if gotType := le.Uint32(root.value[36:40]); gotType != 1 {
		t.Fatalf("%s dwFileType = %d, want 1 (VFT_APP)", exePath, gotType)
	}

	tables := map[string]map[string]string{}
	var translationBytes []byte
	for _, child := range root.children {
		switch child.key {
		case "StringFileInfo":
			for _, tbl := range child.children {
				kv := map[string]string{}
				for _, entry := range tbl.children {
					kv[entry.key] = decodeUTF16Z(entry.value)
				}
				tables[strings.ToLower(tbl.key)] = kv
			}
		case "VarFileInfo":
			for _, v := range child.children {
				if v.key == "Translation" {
					translationBytes = v.value
				}
			}
		}
	}

	for langKey, wantDesc := range map[string]string{
		"040904b0": spec.FileDescriptionEN,
		"080404b0": spec.FileDescriptionZH,
	} {
		kv, ok := tables[langKey]
		if !ok {
			t.Fatalf("%s missing StringTable %s (have %v)", exePath, langKey, tables)
		}
		for field, want := range map[string]string{
			"CompanyName":      cfg.Publisher,
			"ProductName":      cfg.Name,
			"FileDescription":  wantDesc,
			"FileVersion":      cfg.Version,
			"ProductVersion":   cfg.Version,
			"InternalName":     spec.InternalName,
			"OriginalFilename": spec.OriginalFilename,
			"LegalCopyright":   cfg.Copyright,
		} {
			if kv[field] != want {
				t.Fatalf("%s [%s] %s = %q, want %q", exePath, langKey, field, kv[field], want)
			}
		}
	}
	wantTrans := []byte{0x09, 0x04, 0xB0, 0x04, 0x04, 0x08, 0xB0, 0x04}
	if !bytes.Equal(translationBytes, wantTrans) {
		t.Fatalf("%s VarFileInfo Translation = %x, want %x", exePath, translationBytes, wantTrans)
	}

	// 2. Verify RT_MANIFEST (valid XML + asInvoker + PerMonitorV2 + Win10/11)
	manifestBytes := resources[winresRTManifest][1]
	if len(manifestBytes) == 0 {
		t.Fatalf("%s missing RT_MANIFEST resource", exePath)
	}
	var parsedXML any
	if err := xml.Unmarshal(manifestBytes, &parsedXML); err != nil {
		t.Fatalf("%s RT_MANIFEST invalid XML: %v\n%s", exePath, err, manifestBytes)
	}
	manifestText := string(manifestBytes)
	wantManifestVer := fmt.Sprintf(`version="%d.%d.%d.%d"`, wantVer[0], wantVer[1], wantVer[2], wantVer[3])
	for _, needle := range []string{
		fmt.Sprintf(`name="%s"`, spec.AssemblyName),
		wantManifestVer,
		fmt.Sprintf("<description>%s</description>", spec.FileDescriptionEN),
		`level="asInvoker"`,
		`uiAccess="false"`,
		`{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}`,
		`PerMonitorV2`,
		`UTF-8`,
	} {
		if !strings.Contains(manifestText, needle) {
			t.Fatalf("%s RT_MANIFEST missing %q:\n%s", exePath, needle, manifestText)
		}
	}

	if spec.MyGoIdentifier != "" {
		for _, langKey := range []string{"040904b0", "080404b0"} {
			if got := tables[langKey]["MyGoIdentifier"]; got != spec.MyGoIdentifier {
				t.Fatalf("%s [%s] MyGoIdentifier = %q, want %q", exePath, langKey, got, spec.MyGoIdentifier)
			}
		}
	}
	if spec.IncludeCommonControls && !strings.Contains(manifestText, "Microsoft.Windows.Common-Controls") {
		t.Fatalf("%s RT_MANIFEST missing Microsoft.Windows.Common-Controls:\n%s", exePath, manifestText)
	}
	hasDebugInfo := false
	for _, sec := range f.Sections {
		if sec.Name == ".zdebug_info" || sec.Name == ".debug_info" {
			hasDebugInfo = true
			break
		}
	}
	if !hasDebugInfo || len(f.Symbols) == 0 {
		t.Fatalf("%s missing unstripped symbols/DWARF (symbols=%d hasDebugInfo=%v; Windows binaries must retain symbols/DWARF to reduce AV false positives)", exePath, len(f.Symbols), hasDebugInfo)
	}

	// 3. Verify RT_GROUP_ICON + every RT_ICON PNG frame
	groupBytes := resources[winresRTGroupIcon][1]
	if len(groupBytes) < 6 {
		t.Fatalf("%s missing or truncated RT_GROUP_ICON (%d bytes)", exePath, len(groupBytes))
	}
	if reserved := le.Uint16(groupBytes[0:2]); reserved != 0 {
		t.Fatalf("%s GRPICONDIR reserved = %d, want 0", exePath, reserved)
	}
	if iconType := le.Uint16(groupBytes[2:4]); iconType != 1 {
		t.Fatalf("%s GRPICONDIR type = %d, want 1", exePath, iconType)
	}
	count := int(le.Uint16(groupBytes[4:6]))
	if count != len(windowsIconSizes) {
		t.Fatalf("%s GRPICONDIR count = %d, want %d", exePath, count, len(windowsIconSizes))
	}
	if len(groupBytes) != 6+14*count {
		t.Fatalf("%s RT_GROUP_ICON len = %d, want %d", exePath, len(groupBytes), 6+14*count)
	}
	for i, wantSize := range windowsIconSizes {
		off := 6 + 14*i
		w := int(groupBytes[off])
		h := int(groupBytes[off+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		if w != wantSize || h != wantSize {
			t.Fatalf("%s icon entry %d dims = %dx%d, want %dx%d", exePath, i, w, h, wantSize, wantSize)
		}
		byteSize := le.Uint32(groupBytes[off+8 : off+12])
		iconID := le.Uint16(groupBytes[off+12 : off+14])
		pngBytes := resources[winresRTIcon][iconID]
		if uint32(len(pngBytes)) != byteSize {
			t.Fatalf("%s RT_ICON[%d] len = %d, want %d", exePath, iconID, len(pngBytes), byteSize)
		}
		pngCfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatalf("%s RT_ICON[%d] decode PNG: %v", exePath, iconID, err)
		}
		if pngCfg.Width != wantSize || pngCfg.Height != wantSize {
			t.Fatalf("%s RT_ICON[%d] PNG size = %dx%d, want %dx%d", exePath, iconID, pngCfg.Width, pngCfg.Height, wantSize, wantSize)
		}
	}
}

func extractPEResources(t *testing.T, f *pe.File, label string) map[uint16]map[uint16][]byte {
	t.Helper()

	sec := f.Section(".rsrc")
	if sec == nil {
		t.Fatalf("%s has no .rsrc section", label)
	}
	raw, err := sec.Data()
	if err != nil {
		t.Fatalf("%s read .rsrc section: %v", label, err)
	}
	if len(raw) < 16 {
		t.Fatalf("%s .rsrc section truncated (%d bytes)", label, len(raw))
	}

	le := binary.LittleEndian
	out := map[uint16]map[uint16][]byte{}

	readDirEntries := func(off uint32) []struct {
		id    uint32
		value uint32
	} {
		if int(off)+16 > len(raw) {
			t.Fatalf("%s resource directory offset %d out of range (%d)", label, off, len(raw))
		}
		named := int(le.Uint16(raw[off+12 : off+14]))
		byID := int(le.Uint16(raw[off+14 : off+16]))
		total := named + byID
		entries := make([]struct {
			id    uint32
			value uint32
		}, 0, total)
		for i := range total {
			pos := int(off) + 16 + 8*i
			if pos+8 > len(raw) {
				t.Fatalf("%s resource entry out of range", label)
			}
			entries = append(entries, struct {
				id    uint32
				value uint32
			}{
				id:    le.Uint32(raw[pos : pos+4]),
				value: le.Uint32(raw[pos+4 : pos+8]),
			})
		}
		return entries
	}

	for _, rtEntry := range readDirEntries(0) {
		if rtEntry.value&0x80000000 == 0 {
			continue
		}
		rt := uint16(rtEntry.id)
		out[rt] = map[uint16][]byte{}
		for _, idEntry := range readDirEntries(rtEntry.value & 0x7FFFFFFF) {
			if idEntry.value&0x80000000 == 0 {
				continue
			}
			id := uint16(idEntry.id)
			for _, langEntry := range readDirEntries(idEntry.value & 0x7FFFFFFF) {
				if langEntry.value&0x80000000 != 0 {
					continue
				}
				dataEntryOff := int(langEntry.value)
				if dataEntryOff+16 > len(raw) {
					t.Fatalf("%s resource data entry out of range", label)
				}
				dataRVA := le.Uint32(raw[dataEntryOff : dataEntryOff+4])
				dataSize := le.Uint32(raw[dataEntryOff+4 : dataEntryOff+8])
				if dataRVA < sec.VirtualAddress {
					t.Fatalf("%s resource RVA 0x%x < .rsrc VA 0x%x", label, dataRVA, sec.VirtualAddress)
				}
				start := int(dataRVA - sec.VirtualAddress)
				end := start + int(dataSize)
				if start < 0 || end > len(raw) {
					t.Fatalf("%s resource payload [%d:%d] outside .rsrc (%d bytes)", label, start, end, len(raw))
				}
				out[rt][id] = raw[start:end]
				break
			}
		}
	}
	return out
}

type parsedVerNode struct {
	key      string
	value    []byte
	children []parsedVerNode
}

func parseVerNode(t *testing.T, data []byte) parsedVerNode {
	t.Helper()
	node, _ := parseVerNodeAt(t, data, 0)
	return node
}

func parseVerNodeAt(t *testing.T, data []byte, start int) (parsedVerNode, int) {
	t.Helper()
	if start+6 > len(data) {
		t.Fatalf("version node header at %d exceeds %d bytes", start, len(data))
	}
	le := binary.LittleEndian
	wLength := int(le.Uint16(data[start : start+2]))
	wValueLength := int(le.Uint16(data[start+2 : start+4]))
	wType := le.Uint16(data[start+4 : start+6])
	end := start + wLength
	if wLength < 6 || end > len(data) {
		t.Fatalf("invalid version node wLength=%d at %d (total=%d)", wLength, start, len(data))
	}

	pos := start + 6
	var keyUnits []uint16
	for pos+2 <= end {
		u := le.Uint16(data[pos : pos+2])
		pos += 2
		if u == 0 {
			break
		}
		keyUnits = append(keyUnits, u)
	}
	for pos%4 != 0 && pos < end {
		pos++
	}
	valBytes := wValueLength
	if wType == 1 {
		valBytes = wValueLength * 2
	}
	if pos+valBytes > end {
		t.Fatalf("version node %q value exceeds end (%d+%d > %d)", string(utf16.Decode(keyUnits)), pos, valBytes, end)
	}
	val := append([]byte(nil), data[pos:pos+valBytes]...)
	pos += valBytes

	var children []parsedVerNode
	for pos < end {
		for pos%4 != 0 && pos < end {
			pos++
		}
		if pos >= end {
			break
		}
		child, nextPos := parseVerNodeAt(t, data, pos)
		children = append(children, child)
		pos = nextPos
	}

	return parsedVerNode{
		key:      string(utf16.Decode(keyUnits)),
		value:    val,
		children: children,
	}, end
}

func decodeUTF16Z(raw []byte) string {
	le := binary.LittleEndian
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		u := le.Uint16(raw[i : i+2])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}
