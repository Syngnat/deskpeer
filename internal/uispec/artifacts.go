package uispec

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func BuildArtifacts(b *Bundle, target Target) ([]GeneratedArtifact, error) {
	var out []GeneratedArtifact
	if target == TargetGo || target == TargetAll {
		goStyles, err := EmitDesktopGoStyles(b)
		if err != nil {
			return nil, fmt.Errorf("emit go styles: %w", err)
		}
		goMotion, err := EmitDesktopGoMotion(b)
		if err != nil {
			return nil, fmt.Errorf("emit go motion: %w", err)
		}
		out = append(out,
			GeneratedArtifact{RelPath: filepath.Join("internal", "ui", "desktop", "styles", "tokens_gen.go"), Content: goStyles},
			GeneratedArtifact{RelPath: filepath.Join("internal", "ui", "desktop", "motion", "tokens_gen.go"), Content: goMotion},
		)
		for _, flat := range b.Flat {
			goFlat, err := EmitDesktopGoFlatStyles(&flat)
			if err != nil {
				return nil, fmt.Errorf("emit go flat preset %s: %w", flat.PresetID, err)
			}
			out = append(out, GeneratedArtifact{
				RelPath: filepath.Join("internal", "ui", "desktop", "styles", "tokens_"+flat.PresetID+"_gen.go"),
				Content: goFlat,
			})
		}
	}
	if target == TargetAndroid || target == TargetAll {
		ktStyles, ktMotion := EmitAndroidKotlin(b)
		base := filepath.Join("android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "n4")
		out = append(out,
			GeneratedArtifact{RelPath: filepath.Join(base, "styles", "N4TokensGen.kt"), Content: ktStyles},
			GeneratedArtifact{RelPath: filepath.Join(base, "motion", "N4MotionTokensGen.kt"), Content: ktMotion},
		)
		designBase := filepath.Join("android", "app", "src", "main", "java", "top", "syngnat", "deskpeer", "ui", "design", "tokens")
		for _, flat := range b.Flat {
			out = append(out, GeneratedArtifact{
				RelPath: filepath.Join(designBase, flatPresetIdent(flat.PresetID)+"TokensGen.kt"),
				Content: EmitAndroidFlatTokens(&flat),
			})
		}
	}
	if target == TargetIOS || target == TargetAll {
		swStyles, swMotion := EmitIOSSwift(b)
		base := filepath.Join("ios", "DeskPeerApp", "UI", "N4")
		out = append(out,
			GeneratedArtifact{RelPath: filepath.Join(base, "Styles", "N4TokensGen.swift"), Content: swStyles},
			GeneratedArtifact{RelPath: filepath.Join(base, "Motion", "N4MotionTokensGen.swift"), Content: swMotion},
		)
		designBase := filepath.Join("ios", "DeskPeerApp", "UI", "Design", "Tokens")
		for _, flat := range b.Flat {
			out = append(out, GeneratedArtifact{
				RelPath: filepath.Join(designBase, flatPresetIdent(flat.PresetID)+"TokensGen.swift"),
				Content: EmitIOSFlatTokens(&flat),
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("unknown target %q (want go, android, ios, or all)", target)
	}
	return out, nil
}

func WriteOrCheck(repoRoot string, target Target, checkOnly bool) ([]string, error) {
	bundle, err := LoadAndValidate(repoRoot)
	if err != nil {
		return nil, err
	}
	artifacts, err := BuildArtifacts(bundle, target)
	if err != nil {
		return nil, err
	}
	var paths []string
	var mismatches []string
	for _, art := range artifacts {
		abs := filepath.Join(repoRoot, art.RelPath)
		paths = append(paths, art.RelPath)
		if checkOnly {
			onDisk, err := os.ReadFile(abs)
			if err != nil {
				mismatches = append(mismatches, fmt.Sprintf("%s (missing: %v)", art.RelPath, err))
				continue
			}
			if !bytes.Equal(normalizeLF(onDisk), normalizeLF(art.Content)) {
				mismatches = append(mismatches, fmt.Sprintf("%s (out of sync with ui-spec; run: go run ./tools/gen-ui-spec)", art.RelPath))
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir %s: %w", filepath.Dir(abs), err)
		}
		if err := os.WriteFile(abs, art.Content, 0o644); err != nil {
			return nil, fmt.Errorf("write %s: %w", abs, err)
		}
	}
	if len(mismatches) > 0 {
		return paths, fmt.Errorf("ui-spec drift detected:\n  - %s", strings.Join(mismatches, "\n  - "))
	}
	return paths, nil
}

func normalizeLF(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}
