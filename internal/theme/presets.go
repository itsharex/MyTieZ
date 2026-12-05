package theme

import (
	"runtime"
	"strings"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func defaultThemeFontForOS(goos string) string {
	if goos == "windows" {
		return "Microsoft YaHei UI"
	}
	return ""
}

func defaultTerminalFontForOS(goos string) string {
	if goos == "darwin" {
		return "Menlo"
	}
	return "Consolas"
}

type palette struct {
	bg             string
	surface        string
	surfaceHover   string
	surfacePressed string
	border         string
	text           string
	textMuted      string
	accent         string
	accentHover    string
	accentPressed  string
	accentText     string
	danger         string
}

var (
	// LightDefault is the default light color theme for MyTieZ.
	LightDefault = buildDefaultTheme(false)
	// DarkDefault is the default dark color theme for MyTieZ.
	DarkDefault = buildDefaultTheme(true)
)

func buildDefaultTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = ui.Hex("#181818")
		t.Surface = ui.Hex("#242424")
		t.SurfaceHover = ui.Hex("#2e2e2e")
		t.SurfacePressed = ui.Hex("#383838")
		t.Border = ui.Hex("#444444")
		t.Text = ui.Hex("#eeeeee")
		t.TextMuted = ui.Hex("#adadad")
		ApplyAccent(t, ui.Hex("#10b981"), true)
		t.Danger = ui.Hex("#f87171")
		t.Radius = DefaultMetrics.RadiusControl
		t.Spacing = 4.8
		t.FontSize = 13.5
		if f := defaultThemeFontForOS(runtime.GOOS); f != "" {
			t.Font = f
		}
		return t
	}
	t := ui.LightTheme()
	t.Background = ui.Hex("#f4f6f9")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#f8fafc")
	t.SurfacePressed = ui.Hex("#eef2f6")
	t.Border = ui.Hex("#e4e7ec")
	t.Text = ui.Hex("#182235")
	t.TextMuted = ui.Hex("#5d6676")
	ApplyAccent(t, ui.Hex("#10b981"), false)
	t.Danger = ui.Hex("#c42b1c")
	t.Radius = DefaultMetrics.RadiusControl
	t.Spacing = 4.8
	t.FontSize = 13.5
	if f := defaultThemeFontForOS(runtime.GOOS); f != "" {
		t.Font = f
	}
	return t
}

func cloneThemeWithRadius(base *ui.Theme, radius float32) *ui.Theme {
	cloned := *base
	cloned.Radius = radius
	return &cloned
}

func buildThemeFromPalette(dark bool, p palette, m Metrics, font string) *ui.Theme {
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Dark = dark
	t.Background = ui.Hex(p.bg)
	t.Surface = ui.Hex(p.surface)
	t.SurfaceHover = ui.Hex(p.surfaceHover)
	t.SurfacePressed = ui.Hex(p.surfacePressed)
	t.Border = ui.Hex(p.border)
	t.Text = ui.Hex(p.text)
	t.TextMuted = ui.Hex(p.textMuted)
	t.Danger = ui.Hex(p.danger)
	if p.accentHover != "" && p.accentPressed != "" && p.accentText != "" {
		t.Accent = ui.Hex(p.accent)
		t.AccentHover = ui.Hex(p.accentHover)
		t.AccentPressed = ui.Hex(p.accentPressed)
		t.AccentText = ui.Hex(p.accentText)
		t.InactiveAccent = t.Accent
	} else {
		ApplyAccent(t, ui.Hex(p.accent), dark)
	}
	t.Radius = m.RadiusControl
	t.Spacing = 4.8
	t.FontSize = 13.5
	if font != "" {
		t.Font = font
	} else if f := defaultThemeFontForOS(runtime.GOOS); f != "" {
		t.Font = f
	}
	return t
}

