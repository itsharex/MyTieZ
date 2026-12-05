package app

import (
	"fmt"
	"strings"

	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	recordTargetGlobal      = "global"
	recordTargetGlobalPlain = "global_plain_paste"
	recordTargetSeqPaste    = "seq_paste"
)

type hotkeyRecorderState struct {
	recording         bool
	target            string // "" | "global" | "global_plain_paste" | "seq_paste"
	focusPending      bool
	mods              ui.Modifiers
	globalHandle      ui.Handle
	globalPlainHandle ui.Handle
	seqHandle         ui.Handle
}

func (a *clipApp) startHotkeyRecording() {
	a.startHotkeyRecordingFor(recordTargetGlobal, a.shortcut)
}

func (a *clipApp) startGlobalPlainHotkeyRecording() {
	a.startHotkeyRecordingFor(recordTargetGlobalPlain, a.globalPlainShortcut)
}

func (a *clipApp) startSeqPasteHotkeyRecording() {
	a.startHotkeyRecordingFor(recordTargetSeqPaste, a.seqPasteShortcut)
}

func (a *clipApp) startHotkeyRecordingFor(target, registered string) {
	a.activatePanelForInput()
	if a.hotkeyRec.recording && a.hotkeyRec.target == target {
		a.hotkeyRec.focusPending = true
		return
	}
	a.cancelHotkeyRecording()
	if mygo.App.IsReady() && registered != "" {
		mygo.GlobalShortcut.Unregister(registered)
	}
	a.hotkeyRec.recording = true
	a.hotkeyRec.target = target
	a.hotkeyRec.focusPending = true
	a.hotkeyRec.mods = 0
}

func (a *clipApp) cancelHotkeyRecording() {
	if !a.hotkeyRec.recording {
		return
	}
	target := a.hotkeyRec.target
	a.hotkeyRec.recording = false
	a.hotkeyRec.target = ""
	a.hotkeyRec.focusPending = false
	a.hotkeyRec.mods = 0
	if target == recordTargetGlobal && !(supportsWinVOverride() && a.settings.OverrideWinV) && mygo.App.IsReady() && a.shortcut != "" && !mygo.GlobalShortcut.IsRegistered(a.shortcut) {
		_ = mygo.GlobalShortcut.Register(a.shortcut, a.togglePanel)
	}
	if target == recordTargetGlobalPlain && mygo.App.IsReady() && a.globalPlainShortcut != "" && !mygo.GlobalShortcut.IsRegistered(a.globalPlainShortcut) {
		_ = mygo.GlobalShortcut.Register(a.globalPlainShortcut, a.pasteLatestPlainTextGlobal)
	}
	if target == recordTargetSeqPaste && a.shouldRegisterSequentialHotkey() && mygo.App.IsReady() && a.seqPasteShortcut != "" && !mygo.GlobalShortcut.IsRegistered(a.seqPasteShortcut) {
		_ = mygo.GlobalShortcut.Register(a.seqPasteShortcut, a.pasteNextInQueue)
	}
}

func (a *clipApp) finishHotkeyRecording(combo string) {
	target := a.hotkeyRec.target
	a.hotkeyRec.recording = false
	a.hotkeyRec.target = ""
	a.hotkeyRec.focusPending = false
	a.hotkeyRec.mods = 0
	switch target {
	case recordTargetGlobalPlain:
		a.applyGlobalPlainPasteHotkey(combo)
	case recordTargetSeqPaste:
		a.applySequentialPasteHotkey(combo)
	default:
		a.applyHotkey(combo)
	}
}

func (a *clipApp) activeMainHotkey() string {
	if supportsWinVOverride() && a.settings.OverrideWinV {
		return "Win+V"
	}
	if a.shortcut != "" {
		return a.shortcut
	}
	return a.settings.Hotkey
}

func (a *clipApp) conflictsWithGlobalHotkey(target, combo string) bool {
	if strings.TrimSpace(combo) == "" {
		return false
	}
	if target != recordTargetGlobal && strings.EqualFold(combo, a.activeMainHotkey()) {
		return true
	}
	if target != recordTargetGlobalPlain && strings.TrimSpace(a.settings.GlobalPlainPasteHotkey) != "" && strings.EqualFold(combo, a.settings.GlobalPlainPasteHotkey) {
		return true
	}
	if target != recordTargetSeqPaste && a.shouldRegisterSequentialHotkey() && strings.EqualFold(combo, a.settings.SequentialPasteHotkey) {
		return true
	}
	return false
}

