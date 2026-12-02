package app

import (
	"strings"
	"time"

	"mytiez/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	panelWidth     = 400
	panelHeight    = 660
	minPanelWidth  = 360
	minPanelHeight = 420

	radiusCard    float32 = 18
	radiusControl float32 = 14
	radiusGroup   float32 = 12
	radiusMicro   float32 = 6
	radiusPill    float32 = 9999

	headerBtnSize    float32 = 32
	headerBtnRadius  float32 = 10
	searchBoxHeight  float32 = 44
	filterPillHeight float32 = 28
	pillHeight       float32 = 30
	cardActionSize   float32 = 22
)

func shadowAlpha(t *ui.Theme, light, dark float32) float32 {
	if t.Dark {
		return dark
	}
	return light
}

func surfaceBg(t *ui.Theme, hovered bool) ui.Color {
	if hovered {
		return t.SurfaceHover
	}
	return t.Surface
}

var (
	myTiezLightTheme = buildMyTiezTheme(false)
	myTiezDarkTheme  = buildMyTiezTheme(true)

	colorTransition = ui.ElementTransition{
		Colors:   true,
		Duration: 140 * time.Millisecond,
	}
	cardTransition = ui.ElementTransition{
		Duration: 260 * time.Millisecond,
		Ease:     ui.EaseOut,
		Colors:   true,
		Shadows:  true,
	}
	settingsEnterTransition = ui.ElementTransition{
		Animation: &ui.Animation{
			Spring: ui.SpringOptions{
				Duration: 360 * time.Millisecond,
				Bounce:   0.25,
			},
		},
		Enter: &ui.Motion{X: 36, Opacity: 0},
	}
)

func buildMyTiezTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = ui.Hex("#181818")
		t.Surface = ui.Hex("#242424")
		t.SurfaceHover = ui.Hex("#2e2e2e")
		t.SurfacePressed = ui.Hex("#383838")
		t.Border = ui.Hex("#363636")
		t.Text = ui.Hex("#e8e8e8")
		t.TextMuted = ui.Hex("#9e9e9e")
		t.Accent = ui.Hex("#3b82f6")
		t.AccentHover = ui.Hex("#60a5fa")
		t.AccentPressed = ui.Hex("#2563eb")
		t.AccentText = ui.Hex("#ffffff")
		t.InactiveAccent = t.Accent
		t.Danger = ui.Hex("#ef4444")
		t.Radius = radiusControl
		t.Spacing = 4.8
		t.FontSize = 13.5
		t.Font = "Microsoft YaHei UI"
		return t
	}
	t := ui.LightTheme()
	t.Background = ui.Hex("#f4f6f9")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#f8fafc")
	t.SurfacePressed = ui.Hex("#eef2f6")
	t.Border = ui.Hex("#e4e7ec")
	t.Text = ui.Hex("#182235")
	t.TextMuted = ui.Hex("#646d7d")
	t.Accent = ui.Hex("#2f6fed")
	t.AccentHover = ui.Hex("#245dce")
	t.AccentPressed = ui.Hex("#1d4ed8")
	t.AccentText = ui.Hex("#ffffff")
	t.InactiveAccent = t.Accent
	t.Danger = ui.Hex("#c42b1c")
	t.Radius = radiusControl
	t.Spacing = 4.8
	t.FontSize = 13.5
	t.Font = "Microsoft YaHei UI"
	return t
}

type backdropPreset struct {
	vibrancy          mygo.Vibrancy
	isMica            bool
	rootOverlayDark   float32
	rootOverlayLight  float32
	surfaceDark       float32
	surfaceLight      float32
	surfaceHoverDark  float32
	surfaceHoverLight float32
	surfacePressDark  float32
	surfacePressLight float32
	borderDark        float32
	borderLight       float32
}