func makePreset(id string, lightPal, darkPal palette, m Metrics, mo Motion, fx Effects, surfaceOpacity float32, font string, name func(locales.Messages) string, keywords string) Preset {
	light := buildThemeFromPalette(false, lightPal, m, font)
	dark := buildThemeFromPalette(true, darkPal, m, font)
	if surfaceOpacity > 0 {
		ApplySurfaceOpacity(light, surfaceOpacity)
		ApplySurfaceOpacity(dark, surfaceOpacity)
	}
	return Preset{
		ID:             id,
		Light:          light,
		Dark:           dark,
		Metrics:        m,
		Motion:         mo,
		Effects:        fx,
		SurfaceOpacity: surfaceOpacity,
		Font:           font,
		Name:           name,
		Keywords:       keywords,
	}
}

var (
	micaBackdrop = BackdropPreset{
		Vibrancy:          mygo.VibrancyMica,
		IsMica:            true,
		RootOverlayDark:   0,
		RootOverlayLight:  0,
		SurfaceDark:       0.06,
		SurfaceLight:      0.70,
		SurfaceHoverDark:  0.095,
		SurfaceHoverLight: 0.86,
		SurfacePressDark:  0.13,
		SurfacePressLight: 0.94,
		BorderDark:        0.11,
		BorderLight:       0.06,
	}
	acrylicBackdrop = BackdropPreset{
		Vibrancy:          mygo.VibrancyAcrylic,
		IsMica:            false,
		RootOverlayDark:   0.36,
		RootOverlayLight:  0.58,
		SurfaceDark:       0.085,
		SurfaceLight:      0.78,
		SurfaceHoverDark:  0.125,
		SurfaceHoverLight: 0.90,
		SurfacePressDark:  0.165,
		SurfacePressLight: 0.95,
		BorderDark:        0.12,
		BorderLight:       0.06,
	}

	micaMetrics = Metrics{
		RadiusCard: 16, RadiusControl: 12, RadiusGroup: 10, RadiusMicro: 6,
		HeaderBtnSize: 32, HeaderBtnRadius: 8,
		SearchBoxHeight: 44, FilterPillHeight: 28, PillHeight: 30, CardActionSize: 22,
		CardPadTop: 10, CardPadX: 12, CardPadBottom: 11,
		PillControls: false,
	}
	acrylicMetrics = Metrics{
		RadiusCard: 20, RadiusControl: 14, RadiusGroup: 12, RadiusMicro: 7,
		HeaderBtnSize: 32, HeaderBtnRadius: 10,
		SearchBoxHeight: 44, FilterPillHeight: 28, PillHeight: 30, CardActionSize: 22,
		CardPadTop: 10, CardPadX: 13, CardPadBottom: 11,
		PillControls: false,
	}
	sakuraMetrics = Metrics{
		RadiusCard: 22, RadiusControl: 18, RadiusGroup: 15, RadiusMicro: 10,
		HeaderBtnSize: 34, HeaderBtnRadius: 17,
		SearchBoxHeight: 46, FilterPillHeight: 30, PillHeight: 32, CardActionSize: 23,
		CardPadTop: 11, CardPadX: 14, CardPadBottom: 12,
		PillControls: true,
	}
	walnutMetrics = Metrics{
		RadiusCard: 10, RadiusControl: 8, RadiusGroup: 7, RadiusMicro: 5,
		HeaderBtnSize: 31, HeaderBtnRadius: 7,
		SearchBoxHeight: 42, FilterPillHeight: 27, PillHeight: 29, CardActionSize: 22,
		CardPadTop: 10, CardPadX: 12, CardPadBottom: 10,
		PillControls: false,
	}
	cyberpunkMetrics = Metrics{
		RadiusCard: 8, RadiusControl: 6, RadiusGroup: 5, RadiusMicro: 3,
		HeaderBtnSize: 31, HeaderBtnRadius: 5,
		SearchBoxHeight: 42, FilterPillHeight: 27, PillHeight: 29, CardActionSize: 22,
		CardPadTop: 9, CardPadX: 12, CardPadBottom: 10,
		PillControls: false,
	}
	goldMetrics = Metrics{
		RadiusCard: 14, RadiusControl: 10, RadiusGroup: 8, RadiusMicro: 5,
		HeaderBtnSize: 32, HeaderBtnRadius: 16,
		SearchBoxHeight: 44, FilterPillHeight: 28, PillHeight: 30, CardActionSize: 22,
		CardPadTop: 10, CardPadX: 13, CardPadBottom: 11,
		PillControls: false,
	}
	monoMetrics = Metrics{
		RadiusCard: 10, RadiusControl: 8, RadiusGroup: 6, RadiusMicro: 4,
		HeaderBtnSize: 31, HeaderBtnRadius: 6,
		SearchBoxHeight: 42, FilterPillHeight: 27, PillHeight: 29, CardActionSize: 22,
		CardPadTop: 10, CardPadX: 12, CardPadBottom: 10,
		PillControls: false,
	}
	mochiMetrics = Metrics{
		RadiusCard: 24, RadiusControl: 20, RadiusGroup: 16, RadiusMicro: 12,
		HeaderBtnSize: 34, HeaderBtnRadius: 17,
		SearchBoxHeight: 46, FilterPillHeight: 30, PillHeight: 32, CardActionSize: 24,
		CardPadTop: 12, CardPadX: 14, CardPadBottom: 12,
		PillControls: true,
	}
	terminalMetrics = Metrics{
		RadiusCard: 4, RadiusControl: 3, RadiusGroup: 2, RadiusMicro: 2,
		HeaderBtnSize: 28, HeaderBtnRadius: 3,
		SearchBoxHeight: 38, FilterPillHeight: 24, PillHeight: 26, CardActionSize: 20,
		CardPadTop: 8, CardPadX: 10, CardPadBottom: 8,
		PillControls: false,
	}
)

