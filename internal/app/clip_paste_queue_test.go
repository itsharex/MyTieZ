package app

import (
	"errors"
	"testing"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func TestAutoSequentialPasteQueueLifecycle(t *testing.T) {
	writes := stubWriteClipItem(t)
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	it1, err := st.UpsertText("first")
	if err != nil {
		t.Fatal(err)
	}
	it2, err := st.UpsertText("second")
	if err != nil {
		t.Fatal(err)
	}
	it3, err := st.UpsertText("third")
	if err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.settings.SequentialPasteEnabled = true
	a.reload()

	// Auto-enqueue in copy order: first -> second.
	a.onItemSaved(it1.ID)
	a.onItemSaved(it2.ID)
	if len(a.queue.items) != 2 || a.queue.items[0] != it1.ID || a.queue.items[1] != it2.ID {
		t.Fatalf("unexpected queue after auto-enqueue: %v", a.queue.items)
	}

	// Paste first item in FIFO order.
	a.pasteNextInQueue()
	if len(*writes) != 1 || (*writes)[0].item.Text != "first" {
		t.Fatalf("expected 'first' pasted, got %+v", *writes)
	}
	if len(a.queue.items) != 1 || !a.queue.lastWasPaste {
		t.Fatalf("expected 1 remaining item and queueLastWasPaste=true, got len=%d last=%v", len(a.queue.items), a.queue.lastWasPaste)
	}

	// Starting a new copy after pasting resets the old queue and begins a fresh round.
	a.onItemSaved(it3.ID)
	if len(a.queue.items) != 1 || a.queue.items[0] != it3.ID || a.queue.lastWasPaste {
		t.Fatalf("expected fresh round with [third], got queue=%v last=%v", a.queue.items, a.queue.lastWasPaste)
	}

	a.pasteNextInQueue()
	if len(*writes) != 2 || (*writes)[1].item.Text != "third" || len(a.queue.items) != 0 {
		t.Fatalf("expected 'third' pasted and queue empty, writes=%+v queue=%v", *writes, a.queue.items)
	}
}

func TestMultiSelectQueueCopyAndDelete(t *testing.T) {
	writes := stubWriteClipItem(t)
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	itA, _ := st.UpsertText("alpha")
	itB, _ := st.UpsertText("beta")
	itC, _ := st.UpsertText("gamma")

	a := newClipApp(st, nil)
	a.reload()

	// Enter multi-select via item B, then pick item A (order: B -> A).
	a.enterMultiSelectWith(itB.ID)
	a.toggleMultiSelectItem(itA.ID)
	if a.multiSelectPositionOf(itB.ID) != 1 || a.multiSelectPositionOf(itA.ID) != 2 {
		t.Fatalf("expected order B=1, A=2, got %v", a.multiSelect.items)
	}

	// Render multi-select view and floating action bar without panic.
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.Frame()

	// Merge & copy preserves selection order.
	a.copyMultiSelected()
	if a.multiSelect.active {
		t.Fatalf("expected copyMultiSelected to exit multi-select mode")
	}
	if len(*writes) != 1 || (*writes)[0].item.Text != "beta\nalpha" {
		t.Fatalf("expected merged text 'beta\\nalpha', got %+v", *writes)
	}

	// Start manual sequential paste queue with C -> A.
	a.enterMultiSelectWith(itC.ID)
	a.toggleMultiSelectItem(itA.ID)
	a.startManualPasteQueue(a.multiSelect.items)
	if a.multiSelect.active {
		t.Fatalf("expected startManualPasteQueue to exit multi-select mode")
	}
	if len(a.queue.items) != 2 || a.queue.items[0] != itC.ID || a.queue.items[1] != itA.ID {
		t.Fatalf("unexpected manual queue: %v", a.queue.items)
	}
	// Render active queue floating bar.
	tt.Frame()

	// Deleting queued item C removes it from queue so pasteNext skips directly to A.
	a.enterMultiSelectWith(itC.ID)
	a.deleteMultiSelected()
	if len(a.queue.items) != 1 || a.queue.items[0] != itA.ID {
		t.Fatalf("expected deleted item removed from queue, got %v", a.queue.items)
	}

	a.pasteNextInQueue()
	if len(*writes) != 2 || (*writes)[1].item.Text != "alpha" {
		t.Fatalf("expected 'alpha' pasted after C deleted, got %+v", *writes)
	}

	// clearUnpinned must prune deleted unpinned items from pasteQueue while keeping pinned ones.
	itPinned, _ := st.UpsertText("stay-pinned")
	_, _ = st.TogglePin(itPinned.ID)
	itDrop, _ := st.UpsertText("drop-unpinned")
	a.startManualPasteQueue([]int64{itDrop.ID, itPinned.ID})
	a.clearUnpinned()
	if len(a.queue.items) != 1 || a.queue.items[0] != itPinned.ID {
		t.Fatalf("expected clearUnpinned to keep only pinned queued item, got %v", a.queue.items)
	}

	// DeleteAfterPaste must also remove the pasted item from pasteQueue.
	a.settings.DeleteAfterPaste = true
	a.pasteItem(itPinned, false)
	if len(a.queue.items) != 0 {
		t.Fatalf("expected DeleteAfterPaste to prune pasteQueue, got %v", a.queue.items)
	}
	a.settings.DeleteAfterPaste = false

	// Mixed selection (text + image) reports partial copy count in toast.
	itTxt, _ := st.UpsertText("only-text")
	itImg := saveTestImage(t, st)
	a.enterMultiSelectWith(itTxt.ID)
	a.toggleMultiSelectItem(itImg.ID)
	a.copyMultiSelected()
	if a.toast.message != locales.MultiSelectCopiedPartial(1, 2) {
		t.Fatalf("expected partial copy toast %q, got %q", locales.MultiSelectCopiedPartial(1, 2), a.toast.message)
	}
}

func TestSeqPasteHotkeyValidationAndSettingsRender(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	a.settings.Hotkey = "Alt+V"
	a.hotkeys.toggle = "Alt+V"

	// Conflict with main hotkey must be rejected.
	a.startSeqPasteHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV, Mods: ui.Alt})
	if a.settings.SequentialPasteHotkey != "Alt+Shift+V" {
		t.Fatalf("expected conflicting Alt+V rejected, got %q", a.settings.SequentialPasteHotkey)
	}

	// Custom valid hotkey succeeds.
	a.startSeqPasteHotkeyRecording()
	a.handleHotkeyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyQ, Mods: ui.Ctrl | ui.Alt})
	if a.settings.SequentialPasteHotkey != "Ctrl+Alt+Q" {
		t.Fatalf("expected Ctrl+Alt+Q saved, got %q", a.settings.SequentialPasteHotkey)
	}

	// When SequentialPasteHotkey conflicts with GlobalPlainPasteHotkey, starting a manual queue
	// must report no active hotkey instead of advertising the conflicting combo.
	a.settings.SequentialPasteEnabled = false
	a.applyGlobalPlainPasteHotkey("Ctrl+Alt+Q")
	if a.settings.GlobalPlainPasteHotkey != "Ctrl+Alt+Q" {
		t.Fatalf("expected global plain paste allowed while sequential mode off, got %q", a.settings.GlobalPlainPasteHotkey)
	}
	it, _ := st.UpsertText("queued-item")
	a.startManualPasteQueue([]int64{it.ID})
	if a.activeSequentialPasteHotkey() != "" || a.toast.message != locales.QueueStartedNoHotkeyToast(1) {
		t.Fatalf("expected conflict fallback toast, active=%q toast=%q", a.activeSequentialPasteHotkey(), a.toast.message)
	}
	a.clearPasteQueue()
	a.applyGlobalPlainPasteHotkey("")

	// Render settings view with sequential paste controls.
	a.settingsPage.open = true
	a.expanded.shortcuts = true
	a.expanded.clipboard = true
	tt := ui.NewTester(a.view, panelWidth, 1400)
	tt.Frame()
	msgs := locales.In("zh-Hans")
	wantSeqHotkey := formatHotkeySymbolsForOS(currentOS, "Ctrl+Alt+Q")
	if !tt.HasText(msgs.SettingsSequentialPaste()) || !tt.HasText(wantSeqHotkey) {
		t.Fatalf("expected sequential paste settings visible (want %q), texts=%q", wantSeqHotkey, tt.Texts())
	}
}