// WinUI 3 / Fluent Design 标准材质参数：
// - Mica / Mica Alt 由 DWM 原生绘制背景（根遮罩为 0），仅在卡片层叠加标准 LayerFillColor；
// - Acrylic / Acrylic Thin 在 DWM 模糊底上叠加标准 TintColor/TintOpacity 面纱，抑制杂色并保持通透。
var backdropPresets = map[string]backdropPreset{
	"mica": {
		vibrancy:          mygo.VibrancyMica,
		isMica:            true,
		rootOverlayDark:   0,
		rootOverlayLight:  0,
		surfaceDark:       0.055,
		surfaceLight:      0.70,
		surfaceHoverDark:  0.085,
		surfaceHoverLight: 0.86,
		surfacePressDark:  0.115,
		surfacePressLight: 0.94,
		borderDark:        0.08,
		borderLight:       0.06,
	},
	"mica_alt": {
		vibrancy:          mygo.VibrancyTabbed,
		isMica:            true,
		rootOverlayDark:   0,
		rootOverlayLight:  0,
		surfaceDark:       0.055,
		surfaceLight:      0.70,
		surfaceHoverDark:  0.085,
		surfaceHoverLight: 0.86,
		surfacePressDark:  0.115,
		surfacePressLight: 0.94,
		borderDark:        0.08,
		borderLight:       0.06,
	},
	"acrylic_base": {
		vibrancy:          mygo.VibrancyAcrylic,
		rootOverlayDark:   0.36,
		rootOverlayLight:  0.58,
		surfaceDark:       0.08,
		surfaceLight:      0.78,
		surfaceHoverDark:  0.12,
		surfaceHoverLight: 0.90,
		surfacePressDark:  0.16,
		surfacePressLight: 0.95,
		borderDark:        0.09,
		borderLight:       0.06,
	},
	"acrylic": {
		vibrancy:          mygo.VibrancyAcrylic,
		rootOverlayDark:   0.16,
		rootOverlayLight:  0.36,
		surfaceDark:       0.06,
		surfaceLight:      0.68,
		surfaceHoverDark:  0.10,
		surfaceHoverLight: 0.84,
		surfacePressDark:  0.14,
		surfacePressLight: 0.92,
		borderDark:        0.08,
		borderLight:       0.06,
	},
}

func backdropPresetFor(mode string) (backdropPreset, bool) {
	if mode == "solid" {
		return backdropPreset{}, false
	}
	if p, ok := backdropPresets[mode]; ok {
		return p, true
	}
	return backdropPresets["mica"], true
}

func backdropVibrancy(mode string) mygo.Vibrancy {
	if p, ok := backdropPresetFor(mode); ok {
		return p.vibrancy
	}
	return mygo.VibrancyNone
}

func (a *clipApp) usingVibrancy(c *ui.Context) bool {
	return c.Vibrancy() && a.settings.BackdropMode != "solid"
}

func (a *clipApp) rootBackground(c *ui.Context, t *ui.Theme) ui.Color {
	if !a.usingVibrancy(c) {
		return t.Background
	}
	p, ok := backdropPresetFor(a.settings.BackdropMode)
	if !ok {
		return t.Background
	}
	if t.Dark {
		if p.rootOverlayDark <= 0 {
			return ui.Transparent
		}
		// 冷调深色中和 Win11 DWM Acrylic 原生暖灰雾感。
		return ui.RGBA(18, 20, 26, p.rootOverlayDark)
	}
	if p.rootOverlayLight <= 0 {
		return ui.Transparent
	}
	// 纯白面纱中和 Win11 DWM 暖灰/米白偏色，同时保持背景色彩通透度。
	return ui.RGBA(255, 255, 255, p.rootOverlayLight)
}

func (a *clipApp) floatingSurface(c *ui.Context, t *ui.Theme) ui.Color {
	if !a.usingVibrancy(c) {
		return t.Surface
	}
	if t.Dark {
		return myTiezDarkTheme.Surface.Alpha(0.90)
	}
	return myTiezLightTheme.Surface.Alpha(0.94)
}

func (a *clipApp) attachTooltip(c *ui.Context, anchor ui.Element, tip string) {
	if tip == "" {
		return
	}
	ui.TooltipBase(c, anchor, func(el ui.Element) {
		t := c.Theme()
		var bg, border ui.Color
		if t.Dark {
			bg = myTiezDarkTheme.Surface.Mix(t.Accent, 0.16)
			border = t.Accent.Alpha(0.36)
		} else {
			bg = myTiezLightTheme.Surface.Mix(t.Accent, 0.08)
			border = t.Accent.Alpha(0.28)
		}
		el.Padding(5, 10).Radius(10).MaxWidth(240).
			Background(bg).
			Border(1, border).
			Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, shadowAlpha(t, 0.08, 0.30))).
			Children(func() {
				ui.Text(c, tip).FontSize(13).FontWeight(500).TextColor(t.Text).Wrap()
			})
	})
}