// All holds the 10 built-in theme presets (Default, Mica, Acrylic, and 7 solid themes).
var All = []Preset{
	{
		ID:       "default",
		Light:    LightDefault,
		Dark:     DarkDefault,
		Metrics:  DefaultMetrics,
		Motion:   defaultMotion,
		Name:     func(m locales.Messages) string { return m.ThemeDefault() },
		Keywords: "default classic green solid 默认 预设 纯色",
	},
	{
		ID:       "mica",
		Light:    cloneThemeWithRadius(LightDefault, micaMetrics.RadiusControl),
		Dark:     cloneThemeWithRadius(DarkDefault, micaMetrics.RadiusControl),
		Metrics:  micaMetrics,
		Motion:   smoothMotion,
		Backdrop: &micaBackdrop,
		Name:     func(m locales.Messages) string { return m.ThemeMica() },
		Keywords: "mica win11 fluent glass vibrancy 云母 雲母 毛玻璃 透明",
	},
	{
		ID: "acrylic",
		Light: buildThemeFromPalette(false, palette{
			bg: "#eef2f7", surface: "#ffffff", surfaceHover: "#f4f7fb", surfacePressed: "#e6ecf5",
			border: "#dce4ef", text: "#182235", textMuted: "#586477", accent: "#10b981", danger: "#c42b1c",
		}, acrylicMetrics, ""),
		Dark: buildThemeFromPalette(true, palette{
			bg: "#141720", surface: "#202430", surfaceHover: "#2a3040", surfacePressed: "#343b4f",
			border: "#3e475c", text: "#eef2fb", textMuted: "#a6b2c7", accent: "#10b981", danger: "#f87171",
		}, acrylicMetrics, ""),
		Metrics:  acrylicMetrics,
		Motion:   smoothMotion,
		Backdrop: &acrylicBackdrop,
		Name:     func(m locales.Messages) string { return m.ThemeAcrylic() },
		Keywords: "acrylic frosted blur glass vibrancy 亚克力 壓克力 毛玻璃 磨砂 透明",
	},
	makePreset(
		"sakura",
		palette{
			bg: "#fff5f7", surface: "#ffffff", surfaceHover: "#fff0f4", surfacePressed: "#ffe4ec",
			border: "#f4d8e2", text: "#3a2430", textMuted: "#735564", accent: "#c92a63", danger: "#c42840",
		},
		palette{
			bg: "#1c1218", surface: "#271a22", surfaceHover: "#32222c", surfacePressed: "#3d2a36",
			border: "#543b4a", text: "#faf0f4", textMuted: "#cfb2c1", accent: "#f472a6", danger: "#fb7185",
		},
		sakuraMetrics,
		bouncyMotion,
		Effects{Ground: GroundSakura},
		0.94,
		"",
		func(m locales.Messages) string { return m.ThemeSakura() },
		"sakura pink cherry blossom 樱花 櫻花 粉",
	),
	makePreset(
		"walnut",
		palette{
			bg: "#f9f2e9", surface: "#fffaf4", surfaceHover: "#f5ece1", surfacePressed: "#ebdfd0",
			border: "#e6d7c6", text: "#26170b", textMuted: "#65503f", accent: "#b84d06", danger: "#b42d1c",
		},
		palette{
			bg: "#20140b", surface: "#2b1c11", surfaceHover: "#362417", surfacePressed: "#422d1e",
			border: "#573d2a", text: "#f8f3eb", textMuted: "#ccb7a1", accent: "#fa8927", danger: "#ff6e5f",
		},
		walnutMetrics,
		withHoverLift(smoothMotion, -1.5),
		Effects{Ground: GroundWarmVignette},
		0.95,
		"",
		func(m locales.Messages) string { return m.ThemeWalnut() },
		"walnut warm amber brown wood 胡桃 暖棕",
	),
	makePreset(
		"cyberpunk",
		palette{
			bg: "#f3f0ff", surface: "#ffffff", surfaceHover: "#f6f2ff", surfacePressed: "#ebe3ff",
			border: "#c4b5fd", text: "#1a1033", textMuted: "#0c6982", accent: "#d1186a", danger: "#d41942",
		},
		palette{
			bg: "#0a0718", surface: "#140e29", surfaceHover: "#1e163d", surfacePressed: "#291e52",
			border: "#4b4d96", text: "#eef8ff", textMuted: "#8be0f0", accent: "#ff4da6", danger: "#ff5c7c",
		},
		cyberpunkMetrics,
		withHoverLift(snappyMotion, -2),
		Effects{Ground: GroundCyberpunk},
		0.90,
		"",
		func(m locales.Messages) string { return m.ThemeCyberpunk() },
		"cyberpunk neon synthwave magenta cyan 赛博朋克 賽博龐克 霓虹",
	),
	makePreset(
		"gold",
		palette{
			bg: "#f8f4eb", surface: "#fffdf8", surfaceHover: "#f5efe0", surfacePressed: "#ebe2cc",
			border: "#dfd1b0", text: "#221c10", textMuted: "#66573b", accent: "#8f670e", danger: "#c53030",
		},
		palette{
			bg: "#0e0d0b", surface: "#171510", surfaceHover: "#221e16", surfacePressed: "#2e281d",
			border: "#5e4e30", text: "#f7f1e3", textMuted: "#c7b68e", accent: "#e5c158", danger: "#f87171",
		},
		goldMetrics,
		withHoverLift(smoothMotion, -2),
		Effects{Ground: GroundGold},
		0.94,
		"",
		func(m locales.Messages) string { return m.ThemeGold() },
		"gold obsidian luxury champagne amber 曜金 黑金 鎏金 金色",
	),
	makePreset(
		"mono",
		palette{
			bg: "#ffffff", surface: "#ffffff", surfaceHover: "#f5f5f5", surfacePressed: "#e5e5e5",
			border: "#262626", text: "#0a0a0a", textMuted: "#525252", accent: "#111111", danger: "#c81e1e",
		},
		palette{
			bg: "#090909", surface: "#121212", surfaceHover: "#1c1c1c", surfacePressed: "#272727",
			border: "#484848", text: "#fafafa", textMuted: "#ababab", accent: "#f5f5f5", danger: "#f87171",
		},
		monoMetrics,
		withHoverLift(snappyMotion, -1),
		Effects{},
		0,
		"",
		func(m locales.Messages) string { return m.ThemeMono() },
		"mono monochrome minimal ink black white 极简黑白 極簡黑白 黑白 极简",
	),
	makePreset(
		"mochi",
		palette{
			bg: "#f7f3ff", surface: "#ffffff", surfaceHover: "#f9f5ff", surfacePressed: "#eee6ff",
			border: "#e6dcf8", text: "#34264a", textMuted: "#675780", accent: "#7c3aed", danger: "#c81e1e",
		},
		palette{
			bg: "#181424", surface: "#231d33", surfaceHover: "#2d2642", surfacePressed: "#372f50",
			border: "#4c416e", text: "#f3efff", textMuted: "#bfb3d9", accent: "#a78bfa", danger: "#fb7185",
		},
		mochiMetrics,
		withHoverLift(bouncyMotion, -3.5),
		Effects{Ground: GroundMochiSparkles},
		0.93,
		"",
		func(m locales.Messages) string { return m.ThemeMochi() },
		"mochi lavender purple violet 麻薯 麻糬 紫",
	),
	makePreset(
		"terminal",
		palette{
			bg: "#f2f5f2", surface: "#fbfdfb", surfaceHover: "#edf3ed", surfacePressed: "#e0ebe0",
			border: "#cad9ca", text: "#0d220d", textMuted: "#446144", accent: "#15803d", danger: "#c81e1e",
		},
		palette{
			bg: "#070c07", surface: "#0d160d", surfaceHover: "#152315", surfacePressed: "#1c2f1c",
			border: "#2f5a2f", text: "#c8fac4", textMuted: "#82c97e", accent: "#34d369", danger: "#ff6b63",
		},
		terminalMetrics,
		withHoverLift(snappyMotion, 0),
		Effects{Scanlines: true},
		0,
		defaultTerminalFontForOS(runtime.GOOS),
		func(m locales.Messages) string { return m.ThemeTerminal() },
		"terminal phosphor matrix green 终端 終端 极客",
	),
}

