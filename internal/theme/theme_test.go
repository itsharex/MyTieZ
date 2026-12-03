package theme

import (
	"slices"
	"testing"

	"mytiez/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPresetsMetadataGeometryAndMotion(t *testing.T) {
	if len(All) != len(store.BuiltinThemeIDs) {
		t.Fatalf("expected %d theme presets matching store.BuiltinThemeIDs, got %d", len(store.BuiltinThemeIDs), len(All))
	}
	gotIDs := make([]string, len(All))
	for i, p := range All {
		gotIDs[i] = p.ID
	}
	if !slices.Equal(gotIDs, store.BuiltinThemeIDs) {
		t.Fatalf("theme.All IDs %v diverged from store.BuiltinThemeIDs %v", gotIDs, store.BuiltinThemeIDs)
	}

	seen := make(map[string]bool, len(All))
	for _, p := range All {
		if p.ID == "" {
			t.Fatalf("found preset with empty ID")
		}
		if seen[p.ID] {
			t.Fatalf("duplicate preset ID %q", p.ID)
		}
		seen[p.ID] = true

		if p.Light == nil || p.Dark == nil {
			t.Fatalf("preset %q missing Light or Dark theme", p.ID)
		}
		if p.Metrics.RadiusCard <= 0 || p.Metrics.RadiusControl <= 0 || p.Metrics.RadiusGroup <= 0 || p.Metrics.RadiusMicro <= 0 {
			t.Fatalf("preset %q has non-positive radius metrics: %+v", p.ID, p.Metrics)
		}
		if p.Metrics.HeaderBtnSize <= 0 || p.Metrics.SearchBoxHeight <= 0 || p.Metrics.FilterPillHeight <= 0 || p.Metrics.PillHeight <= 0 || p.Metrics.CardActionSize <= 0 {
			t.Fatalf("preset %q has non-positive control dimensions: %+v", p.ID, p.Metrics)
		}
		if p.Motion.Color.Duration <= 0 || p.Motion.Card.Duration <= 0 || p.Motion.ListMove == nil || p.Motion.SwitchMs <= 0 {
			t.Fatalf("preset %q has invalid motion config: %+v", p.ID, p.Motion)
		}
		switch p.ID {
		case "mica", "acrylic":
			if !p.UsesVibrancy() || p.Backdrop == nil {
				t.Fatalf("expected %q to use vibrancy", p.ID)
			}
		default:
			if p.UsesVibrancy() || p.Vibrancy() != mygo.VibrancyNone {
				t.Fatalf("expected solid theme %q to have VibrancyNone, got %v", p.ID, p.Vibrancy())
			}
		}
	}

	mica := ByID("mica")
	if mica.Vibrancy() != mygo.VibrancyMica || !mica.Backdrop.IsMica || mica.Backdrop.RootOverlayDark != 0 || mica.Backdrop.RootOverlayLight != 0 {
		t.Fatalf("unexpected mica preset: %+v", mica.Backdrop)
	}
	acrylic := ByID("acrylic")
	if acrylic.Vibrancy() != mygo.VibrancyAcrylic || acrylic.Backdrop.IsMica || acrylic.Backdrop.RootOverlayDark <= 0 || acrylic.Backdrop.RootOverlayLight <= 0 {
		t.Fatalf("unexpected acrylic preset: %+v", acrylic.Backdrop)
	}

	term := ByID("terminal")
	def := ByID("default")
	mochi := ByID("mochi")

	if !(term.Metrics.RadiusCard < def.Metrics.RadiusCard && def.Metrics.RadiusCard < mochi.Metrics.RadiusCard) {
		t.Fatalf("expected terminal (%v) < default (%v) < mochi (%v) card radius",
			term.Metrics.RadiusCard, def.Metrics.RadiusCard, mochi.Metrics.RadiusCard)
	}
	if term.Font != "Consolas" {
		t.Fatalf("expected terminal font Consolas, got %q", term.Font)
	}
	if !mochi.Metrics.PillControls {
		t.Fatalf("expected mochi PillControls=true")
	}
	if mochi.Metrics.SearchRadius() != mochi.Metrics.SearchBoxHeight/2 {
		t.Fatalf("expected pill search radius %v, got %v", mochi.Metrics.SearchBoxHeight/2, mochi.Metrics.SearchRadius())
	}
	if def.Metrics.SearchRadius() != def.Metrics.RadiusControl {
		t.Fatalf("expected default search radius %v, got %v", def.Metrics.RadiusControl, def.Metrics.SearchRadius())
	}
	if !term.Effects.HasOverlay() || term.Effects.HasGround() {
		t.Fatalf("expected terminal to have overlay scanlines only, got %+v", term.Effects)
	}
	if !ByID("cyberpunk").Effects.HasGround() || !ByID("gold").Effects.HasGround() || !ByID("sakura").Effects.HasGround() {
		t.Fatalf("expected cyberpunk, gold, and sakura to enable ground effects")
	}
	if ByID("mono").Effects.HasGround() || ByID("mono").Effects.HasOverlay() {
		t.Fatalf("expected mono theme to remain pure minimal without effects")
	}
}

