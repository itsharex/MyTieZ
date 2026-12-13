package app

import (
	"fmt"
	"image"
	"testing"
	"time"

	"mytiez/internal/store"

	"github.com/egoist/mygo/ui"
)

func TestHiddenMemoryAndCacheRetention(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	a.richCache.spans = map[int64][]ui.Span{1: {{Text: "cached span"}}}
	for i := 0; i < warmThumbCacheLimit; i++ {
		a.thumbs.put(string(rune('a'+i)), &ui.Bitmap{})
	}
	a.thumbs.setActiveKeys(map[string]struct{}{"queued-key": {}})

	// 隐藏保留热缓存上限 warmThumbCacheLimit 与 richCache.spans，同时收窄 activeKeys 取消排队解码
	a.hidePanel()
	if a.thumbs.len() != warmThumbCacheLimit || len(a.richCache.spans) != 1 {
		t.Fatalf("expected warm thumb cache (%d) and richCache.spans preserved, got %d / %d", warmThumbCacheLimit, a.thumbs.len(), len(a.richCache.spans))
	}
	if a.thumbs.isActive("queued-key") {
		t.Fatalf("expected pending decode keys deactivated on hide")
	}

	a.thumbs.put("overflow", &ui.Bitmap{})
	a.hidePanel()
	if a.thumbs.len() != warmThumbCacheLimit || len(a.richCache.spans) != 1 {
		t.Fatalf("expected oversized thumb cache pruned to %d, got %d", warmThumbCacheLimit, a.thumbs.len())
	}
}

func TestThumbWindowRetentionAndEviction(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	items := make([]store.ClipItem, 50)
	for i := range items {
		path := fmt.Sprintf("img-%02d.png", i)
		items[i] = store.ClipItem{
			ID:        int64(i + 1),
			Kind:      store.KindImage,
			ImagePath: path,
		}
		a.thumbs.put(path, &ui.Bitmap{})
	}
	// Mark index 10 as sensitive and unrevealed; syncThumbWindow should evict it immediately.
	items[10].Tags = []string{store.SensitiveTag}

	// Viewport [8, 12] touches [8..12], evicts sensitive index 10, and prunes total cache to maxThumbCacheCount.
	a.syncThumbWindow(items, 8, 12)
	if a.thumbs.len() != maxThumbCacheCount {
		t.Fatalf("expected cache pruned to %d, got %d", maxThumbCacheCount, a.thumbs.len())
	}
	if _, exists := a.thumbs.items[items[10].ImagePath]; exists {
		t.Fatalf("expected sensitive unrevealed thumb %s evicted", items[10].ImagePath)
	}
	for i := 8; i <= 12; i++ {
		if i == 10 {
			continue
		}
		if _, exists := a.thumbs.items[items[i].ImagePath]; !exists {
			t.Fatalf("expected visible thumb %d (%s) retained", i, items[i].ImagePath)
		}
	}
	// Recently used top entry (when total <= maxThumbCacheCount) stays cached on scroll down.
	if _, exists := a.thumbs.items[items[49].ImagePath]; !exists {
		t.Fatalf("expected recent entry %s retained within LRU capacity", items[49].ImagePath)
	}
	if _, exists := a.thumbs.items[items[0].ImagePath]; exists {
		t.Fatalf("expected oldest LRU entry %s evicted", items[0].ImagePath)
	}

	// Empty / invalid range does not drop existing warm cache, and empty items clears activeKeys.
	before := a.thumbs.len()
	a.syncThumbWindow(items, 0, -1)
	if a.thumbs.len() != before {
		t.Fatalf("expected warm cache preserved (%d) on invalid range, got %d", before, a.thumbs.len())
	}
	a.syncThumbWindow(nil, 0, -1)
	if a.thumbs.len() != before {
		t.Fatalf("expected warm cache preserved (%d) on empty items, got %d", before, a.thumbs.len())
	}
	if a.thumbs.isActive(items[8].ImagePath) {
		t.Fatalf("expected empty items to clear activeKeys")
	}
}

