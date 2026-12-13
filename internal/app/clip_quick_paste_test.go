package app

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"mytiez/internal/store"
	"mytiez/internal/sys"

	"github.com/egoist/mygo/ui"
)

type stubGlobalShortcuts struct {
	handlers map[string]func()
	failFor  map[string]error
}

func newStubGlobalShortcuts(t *testing.T) *stubGlobalShortcuts {
	t.Helper()
	s := &stubGlobalShortcuts{
		handlers: make(map[string]func()),
		failFor:  make(map[string]error),
	}
	prevReady := globalShortcutsReadyFn
	prevReg := globalShortcutRegisterFn
	prevUnreg := globalShortcutUnregisterFn
	prevIsReg := globalShortcutIsRegisteredFn
	globalShortcutsReadyFn = func() bool { return true }
	globalShortcutRegisterFn = func(acc string, fn func()) error {
		if err, bad := s.failFor[acc]; bad {
			return err
		}
		if _, dup := s.handlers[acc]; dup {
			return fmt.Errorf("duplicate registration: %s", acc)
		}
		s.handlers[acc] = fn
		return nil
	}
	globalShortcutUnregisterFn = func(acc string) {
		delete(s.handlers, acc)
	}
	globalShortcutIsRegisteredFn = func(acc string) bool {
		_, ok := s.handlers[acc]
		return ok
	}
	t.Cleanup(func() {
		globalShortcutsReadyFn = prevReady
		globalShortcutRegisterFn = prevReg
		globalShortcutUnregisterFn = prevUnreg
		globalShortcutIsRegisteredFn = prevIsReg
	})
	return s
}

