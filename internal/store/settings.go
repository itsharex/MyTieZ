package store

import (
	"database/sql"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
)

// Settings holds persisted user preferences for the clipboard manager.
type Settings struct {
	AutoStart                bool     `json:"auto_start"`
	ElevatedAutoStart        bool     `json:"elevated_auto_start"`
	HideTrayIcon             bool     `json:"hide_tray_icon"`
	FollowMouse              bool     `json:"follow_mouse"`
	FollowMouseAnchor        string   `json:"follow_mouse_anchor"` // "top_left" | "side_center" | "vertical_center"
	NoFocusMode              bool     `json:"no_focus_mode"`
	AutoHideOnBlur           bool     `json:"auto_hide_on_blur"`
	EdgeDocking              bool     `json:"edge_docking"`
	PinSearchBox             bool     `json:"pin_search_box"`
	ScrollTopButton          bool     `json:"scroll_top_button"`
	Hotkey                   string   `json:"hotkey"`
	OverrideWinV             bool     `json:"override_win_v"`
	Deduplicate              bool     `json:"deduplicate"`
	MaxHistory               int      `json:"max_history"`
	CaptureFiles             bool     `json:"capture_files"`
	CaptureRichText          bool     `json:"capture_rich_text"`
	ClickCopyOnly            bool     `json:"click_copy_only"`
	MoveToTopOnPaste         bool     `json:"move_to_top_on_paste"`
	DeleteAfterPaste         bool     `json:"delete_after_paste"`
	PasteMethod              string        `json:"paste_method"`              // "auto" | "shift_insert" | "ctrl_v" | "game_mode"
	QuickPasteModifier       string        `json:"quick_paste_modifier"`      // "none" | "alt" | "ctrl" | "cmd"
	GlobalPlainPasteHotkey   string        `json:"global_plain_paste_hotkey"` // e.g. "Ctrl+Shift+V" (global, ""=disabled)
	SequentialPasteEnabled   bool          `json:"sequential_paste_enabled"`  // auto-enqueue newly copied items
	SequentialPasteHotkey    string        `json:"sequential_paste_hotkey"`   // e.g. "Alt+Shift+V" (global when active)
	PrivacyProtection        bool          `json:"privacy_protection"`
	PrivacyKinds             []string      `json:"privacy_kinds"`
	PrivacyCustomRules       string        `json:"privacy_custom_rules"`
	SensitiveMaskPrefix      int           `json:"sensitive_mask_prefix"`
	SensitiveMaskSuffix      int           `json:"sensitive_mask_suffix"`
	SensitiveMaskEmailDomain bool          `json:"sensitive_mask_email_domain"`
	CopyRulesEnabled         bool          `json:"copy_rules_enabled"`
	CleanupRules             string        `json:"cleanup_rules"`
	AppCopyRules             []AppCopyRule `json:"app_copy_rules"`
	ColorMode                string   `json:"color_mode"`       // "system" | "light" | "dark"
	Theme                    string   `json:"theme"`            // "default" | "mica" | "acrylic" | "sakura" | "walnut" | "cyberpunk" | "gold" | "mono" | "mochi" | "terminal"
	AccentColor              string   `json:"accent_color"`     // "" (theme default) or "#rrggbb"
	BackgroundColor          string   `json:"background_color"` // "" (theme default) or "#rrggbb"
	SurfaceColor             string   `json:"surface_color"`    // "" (theme default) or "#rrggbb"
	SurfaceOpacity           float32  `json:"surface_opacity"`  // 0 (theme default) or 0.05..1.0
	BorderColor              string   `json:"border_color"`     // "" (theme default) or "#rrggbb"
	TextColor                string   `json:"text_color"`       // "" (theme default) or "#rrggbb"
	CardRadius               float32  `json:"card_radius"`      // 0 (preset default) or >0 custom radius
	DisableEffects           bool     `json:"disable_effects"`  // disable preset canvas ground/overlay effects
	FontFamily               string   `json:"font_family"`      // "" (default Microsoft YaHei UI) or font family name
	UIScale                  float32  `json:"ui_scale"`         // 0 (auto) or explicit zoom factor in [0.70, 1.30]
	CompactMode              bool     `json:"compact_mode"`
	SortMode                 SortMode `json:"sort_mode"` // "activity" | "created" | "last_used" | "usage"
	ShowAllCardActions       bool     `json:"show_all_card_actions"`
	HideCardActions          bool     `json:"hide_card_actions"`
	ShowSourceIcon           bool     `json:"show_source_icon"`
	OpenAppText              string   `json:"open_app_text"`
	OpenAppRichText          string   `json:"open_app_rich_text"`
	OpenAppImage             string   `json:"open_app_image"`
	WindowWidth              int      `json:"window_width"`
	WindowHeight             int      `json:"window_height"`
	LastUpdateCheck          int64    `json:"last_update_check"`
}