func TestSelectThumbPreloadsBudgetAndOrder(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	items := make([]store.ClipItem, 20)
	for i := range items {
		items[i] = store.ClipItem{
			ID:        int64(i + 1),
			Kind:      store.KindImage,
			ImagePath: fmt.Sprintf("pre-img-%02d.png", i),
		}
	}
	activeWindow := func(start, end int) map[string]struct{} {
		m := make(map[string]struct{}, end-start+1)
		for i := start; i <= end; i++ {
			m[items[i].ImagePath] = struct{}{}
		}
		return m
	}

	fullThumb := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, thumbMaxWidth, thumbMaxHeight))) // 850,000 B

	// 1) pruned == true skips preloading for this frame.
	if got := a.selectThumbPreloads(items, 10, 11, 8, 13, activeWindow(8, 13), true); len(got) != 0 {
		t.Fatalf("expected no preloads when pruned=true, got %v", got)
	}

	// 2) Full cache of cold out-of-window entries must not block active window preloading;
	//    nearest-first order should alternate below then above (12, 9, 13, 8).
	for i := 0; i < maxThumbCacheCount; i++ {
		a.thumbs.put(fmt.Sprintf("cold-%02d.png", i), fullThumb)
	}
	a.thumbs.put(items[10].ImagePath, fullThumb)
	a.thumbs.put(items[11].ImagePath, fullThumb)
	got := a.selectThumbPreloads(items, 10, 11, 8, 13, activeWindow(8, 13), false)
	want := []string{items[12].ImagePath, items[9].ImagePath, items[13].ImagePath, items[8].ImagePath}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("preload order[%d]: want %s, got %s (full=%v)", i, want[i], got[i], got)
		}
	}

	// 3) In-flight loading key must not be double-counted against remaining byte budget.
	//    7 cached (5.95 MB) + 1 loading (0.85 MB) = 6.80 MB; remaining 1.58 MB fits exactly 1 more (items[2]).
	a.thumbs.clear()
	for i := 3; i <= 9; i++ {
		a.thumbs.put(items[i].ImagePath, fullThumb)
	}
	a.thumbs.startLoading(items[10].ImagePath)
	defer a.thumbs.finishLoading(items[10].ImagePath)
	got = a.selectThumbPreloads(items, 3, 9, 1, 11, activeWindow(1, 11), false)
	if len(got) != 1 || got[0] != items[2].ImagePath {
		t.Fatalf("expected in-flight item[10] skipped without double-counting and item[2] selected, got %v", got)
	}

	// 4) Active window already at byte budget (9 * 850 KB = 7.65 MB; +850 KB > 8 MB) stops preloading to prevent thrash.
	a.thumbs.clear()
	for i := 2; i <= 10; i++ {
		a.thumbs.put(items[i].ImagePath, fullThumb)
	}
	if got := a.selectThumbPreloads(items, 2, 10, 0, 12, activeWindow(0, 12), false); len(got) != 0 {
		t.Fatalf("expected no preloads when active window fills byte budget, got %v", got)
	}
}

func TestListViewportThumbEvictionOnScroll(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	const total = 32
	items := make([]store.ClipItem, total)
	for i := range items {
		path := fmt.Sprintf("scroll-img-%02d.png", i)
		items[i] = store.ClipItem{
			ID:        int64(i + 1),
			Kind:      store.KindImage,
			ImagePath: path,
			Preview:   fmt.Sprintf("100 × 100 · #%02d", i),
		}
	}
	// Seed cache with realistic thumbnail dimensions so viewport pagination matches production (~4 cards/page).
	thumbBmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 340, 100)))
	for _, it := range items {
		a.thumbs.put(it.ImagePath, thumbBmp)
	}
	a.items = items

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.Frame()

	first0, last0 := a.listUI.list.Visible()
	if last0 < first0 {
		t.Fatalf("expected visible rows after initial frame, got (%d, %d)", first0, last0)
	}
	if a.thumbs.len() > maxThumbCacheCount {
		t.Fatalf("expected cache bounded to %d, got %d", maxThumbCacheCount, a.thumbs.len())
	}
	if _, ok := a.thumbs.items[items[0].ImagePath]; !ok {
		t.Fatalf("expected top visible image retained at top")
	}

	// Scroll to bottom: simulate async decode of bottom visible thumbnails (since tester has no panel window),
	// then verify bottom items are retained and recently viewed top row 0 stays cached within the LRU budget.
	a.listUI.list.ScrollToEnd()
	tt.Frame()
	first1, last1 := a.listUI.list.Visible()
	if last1 < first1 || last1 < total-2 {
		t.Fatalf("expected list scrolled near bottom, got visible (%d, %d)", first1, last1)
	}
	for i := first1; i <= last1; i++ {
		a.thumbs.put(items[i].ImagePath, thumbBmp)
	}
	tt.Frame()
	if a.thumbs.len() > maxThumbCacheCount {
		t.Fatalf("expected cache bounded to %d after scroll, got %d", maxThumbCacheCount, a.thumbs.len())
	}
	if _, ok := a.thumbs.items[items[total-1].ImagePath]; !ok {
		t.Fatalf("expected bottom visible image retained after scrolling to bottom")
	}
	if _, ok := a.thumbs.items[items[0].ImagePath]; !ok {
		t.Fatalf("expected recently viewed top image retained in LRU after scrolling to bottom")
	}
}

