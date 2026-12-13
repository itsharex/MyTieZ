package app

import (
	"fmt"
	"log"
	"strings"

	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	recordTargetGlobal      = "global"
	recordTargetGlobalPlain = "global_plain_paste"
	recordTargetSeqPaste    = "seq_paste"
	recordTargetQuickPaste  = "quick_paste"

	maxQuickPasteSlots = 9
)

var (
	globalShortcutsReadyFn       = func() bool { return mygo.App.IsReady() }
	globalShortcutRegisterFn     = func(acc string, fn func()) error { return mygo.GlobalShortcut.Register(acc, fn) }
	globalShortcutUnregisterFn   = func(acc string) { mygo.GlobalShortcut.Unregister(acc) }
	globalShortcutIsRegisteredFn = func(acc string) bool { return mygo.GlobalShortcut.IsRegistered(acc) }
)

type globalHotkeysState struct {
	toggle     string
	plainPaste string
	seqPaste   string
	quickPaste [maxQuickPasteSlots]string
}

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
	a.startHotkeyRecordingFor(recordTargetGlobal, a.hotkeys.toggle)
}

func (a *clipApp) startGlobalPlainHotkeyRecording() {
	a.startHotkeyRecordingFor(recordTargetGlobalPlain, a.hotkeys.plainPaste)
}

