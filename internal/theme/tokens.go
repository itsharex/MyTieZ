package theme

import (
	"time"

	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// RadiusPill represents a fully rounded pill corner radius.
const RadiusPill float32 = 9999

// Metrics defines the corner radii, control heights, and card padding for a theme.
type Metrics struct {
	RadiusCard       float32
	RadiusControl    float32
	RadiusGroup      float32
	RadiusMicro      float32
	HeaderBtnSize    float32
	HeaderBtnRadius  float32
	SearchBoxHeight  float32
	FilterPillHeight float32
	PillHeight       float32
	CardActionSize   float32
	CardPadTop       float32
	CardPadX         float32
	CardPadBottom    float32
	PillControls     bool
}

// SearchRadius returns the corner radius for search boxes.
func (m Metrics) SearchRadius() float32 {
	if m.PillControls {
		return m.SearchBoxHeight / 2
	}
	return m.RadiusControl
}

// ControlRadius returns the corner radius for a pill or button of height h.
func (m Metrics) ControlRadius(h float32) float32 {
	if m.PillControls && h > 0 {
		return h / 2
	}
	return m.RadiusGroup
}

// FilterRadius returns the corner radius for filter tabs.
func (m Metrics) FilterRadius() float32 {
	if m.PillControls {
		return m.FilterPillHeight / 2
	}
	return m.RadiusMicro
}

// DefaultMetrics holds the baseline MyTieZ geometry metrics.
var DefaultMetrics = Metrics{
	RadiusCard:       18,
	RadiusControl:    14,
	RadiusGroup:      12,
	RadiusMicro:      6,
	HeaderBtnSize:    32,
	HeaderBtnRadius:  10,
	SearchBoxHeight:  44,
	FilterPillHeight: 28,
	PillHeight:       30,
	CardActionSize:   22,
	CardPadTop:       10,
	CardPadX:         12,
	CardPadBottom:    11,
	PillControls:     false,
}

// Motion defines the animation transitions, hover lift, and spring physics for a theme.
type Motion struct {
	Color         ui.ElementTransition
	Card          ui.ElementTransition
	CardPose      ui.Animation
	CardHoverLift float32
	SettingsEnter ui.ElementTransition
	ListMove      *ui.Animation
	SwitchMs      time.Duration
}

var (
	defaultMotion = Motion{
		Color: ui.ElementTransition{
			Colors:   true,
			Duration: 140 * time.Millisecond,
		},
		Card: ui.ElementTransition{
			Duration: 260 * time.Millisecond,
			Ease:     ui.EaseOut,
			Colors:   true,
			Shadows:  true,
		},
		CardPose:      ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut},
		CardHoverLift: -2,
		SettingsEnter: ui.ElementTransition{
			Animation: &ui.Animation{
				Spring: ui.SpringOptions{
					Duration: 360 * time.Millisecond,
					Bounce:   0.25,
				},
			},
			Enter: &ui.Motion{X: 36, Opacity: 0},
		},
		ListMove: &ui.Snappy,
		SwitchMs: 140 * time.Millisecond,
	}

	snappyMotion = Motion{
		Color: ui.ElementTransition{
			Colors:   true,
			Duration: 70 * time.Millisecond,
		},
		Card: ui.ElementTransition{
			Duration: 120 * time.Millisecond,
			Ease:     ui.EaseOut,
			Colors:   true,
			Shadows:  true,
		},
		CardPose:      ui.Animation{Duration: 90 * time.Millisecond, Ease: ui.EaseOut},
		CardHoverLift: -1.5,
		SettingsEnter: ui.ElementTransition{
			Animation: &ui.Animation{
				Duration: 150 * time.Millisecond,
				Ease:     ui.EaseOut,
			},
			Enter: &ui.Motion{X: 16, Opacity: 0},
		},
		ListMove: &ui.Animation{Spring: ui.SpringOptions{Stiffness: 1200, Damping: 70}},
		SwitchMs: 80 * time.Millisecond,
	}

	smoothMotion = Motion{
		Color: ui.ElementTransition{
			Colors:   true,
			Duration: 160 * time.Millisecond,
		},
		Card: ui.ElementTransition{
			Duration: 280 * time.Millisecond,
			Ease:     ui.EaseOut,
			Colors:   true,
			Shadows:  true,
		},
		CardPose:      ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.EaseOut},
		CardHoverLift: -2,
		SettingsEnter: ui.ElementTransition{
			Animation: &ui.Animation{
				Spring: ui.SpringOptions{
					Duration: 320 * time.Millisecond,
					Bounce:   0.10,
				},
			},
			Enter: &ui.Motion{X: 28, Opacity: 0},
		},
		ListMove: &ui.Animation{Spring: ui.SpringOptions{Stiffness: 700, Damping: 48}},
		SwitchMs: 160 * time.Millisecond,
	}

	bouncyMotion = Motion{
		Color: ui.ElementTransition{
			Colors:   true,
			Duration: 180 * time.Millisecond,
		},
		Card: ui.ElementTransition{
			Duration: 320 * time.Millisecond,
			Ease:     ui.EaseOut,
			Colors:   true,
			Shadows:  true,
		},
		CardPose: ui.Animation{
			Spring: ui.SpringOptions{
				Duration: 320 * time.Millisecond,
				Bounce:   0.30,
			},
		},
		CardHoverLift: -3,
		SettingsEnter: ui.ElementTransition{
			Animation: &ui.Animation{
				Spring: ui.SpringOptions{
					Duration: 400 * time.Millisecond,
					Bounce:   0.32,
				},
			},
			Enter: &ui.Motion{X: 42, Opacity: 0},
		},
		ListMove: &ui.Animation{Spring: ui.SpringOptions{Stiffness: 380, Damping: 31}},
		SwitchMs: 180 * time.Millisecond,
	}
)

