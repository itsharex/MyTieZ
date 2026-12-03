package theme

import (
	"math"

	"github.com/egoist/mygo/ui"
)

var (
	colorBlack   = ui.RGB(0, 0, 0)
	colorWhite   = ui.RGB(255, 255, 255)
	colorInkDark = ui.Hex("#182235")
)

// Luminance returns the WCAG 2.1 relative luminance of c in [0, 1].
func Luminance(c ui.Color) float64 {
	lin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// Contrast returns the WCAG 2.1 contrast ratio between opaque colors a and b.
func Contrast(a, b ui.Color) float64 {
	la, lb := Luminance(a), Luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// Over composites fg over an opaque ground color in sRGB.
func Over(fg, ground ui.Color) ui.Color {
	if fg.A == 255 {
		return fg
	}
	if fg.A == 0 {
		return ui.RGB(ground.R, ground.G, ground.B)
	}
	t := float32(fg.A) / 255
	out := ui.RGB(ground.R, ground.G, ground.B).Mix(ui.RGB(fg.R, fg.G, fg.B), t)
	out.A = 255
	return out
}

// InkOn picks dark or white ink that reads at WCAG AA (>= 4.5:1) on bg.
// It prefers MyTieZ's deep slate ink (#182235) on bright surfaces, falling back
// to pure black (#000000) on mid-bright accents where slate would dip below 4.5:1.
func InkOn(bg ui.Color) ui.Color {
	solid := ui.RGB(bg.R, bg.G, bg.B)
	if Contrast(colorInkDark, solid) >= 4.5 {
		return colorInkDark
	}
	if Luminance(solid) > 0.17912878 {
		return colorBlack
	}
	return colorWhite
}

// ReadableAt shifts c toward white or black, preserving its hue, until its
// contrast against ground reaches at least minRatio (typically 3.0 or 4.5).
// Colors that already meet minRatio are returned unchanged.
func ReadableAt(c, ground ui.Color, minRatio float64) ui.Color {
	ground = Over(ground, colorBlack)
	c = Over(c, ground)
	if Contrast(c, ground) >= minRatio {
		return c
	}
	toward, other := colorWhite, colorBlack
	if Luminance(c) < Luminance(ground) {
		toward, other = colorBlack, colorWhite
	}
	if Contrast(toward, ground) < minRatio {
		toward = other
	}
	for range 40 {
		c = c.Mix(toward, 0.15)
		c.A = 255
		if Contrast(c, ground) >= minRatio {
			return c
		}
	}
	return toward
}