func (a *clipApp) attachTruncatedTooltip(c *ui.Context, anchor ui.Element, tip string) {
	if tip != "" && anchor.Truncated() {
		a.attachTooltip(c, anchor, tip)
	}
}

var applyThemeSourceFn = func(source mygo.ThemeSource) {
	if mygo.App.IsReady() {
		mygo.Theme.SetSource(source)
	}
}

func themeSourceFor(mode string) mygo.ThemeSource {
	switch mode {
	case "dark":
		return mygo.ThemeDark
	case "light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

func (a *clipApp) applyColorMode() {
	applyThemeSourceFn(themeSourceFor(a.settings.ColorMode))
	a.invalidateStickers()
}

func (a *clipApp) applyBackdrop() {
	if a.panel == nil {
		return
	}
	a.panel.SetVibrancy(backdropVibrancy(a.settings.BackdropMode))
}

func (a *clipApp) resolveTheme(c *ui.Context) *ui.Theme {
	useDark := c.Theme().Dark
	switch a.settings.ColorMode {
	case "dark":
		useDark = true
	case "light":
		useDark = false
	}
	base := myTiezLightTheme
	if useDark {
		base = myTiezDarkTheme
	}
	vibrancy := a.usingVibrancy(c)
	scale := c.Preferences().TextScale
	accentHex := store.NormalizeHexColor(a.settings.AccentColor)
	fontFamily := strings.TrimSpace(a.settings.FontFamily)
	if !vibrancy && (scale <= 0 || scale == 1) && accentHex == "" && fontFamily == "" {
		return base
	}
	cloned := *base
	if fontFamily != "" {
		cloned.Font = fontFamily
	}
	if accentHex != "" {
		applyAccentColor(&cloned, ui.Hex(accentHex), useDark)
	}
	if scale > 0 && scale != 1 {
		cloned.FontSize *= scale
		cloned.Spacing *= scale
	}
	if vibrancy {
		p, _ := backdropPresetFor(a.settings.BackdropMode)
		if useDark {
			glass := ui.RGB(255, 255, 255)
			cloned.Surface = glass.Alpha(p.surfaceDark)
			cloned.SurfaceHover = glass.Alpha(p.surfaceHoverDark)
			cloned.SurfacePressed = glass.Alpha(p.surfacePressDark)
			cloned.Border = glass.Alpha(p.borderDark)
			cloned.Text = ui.RGB(245, 246, 248)
			if p.isMica {
				cloned.TextMuted = glass.Alpha(0.68)
			} else {
				cloned.TextMuted = glass.Alpha(0.76)
			}
		} else {
			cloned.Surface = cloned.Surface.Alpha(p.surfaceLight)
			cloned.SurfaceHover = cloned.SurfaceHover.Alpha(p.surfaceHoverLight)
			cloned.SurfacePressed = cloned.SurfacePressed.Alpha(p.surfacePressLight)
			cloned.Border = ui.RGBA(0, 0, 0, p.borderLight)
			if p.isMica {
				cloned.TextMuted = cloned.Text.Alpha(0.68)
			} else {
				cloned.TextMuted = cloned.Text.Alpha(0.72)
			}
		}
	}
	return &cloned
}

func applyAccentColor(t *ui.Theme, accent ui.Color, dark bool) {
	solid := ui.RGB(accent.R, accent.G, accent.B)
	t.Accent = solid
	t.InactiveAccent = solid
	if dark {
		t.AccentHover = solid.Mix(ui.RGB(255, 255, 255), 0.16)
		t.AccentPressed = solid.Mix(ui.RGB(0, 0, 0), 0.18)
	} else {
		t.AccentHover = solid.Mix(ui.RGB(0, 0, 0), 0.14)
		t.AccentPressed = solid.Mix(ui.RGB(0, 0, 0), 0.26)
	}
	// 根据感知亮度自动切换白字/深色字，确保高亮度强调色下的可读性。
	luma := 0.299*float32(solid.R)/255 + 0.587*float32(solid.G)/255 + 0.114*float32(solid.B)/255
	if luma > 0.64 {
		t.AccentText = ui.Hex("#182235")
	} else {
		t.AccentText = ui.Hex("#ffffff")
	}
}