func (a *clipApp) startSeqPasteHotkeyRecording() {
	a.startHotkeyRecordingFor(recordTargetSeqPaste, a.hotkeys.seqPaste)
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
	if target == recordTargetGlobal && !(supportsWinVOverride() && a.settings.OverrideWinV) && mygo.App.IsReady() && a.hotkeys.toggle != "" && !mygo.GlobalShortcut.IsRegistered(a.hotkeys.toggle) {
		_ = mygo.GlobalShortcut.Register(a.hotkeys.toggle, a.togglePanel)
	}
	if target == recordTargetGlobalPlain && mygo.App.IsReady() && a.hotkeys.plainPaste != "" && !mygo.GlobalShortcut.IsRegistered(a.hotkeys.plainPaste) {
		_ = mygo.GlobalShortcut.Register(a.hotkeys.plainPaste, a.pasteLatestPlainTextGlobal)
	}
	if target == recordTargetSeqPaste && a.shouldRegisterSequentialHotkey() && mygo.App.IsReady() && a.hotkeys.seqPaste != "" && !mygo.GlobalShortcut.IsRegistered(a.hotkeys.seqPaste) {
		_ = mygo.GlobalShortcut.Register(a.hotkeys.seqPaste, a.pasteNextInQueue)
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
	if a.hotkeys.toggle != "" {
		return a.hotkeys.toggle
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
	if target != recordTargetQuickPaste && matchesQuickPasteModifier(a.settings.QuickPasteModifier, combo) {
		return true
	}
	return false
}

func (a *clipApp) setHotkeyOccupiedStatus(combo string) {
	a.setStatus(locales.SettingsHotkeyOccupied(formatHotkeyDisplay(combo)))
}

func (a *clipApp) applyHotkey(combo string) {
	if a.conflictsWithGlobalHotkey(recordTargetGlobal, combo) {
		if a.hotkeys.toggle != "" && !(supportsWinVOverride() && a.settings.OverrideWinV) && mygo.App.IsReady() && !mygo.GlobalShortcut.IsRegistered(a.hotkeys.toggle) {
			_ = mygo.GlobalShortcut.Register(a.hotkeys.toggle, a.togglePanel)
		}
		a.setHotkeyOccupiedStatus(combo)
		return
	}
	if err := a.switchHotkey(combo); err != nil {
		if a.hotkeys.toggle != "" {
			a.settings.Hotkey = a.hotkeys.toggle
			if mygo.App.IsReady() && !mygo.GlobalShortcut.IsRegistered(a.hotkeys.toggle) {
				_ = mygo.GlobalShortcut.Register(a.hotkeys.toggle, a.togglePanel)
			}
		}
		a.setHotkeyOccupiedStatus(combo)
		return
	}
	a.settings.Hotkey = combo
	a.syncQuickPasteHotkeys()
	a.persistSettings()
}

func (a *clipApp) applyGlobalPlainPasteHotkey(combo string) {
	combo = strings.TrimSpace(combo)
	if a.conflictsWithGlobalHotkey(recordTargetGlobalPlain, combo) {
		if mygo.App.IsReady() && a.hotkeys.plainPaste != "" && !mygo.GlobalShortcut.IsRegistered(a.hotkeys.plainPaste) {
			_ = mygo.GlobalShortcut.Register(a.hotkeys.plainPaste, a.pasteLatestPlainTextGlobal)
		}
		a.setHotkeyOccupiedStatus(combo)
		return
	}
	oldKey := a.hotkeys.plainPaste
	if err := a.switchGlobalPlainPasteHotkey(combo); err != nil {
		a.settings.GlobalPlainPasteHotkey = oldKey
		a.setHotkeyOccupiedStatus(combo)
		return
	}
	a.settings.GlobalPlainPasteHotkey = combo
	a.syncQuickPasteHotkeys()
	a.persistSettings()
}

func (a *clipApp) syncGlobalPlainPasteHotkey() {
	combo := strings.TrimSpace(a.settings.GlobalPlainPasteHotkey)
	if combo != "" && a.conflictsWithGlobalHotkey(recordTargetGlobalPlain, combo) {
		combo = ""
		a.settings.GlobalPlainPasteHotkey = ""
	}
	if err := a.switchGlobalPlainPasteHotkey(combo); err != nil {
		a.hotkeys.plainPaste = ""
	}
}

func (a *clipApp) switchGlobalPlainPasteHotkey(newKey string) error {
	if !mygo.App.IsReady() {
		a.hotkeys.plainPaste = newKey
		return nil
	}
	if newKey == a.hotkeys.plainPaste {
		if newKey != "" && !mygo.GlobalShortcut.IsRegistered(newKey) {
			return mygo.GlobalShortcut.Register(newKey, a.pasteLatestPlainTextGlobal)
		}
		return nil
	}
	oldKey := a.hotkeys.plainPaste
	if oldKey != "" {
		mygo.GlobalShortcut.Unregister(oldKey)
	}
	if newKey == "" {
		a.hotkeys.plainPaste = ""
		return nil
	}
	if err := mygo.GlobalShortcut.Register(newKey, a.pasteLatestPlainTextGlobal); err != nil {
		if oldKey != "" && !mygo.GlobalShortcut.IsRegistered(oldKey) {
			_ = mygo.GlobalShortcut.Register(oldKey, a.pasteLatestPlainTextGlobal)
		}
		return err
	}
	a.hotkeys.plainPaste = newKey
	return nil
}

func (a *clipApp) applySequentialPasteHotkey(combo string) {
	combo = strings.TrimSpace(combo)
	if a.conflictsWithGlobalHotkey(recordTargetSeqPaste, combo) {
		a.syncSequentialPasteHotkey()
		a.setHotkeyOccupiedStatus(combo)
		return
	}
	oldSetting := a.settings.SequentialPasteHotkey
	a.settings.SequentialPasteHotkey = combo
	if err := a.switchSequentialPasteHotkey(combo); err != nil {
		a.settings.SequentialPasteHotkey = oldSetting
		a.setHotkeyOccupiedStatus(combo)
		return
	}
	a.syncQuickPasteHotkeys()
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
		a.hotkeys.seqPaste = ""
	}
}

func (a *clipApp) switchSequentialPasteHotkey(newKey string) error {
	if !a.shouldRegisterSequentialHotkey() {
		newKey = ""
	}
	if !mygo.App.IsReady() {
		a.hotkeys.seqPaste = newKey
		return nil
	}
	if newKey == a.hotkeys.seqPaste {
		if newKey != "" && !mygo.GlobalShortcut.IsRegistered(newKey) {
			return mygo.GlobalShortcut.Register(newKey, a.pasteNextInQueue)
		}
		return nil
	}
	oldKey := a.hotkeys.seqPaste
	if oldKey != "" {
		mygo.GlobalShortcut.Unregister(oldKey)
	}
	if newKey == "" {
		a.hotkeys.seqPaste = ""
		return nil
	}
	if err := mygo.GlobalShortcut.Register(newKey, a.pasteNextInQueue); err != nil {
		if oldKey != "" && a.shouldRegisterSequentialHotkey() && !mygo.GlobalShortcut.IsRegistered(oldKey) {
			_ = mygo.GlobalShortcut.Register(oldKey, a.pasteNextInQueue)
		}
		return err
	}
	a.hotkeys.seqPaste = newKey
	return nil
}

func quickPasteCombo(mod string, index int) string {
	if index < 0 || index >= maxQuickPasteSlots {
		return ""
	}
	switch mod {
	case "alt":
		return fmt.Sprintf("Alt+%d", index+1)
	case "ctrl":
		return fmt.Sprintf("Ctrl+%d", index+1)
	default:
		return ""
	}
}

func matchesQuickPasteModifier(mod, combo string) bool {
	combo = strings.TrimSpace(combo)
	if combo == "" || quickPasteCombo(mod, 0) == "" {
		return false
	}
	for i := 0; i < maxQuickPasteSlots; i++ {
		if strings.EqualFold(combo, quickPasteCombo(mod, i)) {
			return true
		}
	}
	return false
}

func (a *clipApp) desiredQuickPasteSlotCount() int {
	if quickPasteCombo(a.settings.QuickPasteModifier, 0) == "" || a.store == nil {
		return 0
	}
	pinnedCount, err := a.store.CountPinned()
	if err != nil {
		log.Printf("count pinned items: %v", err)
		return 0
	}
	if pinnedCount <= 0 {
		return 0
	}
	return min(pinnedCount, maxQuickPasteSlots)
}

func (a *clipApp) unregisterQuickPasteHotkeys() {
	ready := globalShortcutsReadyFn()
	for i, old := range a.hotkeys.quickPaste {
		if old != "" {
			if ready {
				globalShortcutUnregisterFn(old)
			}
			a.hotkeys.quickPaste[i] = ""
		}
	}
}

func (a *clipApp) syncQuickPasteHotkeys() (desiredCount, registeredCount int, firstFailed string) {
	desiredCount = a.desiredQuickPasteSlotCount()
	var want [maxQuickPasteSlots]string
	for i := 0; i < desiredCount; i++ {
		combo := quickPasteCombo(a.settings.QuickPasteModifier, i)
		if combo == "" {
			continue
		}
		if a.conflictsWithGlobalHotkey(recordTargetQuickPaste, combo) {
			if firstFailed == "" {
				firstFailed = combo
			}
			continue
		}
		want[i] = combo
	}

	if !globalShortcutsReadyFn() {
		a.hotkeys.quickPaste = want
		for _, combo := range want {
			if combo != "" {
				registeredCount++
			}
		}
		return desiredCount, registeredCount, firstFailed
	}

	// Unregister obsolete or changed slots first so rebinding stays clean.
	for i := 0; i < maxQuickPasteSlots; i++ {
		old := a.hotkeys.quickPaste[i]
		if old != "" && old != want[i] {
			globalShortcutUnregisterFn(old)
			a.hotkeys.quickPaste[i] = ""
		}
	}

	for i := 0; i < maxQuickPasteSlots; i++ {
		combo := want[i]
		if combo == "" {
			continue
		}
		if a.hotkeys.quickPaste[i] == combo && globalShortcutIsRegisteredFn(combo) {
			registeredCount++
			continue
		}
		slot := i
		if err := globalShortcutRegisterFn(combo, func() { a.pasteQuickPinned(slot) }); err != nil {
			log.Printf("register quick paste shortcut %s: %v", combo, err)
			a.hotkeys.quickPaste[i] = ""
			if firstFailed == "" {
				firstFailed = combo
			}
			continue
		}
		a.hotkeys.quickPaste[i] = combo
		registeredCount++
	}
	return desiredCount, registeredCount, firstFailed
}

func (a *clipApp) applyQuickPasteModifier(mod string) {
	switch mod {
	case "none", "alt", "ctrl":
	default:
		mod = "none"
	}
	oldMod := a.settings.QuickPasteModifier
	a.settings.QuickPasteModifier = mod
	desired, registered, firstFailed := a.syncQuickPasteHotkeys()
	if mod != "none" && firstFailed == "" {
		for i := 0; i < maxQuickPasteSlots; i++ {
			combo := quickPasteCombo(mod, i)
			if a.conflictsWithGlobalHotkey(recordTargetQuickPaste, combo) {
				firstFailed = combo
				break
			}
		}
	}
	if mod != "none" && desired > 0 && registered == 0 && firstFailed != "" {
		a.settings.QuickPasteModifier = oldMod
		a.syncQuickPasteHotkeys()
		a.setHotkeyOccupiedStatus(firstFailed)
		return
	}
	a.persistSettings()
	if firstFailed != "" {
		a.setHotkeyOccupiedStatus(firstFailed)
	}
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

// formatHotkeyDisplay formats a stored hotkey combo for tooltip/search/status display on the current OS.
func formatHotkeyDisplay(combo string) string {
	return formatHotkeyDisplayForOS(currentOS, combo)
}

// formatHotkeyDisplayForOS formats a stored hotkey combo into human-readable modifier names
// (e.g. Option+V on darwin, Alt+V on Windows/other platforms).
func formatHotkeyDisplayForOS(goos, combo string) string {
	combo = strings.TrimSpace(combo)
	if goos != "darwin" || combo == "" {
		return combo
	}
	parts := strings.Split(combo, "+")
	out := make([]string, 0, len(parts))
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		switch strings.ToLower(part) {
		case "alt", "option":
			out = append(out, "Option")
		case "win", "super", "cmd", "command":
			out = append(out, "Cmd")
		case "ctrl", "control":
			out = append(out, "Ctrl")
		case "shift":
			out = append(out, "Shift")
		default:
			out = append(out, part)
		}
	}
	return strings.Join(out, "+")
}

// formatHotkeySymbolsForOS formats a hotkey combo using compact macOS modifier
// symbols (⌃, ⌥, ⇧, ⌘) on darwin, returning combo unchanged on other platforms.
func formatHotkeySymbolsForOS(goos, combo string) string {
	combo = strings.TrimSpace(combo)
	if goos != "darwin" || combo == "" {
		return combo
	}
	parts := strings.Split(combo, "+")
	out := make([]string, 0, len(parts))
	hasSymbol := false
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		switch strings.ToLower(part) {
		case "ctrl", "control":
			out = append(out, "⌃")
			hasSymbol = true
		case "alt", "option":
			out = append(out, "⌥")
			hasSymbol = true
		case "shift":
			out = append(out, "⇧")
			hasSymbol = true
		case "cmd", "command", "super", "win":
			out = append(out, "⌘")
			hasSymbol = true
		default:
			out = append(out, part)
		}
	}
	if !hasSymbol {
		return combo
	}
	return strings.Join(out, "+")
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