func withHoverLift(m Motion, lift float32) Motion {
	m.CardHoverLift = lift
	return m
}

// GroundEffect identifies the mutually exclusive static background effect for a theme.
type GroundEffect uint8

const (
	GroundNone GroundEffect = iota
	GroundCyberpunk
	GroundSakura
	GroundWarmVignette
	GroundGold
	GroundMochiSparkles
)

// Effects declares static, zero-polling canvas ground and overlay decorations for a theme.
type Effects struct {
	Ground    GroundEffect
	Scanlines bool
}

// HasGround reports whether any background ground effect is enabled.
func (e Effects) HasGround() bool {
	return e.Ground != GroundNone
}

// HasOverlay reports whether a foreground overlay effect is enabled.
func (e Effects) HasOverlay() bool {
	return e.Scanlines
}

// BackdropPreset defines vibrancy and translucent surface parameters for a window backdrop theme.
type BackdropPreset struct {
	Vibrancy          mygo.Vibrancy
	IsMica            bool
	RootOverlayDark   float32
	RootOverlayLight  float32
	SurfaceDark       float32
	SurfaceLight      float32
	SurfaceHoverDark  float32
	SurfaceHoverLight float32
	SurfacePressDark  float32
	SurfacePressLight float32
	BorderDark        float32
	BorderLight       float32
}

// Preset defines a complete theme bundle including light/dark palettes, metrics, motion, backdrop, and effects.
type Preset struct {
	ID             string
	Light          *ui.Theme
	Dark           *ui.Theme
	Metrics        Metrics
	Motion         Motion
	Backdrop       *BackdropPreset
	Effects        Effects
	SurfaceOpacity float32
	Font           string
	Name           func(locales.Messages) string
	Keywords       string
}

// ThemeFor returns the light or dark *ui.Theme for this preset.
func (p Preset) ThemeFor(dark bool) *ui.Theme {
	if dark {
		return p.Dark
	}
	return p.Light
}

// UsesVibrancy reports whether this theme uses OS-level DWM vibrancy (Mica or Acrylic).
func (p Preset) UsesVibrancy() bool {
	return p.Backdrop != nil
}

// Vibrancy returns the mygo.Vibrancy mode required by this theme.
func (p Preset) Vibrancy() mygo.Vibrancy {
	if p.Backdrop != nil {
		return p.Backdrop.Vibrancy
	}
	return mygo.VibrancyNone
}