func TestResolveThemeFontAccentAndDefaultIdentity(t *testing.T) {
	if got := Resolve(ResolveOptions{ThemeID: "default", ColorMode: "light"}); got != LightDefault {
		t.Fatalf("expected default light theme to return LightDefault pointer directly")
	}
	if got := Resolve(ResolveOptions{ThemeID: "default", ColorMode: "dark"}); got != DarkDefault {
		t.Fatalf("expected default dark theme to return DarkDefault pointer directly")
	}
	// Solid themes stay opaque/unmodified even if host Vibrancy flag is true.
	if got := Resolve(ResolveOptions{ThemeID: "default", ColorMode: "light", Vibrancy: true}); got != LightDefault {
		t.Fatalf("expected solid default theme to ignore Vibrancy=true")
	}

	micaLight := Resolve(ResolveOptions{ThemeID: "mica", ColorMode: "light", Vibrancy: true})
	if micaLight.Surface.A >= 255 {
		t.Fatalf("expected translucent surface for mica under vibrancy, got alpha=%d", micaLight.Surface.A)
	}
	if bg := RootBackground("mica", micaLight, true); bg != ui.Transparent {
		t.Fatalf("expected transparent RootBackground for mica, got %+v", bg)
	}

	acrylicLight := Resolve(ResolveOptions{ThemeID: "acrylic", ColorMode: "light", Vibrancy: true})
	if bg := RootBackground("acrylic", acrylicLight, true); bg.A == 0 || bg.A >= 255 {
		t.Fatalf("expected semi-transparent RootBackground veil for acrylic, got %+v", bg)
	}

	termLight := Resolve(ResolveOptions{ThemeID: "terminal", ColorMode: "light"})
	if termLight.Font != "Consolas" {
		t.Fatalf("expected terminal resolved font Consolas, got %q", termLight.Font)
	}

	customFont := Resolve(ResolveOptions{ThemeID: "terminal", ColorMode: "light", FontFamily: "Segoe UI"})
	if customFont.Font != "Segoe UI" {
		t.Fatalf("expected user FontFamily to override terminal default font, got %q", customFont.Font)
	}

	customAccent := Resolve(ResolveOptions{ThemeID: "sakura", ColorMode: "dark", AccentColor: "#10b981"})
	if customAccent.Accent != ui.Hex("#10b981") {
		t.Fatalf("expected custom accent #10b981, got %+v", customAccent.Accent)
	}
	if customAccent.Background != ByID("sakura").Dark.Background {
		t.Fatalf("expected custom accent to preserve sakura dark background")
	}
}

