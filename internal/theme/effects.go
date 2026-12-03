package theme

import "github.com/egoist/mygo/ui"

// PaintGround draws static, zero-polling theme background decorations under window content.
func PaintGround(p *ui.Painter, r ui.Rect, preset Preset, t *ui.Theme) {
	if r.W <= 0 || r.H <= 0 || !preset.Effects.HasGround() {
		return
	}

	switch preset.Effects.Ground {
	case GroundCyberpunk:
		paintCyberpunkGlow(p, r, t)
	case GroundSakura:
		paintSakuraPetals(p, r, t)
	case GroundWarmVignette:
		paintTopWash(p, r, t.Accent, 0.08, 0.45)
	case GroundGold:
		paintGoldGlow(p, r, t)
	case GroundMochiSparkles:
		paintMochiSparkles(p, r, t)
	}
}

// PaintOverlay draws static, zero-polling theme foreground overlay effects (such as scanlines).
func PaintOverlay(p *ui.Painter, r ui.Rect, preset Preset, t *ui.Theme) {
	if r.W <= 0 || r.H <= 0 || !preset.Effects.Scanlines {
		return
	}
	lineAlpha := float32(0.025)
	if t.Dark {
		lineAlpha = 0.05
	}
	lineCol := ui.RGBA(0, 0, 0, lineAlpha)
	var path ui.Path
	x0, x1 := r.X, r.X+r.W
	for y := r.Y; y < r.Y+r.H; y += 4 {
		path.MoveTo(x0, y).LineTo(x1, y).LineTo(x1, y+1).LineTo(x0, y+1).Close()
	}
	p.FillPath(&path, lineCol)
}

func paintCyberpunkGlow(p *ui.Painter, r ui.Rect, t *ui.Theme) {
	topAlpha := float32(0.09)
	botAlpha := float32(0.09)
	cyanCol := ui.Hex("#00d8f5")
	if t.Dark {
		topAlpha = 0.16
		botAlpha = 0.15
		cyanCol = ui.Hex("#00e5ff")
	}
	topRect := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H * 0.58}
	p.FillGradient(topRect, ui.LinearGradient{
		From:  t.Accent.Alpha(topAlpha),
		To:    ui.Transparent,
		Angle: 145,
		Oklab: true,
	}, 0)

	botH := r.H * 0.58
	botRect := ui.Rect{X: r.X, Y: r.Y + r.H - botH, W: r.W, H: botH}
	p.FillGradient(botRect, ui.LinearGradient{
		From:  ui.Transparent,
		To:    cyanCol.Alpha(botAlpha),
		Angle: 135,
		Oklab: true,
	}, 0)
}

func paintTopWash(p *ui.Painter, r ui.Rect, accent ui.Color, alpha, heightRatio float32) {
	washRect := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H * heightRatio}
	p.FillGradient(washRect, ui.LinearGradient{
		From:  accent.Alpha(alpha),
		To:    ui.Transparent,
		Angle: 180,
		Oklab: true,
	}, 0)
}

func paintGoldGlow(p *ui.Painter, r ui.Rect, t *ui.Theme) {
	topAlpha := float32(0.07)
	botAlpha := float32(0.05)
	if t.Dark {
		topAlpha = 0.12
		botAlpha = 0.08
	}
	p.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H * 0.45}, ui.LinearGradient{
		From:  t.Accent.Alpha(topAlpha),
		To:    ui.Transparent,
		Angle: 180,
		Oklab: true,
	}, 0)
	botH := r.H * 0.40
	p.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - botH, W: r.W, H: botH}, ui.LinearGradient{
		From:  ui.Transparent,
		To:    t.Accent.Alpha(botAlpha),
		Angle: 180,
		Oklab: true,
	}, 0)
}

func paintSakuraPetals(p *ui.Painter, r ui.Rect, t *ui.Theme) {
	baseAlpha := float32(0.09)
	if t.Dark {
		baseAlpha = 0.12
	}
	col := t.Accent.Alpha(baseAlpha)
	softCol := t.Accent.Alpha(baseAlpha * 0.72)

	petals := []struct {
		x, y, rx, ry float32
		c            ui.Color
	}{
		{r.X + r.W - 44, r.Y + 46, 15, 8, col},
		{r.X + r.W - 86, r.Y + 26, 10, 5.5, softCol},
		{r.X + r.W - 28, r.Y + 96, 11, 6, softCol},
		{r.X + 42, r.Y + r.H - 46, 16, 8.5, col},
		{r.X + 86, r.Y + r.H - 28, 10, 5.5, softCol},
		{r.X + 26, r.Y + r.H - 94, 11, 6, softCol},
	}

	var path ui.Path
	for _, pt := range petals {
		path.Reset()
		path.MoveTo(pt.x-pt.rx, pt.y).
			QuadTo(pt.x, pt.y-pt.ry*1.4, pt.x+pt.rx, pt.y).
			QuadTo(pt.x, pt.y+pt.ry*1.4, pt.x-pt.rx, pt.y).
			Close()
		p.FillPath(&path, pt.c)
	}
}

func paintMochiSparkles(p *ui.Painter, r ui.Rect, t *ui.Theme) {
	accentCol := t.Accent.Alpha(0.16)
	mutedCol := t.TextMuted.Alpha(0.12)

	stars := []struct {
		x, y, rad float32
		c         ui.Color
	}{
		{r.X + r.W - 38, r.Y + 42, 7.5, accentCol},
		{r.X + r.W - 82, r.Y + 28, 4.5, mutedCol},
		{r.X + r.W - 24, r.Y + 92, 5.0, accentCol},
		{r.X + 34, r.Y + 112, 4.5, mutedCol},
		{r.X + 38, r.Y + r.H - 44, 7.5, accentCol},
		{r.X + 84, r.Y + r.H - 26, 4.5, mutedCol},
		{r.X + r.W - 46, r.Y + r.H - 68, 5.5, mutedCol},
	}

	var path ui.Path
	for _, st := range stars {
		inner := st.rad * 0.24
		path.Reset()
		path.MoveTo(st.x, st.y-st.rad).
			QuadTo(st.x+inner, st.y-inner, st.x+st.rad, st.y).
			QuadTo(st.x+inner, st.y+inner, st.x, st.y+st.rad).
			QuadTo(st.x-inner, st.y+inner, st.x-st.rad, st.y).
			QuadTo(st.x-inner, st.y-inner, st.x, st.y-st.rad).
			Close()
		p.FillPath(&path, st.c)
	}
}
