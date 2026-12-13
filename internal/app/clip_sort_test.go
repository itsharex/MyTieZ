package app

import (
	"slices"
	"testing"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func TestSearchBarSortMenuAndUsageOrder(t *testing.T) {
	stubWriteClipItem(t)
	msgs := locales.In("zh-Hans")

	st, a := newTestAppWithStore(t)
	a.settings.MoveToTopOnPaste = false

	itemA, err := st.UpsertText("alpha-first")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	itemB, err := st.UpsertText("beta-second")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	// Deduplicate itemA so activity order becomes [alpha-first, beta-second],
	// while created order remains [beta-second, alpha-first].
	if _, err := st.UpsertText("alpha-first"); err != nil {
		t.Fatal(err)
	}
	a.reload()

	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	itemTexts := func() []string {
		out := make([]string, len(a.items))
		for i, it := range a.items {
			out[i] = it.Text
		}
		return out
	}

	if got := itemTexts(); !slices.Equal(got, []string{"alpha-first", "beta-second"}) {
		t.Fatalf("initial activity order = %v, want [alpha-first beta-second]", got)
	}

	// Open the sort menu from the button inside the right side of the search bar.
	sortLabel := msgs.SortButtonLabel(msgs.SortModeActivity())
	if err := tt.Click(sortLabel); err != nil {
		t.Fatalf("click sort button %q: %v", sortLabel, err)
	}
	wantMenu := []string{
		msgs.SortModeActivity(),
		msgs.SortModeCreated(),
		msgs.SortModeLastUsed(),
		msgs.SortModeUsage(),
	}
	if got := tt.Menu(); !slices.Equal(got, wantMenu) {
		t.Fatalf("sort menu = %q, want %q", got, wantMenu)
	}
	if itemInfo, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.SortModeActivity()); !ok || itemInfo.Bounds.W > 115 {
		t.Fatalf("expected compact sort menu item width <= 115, got ok=%v bounds=%+v", ok, itemInfo.Bounds)
	}

	// Switch to "首次复制" (SortCreated).
	if err := tt.ChooseMenuItem(msgs.SortModeCreated()); err != nil {
		t.Fatalf("choose SortModeCreated: %v", err)
	}
	tt.Frame()
	if a.settings.SortMode != store.SortCreated {
		t.Fatalf("expected SortMode=%q, got %q", store.SortCreated, a.settings.SortMode)
	}
	if got := itemTexts(); !slices.Equal(got, []string{"beta-second", "alpha-first"}) {
		t.Fatalf("created order = %v, want [beta-second alpha-first]", got)
	}
	loaded, err := st.LoadSettings()
	if err != nil || loaded.SortMode != store.SortCreated {
		t.Fatalf("expected persisted SortMode=%q, got %+v err=%v", store.SortCreated, loaded, err)
	}

	// Paste beta-second twice and alpha-first once (afterwards), so:
	// - usage order:     [beta-second(2), alpha-first(2? wait: alpha had 1 from dedup + 1 paste = 2)]
	// Paste beta-second 3 times so beta-second(3) > alpha-first(2), and alpha-first is most recently used.
	a.pasteItemWithOptions(itemB, pasteOptions{forcePaste: true})
	a.pasteItemWithOptions(itemB, pasteOptions{forcePaste: true})
	a.pasteItemWithOptions(itemB, pasteOptions{forcePaste: true})
	time.Sleep(5 * time.Millisecond)
	a.pasteItemWithOptions(itemA, pasteOptions{forcePaste: true})
	tt.Frame()

	// Switch to "最近使用" (SortLastUsed).
	if err := tt.Click(msgs.SortButtonLabel(msgs.SortModeCreated())); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(msgs.SortModeLastUsed()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := itemTexts(); !slices.Equal(got, []string{"alpha-first", "beta-second"}) {
		t.Fatalf("last_used order = %v, want [alpha-first beta-second]", got)
	}

	// Switch to "使用次数" (SortUsage).
	if err := tt.Click(msgs.SortButtonLabel(msgs.SortModeLastUsed())); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(msgs.SortModeUsage()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := itemTexts(); !slices.Equal(got, []string{"beta-second", "alpha-first"}) {
		t.Fatalf("usage order = %v, want [beta-second alpha-first]", got)
	}

	// In NoFocusMode, opening the sort menu must not activate routed search,
	// and Escape in routed keys closes the sort menu cleanly.
	a.applyNoFocusMode(true)
	a.noActivate.stopKeyRouter = func() {}
	tt.Frame()
	if err := tt.Click(msgs.SortButtonLabel(msgs.SortModeUsage())); err != nil {
		t.Fatal(err)
	}
	if !a.sortMenu.open || a.noActivate.routedSearch {
		t.Fatalf("expected sortMenu open without routedSearch, open=%v routed=%v", a.sortMenu.open, a.noActivate.routedSearch)
	}
	a.applyRoutedKey(sys.RoutedKey{VK: vkEscape})
	if a.sortMenu.open {
		t.Fatalf("expected Escape in routed keys to close sort menu")
	}
}