func (s *stubGlobalShortcuts) registeredKeys() []string {
	keys := make([]string, 0, len(s.handlers))
	for k := range s.handlers {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestQuickPasteGlobalRegistrationAndPinnedOnly(t *testing.T) {
	writes := stubWriteClipItem(t)
	gs := newStubGlobalShortcuts(t)

	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Unpinned items exist, no pinned items yet.
	unpinned1, err := st.SaveText("unpinned first", store.SaveOptions{Deduplicate: false})
	if err != nil {
		t.Fatal(err)
	}
	unpinned2, err := st.SaveText("unpinned second", store.SaveOptions{Deduplicate: false})
	if err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.settings.ClickCopyOnly = true
	a.reload()

	// Enabling Alt+1~9 with 0 pinned items registers nothing and pastes nothing.
	a.applyQuickPasteModifier("alt")
	if a.settings.QuickPasteModifier != "alt" {
		t.Fatalf("expected QuickPasteModifier=alt, got %q", a.settings.QuickPasteModifier)
	}
	if got := gs.registeredKeys(); len(got) != 0 {
		t.Fatalf("expected no hotkeys registered without pinned items, got %v", got)
	}
	a.pasteQuickPinned(0)
	if len(*writes) != 0 {
		t.Fatalf("expected no paste when nothing is pinned, got %+v", *writes)
	}

	// Pin two items: Alt+1 and Alt+2 become globally registered.
	a.togglePin(unpinned1.ID)
	if got := gs.registeredKeys(); !slices.Equal(got, []string{"Alt+1"}) {
		t.Fatalf("expected [Alt+1] after first pin, got %v", got)
	}
	a.togglePin(unpinned2.ID)
	if got := gs.registeredKeys(); !slices.Equal(got, []string{"Alt+1", "Alt+2"}) {
		t.Fatalf("expected [Alt+1 Alt+2] after second pin, got %v", got)
	}

	// Save a newer unpinned item; Alt+1 must still paste pinned item #1 (unpinned2), not the newer unpinned item.
	if _, err := st.SaveText("brand new unpinned", store.SaveOptions{Deduplicate: false}); err != nil {
		t.Fatal(err)
	}

	// Trigger globally while panel is hidden (a.panel == nil) and even with ClickCopyOnly=true.
	gs.handlers["Alt+1"]()
	gs.handlers["Alt+2"]()
	if len(*writes) != 2 {
		t.Fatalf("expected 2 writes, got %d", len(*writes))
	}
	if (*writes)[0].item.ID != unpinned2.ID || (*writes)[1].item.ID != unpinned1.ID {
		t.Fatalf("expected pinned order [unpinned2, unpinned1], got [%d, %d]", (*writes)[0].item.ID, (*writes)[1].item.ID)
	}

	// Reordering pinned items changes which item Alt+1 pastes without re-registering.
	if err := st.ReorderPinned([]int64{unpinned1.ID, unpinned2.ID}); err != nil {
		t.Fatal(err)
	}
	gs.handlers["Alt+1"]()
	if (*writes)[2].item.ID != unpinned1.ID {
		t.Fatalf("expected Alt+1 to paste reordered first pinned item %d, got %d", unpinned1.ID, (*writes)[2].item.ID)
	}

	// Recording any hotkey suppresses global quick paste trigger.
	a.hotkeyRec.recording = true
	gs.handlers["Alt+1"]()
	a.hotkeyRec.recording = false
	if len(*writes) != 3 {
		t.Fatalf("expected quick paste ignored during hotkey recording, writes=%d", len(*writes))
	}

	// Routed Ctrl+1 in NoFocusMode must not paste anything directly.
	a.applyQuickPasteModifier("ctrl")
	if got := gs.registeredKeys(); !slices.Equal(got, []string{"Ctrl+1", "Ctrl+2"}) {
		t.Fatalf("expected [Ctrl+1 Ctrl+2] after switching to ctrl, got %v", got)
	}
	a.applyRoutedKey(sys.RoutedKey{VK: '1', Ctrl: true})
	if len(*writes) != 3 {
		t.Fatalf("expected routed Ctrl+1 ignored in keyrouter, writes=%d", len(*writes))
	}

	// DeleteAfterPaste deletes the pasted pinned item and immediately unregisters the freed slot.
	a.settings.DeleteAfterPaste = true
	gs.handlers["Ctrl+1"]()
	if got := gs.registeredKeys(); !slices.Equal(got, []string{"Ctrl+1"}) {
		t.Fatalf("expected [Ctrl+1] after pinned item deleted on paste, got %v", got)
	}

	// Unpinning the last pinned item unregisters Ctrl+1.
	a.togglePin(unpinned2.ID)
	if got := gs.registeredKeys(); len(got) != 0 {
		t.Fatalf("expected 0 hotkeys after unpinning all items, got %v", got)
	}

	// Cap registration at 9 slots even if more than 9 items are pinned.
	for i := 0; i < 11; i++ {
		it, err := st.SaveText(fmt.Sprintf("pin-%d", i), store.SaveOptions{Deduplicate: false})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.TogglePin(it.ID); err != nil {
			t.Fatal(err)
		}
	}
	a.syncQuickPasteHotkeys()
	if got := gs.registeredKeys(); len(got) != 9 || got[0] != "Ctrl+1" || got[8] != "Ctrl+9" {
		t.Fatalf("expected Ctrl+1..Ctrl+9 registered, got %v", got)
	}

	// Resetting settings disables QuickPasteModifier and unregisters all slots.
	a.resetSettings()
	if a.settings.QuickPasteModifier != "none" || len(gs.registeredKeys()) != 0 {
		t.Fatalf("expected resetSettings to clear quick paste, mod=%q keys=%v", a.settings.QuickPasteModifier, gs.registeredKeys())
	}
}

func TestQuickPasteHotkeyConflictsAndOccupiedFallback(t *testing.T) {
	gs := newStubGlobalShortcuts(t)

	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	it1, err := st.SaveText("pinned one", store.SaveOptions{Deduplicate: false})
	if err != nil {
		t.Fatal(err)
	}
	it2, err := st.SaveText("pinned two", store.SaveOptions{Deduplicate: false})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.TogglePin(it1.ID)
	_, _ = st.TogglePin(it2.ID)

	a := newClipApp(st, nil)
	a.settings.Hotkey = "Alt+V"
	a.hotkeys.toggle = "Alt+V"

	// Enable Alt+1~9, then verify recording Alt+3 for global plain paste is rejected as conflicting.
	a.applyQuickPasteModifier("alt")
	a.startGlobalPlainHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.Key3, Mods: ui.Alt})
	if a.settings.GlobalPlainPasteHotkey != "" {
		t.Fatalf("expected Alt+3 rejected while Alt+1~9 quick paste is active, got %q", a.settings.GlobalPlainPasteHotkey)
	}

	// Partial failure: Ctrl+1 occupied by external app, Ctrl+2 still registers, status toast reported.
	a.applyQuickPasteModifier("none")
	gs.failFor["Ctrl+1"] = errors.New("hotkey occupied")
	a.applyQuickPasteModifier("ctrl")
	if a.settings.QuickPasteModifier != "ctrl" {
		t.Fatalf("expected partial registration to keep ctrl modifier, got %q", a.settings.QuickPasteModifier)
	}
	if got := gs.registeredKeys(); !slices.Equal(got, []string{"Ctrl+2"}) {
		t.Fatalf("expected only [Ctrl+2] registered when Ctrl+1 fails, got %v", got)
	}
	if a.toast.message == "" {
		t.Fatalf("expected occupied status toast when Ctrl+1 fails")
	}

	// Total failure: all desired slots occupied -> revert to previous modifier.
	a.applyQuickPasteModifier("none")
	a.toast.message = ""
	gs.failFor["Ctrl+2"] = errors.New("hotkey occupied")
	a.applyQuickPasteModifier("ctrl")
	if a.settings.QuickPasteModifier != "none" {
		t.Fatalf("expected total registration failure to revert to none, got %q", a.settings.QuickPasteModifier)
	}
	if a.toast.message == "" {
		t.Fatalf("expected occupied status toast on total failure")
	}

	// Unregister cleanup on quit clears all tracked quick-paste hotkeys.
	delete(gs.failFor, "Ctrl+1")
	delete(gs.failFor, "Ctrl+2")
	a.applyQuickPasteModifier("alt")
	a.unregisterQuickPasteHotkeys()
	if len(gs.registeredKeys()) != 0 {
		t.Fatalf("expected unregisterQuickPasteHotkeys to clear all slots, got %v", gs.registeredKeys())
	}
}
