package styles

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGeneratedFlatThemes(t *testing.T) {
	light := TwelveTTheme(false, false)
	if light.ID() != "12t" || light.Dark() {
		t.Fatalf("12T light identity = %q dark=%v", light.ID(), light.Dark())
	}
	if got, want := light.Color(ColorCanvas), ui.Hex("#F6F2F9"); got != want {
		t.Fatalf("12T light canvas = %v, want %v", got, want)
	}
	if got := light.FontSize(TextRoleBody); got != 14 {
		t.Fatalf("12T body size = %v, want 14", got)
	}
	if got := light.FontWeight(TextRoleTitle); got != 600 {
		t.Fatalf("12T title weight = %d, want 600", got)
	}
	if got := light.Radius(RadiusRolePill); got != 999 {
		t.Fatalf("12T pill radius = %v, want 999", got)
	}
	if got, want := light.Tone(ToneDanger).FG, light.Color(ColorDanger); got != want {
		t.Fatalf("12T danger tone fg = %v, want %v", got, want)
	}

	dark := TwelveTTheme(true, false)
	if !dark.Dark() {
		t.Fatal("12T dark theme reports light")
	}
	if got, want := dark.Color(ColorCanvas), ui.Hex("#141117"); got != want {
		t.Fatalf("12T dark canvas = %v, want %v", got, want)
	}
	if got, want := dark.Color(ColorTextPrimary), ui.Hex("#F6EFFA"); got != want {
		t.Fatalf("12T dark text = %v, want %v", got, want)
	}

	hcLight := TwelveTTheme(false, true)
	if got, want := hcLight.Color(ColorTextPrimary), ui.Hex("#000000"); got != want {
		t.Fatalf("12T high-contrast light text = %v, want %v", got, want)
	}
	hcDark := TwelveTTheme(true, true)
	if got, want := hcDark.Color(ColorTextPrimary), ui.Hex("#FFFFFF"); got != want {
		t.Fatalf("12T high-contrast dark text = %v, want %v", got, want)
	}

	minimal := MinimalTheme(true, false)
	if minimal.ID() != "minimal" || !minimal.Dark() {
		t.Fatalf("minimal identity = %q dark=%v", minimal.ID(), minimal.Dark())
	}
	if got, want := minimal.Color(ColorAccent), ui.Hex("#6E9BFF"); got != want {
		t.Fatalf("minimal dark accent = %v, want %v", got, want)
	}
	if got, want := minimal.Color(ColorPrimaryFill), ui.Hex("#6E9BFF"); got != want {
		t.Fatalf("minimal primary fill = %v, want %v", got, want)
	}
}
