package app

import (
	"testing"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func TestRichTextContextMenuPlainPasteAndCopyOnly(t *testing.T) {
	writes := stubWriteClipItem(t)
	msgs := locales.In("zh-Hans")

	const (
		richText = "Hello Rich World"
		richHTML = "<p><strong>Hello</strong> Rich World</p>"
	)
	a := newTestAppWithRichText(t, richText, richHTML)
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	rect, ok := tt.Find(richText)
	if !ok {
		t.Fatalf("expected rich text preview in view, texts=%q", tt.Texts())
	}
	tt.RightClickAt(rect.X+12, rect.Y+rect.H/2)

	plainInfo, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.RichMenuPastePlain())
	if !ok {
		t.Fatalf("expected %q in rich text context menu, menu=%q", msgs.RichMenuPastePlain(), tt.Menu())
	}
	clickCenter(tt, plainInfo.Bounds)

	if len(*writes) != 1 || !(*writes)[0].plainText || (*writes)[0].item.Text != richText {
		t.Fatalf("expected single plain-text write of %q, got %+v", richText, *writes)
	}
	wantPlainHash := store.TextContentHash(richText, "")
	if a.clipWatch.ignoreHash != wantPlainHash {
		t.Fatalf("expected plain-text ignoreHash %q to prevent loop, got %q", wantPlainHash, a.clipWatch.ignoreHash)
	}

	// ClickCopyOnly switches menu label to "Copy as Plain Text".
	a.settings.ClickCopyOnly = true
	tt.RightClickAt(rect.X+12, rect.Y+rect.H/2)
	copyPlainInfo, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.RichMenuCopyPlain())
	if !ok {
		t.Fatalf("expected %q under ClickCopyOnly, menu=%q", msgs.RichMenuCopyPlain(), tt.Menu())
	}
	clickCenter(tt, copyPlainInfo.Bounds)
	if len(*writes) != 2 || !(*writes)[1].plainText {
		t.Fatalf("expected second plain-text copy write, got %+v", *writes)
	}
}

func TestGlobalPlainPasteHotkeyAndLatestItem(t *testing.T) {
	writes := stubWriteClipItem(t)
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pinned, err := st.SaveText("pinned old item", store.SaveOptions{Deduplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePin(pinned.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveText("latest rich item", store.SaveOptions{
		Deduplicate: true,
		HTML:        "<p><b>latest</b> rich item</p>",
	}); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.settings.ClickCopyOnly = true
	a.reload()

	// When panel is hidden (nil in unit test), global plain paste must pick the
	// most recently updated item (not the older pinned item) and strip HTML.
	a.pasteLatestPlainTextGlobal()
	if len(*writes) != 1 || !(*writes)[0].plainText || (*writes)[0].item.Text != "latest rich item" {
		t.Fatalf("expected latest rich item written as plain text, got %+v", *writes)
	}

	// Recording global plain paste hotkey: reject conflict with main hotkey.
	a.settings.Hotkey = "Alt+V"
	a.hotkeys.toggle = "Alt+V"
	a.startGlobalPlainHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV, Mods: ui.Alt})
	if a.settings.GlobalPlainPasteHotkey != "" {
		t.Fatalf("expected conflicting Alt+V rejected, got %q", a.settings.GlobalPlainPasteHotkey)
	}

	// While sequential paste mode is off, Alt+Shift+V (default sequential hotkey)
	// must NOT be treated as conflicting with global plain paste hotkey.
	a.settings.SequentialPasteEnabled = false
	a.startGlobalPlainHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV, Mods: ui.Alt | ui.Shift})
	if a.hotkeyRec.recording || a.settings.GlobalPlainPasteHotkey != "Alt+Shift+V" {
		t.Fatalf("expected Alt+Shift+V allowed when sequential mode is off, recording=%v got=%q", a.hotkeyRec.recording, a.settings.GlobalPlainPasteHotkey)
	}

	// Once sequential paste mode is enabled, conflict with its active hotkey is rejected.
	a.applyGlobalPlainPasteHotkey("")
	a.settings.SequentialPasteEnabled = true
	a.startGlobalPlainHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV, Mods: ui.Alt | ui.Shift})
	if a.settings.GlobalPlainPasteHotkey != "" {
		t.Fatalf("expected Alt+Shift+V rejected while sequential mode is active, got %q", a.settings.GlobalPlainPasteHotkey)
	}
	a.settings.SequentialPasteEnabled = false

	// Valid combo Ctrl+Shift+V succeeds, then Backspace disables it.
	a.startGlobalPlainHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV, Mods: ui.Ctrl | ui.Shift})
	if a.hotkeyRec.recording || a.settings.GlobalPlainPasteHotkey != "Ctrl+Shift+V" {
		t.Fatalf("expected Ctrl+Shift+V saved, recording=%v got=%q", a.hotkeyRec.recording, a.settings.GlobalPlainPasteHotkey)
	}
	a.startGlobalPlainHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace})
	if a.hotkeyRec.recording || a.settings.GlobalPlainPasteHotkey != "" {
		t.Fatalf("expected Backspace to clear global plain paste hotkey, got %q", a.settings.GlobalPlainPasteHotkey)
	}

	// Recording any hotkey suppresses global plain paste trigger.
	beforeWrites := len(*writes)
	a.hotkeyRec.recording = true
	a.pasteLatestPlainTextGlobal()
	a.hotkeyRec.recording = false
	if len(*writes) != beforeWrites {
		t.Fatalf("expected global plain paste ignored while recording hotkey")
	}

	// Selection is only used when panel is visible and list is not covered.
	a.selected = 0
	if !a.plainPasteUsesSelection(true) {
		t.Fatalf("expected selection used when panel visible and list uncovered")
	}
	a.settingsPage.open = true
	if a.plainPasteUsesSelection(true) {
		t.Fatalf("expected selection ignored while settings page is open")
	}
	a.settingsPage.open = false
	a.multiSelect.active = true
	if a.plainPasteUsesSelection(true) {
		t.Fatalf("expected selection ignored in multi-select mode")
	}
	a.multiSelect.active = false

	// Verify settings UI renders with Auto paste method and global plain paste recorder.
	a.settingsPage.open = true
	a.expanded.shortcuts = true
	a.expanded.clipboard = true
	tt := ui.NewTester(a.view, panelWidth, 1400)
	tt.Frame()
}
