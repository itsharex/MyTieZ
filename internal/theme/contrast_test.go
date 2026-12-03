package theme

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

var contrastTestAccents = []string{
	"",
	"#ffe600",
	"#00c8ff",
	"#808080",
	"#5a3a1a",
	"#0a1a6e",
	"#ff0000",
	"#00ff66",
	"#f5f5f5",
	"#111111",
	"#10b981",
	"#fde047",
}

type contrastRole struct {
	name     string
	fg, bg   ui.Color
	minRatio float64
}

func checkContrastRoles(t *testing.T, label string, roles []contrastRole) {
	t.Helper()
	for _, r := range roles {
		bg := Over(r.bg, colorBlack)
		fg := Over(r.fg, bg)
		if got := Contrast(fg, bg); got < r.minRatio {
			t.Errorf("%s: %s contrast = %.2f:1 (want >= %.1f:1, fg=%+v bg=%+v)", label, r.name, got, r.minRatio, fg, bg)
		}
	}
}

// TestBuiltinThemesContrast verifies that every built-in preset meets WCAG AA
// (4.5:1) across light and dark modes, solid and vibrancy backdrops, and with
// arbitrary user-chosen accent colors (inspired by MixMusic's contrast_test.go).
func TestBuiltinThemesContrast(t *testing.T) {
	for _, preset := range All {
		for _, mode := range []string{"light", "dark"} {
			vibrancyModes := []bool{false}
			if preset.UsesVibrancy() {
				vibrancyModes = append(vibrancyModes, true)
			}
			for _, vib := range vibrancyModes {
				for _, accent := range contrastTestAccents {
					th := Resolve(ResolveOptions{
						ThemeID:     preset.ID,
						ColorMode:   mode,
						AccentColor: accent,
						Vibrancy:    vib,
					})
					bg := Over(th.Background, colorBlack)
					sf := Over(th.Surface, bg)
					sfHover := Over(th.SurfaceHover, bg)
					sfPress := Over(th.SurfacePressed, bg)

					label := fmt.Sprintf("%s/%s vib=%v accent=%q", preset.ID, mode, vib, accent)
					roles := []contrastRole{
						{"text on background", th.Text, bg, 4.5},
						{"text on surface", th.Text, sf, 4.5},
						{"text on surfaceHover", th.Text, sfHover, 4.5},
						{"text on surfacePressed", th.Text, sfPress, 4.5},
						{"textMuted on background", th.TextMuted, bg, 4.5},
						{"textMuted on surface", th.TextMuted, sf, 4.5},
						{"textMuted on surfaceHover", th.TextMuted, sfHover, 4.5},
						{"textMuted on surfacePressed", th.TextMuted, sfPress, 4.5},
						{"danger on background", th.Danger, bg, 4.5},
						{"danger on surface", th.Danger, sf, 4.5},
					}
					if accent == "" && mode == "dark" {
						roles = append(roles,
							contrastRole{"accent on background", th.Accent, bg, 4.5},
							contrastRole{"accent on surface", th.Accent, sf, 4.5},
						)
					}
					if accent != "" && th.Accent != ui.Hex(accent) {
						t.Errorf("%s: custom accent should be preserved as %s, got %+v", label, accent, th.Accent)
					}
					checkContrastRoles(t, label, roles)
				}
			}
		}
	}
}

func TestReadableAtPreservesReadableColor(t *testing.T) {
	darkSurface := ui.Hex("#271a22")
	emerald := ui.Hex("#10b981")
	if got := ReadableAt(emerald, darkSurface, 4.5); got != emerald {
		t.Fatalf("expected already-readable emerald on dark surface to stay %+v, got %+v", emerald, got)
	}

	navy := ui.Hex("#0a1a6e")
	lifted := ReadableAt(navy, darkSurface, 4.5)
	if Contrast(lifted, darkSurface) < 4.5 {
		t.Fatalf("expected dark navy to be lifted to >= 4.5:1, got %.2f:1 (%+v)", Contrast(lifted, darkSurface), lifted)
	}
}
