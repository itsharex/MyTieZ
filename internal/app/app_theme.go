package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mytiez/internal/theme"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	panelWidth        = 400
	panelHeight       = 480
	minPanelWidth     = 320
	minPanelHeight    = 300
	panelCornerRadius = 12

	radiusPill = theme.RadiusPill
)

var (
	myTiezLightTheme = theme.LightDefault
	myTiezDarkTheme  = theme.DarkDefault

	shadowAlpha    = theme.ShadowAlpha
	surfaceBg      = theme.SurfaceBg
	themeSourceFor = theme.ThemeSourceFor
	applyAccentColor = theme.ApplyAccent
)

var applyThemeSourceFn = func(source mygo.ThemeSource) {
	if mygo.App.IsReady() {
		mygo.Theme.SetSource(source)
	}
}

type themeCacheState struct {
	customLoaded     bool
	customDir        string
	custom           []theme.Preset
	presetValid      bool
	presetID         string
	preset           theme.Preset
	metricsValid     bool
	metricsID        string
	cardRadius       float32
	metrics          theme.Metrics
	resolvedValid    bool
	resolvedOpts     theme.ResolveOptions
	resolvedTheme    *ui.Theme
	compiledPresetID string
	compiledTheme    *ui.Theme
	compiled         *theme.CompiledStyle
}

func (a *clipApp) themesDir() string {
	if a.themeCache.customDir != "" {
		return a.themeCache.customDir
	}
	if a.store != nil && a.store.BaseDir() != "" {
		return filepath.Join(a.store.BaseDir(), "themes")
	}
	return ""
}

func (a *clipApp) customThemes() []theme.Preset {
	if !a.themeCache.customLoaded {
		a.themeCache.customLoaded = true
		a.themeCache.custom = theme.LoadCustomThemes(a.themesDir())
	}
	return a.themeCache.custom
}

func (a *clipApp) reloadCustomThemes() {
	a.themeCache.customLoaded = true
	a.themeCache.custom = theme.LoadCustomThemes(a.themesDir())
	a.themeCache.presetValid = false
	a.themeCache.metricsValid = false
	a.themeCache.resolvedValid = false
	a.themeCache.compiled = nil
	a.themeCache.compiledTheme = nil
	a.themeCache.compiledPresetID = ""
}

func (a *clipApp) allThemes() []theme.Preset {
	custom := a.customThemes()
	out := make([]theme.Preset, 0, len(theme.All)+len(custom))
	out = append(out, theme.All...)
	out = append(out, custom...)
	return out
}

func (a *clipApp) findThemePreset(id string) (theme.Preset, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range a.customThemes() {
		if p.ID == norm {
			return p, true
		}
	}
	for _, p := range theme.All {
		if p.ID == norm {
			return p, true
		}
	}
	return theme.All[0], false
}

func (a *clipApp) activePresetPtr() *theme.Preset {
	if a.themeCache.presetValid && a.themeCache.presetID == a.settings.Theme {
		return &a.themeCache.preset
	}
	p, ok := a.findThemePreset(a.settings.Theme)
	if !ok {
		p = theme.All[0]
	}
	a.themeCache.presetValid = true
	a.themeCache.presetID = a.settings.Theme
	a.themeCache.preset = p
	return &a.themeCache.preset
}

func (a *clipApp) activePreset() theme.Preset {
	return *a.activePresetPtr()
}

func (a *clipApp) compiledTheme(t *ui.Theme) *theme.CompiledStyle {
	preset := a.activePresetPtr()
	if a.themeCache.compiled != nil && a.themeCache.compiledTheme == t && a.themeCache.compiledPresetID == preset.ID {
		return a.themeCache.compiled
	}
	cs := theme.CompileStyle(preset, t)
	a.themeCache.compiled = cs
	a.themeCache.compiledTheme = t
	a.themeCache.compiledPresetID = preset.ID
	return cs
}

func (a *clipApp) themeMetrics() theme.Metrics {
	if a.themeCache.metricsValid && a.themeCache.metricsID == a.settings.Theme && a.themeCache.cardRadius == a.settings.CardRadius {
		return a.themeCache.metrics
	}
	m := a.activePresetPtr().Metrics
	if a.settings.CardRadius > 0 {
		m.RadiusCard = min(a.settings.CardRadius, 32)
	}
	a.themeCache.metricsValid = true
	a.themeCache.metricsID = a.settings.Theme
	a.themeCache.cardRadius = a.settings.CardRadius
	a.themeCache.metrics = m
	return m
}

func (a *clipApp) themeMotion() theme.Motion {
	return a.activePresetPtr().Motion
}

func (a *clipApp) themeCardActions() theme.CardActionStyle {
	return a.activePresetPtr().CardActions
}

func (a *clipApp) themeSwitch() theme.SwitchStyle {
	return a.activePresetPtr().Switch
}

func (a *clipApp) themeScrollTop() theme.ScrollTopStyle {
	return a.activePresetPtr().ScrollTop
}