func TestUnloadHiddenIdleStateAndReload(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.SaveText("idle-unload-item", store.SaveOptions{Deduplicate: true, MaxHistory: 50}); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	if len(a.items) != 1 {
		t.Fatalf("expected 1 loaded item, got %d", len(a.items))
	}
	a.thumbs.put("t1", &ui.Bitmap{})
	a.appIcons.put("i1", &ui.Bitmap{})
	a.richCache.spans = map[int64][]ui.Span{1: {{Text: "span"}}}
	a.search.hits = append([]store.ClipItem(nil), a.items...)
	a.selected = 0

	// Stale timer generation callback must not unload active state.
	staleGen := a.memTrim.idleGen
	a.stopIdleUnloadTimer()
	a.unloadHiddenIdleStateForGen(staleGen)
	if len(a.items) != 1 || a.thumbs.len() != 1 {
		t.Fatalf("expected stale idle unload gen ignored, got items=%d thumbs=%d", len(a.items), a.thumbs.len())
	}

	a.unloadHiddenIdleState()

	if a.thumbs.len() != 0 || a.appIcons.len() != 0 || len(a.richCache.spans) != 0 {
		t.Fatalf("expected all caches cleared on idle unload, got thumbs=%d icons=%d spans=%d", a.thumbs.len(), a.appIcons.len(), len(a.richCache.spans))
	}
	if len(a.items) != 0 || len(a.search.hits) != 0 || a.selected != -1 || a.loaded.revision != 0 {
		t.Fatalf("expected list state unloaded, got items=%d searchHits=%d selected=%d rev=%d", len(a.items), len(a.search.hits), a.selected, a.loaded.revision)
	}

	// Next wake-up reloads transparently via reloadIfStale.
	a.reloadIfStale()
	if len(a.items) != 1 || a.items[0].Text != "idle-unload-item" {
		t.Fatalf("expected item reloaded after idle unload, got %+v", a.items)
	}
}

func TestReleaseHiddenMemoryPreservesWarmCaches(t *testing.T) {
	a := newClipApp(nil, nil)
	for i := 0; i < warmThumbCacheLimit+2; i++ {
		a.thumbs.put(fmt.Sprintf("t%d", i), &ui.Bitmap{})
	}
	a.appIcons.put("i1", &ui.Bitmap{})
	a.richCache.spans = map[int64][]ui.Span{1: {{Text: "span"}}}
	a.widePreview.hydratedID = 42
	a.widePreview.hydratedItem = store.ClipItem{ID: 42, Text: "large hydrated payload"}
	a.widePreview.selectedItemID = 42
	a.widePreview.selectedText = "selected"

	// Immediate hide release drops hydrated wide-preview payload while keeping warm caches intact.
	a.releaseHiddenMemory()
	if a.thumbs.len() != warmThumbCacheLimit {
		t.Fatalf("expected %d warm thumbnails preserved on hide, got %d", warmThumbCacheLimit, a.thumbs.len())
	}
	if a.appIcons.len() != 1 || len(a.richCache.spans) != 1 {
		t.Fatalf("expected icons and richCache.spans preserved on hide, got icons=%d spans=%d", a.appIcons.len(), len(a.richCache.spans))
	}
	if a.widePreview.hydratedID != 0 || a.widePreview.hydratedItem.Text != "" || a.widePreview.selectedItemID != 0 || a.widePreview.selectedText != "" {
		t.Fatalf("expected widePreview hydrated item and selection cleared on hide, got id=%d text=%q selID=%d sel=%q",
			a.widePreview.hydratedID, a.widePreview.hydratedItem.Text, a.widePreview.selectedItemID, a.widePreview.selectedText)
	}

	// Clearing warm caches (invoked only if total working set remains >128 MB after FreeOSMemory) evicts them.
	a.clearHiddenWarmCaches()
	if a.thumbs.len() != 0 || a.appIcons.len() != 0 || len(a.richCache.spans) != 0 {
		t.Fatalf("expected warm caches cleared, got thumbs=%d icons=%d spans=%d", a.thumbs.len(), a.appIcons.len(), len(a.richCache.spans))
	}
}

