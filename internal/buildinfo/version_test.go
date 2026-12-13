package buildinfo

import "testing"

func TestNormalizeCompareAndOutdated(t *testing.T) {
	if got := NormalizeVersion(" v0.1.18 "); got != "0.1.18" {
		t.Fatalf("NormalizeVersion = %q, want 0.1.18", got)
	}
	if got := NormalizeVersion("bad version!!"); got != "" {
		t.Fatalf("NormalizeVersion(invalid) = %q, want empty", got)
	}
	if got := NormalizeVersion("no-digits"); got != "" {
		t.Fatalf("NormalizeVersion(no-digits) = %q, want empty", got)
	}
	if CompareVersions("0.1.18", "0.1.19") != -1 {
		t.Fatal("expected 0.1.18 < 0.1.19")
	}
	if CompareVersions("0.1.2", "0.1.18") != -1 {
		t.Fatal("expected 0.1.2 < 0.1.18 numerically")
	}
	if CompareVersions("v0.1.19", "0.1.19") != 0 {
		t.Fatal("expected v0.1.19 == 0.1.19")
	}
	if CompareVersions("0.1.19-rc.1", "0.1.19") != -1 {
		t.Fatal("expected prerelease < final")
	}
	if !IsOutdated("0.1.18", "0.1.19") {
		t.Fatal("expected 0.1.18 outdated vs 0.1.19")
	}
	if IsOutdated("", "0.1.19") || IsOutdated("0.1.19", "0.1.19") || IsOutdated("0.1.20", "0.1.19") {
		t.Fatal("unexpected IsOutdated true")
	}
	if got := MaxVersion("v0.1.18", "0.1.19"); got != "0.1.19" {
		t.Fatalf("MaxVersion = %q, want 0.1.19", got)
	}
}