func (a *clipApp) themeOrderBadge() theme.OrderBadgeStyle {
	return a.activePresetPtr().OrderBadge
}

func (a *clipApp) themeTags() theme.TagStyle {
	return a.activePresetPtr().Tags
}

func (a *clipApp) activeThemeBase(dark bool) *ui.Theme {
	return a.activePresetPtr().ThemeFor(dark)
}

func (a *clipApp) usingVibrancy(c *ui.Context) bool {
	return c.Vibrancy() && a.activePresetPtr().UsesVibrancy()
}

func (a *clipApp) rootBackground(c *ui.Context, t *ui.Theme) ui.Color {
	preset := a.activePresetPtr()
	if !a.usingVibrancy(c) || preset.Backdrop == nil {
		return t.Background
	}
	p := preset.Backdrop
	if t.Dark {
		if p.RootOverlayDark <= 0 {
			return ui.Transparent
		}
		return ui.RGBA(18, 20, 26, p.RootOverlayDark)
	}
	if p.RootOverlayLight <= 0 {
		return ui.Transparent
	}
	return ui.RGBA(255, 255, 255, p.RootOverlayLight)
}

func (a *clipApp) floatingSurface(c *ui.Context, t *ui.Theme) ui.Color {
	if !a.usingVibrancy(c) {
		return t.Surface
	}
	base := a.activePresetPtr().ThemeFor(t.Dark)
	if t.Dark {
		return base.Surface.Alpha(0.90)
	}
	return base.Surface.Alpha(0.94)
}

func (a *clipApp) attachTooltip(c *ui.Context, anchor ui.Element, tip string) {
	if tip == "" {
		return
	}
	ui.TooltipBase(c, anchor, func(el ui.Element) {
		t := c.Theme()
		bg, border := theme.TooltipColors(a.settings.Theme, t)
		el.Padding(5, 10).Radius(max(float32(0), a.themeMetrics().RadiusGroup-2)).MaxWidth(240).
			Background(bg).
			Border(1, border).
			Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, shadowAlpha(t, 0.08, 0.30))).
			Children(func() {
				ui.Text(c, tip).FontSize(13).FontWeight(500).TextColor(t.Text).Wrap()
			})
	})
}

func (a *clipApp) applyColorMode() {
	applyThemeSourceFn(themeSourceFor(a.settings.ColorMode))
	a.invalidateStickers()
}

func (a *clipApp) applyBackdrop() {
	if a.panel == nil {
		return
	}
	a.panel.SetVibrancy(a.activePreset().Vibrancy())
}

func autoUIScaleForWorkArea(goos string, workArea mygo.Rectangle) float32 {
	if goos == "darwin" {
		if workArea.Height > 0 && workArea.Height < 700 {
			return 0.85
		}
		return 0.88
	}
	if (workArea.Height > 0 && workArea.Height < 760) || (workArea.Width > 0 && workArea.Width < 1100) {
		return 0.90
	}
	return 1.0
}

func (a *clipApp) refreshAutoUIScaleForWorkArea(workArea mygo.Rectangle) {
	next := autoUIScaleForWorkArea(currentOS, workArea)
	if a.uiScale.autoScale == next {
		return
	}
	a.uiScale.autoScale = next
	if a.panel != nil && a.settings.UIScale <= 0 {
		a.panel.Invalidate()
	}
}

func (a *clipApp) refreshAutoUIScale() {
	if a.panel == nil || !mygo.App.IsReady() {
		return
	}
	a.refreshAutoUIScaleForWorkArea(panelDisplay(a.panel).WorkArea)
}

func (a *clipApp) effectiveUIScale(c *ui.Context) float32 {
	if a.settings.UIScale > 0 {
		return max(0.70, min(a.settings.UIScale, 1.30))
	}
	if a.uiScale.autoScale > 0 {
		return a.uiScale.autoScale
	}
	if a.panel != nil && mygo.App.IsReady() {
		a.uiScale.autoScale = autoUIScaleForWorkArea(currentOS, panelDisplay(a.panel).WorkArea)
		return a.uiScale.autoScale
	}
	return 1.0
}

func (a *clipApp) resolveTheme(c *ui.Context) *ui.Theme {
	opts := theme.ResolveOptions{
		ThemeID:         a.settings.Theme,
		ColorMode:       a.settings.ColorMode,
		AccentColor:     a.settings.AccentColor,
		BackgroundColor: a.settings.BackgroundColor,
		SurfaceColor:    a.settings.SurfaceColor,
		SurfaceOpacity:  a.settings.SurfaceOpacity,
		BorderColor:     a.settings.BorderColor,
		TextColor:       a.settings.TextColor,
		FontFamily:      a.settings.FontFamily,
		SystemDark:      c.Theme().Dark,
		Vibrancy:        c.Vibrancy(),
		TextScale:       c.Preferences().TextScale,
	}
	if a.themeCache.resolvedValid && a.themeCache.resolvedOpts == opts {
		return a.themeCache.resolvedTheme
	}
	resolved := theme.ResolvePreset(a.activePreset(), opts)
	a.themeCache.resolvedValid = true
	a.themeCache.resolvedOpts = opts
	a.themeCache.resolvedTheme = resolved
	return resolved
}