func TestHiddenPanelSettlesListAndFirstFrameWithoutJump(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for i := 0; i < 15; i++ {
		if _, err := st.SaveText(
			fmt.Sprintf("entry-%02d clipboard item", i),
			store.SaveOptions{Deduplicate: false},
		); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}

	a := newClipApp(st, nil)
	a.settings.PinSearchBox = false
	a.settings.MoveToTopOnPaste = true
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	// Scroll down so controls collapse and scroll Y leaves the top.
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 300)
	tt.Advance(250 * time.Millisecond)
	if !a.scrollUI.controlsCollapsed || a.listUI.scroll.Y <= hideScrollOffset || a.scrollUI.atTop {
		t.Fatalf("expected scrolled away with controls collapsed, collapsed=%v scrollY=%v atTop=%v", a.scrollUI.controlsCollapsed, a.listUI.scroll.Y, a.scrollUI.atTop)
	}

	// Switch to text tab, then paste an entry from down the list and hide the panel.
	a.filterIdx = 1
	a.onTabChanged()
	tt.Frame()
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 300)
	tt.Advance(250 * time.Millisecond)

	target := a.items[len(a.items)-2]
	time.Sleep(5 * time.Millisecond)
	tt.Move(1, 1)
	tt.Advance(300 * time.Millisecond)
	a.pasteItem(target, false)
	a.hidePanel()

	// Before any new UI frame renders, list order, active tab, and scroll state must already be settled.
	if len(a.items) == 0 || a.items[0].ID != target.ID {
		t.Fatalf("expected pasted item %d settled at top while hidden, got %+v", target.ID, a.items[0])
	}
	if a.filterIdx != 0 || a.listUI.scroll.Y != 0 || !a.scrollUI.atTop || !a.scrollUI.controlsCollapsed || a.selected != -1 {
		t.Fatalf("expected hidden state reset to top/all tab with controls collapsed, filter=%d scrollY=%v atTop=%v collapsed=%v selected=%d",
			a.filterIdx, a.listUI.scroll.Y, a.scrollUI.atTop, a.scrollUI.controlsCollapsed, a.selected)
	}

	// Simulate another clipboard item arriving while the panel remains hidden.
	time.Sleep(5 * time.Millisecond)
	bgItem, err := st.SaveText("background-copied-while-hidden", store.SaveOptions{Deduplicate: false})
	if err != nil {
		t.Fatal(err)
	}
	a.settleHiddenState()
	if len(a.items) == 0 || a.items[0].ID != bgItem.ID || a.items[1].ID != target.ID {
		t.Fatalf("expected background item %d above pasted item %d while hidden, got [%d, %d]",
			bgItem.ID, target.ID, a.items[0].ID, a.items[1].ID)
	}

	// First frame on reopen must already be in its final settled state with no pending animations or position jumps.
	tt.Frame()
	if a.listUI.scroll.Y != 0 || !a.scrollUI.atTop || !a.scrollUI.controlsCollapsed || a.scrollUI.snapNextFrame || a.scrollUI.listResetPending {
		t.Fatalf("expected first frame settled at top with controls collapsed, scrollY=%v atTop=%v collapsed=%v snap=%v reset=%v",
			a.listUI.scroll.Y, a.scrollUI.atTop, a.scrollUI.controlsCollapsed, a.scrollUI.snapNextFrame, a.scrollUI.listResetPending)
	}
	if tt.FramePending() {
		t.Fatalf("expected zero pending animations on first frame after reopen")
	}
	bgFirstRect, ok := tt.Find(bgItem.Text)
	if !ok {
		t.Fatalf("expected background item visible on first frame, texts=%q", tt.Texts())
	}
	targetFirstRect, ok := tt.Find(target.Text)
	if !ok {
		t.Fatalf("expected pasted item visible on first frame, texts=%q", tt.Texts())
	}

	tt.Advance(300 * time.Millisecond)
	bgSettledRect, ok := tt.Find(bgItem.Text)
	if !ok {
		t.Fatalf("expected background item still visible after advancing time")
	}
	targetSettledRect, ok := tt.Find(target.Text)
	if !ok {
		t.Fatalf("expected pasted item still visible after advancing time")
	}
	if bgFirstRect != bgSettledRect || targetFirstRect != targetSettledRect {
		t.Fatalf("expected zero visible jump after reopen: bg %+v -> %+v, target %+v -> %+v",
			bgFirstRect, bgSettledRect, targetFirstRect, targetSettledRect)
	}
}