func defaultHotkeyForOS(goos string) string {
	if goos == "darwin" {
		return "Cmd+Shift+V"
	}
	return "Alt+V"
}

func defaultPasteMethodForOS(goos string) string {
	if goos == "darwin" {
		return "ctrl_v"
	}
	return "auto"
}

func defaultWindowSizeForOS(goos string) (int, int) {
	if goos == "darwin" {
		return 352, 400
	}
	return 400, 480
}

func normalizeQuickPasteModifier(mod, goos string) string {
	switch mod {
	case "none", "alt", "ctrl":
		return mod
	case "cmd":
		if goos == "darwin" {
			return mod
		}
		return "none"
	default:
		return "none"
	}
}

func DefaultSettings() Settings {
	defW, defH := defaultWindowSizeForOS(runtime.GOOS)
	return Settings{
		AutoStart:             false,
		FollowMouse:           true,
		FollowMouseAnchor:     "top_left",
		NoFocusMode:           false,
		AutoHideOnBlur:        true,
		EdgeDocking:           false,
		PinSearchBox:          true,
		ScrollTopButton:       true,
		Hotkey:                defaultHotkeyForOS(runtime.GOOS),
		Deduplicate:           true,
		MaxHistory:            500,
		CaptureFiles:          true,
		CaptureRichText:       true,
		ClickCopyOnly:         false,
		MoveToTopOnPaste:      true,
		DeleteAfterPaste:      false,
		PasteMethod:           defaultPasteMethodForOS(runtime.GOOS),
		QuickPasteModifier:    "none",
		SequentialPasteHotkey: "Alt+Shift+V",
		PrivacyProtection:   true,
		PrivacyKinds:        DefaultPrivacyKinds(),
		SensitiveMaskPrefix: 3,
		SensitiveMaskSuffix: 3,
		ColorMode:           "system",
		Theme:               "default",
		CompactMode:         false,
		SortMode:            SortActivity,
		ShowAllCardActions:  true,
		HideCardActions:     false,
		ShowSourceIcon:      true,
		WindowWidth:         defW,
		WindowHeight:        defH,
	}
}