func TestPasteNextInQueueGuardAndRollback(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	it1, err := st.SaveText("rich first", store.SaveOptions{HTML: "<p><b>rich</b> first</p>"})
	if err != nil {
		t.Fatal(err)
	}
	it2, err := st.UpsertText("plain second")
	if err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.startManualPasteQueue([]int64{it1.ID, it2.ID})

	// While recording a hotkey, pasteNextInQueue must be ignored without mutating the queue.
	writes := stubWriteClipItem(t)
	a.hotkeyRec.recording = true
	a.pasteNextInQueue()
	a.hotkeyRec.recording = false
	if len(*writes) != 0 || len(a.queue.items) != 2 {
		t.Fatalf("expected queue untouched during hotkey recording, writes=%d queue=%v", len(*writes), a.queue.items)
	}

	// If clipboard write fails, the popped item must be restored to the front of the queue.
	prevWrite := writeClipItemFn
	writeClipItemFn = func(store.ClipItem, bool) error { return errors.New("clipboard busy") }
	a.pasteNextInQueue()
	writeClipItemFn = prevWrite
	if len(a.queue.items) != 2 || a.queue.items[0] != it1.ID || a.queue.items[1] != it2.ID || a.queue.lastWasPaste {
		t.Fatalf("expected failed clipboard write to restore queue head, queue=%v lastWasPaste=%v", a.queue.items, a.queue.lastWasPaste)
	}

	// Successful rich-text paste must ignore both full rich hash and plain-text fallback hash.
	a.pasteNextInQueue()
	if len(a.queue.items) != 1 || a.queue.items[0] != it2.ID || !a.queue.lastWasPaste {
		t.Fatalf("expected first item popped after successful write, queue=%v lastWasPaste=%v", a.queue.items, a.queue.lastWasPaste)
	}
	if !a.shouldIgnore(it1.Hash) || !a.shouldIgnore(store.TextContentHash(it1.Text, "")) {
		t.Fatalf("expected both rich and plain hashes ignored after rich-text paste")
	}
}