// ByID returns the matching Preset for id, falling back to "default".
func ByID(id string) Preset {
	norm := store.NormalizeThemeID(id)
	for _, p := range All {
		if p.ID == norm {
			return p
		}
	}
	return All[0]
}

// ShadowAlpha returns light or dark shadow opacity based on t.Dark.
func ShadowAlpha(t *ui.Theme, light, dark float32) float32 {
	if t.Dark {
		return dark
	}
	return light
}

// SurfaceBg returns Surface or SurfaceHover according to hovered.
func SurfaceBg(t *ui.Theme, hovered bool) ui.Color {
	if hovered {
		return t.SurfaceHover
	}
	return t.Surface
}

// ThemeSourceFor maps a color mode string to mygo.ThemeSource.
func ThemeSourceFor(mode string) mygo.ThemeSource {
	switch mode {
	case "dark":
		return mygo.ThemeDark
	case "light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

// ApplyAccent updates accent and derived hover/pressed/text colors on t.
// The accent color itself is preserved as-is, and AccentText switches to dark
// ink only on genuinely bright accents so brand accents like #10b981 keep crisp
// white inverted text.
func ApplyAccent(t *ui.Theme, accent ui.Color, dark bool) {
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
	luma := 0.299*float32(solid.R)/255 + 0.587*float32(solid.G)/255 + 0.114*float32(solid.B)/255
	if luma > 0.64 {
		t.AccentText = colorInkDark
	} else {
		t.AccentText = colorWhite
	}
}

// ApplyBackground updates Background on t.
func ApplyBackground(t *ui.Theme, bg ui.Color) {
	t.Background = ui.RGB(bg.R, bg.G, bg.B)
}

// ApplySurface updates Surface and derives SurfaceHover/SurfacePressed on t.
func ApplySurface(t *ui.Theme, surface ui.Color) {
	solid := ui.RGB(surface.R, surface.G, surface.B)
	t.Surface = solid
	if Luminance(solid) < 0.2 {
		t.SurfaceHover = solid.Mix(colorWhite, 0.06)
		t.SurfacePressed = solid.Mix(colorWhite, 0.12)
	} else {
		t.SurfaceHover = solid.Mix(colorBlack, 0.04)
		t.SurfacePressed = solid.Mix(colorBlack, 0.08)
	}
}

// ApplySurfaceOpacity scales Surface, SurfaceHover, and SurfacePressed alpha on t.
func ApplySurfaceOpacity(t *ui.Theme, opacity float32) {
	if opacity <= 0 {
		return
	}
	alpha := max(float32(0.05), min(opacity, 1))
	t.Surface = ui.RGB(t.Surface.R, t.Surface.G, t.Surface.B).Alpha(alpha)
	t.SurfaceHover = ui.RGB(t.SurfaceHover.R, t.SurfaceHover.G, t.SurfaceHover.B).Alpha(min(1, alpha+0.04))
	t.SurfacePressed = ui.RGB(t.SurfacePressed.R, t.SurfacePressed.G, t.SurfacePressed.B).Alpha(min(1, alpha+0.08))
}

// ApplyBorder updates Border on t.
func ApplyBorder(t *ui.Theme, border ui.Color) {
	t.Border = ui.RGB(border.R, border.G, border.B)
}

// ApplyText updates Text and derives TextMuted on t.
func ApplyText(t *ui.Theme, text ui.Color) {
	solid := ui.RGB(text.R, text.G, text.B)
	t.Text = solid
	if t.Surface.A < 255 {
		t.TextMuted = solid.Alpha(0.72)
	} else {
		t.TextMuted = solid.Mix(t.Surface, 0.35)
	}
}

// ResolveOptions configures theme resolution for a window frame.
type ResolveOptions struct {
	ThemeID         string
	ColorMode       string
	AccentColor     string
	BackgroundColor string
	SurfaceColor    string
	SurfaceOpacity  float32
	BorderColor     string
	TextColor       string
	FontFamily      string
	SystemDark      bool
	Vibrancy        bool
	TextScale       float32
}

// Resolve computes the effective *ui.Theme from user preferences and system state.
func Resolve(opts ResolveOptions) *ui.Theme {
	useDark := opts.SystemDark
	switch opts.ColorMode {
	case "dark":
		useDark = true
	case "light":
		useDark = false
	}
	preset := ByID(opts.ThemeID)
	base := preset.ThemeFor(useDark)
	vibrancy := opts.Vibrancy && preset.Backdrop != nil
	scale := opts.TextScale
	accentHex := store.NormalizeHexColor(opts.AccentColor)
	bgHex := store.NormalizeHexColor(opts.BackgroundColor)
	surfaceHex := store.NormalizeHexColor(opts.SurfaceColor)
	borderHex := store.NormalizeHexColor(opts.BorderColor)
	textHex := store.NormalizeHexColor(opts.TextColor)
	fontFamily := strings.TrimSpace(opts.FontFamily)
	if !vibrancy && (scale <= 0 || scale == 1) && accentHex == "" && bgHex == "" && surfaceHex == "" && opts.SurfaceOpacity <= 0 && borderHex == "" && textHex == "" && fontFamily == "" {
		return base
	}
	cloned := *base
	if fontFamily != "" {
		cloned.Font = fontFamily
	}
	if scale > 0 && scale != 1 {
		cloned.FontSize *= scale
		cloned.Spacing *= scale
	}
	if bgHex != "" {
		ApplyBackground(&cloned, ui.Hex(bgHex))
	}
	if surfaceHex != "" {
		ApplySurface(&cloned, ui.Hex(surfaceHex))
	}
	if vibrancy {
		p := preset.Backdrop
		if useDark {
			baseSurface := ui.RGB(255, 255, 255)
			hoverSurface, pressSurface := baseSurface, baseSurface
			if surfaceHex != "" {
				baseSurface = cloned.Surface
				hoverSurface = cloned.SurfaceHover
				pressSurface = cloned.SurfacePressed
			}
			cloned.Surface = baseSurface.Alpha(p.SurfaceDark)
			cloned.SurfaceHover = hoverSurface.Alpha(p.SurfaceHoverDark)
			cloned.SurfacePressed = pressSurface.Alpha(p.SurfacePressDark)
			cloned.Border = ui.RGB(255, 255, 255).Alpha(p.BorderDark)
			cloned.Text = ui.RGB(245, 246, 248)
			if p.IsMica {
				cloned.TextMuted = ui.RGBA(255, 255, 255, 0.74)
			} else {
				cloned.TextMuted = ui.RGBA(255, 255, 255, 0.78)
			}
		} else {
			cloned.Surface = cloned.Surface.Alpha(p.SurfaceLight)
			cloned.SurfaceHover = cloned.SurfaceHover.Alpha(p.SurfaceHoverLight)
			cloned.SurfacePressed = cloned.SurfacePressed.Alpha(p.SurfacePressLight)
			cloned.Border = ui.RGBA(0, 0, 0, p.BorderLight)
			if p.IsMica {
				cloned.TextMuted = cloned.Text.Alpha(0.70)
			} else {
				cloned.TextMuted = cloned.Text.Alpha(0.74)
			}
		}
	}
	if opts.SurfaceOpacity > 0 {
		ApplySurfaceOpacity(&cloned, opts.SurfaceOpacity)
	}
	if borderHex != "" {
		ApplyBorder(&cloned, ui.Hex(borderHex))
		if vibrancy {
			if useDark {
				cloned.Border = cloned.Border.Alpha(preset.Backdrop.BorderDark)
			} else {
				cloned.Border = cloned.Border.Alpha(preset.Backdrop.BorderLight)
			}
		}
	}
	if textHex != "" {
		ApplyText(&cloned, ui.Hex(textHex))
	}
	if accentHex != "" {
		ApplyAccent(&cloned, ui.Hex(accentHex), useDark)
	}
	return &cloned
}

// RootBackground returns the root panel background color taking vibrancy and theme into account.
func RootBackground(themeID string, t *ui.Theme, usingVibrancy bool) ui.Color {
	preset := ByID(themeID)
	if !usingVibrancy || preset.Backdrop == nil {
		return t.Background
	}
	p := preset.Backdrop
	if t.Dark {
		if p.RootOverlayDark <= 0 {
			return ui.Transparent
		}
		// 冷调深色中和 Win11 DWM Acrylic 原生暖灰雾感。
		return ui.RGBA(18, 20, 26, p.RootOverlayDark)
	}
	if p.RootOverlayLight <= 0 {
		return ui.Transparent
	}
	// 纯白面纱中和 Win11 DWM 暖灰/米白偏色，同时保持背景色彩通透度。
	return ui.RGBA(255, 255, 255, p.RootOverlayLight)
}

// FloatingSurface returns the surface color for floating menus/popovers.
func FloatingSurface(themeID string, t *ui.Theme, usingVibrancy bool) ui.Color {
	if !usingVibrancy {
		return t.Surface
	}
	base := ByID(themeID).ThemeFor(t.Dark)
	if t.Dark {
		return base.Surface.Alpha(0.90)
	}
	return base.Surface.Alpha(0.94)
}

// TooltipColors returns the background and border colors for a tooltip.
func TooltipColors(themeID string, t *ui.Theme) (bg, border ui.Color) {
	base := ByID(themeID).ThemeFor(t.Dark)
	if t.Dark {
		return base.Surface.Mix(t.Accent, 0.16), t.Accent.Alpha(0.36)
	}
	return base.Surface.Mix(t.Accent, 0.08), t.Accent.Alpha(0.28)
}
