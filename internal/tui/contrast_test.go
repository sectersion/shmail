package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func hexLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		t.Fatalf("bad hex color %q", hex)
	}
	var channels [3]float64
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseUint(hex[i*2:i*2+2], 16, 8)
		if err != nil {
			t.Fatalf("bad hex color %q: %v", hex, err)
		}
		c := float64(v) / 255
		if c <= 0.03928 {
			c = c / 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		channels[i] = c
	}
	return 0.2126*channels[0] + 0.7152*channels[1] + 0.0722*channels[2]
}

func hexContrast(t *testing.T, fg, bg string) float64 {
	t.Helper()
	l1 := hexLuminance(t, fg)
	l2 := hexLuminance(t, bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestPaletteContrast(t *testing.T) {
	darkText := map[string]string{
		"TextPrimary": hexTextDark, "TextBody": hexBodyDark, "TextDim": hexDimDark, "TextFaint": hexFaintDark,
		"Indigo": hexIndigoDark, "IndigoBright": hexIndigoBrightD, "Fuchsia": hexFuchsiaD,
		"Green": hexGreenD, "Red": hexRedD, "Warn": hexWarnD, "SubtleIndigo": hexSubtleIndigoD,
	}
	lightText := map[string]string{
		"TextPrimary": hexTextLight, "TextBody": hexBodyLight, "TextDim": hexDimLight, "TextFaint": hexFaintLight,
		"Indigo": hexIndigo, "IndigoBright": hexIndigoBrightL, "Fuchsia": hexFuchsiaL,
		"Green": hexGreenL, "Red": hexRedL, "Warn": hexWarnL, "SubtleIndigo": hexSubtleIndigoL,
	}
	for _, bg := range []string{"#000000", "#121212"} {
		for name, fg := range darkText {
			if got := hexContrast(t, fg, bg); got < 4.5 {
				t.Errorf("dark %s %s on %s contrast %.2f < 4.5", name, fg, bg, got)
			}
		}
	}
	for name, fg := range lightText {
		if got := hexContrast(t, fg, "#FFFFFF"); got < 4.5 {
			t.Errorf("light %s %s on white contrast %.2f < 4.5", name, fg, got)
		}
	}

	selectedDark := map[string]string{
		"TextPrimary": hexTextDark, "TextBody": hexBodyDark, "TextDim": hexDimDark,
		"Indigo": hexIndigoDark, "IndigoBright": hexIndigoBrightD, "Fuchsia": hexFuchsiaD,
		"Green": hexGreenD, "Red": hexRedD, "Warn": hexWarnD,
	}
	selectedLight := map[string]string{
		"TextPrimary": hexTextLight, "TextBody": hexBodyLight, "TextDim": hexDimLight,
		"Indigo": hexIndigo, "IndigoBright": hexIndigoBrightL, "Fuchsia": hexFuchsiaL,
		"Green": hexGreenL, "Red": hexRedL, "Warn": hexWarnL,
	}
	for name, fg := range selectedDark {
		if got := hexContrast(t, fg, hexSelDark); got < 4.5 {
			t.Errorf("dark selected %s %s on %s contrast %.2f < 4.5", name, fg, hexSelDark, got)
		}
	}
	for name, fg := range selectedLight {
		if got := hexContrast(t, fg, hexSelLight); got < 4.5 {
			t.Errorf("light selected %s %s on %s contrast %.2f < 4.5", name, fg, hexSelLight, got)
		}
	}

	borders := []struct {
		name, fg, bg string
	}{
		{"dark border", hexBorderDark, "#000000"},
		{"dark border on gray", hexBorderDark, "#121212"},
		{"light border", hexBorderLight, "#FFFFFF"},
		{"dark separator", hexSubtleIndigoD, "#000000"},
		{"light separator", hexSubtleIndigoL, "#FFFFFF"},
	}
	for _, b := range borders {
		if got := hexContrast(t, b.fg, b.bg); got < 3.0 {
			t.Errorf("%s %s on %s contrast %.2f < 3.0", b.name, b.fg, b.bg, got)
		}
	}

	for _, tc := range []struct {
		name, fg, bg string
	}{
		{"dark code", hexTextDark, hexCodeBgDark},
		{"light code", hexTextLight, hexCodeBgLight},
		{"logo", hexLogoFg, hexLogoBgL},
	} {
		if got := hexContrast(t, tc.fg, tc.bg); got < 4.5 {
			t.Errorf("%s contrast %.2f < 4.5", tc.name, got)
		}
	}
}

func TestColorIsNotTheOnlySignal(t *testing.T) {
	m := newTestLab(120, 34)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "›") {
		t.Fatalf("selected thread needs a non-color marker:\n%s", view)
	}
	if !strings.Contains(view, "●") {
		t.Fatalf("unread thread needs a non-color dot:\n%s", view)
	}
	if !strings.Contains(view, "connected") {
		t.Fatalf("connection status needs text, not just a colored dot:\n%s", view)
	}
	m.toastNow("Saved", false)
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "✓ Saved") {
		t.Fatalf("success toast missing ✓ prefix: %q", fmt.Sprint(m.toast))
	}
	m.toastNow("Boom", true)
	if got := ansi.Strip(m.View().Content); !strings.Contains(got, "! Boom") {
		t.Fatalf("error toast missing ! prefix: %q", fmt.Sprint(m.toast))
	}
}