func (a *clipApp) exportCurrentThemeJSON(msgs locales.Messages) ([]byte, string, error) {
	preset := a.activePreset()
	manifest := theme.ManifestFromPreset(preset, preset.Name(msgs), theme.ResolveOptions{
		AccentColor:     a.settings.AccentColor,
		BackgroundColor: a.settings.BackgroundColor,
		SurfaceColor:    a.settings.SurfaceColor,
		SurfaceOpacity:  a.settings.SurfaceOpacity,
		BorderColor:     a.settings.BorderColor,
		TextColor:       a.settings.TextColor,
		FontFamily:      a.settings.FontFamily,
	}, a.settings.CardRadius)
	data, err := theme.MarshalThemeManifest(manifest)
	if err != nil {
		return nil, "", err
	}
	return data, fmt.Sprintf("%s.theme.json", preset.ID), nil
}

func (a *clipApp) applyImportedManifest(m theme.ThemeManifest, msgs locales.Messages) error {
	saved, err := theme.SaveCustomTheme(a.themesDir(), m, a.customThemes())
	if err != nil {
		return err
	}
	a.reloadCustomThemes()
	a.settings.Theme = saved.ID
	a.settings.AccentColor = ""
	a.richCache.clear()
	a.tags.clearRenderCache()
	a.applyColorMode()
	a.applyBackdrop()
	a.persistSettings()
	a.setStatus(msgs.SettingsThemeImportDone(saved.Name))
	return nil
}

func (a *clipApp) deleteCustomTheme(id string, msgs locales.Messages) {
	preset, ok := a.findThemePreset(id)
	if !ok || preset.Builtin {
		return
	}
	name := preset.Name(msgs)
	if err := theme.DeleteCustomTheme(a.themesDir(), preset.ID); err != nil {
		a.setStatus(msgs.SettingsThemeImportErr(err.Error()))
		return
	}
	a.reloadCustomThemes()
	if strings.EqualFold(a.settings.Theme, preset.ID) {
		a.setTheme("default")
	}
	a.setStatus(msgs.SettingsThemeDeleted(name))
}

func (a *clipApp) startExportTheme(msgs locales.Messages) {
	if a.panelWin.pickingApp {
		return
	}
	data, defaultName, err := a.exportCurrentThemeJSON(msgs)
	if err != nil {
		a.setStatus(msgs.SettingsThemeExportErr(err.Error()))
		return
	}
	panel := a.panel
	a.panelWin.pickingApp = true
	go func() {
		dstPath, saveErr := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      panel,
			Title:       msgs.SettingsThemeExportDialogTitle(),
			DefaultPath: defaultName,
			Filters: []mygo.FileFilter{
				{Name: msgs.SettingsThemeFilterJSON(), Extensions: []string{"json"}},
			},
		})
		if saveErr == nil && strings.TrimSpace(dstPath) != "" {
			saveErr = os.WriteFile(dstPath, data, 0o644)
		}
		if panel == nil {
			return
		}
		panel.Update(func() {
			a.panelWin.pickingApp = false
			if saveErr != nil {
				a.setStatus(msgs.SettingsThemeExportErr(saveErr.Error()))
				return
			}
			if strings.TrimSpace(dstPath) != "" {
				a.setStatus(msgs.SettingsThemeExportDone())
			}
		})
	}()
}

func (a *clipApp) startImportTheme(msgs locales.Messages) {
	if a.panelWin.pickingApp {
		return
	}
	panel := a.panel
	a.panelWin.pickingApp = true
	go func() {
		paths, openErr := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: panel,
			Title:  msgs.SettingsThemeImportDialogTitle(),
			Filters: []mygo.FileFilter{
				{Name: msgs.SettingsThemeFilterJSON(), Extensions: []string{"json"}},
			},
		})
		var manifest theme.ThemeManifest
		var parseErr error
		if openErr == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
			var raw []byte
			raw, parseErr = os.ReadFile(paths[0])
			if parseErr == nil {
				manifest, parseErr = theme.ParseThemeManifest(raw)
			}
		}
		if panel == nil {
			return
		}
		panel.Update(func() {
			a.panelWin.pickingApp = false
			if openErr != nil {
				a.setStatus(msgs.SettingsThemeImportErr(openErr.Error()))
				return
			}
			if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
				return
			}
			if parseErr != nil {
				a.setStatus(msgs.SettingsThemeImportErr(parseErr.Error()))
				return
			}
			if err := a.applyImportedManifest(manifest, msgs); err != nil {
				a.setStatus(msgs.SettingsThemeImportErr(err.Error()))
			}
		})
	}()
}