func (s *Store) LoadSettings() (Settings, error) {
	cfg := DefaultSettings()
	var raw string
	err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = 'config'`).Scan(&raw)
	if err == sql.ErrNoRows {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return DefaultSettings(), err
	}
	if !cfg.NoFocusMode {
		var rawMap map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &rawMap) == nil {
			if _, ok := rawMap["no_focus_mode"]; !ok {
				var legacy struct {
					HotkeyNoFocus bool `json:"hotkey_no_focus"`
				}
				if json.Unmarshal([]byte(raw), &legacy) == nil && legacy.HotkeyNoFocus {
					cfg.NoFocusMode = true
				}
			}
		}
	}
	switch cfg.FollowMouseAnchor {
	case "top_left", "side_center", "vertical_center":
	default:
		cfg.FollowMouseAnchor = DefaultSettings().FollowMouseAnchor
	}
	if cfg.ColorMode != "system" && cfg.ColorMode != "light" && cfg.ColorMode != "dark" {
		cfg.ColorMode = "system"
	}
	if strings.TrimSpace(cfg.Theme) == "" || cfg.Theme == "default" {
		var rawMap map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &rawMap) == nil {
			if _, hasTheme := rawMap["theme"]; !hasTheme {
				var legacy struct {
					BackdropMode string `json:"backdrop_mode"`
				}
				if json.Unmarshal([]byte(raw), &legacy) == nil {
					switch legacy.BackdropMode {
					case "mica", "mica_alt":
						cfg.Theme = "mica"
					case "acrylic", "acrylic_base":
						cfg.Theme = "acrylic"
					}
				}
			}
		}
	}
	cfg.Theme = NormalizeThemeID(cfg.Theme)
	cfg.AccentColor = NormalizeHexColor(cfg.AccentColor)
	cfg.BackgroundColor = NormalizeHexColor(cfg.BackgroundColor)
	cfg.SurfaceColor = NormalizeHexColor(cfg.SurfaceColor)
	if cfg.SurfaceOpacity > 0 {
		cfg.SurfaceOpacity = max(0.05, min(cfg.SurfaceOpacity, 1))
	} else {
		cfg.SurfaceOpacity = 0
	}
	cfg.BorderColor = NormalizeHexColor(cfg.BorderColor)
	cfg.TextColor = NormalizeHexColor(cfg.TextColor)
	if cfg.CardRadius > 0 {
		cfg.CardRadius = min(cfg.CardRadius, 32)
	} else {
		cfg.CardRadius = 0
	}
	cfg.FontFamily = strings.TrimSpace(cfg.FontFamily)
	if cfg.UIScale > 0 {
		cfg.UIScale = max(0.70, min(cfg.UIScale, 1.30))
	} else {
		cfg.UIScale = 0
	}
	cfg.SortMode = NormalizeSortMode(string(cfg.SortMode))
	switch cfg.PasteMethod {
	case "auto", "shift_insert", "ctrl_v", "game_mode":
	default:
		cfg.PasteMethod = defaultPasteMethodForOS(runtime.GOOS)
	}
	cfg.GlobalPlainPasteHotkey = strings.TrimSpace(cfg.GlobalPlainPasteHotkey)
	cfg.SequentialPasteHotkey = strings.TrimSpace(cfg.SequentialPasteHotkey)
	cfg.QuickPasteModifier = normalizeQuickPasteModifier(cfg.QuickPasteModifier, runtime.GOOS)
	if cfg.PrivacyKinds == nil {
		cfg.PrivacyKinds = DefaultPrivacyKinds()
	}
	cfg.AppCopyRules = NormalizeAppCopyRules(cfg.AppCopyRules)
	cfg.SensitiveMaskPrefix = max(0, min(cfg.SensitiveMaskPrefix, 12))
	cfg.SensitiveMaskSuffix = max(0, min(cfg.SensitiveMaskSuffix, 12))
	if cfg.Hotkey == "" {
		cfg.Hotkey = DefaultSettings().Hotkey
	}
	if cfg.MaxHistory < 0 {
		cfg.MaxHistory = 0
	}
	if cfg.WindowWidth < 320 {
		cfg.WindowWidth = DefaultSettings().WindowWidth
	}
	if cfg.WindowHeight < 300 {
		cfg.WindowHeight = DefaultSettings().WindowHeight
	}
	return cfg, nil
}

func (s *Store) SaveSettings(cfg Settings) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err = s.db.Exec(`
INSERT INTO app_settings (key, value) VALUES ('config', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value
`, string(raw))
	return err
}

func (s *Store) ResetSettings() (Settings, error) {
	cfg := DefaultSettings()
	if err := s.SaveSettings(cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// BuiltinThemeIDs lists all supported built-in theme IDs in canonical order.
var BuiltinThemeIDs = []string{
	"default", "mica", "acrylic", "sakura", "walnut",
	"cyberpunk", "gold", "mono", "mochi", "terminal",
}

// NormalizeThemeID 校验并规范化内置主题 ID，未知或空值返回 "default"。
func NormalizeThemeID(raw string) string {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if slices.Contains(BuiltinThemeIDs, norm) {
		return norm
	}
	return "default"
}

// NormalizeHexColor 校验并规范化 #RRGGBB 格式颜色，不合法时返回空字符串。
func NormalizeHexColor(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) != 7 || s[0] != '#' {
		return ""
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return ""
		}
	}
	return strings.ToLower(s)
}