func TestResolveThemeSurfaceBorderTextOverrides(t *testing.T) {
	solid := Resolve(ResolveOptions{
		ThemeID:      "default",
		ColorMode:    "light",
		SurfaceColor: "#f0f4f8",
		BorderColor:  "#cbd5e1",
		TextColor:    "#0f172a",
	})
	if solid.Surface != ui.Hex("#f0f4f8") {
		t.Fatalf("expected custom surface #f0f4f8, got %+v", solid.Surface)
	}
	if solid.SurfaceHover == solid.Surface || solid.SurfacePressed == solid.Surface {
		t.Fatalf("expected derived SurfaceHover/SurfacePressed to differ from Surface")
	}
	if solid.Border != ui.Hex("#cbd5e1") {
		t.Fatalf("expected custom border #cbd5e1, got %+v", solid.Border)
	}
	if solid.Text != ui.Hex("#0f172a") {
		t.Fatalf("expected custom text #0f172a, got %+v", solid.Text)
	}
	if solid.TextMuted == solid.Text || solid.TextMuted == solid.Surface {
		t.Fatalf("expected derived TextMuted between Text and Surface, got %+v", solid.TextMuted)
	}
	if solid.Background != LightDefault.Background {
		t.Fatalf("expected Background preserved from default light theme")
	}

	vib := Resolve(ResolveOptions{
		ThemeID:      "acrylic",
		ColorMode:    "dark",
		Vibrancy:     true,
		SurfaceColor: "#1e293b",
		BorderColor:  "#38bdf8",
		TextColor:    "#e2e8f0",
	})
	if vib.Surface.R != 0x1e || vib.Surface.G != 0x29 || vib.Surface.B != 0x3b || vib.Surface.A >= 255 {
		t.Fatalf("expected vibrancy surface RGB #1e293b with translucent alpha, got %+v", vib.Surface)
	}
	if vib.Border.R != 0x38 || vib.Border.G != 0xbd || vib.Border.B != 0xf8 || vib.Border.A >= 255 {
		t.Fatalf("expected vibrancy border RGB #38bdf8 with translucent alpha, got %+v", vib.Border)
	}
	if vib.Text != ui.Hex("#e2e8f0") || vib.TextMuted.A >= 255 {
		t.Fatalf("expected vibrancy text #e2e8f0 and translucent TextMuted, got text=%+v muted=%+v", vib.Text, vib.TextMuted)
	}

	invalid := Resolve(ResolveOptions{
		ThemeID:      "default",
		ColorMode:    "light",
		SurfaceColor: "not-a-color",
		BorderColor:  "#123",
		TextColor:    "xyz",
	})
	if invalid != LightDefault {
		t.Fatalf("expected invalid hex overrides to be ignored and return LightDefault")
	}

	bgOpacity := Resolve(ResolveOptions{
		ThemeID:         "default",
		ColorMode:       "light",
		BackgroundColor: "#e0f2fe",
		SurfaceOpacity:  0.60,
	})
	if bgOpacity.Background != ui.Hex("#e0f2fe") {
		t.Fatalf("expected custom Background #e0f2fe, got %+v", bgOpacity.Background)
	}
	if bgOpacity.Surface.A == 255 || bgOpacity.SurfaceHover.A == 255 || bgOpacity.SurfacePressed.A == 255 {
		t.Fatalf("expected translucent Surface/Hover/Pressed with SurfaceOpacity=0.60, got alphas=%d,%d,%d",
			bgOpacity.Surface.A, bgOpacity.SurfaceHover.A, bgOpacity.SurfacePressed.A)
	}

	// Ground-effect presets apply subtle default SurfaceOpacity while crisp presets remain opaque.
	for _, id := range []string{"sakura", "walnut", "cyberpunk", "gold", "mochi"} {
		resolved := Resolve(ResolveOptions{ThemeID: id, ColorMode: "dark"})
		if resolved.Surface.A >= 255 {
			t.Fatalf("expected ground-effect preset %q to resolve with translucent Surface, got alpha=%d", id, resolved.Surface.A)
		}
	}
	for _, id := range []string{"default", "mono", "terminal"} {
		resolved := Resolve(ResolveOptions{ThemeID: id, ColorMode: "dark"})
		if resolved.Surface.A != 255 {
			t.Fatalf("expected solid preset %q to remain opaque, got alpha=%d", id, resolved.Surface.A)
		}
	}
}

func TestEffectsPaintGroundAndOverlayRenderCleanly(t *testing.T) {
	for _, p := range All {
		preset := p
		for _, tc := range []struct {
			name string
			dark bool
		}{
			{"light", false},
			{"dark", true},
		} {
			vibrancy := preset.UsesVibrancy()
			tt := ui.NewTester(func(c *ui.Context) {
				th := Resolve(ResolveOptions{
					ThemeID:   preset.ID,
					ColorMode: map[bool]string{false: "light", true: "dark"}[tc.dark],
					Vibrancy:  vibrancy,
				})
				c.SetTheme(th)
				root := c.Root()
				root.Background(RootBackground(preset.ID, th, vibrancy))
				if preset.Effects.HasGround() {
					root.Draw(func(painter *ui.Painter, r ui.Rect) {
						PaintGround(painter, r, preset, th)
					})
				}
				if preset.Effects.HasOverlay() {
					ui.Box(c.Key("overlay")).Absolute().Top(0).Right(0).Bottom(0).Left(0).PassThrough().
						Draw(func(painter *ui.Painter, r ui.Rect) {
							PaintOverlay(painter, r, preset, th)
						})
				}
			}, 400, 660)
			tt.Frame()
		}
	}
}