func (a *clipApp) applyHotkey(combo string) {
	if a.conflictsWithGlobalHotkey(recordTargetGlobal, combo) {
		if a.shortcut != "" && !(supportsWinVOverride() && a.settings.OverrideWinV) && mygo.App.IsReady() && !mygo.GlobalShortcut.IsRegistered(a.shortcut) {
			_ = mygo.GlobalShortcut.Register(a.shortcut, a.togglePanel)
		}
		a.setStatus(locales.SettingsHotkeyOccupied(combo))
		return
	}
	if err := a.switchHotkey(combo); err != nil {
		if a.shortcut != "" {
			a.settings.Hotkey = a.shortcut
			if mygo.App.IsReady() && !mygo.GlobalShortcut.IsRegistered(a.shortcut) {
				_ = mygo.GlobalShortcut.Register(a.shortcut, a.togglePanel)
			}
		}
		a.setStatus(locales.SettingsHotkeyOccupied(combo))
		return
	}
	a.settings.Hotkey = combo
	a.persistSettings()
}

func (a *clipApp) applyGlobalPlainPasteHotkey(combo string) {
	combo = strings.TrimSpace(combo)
	if a.conflictsWithGlobalHotkey(recordTargetGlobalPlain, combo) {
		if mygo.App.IsReady() && a.globalPlainShortcut != "" && !mygo.GlobalShortcut.IsRegistered(a.globalPlainShortcut) {
			_ = mygo.GlobalShortcut.Register(a.globalPlainShortcut, a.pasteLatestPlainTextGlobal)
		}
		a.setStatus(locales.SettingsHotkeyOccupied(combo))
		return
	}
	oldKey := a.globalPlainShortcut
	if err := a.switchGlobalPlainPasteHotkey(combo); err != nil {
		a.settings.GlobalPlainPasteHotkey = oldKey
		a.setStatus(locales.SettingsHotkeyOccupied(combo))
		return
	}
	a.settings.GlobalPlainPasteHotkey = combo
	a.persistSettings()
}

func (a *clipApp) syncGlobalPlainPasteHotkey() {
	combo := strings.TrimSpace(a.settings.GlobalPlainPasteHotkey)
	if combo != "" && a.conflictsWithGlobalHotkey(recordTargetGlobalPlain, combo) {
		combo = ""
		a.settings.GlobalPlainPasteHotkey = ""
	}
	if err := a.switchGlobalPlainPasteHotkey(combo); err != nil {
		a.globalPlainShortcut = ""
	}
}

func (a *clipApp) switchGlobalPlainPasteHotkey(newKey string) error {
	if !mygo.App.IsReady() {
		a.globalPlainShortcut = newKey
		return nil
	}
	if newKey == a.globalPlainShortcut {
		if newKey != "" && !mygo.GlobalShortcut.IsRegistered(newKey) {
			return mygo.GlobalShortcut.Register(newKey, a.pasteLatestPlainTextGlobal)
		}
		return nil
	}
	oldKey := a.globalPlainShortcut
	if oldKey != "" {
		mygo.GlobalShortcut.Unregister(oldKey)
	}
	if newKey == "" {
		a.globalPlainShortcut = ""
		return nil
	}
	if err := mygo.GlobalShortcut.Register(newKey, a.pasteLatestPlainTextGlobal); err != nil {
		if oldKey != "" && !mygo.GlobalShortcut.IsRegistered(oldKey) {
			_ = mygo.GlobalShortcut.Register(oldKey, a.pasteLatestPlainTextGlobal)
		}
		return err
	}
	a.globalPlainShortcut = newKey
	return nil
}

func (a *clipApp) applySequentialPasteHotkey(combo string) {
	combo = strings.TrimSpace(combo)
	if a.conflictsWithGlobalHotkey(recordTargetSeqPaste, combo) {
		a.syncSequentialPasteHotkey()
		a.setStatus(locales.SettingsHotkeyOccupied(combo))
		return
	}
	oldSetting := a.settings.SequentialPasteHotkey
	a.settings.SequentialPasteHotkey = combo
	if err := a.switchSequentialPasteHotkey(combo); err != nil {
		a.settings.SequentialPasteHotkey = oldSetting
		a.setStatus(locales.SettingsHotkeyOccupied(combo))
		return
	}
	a.persistSettings()
}

func (a *clipApp) syncSequentialPasteHotkey() {
	target := ""
	if a.shouldRegisterSequentialHotkey() {
		target = strings.TrimSpace(a.settings.SequentialPasteHotkey)
		if target != "" && a.conflictsWithGlobalHotkey(recordTargetSeqPaste, target) {
			target = ""
		}
	}
	if err := a.switchSequentialPasteHotkey(target); err != nil {
		a.seqPasteShortcut = ""
	}
}

func (a *clipApp) switchSequentialPasteHotkey(newKey string) error {
	if !a.shouldRegisterSequentialHotkey() {
		newKey = ""
	}
	if !mygo.App.IsReady() {
		a.seqPasteShortcut = newKey
		return nil
	}
	if newKey == a.seqPasteShortcut {
		if newKey != "" && !mygo.GlobalShortcut.IsRegistered(newKey) {
			return mygo.GlobalShortcut.Register(newKey, a.pasteNextInQueue)
		}
		return nil
	}
	oldKey := a.seqPasteShortcut
	if oldKey != "" {
		mygo.GlobalShortcut.Unregister(oldKey)
	}
	if newKey == "" {
		a.seqPasteShortcut = ""
		return nil
	}
	if err := mygo.GlobalShortcut.Register(newKey, a.pasteNextInQueue); err != nil {
		if oldKey != "" && a.shouldRegisterSequentialHotkey() && !mygo.GlobalShortcut.IsRegistered(oldKey) {
			_ = mygo.GlobalShortcut.Register(oldKey, a.pasteNextInQueue)
		}
		return err
	}
	a.seqPasteShortcut = newKey
	return nil
}

func (a *clipApp) handleHotkeyInput(ev ui.InputEvent) bool {
	if !a.hotkeyRec.recording {
		return false
	}
	switch ev.Kind {
	case ui.InputKeyUp:
		a.hotkeyRec.mods = ev.Mods
		return true
	case ui.InputText:
		return true
	case ui.InputKeyDown:
		if ev.Repeat {
			return true
		}
		a.hotkeyRec.mods = ev.Mods
		if ev.Mods == 0 && ev.Key == ui.KeyEscape {
			a.cancelHotkeyRecording()
			return true
		}
		if (a.hotkeyRec.target == recordTargetGlobalPlain || a.hotkeyRec.target == recordTargetSeqPaste) && ev.Mods == 0 && (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) {
			a.finishHotkeyRecording("")
			return true
		}
		if ev.Key == ui.KeyUnknown {
			return true
		}
		keyName, ok := keyToAcceleratorName(ev.Key)
		if !ok {
			a.setStatus(locales.SettingsHotkeyUnsupported())
			return true
		}
		hasPrimaryMod := ev.Mods&(ui.Ctrl|ui.Alt|ui.Super) != 0
		if !hasPrimaryMod && !isFunctionKey(ev.Key) {
			a.setStatus(hotkeyNeedModMessage())
			return true
		}
		combo := formatHotkey(ev.Mods, keyName)
		a.finishHotkeyRecording(combo)
		return true
	default:
		return false
	}
}

func recordingHotkeyLabel(msgs locales.Messages, mods ui.Modifiers) string {
	parts := modifierParts(mods)
	if len(parts) == 0 {
		return msgs.SettingsHotkeyPrompt()
	}
	return strings.Join(parts, "+") + "+..."
}

func formatHotkey(mods ui.Modifiers, keyName string) string {
	parts := append(modifierParts(mods), keyName)
	return strings.Join(parts, "+")
}

func modifierParts(mods ui.Modifiers) []string {
	return modifierPartsForOS(currentOS, mods)
}

func modifierPartsForOS(goos string, mods ui.Modifiers) []string {
	var parts []string
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if mods&ui.Super != 0 {
		if goos == "darwin" {
			parts = append(parts, "Cmd")
		} else {
			parts = append(parts, "Win")
		}
	}
	return parts
}

func isFunctionKey(k ui.Key) bool {
	return k >= ui.KeyF1 && k <= ui.KeyF12
}

func keyToAcceleratorName(k ui.Key) (string, bool) {
	if k >= ui.KeyA && k <= ui.KeyZ {
		return string(rune('A' + (k - ui.KeyA))), true
	}
	if k >= ui.Key0 && k <= ui.Key9 {
		return string(rune('0' + (k - ui.Key0))), true
	}
	if k >= ui.KeyF1 && k <= ui.KeyF12 {
		return fmt.Sprintf("F%d", int(k-ui.KeyF1)+1), true
	}
	switch k {
	case ui.KeySpace:
		return "Space", true
	case ui.KeyEnter:
		return "Enter", true
	case ui.KeyTab:
		return "Tab", true
	case ui.KeyBackspace:
		return "Backspace", true
	case ui.KeyDelete:
		return "Delete", true
	case ui.KeyInsert:
		return "Insert", true
	case ui.KeyHome:
		return "Home", true
	case ui.KeyEnd:
		return "End", true
	case ui.KeyPageUp:
		return "PageUp", true
	case ui.KeyPageDown:
		return "PageDown", true
	case ui.KeyUp:
		return "Up", true
	case ui.KeyDown:
		return "Down", true
	case ui.KeyLeft:
		return "Left", true
	case ui.KeyRight:
		return "Right", true
	case ui.KeyMinus:
		return "-", true
	case ui.KeyEqual:
		return "=", true
	case ui.KeyComma:
		return ",", true
	case ui.KeyPeriod:
		return ".", true
	case ui.KeySlash:
		return "/", true
	case ui.KeySemicolon:
		return ";", true
	case ui.KeyQuote:
		return "'", true
	case ui.KeyBracketLeft:
		return "[", true
	case ui.KeyBracketRight:
		return "]", true
	case ui.KeyBackslash:
		return `\`, true
	case ui.KeyBackquote:
		return "`", true
	default:
		return "", false
	}
}
