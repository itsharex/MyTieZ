package store

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func makeTestPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStoreLifecycle(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	txt1, err := st.UpsertText("hello world")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)

	pngBytes := makeTestPNG(t, color.RGBA{R: 255, A: 255})
	imgItem, err := st.UpsertImage(pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(imgItem.ImagePath); err != nil {
		t.Fatalf("expected image file at %s: %v", imgItem.ImagePath, err)
	}
	time.Sleep(5 * time.Millisecond)

	fileItem, err := st.UpsertFiles([]string{filepath.Join("C:\\", "tmp", "demo.txt")})
	if err != nil {
		t.Fatal(err)
	}

	// 去重并顶置
	time.Sleep(5 * time.Millisecond)
	txt1Again, err := st.UpsertText("hello world")
	if err != nil {
		t.Fatal(err)
	}
	if txt1Again.ID != txt1.ID {
		t.Fatalf("expected dedup ID %d, got %d", txt1.ID, txt1Again.ID)
	}

	all, err := st.List("", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].ID != txt1.ID {
		t.Fatalf("expected 3 items with deduped text first, got %+v", all)
	}

	// 置顶图片后应排在最前
	pinned, err := st.TogglePin(imgItem.ID)
	if err != nil || !pinned {
		t.Fatalf("expected pinned=true, got %v, err=%v", pinned, err)
	}
	all, err = st.List("", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if all[0].ID != imgItem.ID {
		t.Fatalf("expected pinned image first, got %+v", all[0])
	}

	// 按分类和关键词查询
	filesOnly, err := st.List("demo", KindFile, 50)
	if err != nil || len(filesOnly) != 1 || filesOnly[0].ID != fileItem.ID {
		t.Fatalf("expected 1 file item, got %+v, err=%v", filesOnly, err)
	}

	// 清空未置顶：只剩置顶的 imgItem
	if err := st.ClearUnpinned(); err != nil {
		t.Fatal(err)
	}
	remaining, err := st.List("", "", 50)
	if err != nil || len(remaining) != 1 || remaining[0].ID != imgItem.ID {
		t.Fatalf("expected only pinned image left, got %+v, err=%v", remaining, err)
	}

	// 删除最后一条图片记录应清理缓存图片文件
	if err := st.Delete(imgItem.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(imgItem.ImagePath); !os.IsNotExist(err) {
		t.Fatalf("expected orphan image file removed, err=%v", err)
	}
}

func TestStoreSettingsAndLimits(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Deduplicate || cfg.MaxHistory != 500 || cfg.Hotkey != "Alt+V" || cfg.NoFocusMode || !cfg.FollowMouse || cfg.FollowMouseAnchor != "top_left" {
		t.Fatalf("unexpected default settings: %+v", cfg)
	}

	for _, anchor := range []string{"top_left", "side_center", "vertical_center"} {
		cfg.FollowMouseAnchor = anchor
		if err := st.SaveSettings(cfg); err != nil {
			t.Fatal(err)
		}
		loadedAnchor, err := st.LoadSettings()
		if err != nil || loadedAnchor.FollowMouseAnchor != anchor {
			t.Fatalf("expected FollowMouseAnchor=%q, got %q err=%v", anchor, loadedAnchor.FollowMouseAnchor, err)
		}
	}
	cfg.FollowMouseAnchor = "invalid_anchor"
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	if fallbackAnchor, err := st.LoadSettings(); err != nil || fallbackAnchor.FollowMouseAnchor != "top_left" {
		t.Fatalf("expected invalid FollowMouseAnchor fallback to top_left, got %q err=%v", fallbackAnchor.FollowMouseAnchor, err)
	}
	cfg.FollowMouseAnchor = "top_left"

	if cfg.PreviewFade {
		t.Fatalf("expected PreviewFade disabled by default")
	}
	cfg.Deduplicate = false
	cfg.CompactMode = true
	cfg.PreviewFade = true
	cfg.NoFocusMode = true
	cfg.ColorMode = "dark"
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Deduplicate || !loaded.CompactMode || !loaded.PreviewFade || !loaded.NoFocusMode || loaded.ColorMode != "dark" {
		t.Fatalf("unexpected loaded settings: %+v", loaded)
	}

	// 关闭去重时允许同内容重复入库
	if _, err := st.SaveText("dup", SaveOptions{Deduplicate: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveText("dup", SaveOptions{Deduplicate: false}); err != nil {
		t.Fatal(err)
	}
	items, err := st.List("", "", 50)
	if err != nil || len(items) != 2 {
		t.Fatalf("expected 2 items without dedup, got %d, err=%v", len(items), err)
	}

	// 置顶 1 条，并测试 MaxHistory=1 只保留 1 条未置顶 + 所有置顶
	if _, err := st.TogglePin(items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveText("third", SaveOptions{Deduplicate: true, MaxHistory: 1}); err != nil {
		t.Fatal(err)
	}
	items, err = st.List("", "", 50)
	if err != nil || len(items) != 2 {
		t.Fatalf("expected 1 pinned + 1 unpinned (2 total), got %d (%+v), err=%v", len(items), items, err)
	}

	// 清空全部应连置顶一起删除
	if err := st.ClearAll(); err != nil {
		t.Fatal(err)
	}
	items, err = st.List("", "", 50)
	if err != nil || len(items) != 0 {
		t.Fatalf("expected 0 items after ClearAll, got %d, err=%v", len(items), err)
	}
}

func TestWindowSizeSettingsFallback(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := DefaultSettings()
	cfg.WindowWidth = 512
	cfg.WindowHeight = 720
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.WindowWidth != 512 || loaded.WindowHeight != 720 {
		t.Fatalf("expected persisted window size 512x720, got %dx%d", loaded.WindowWidth, loaded.WindowHeight)
	}

	// 低于最小尺寸时自动回退默认尺寸
	cfg.WindowWidth = 100
	cfg.WindowHeight = 100
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err = st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	defW, defH := defaultWindowSizeForOS(runtime.GOOS)
	if loaded.WindowWidth != defW || loaded.WindowHeight != defH {
		t.Fatalf("expected fallback window size %dx%d, got %dx%d", defW, defH, loaded.WindowWidth, loaded.WindowHeight)
	}
	if w, h := defaultWindowSizeForOS("darwin"); w != 352 || h != 400 {
		t.Fatalf("expected darwin default window size 352x400, got %dx%d", w, h)
	}
	if w, h := defaultWindowSizeForOS("windows"); w != 400 || h != 480 {
		t.Fatalf("expected windows default window size 400x480, got %dx%d", w, h)
	}

	cfg.WindowWidth = 360
	cfg.WindowHeight = 500
	cfg.UIScale = 0.85
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err = st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UIScale != 0.85 {
		t.Fatalf("expected UIScale 0.85, got %v", loaded.UIScale)
	}

	cfg.UIScale = 2.5
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err = st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UIScale != 1.30 {
		t.Fatalf("expected clamped UIScale 1.30, got %v", loaded.UIScale)
	}
}

func TestSaveRichTextHTML(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	plain, err := st.SaveText("Hello", SaveOptions{Deduplicate: true})
	if err != nil {
		t.Fatal(err)
	}
	rich, err := st.SaveText("Hello", SaveOptions{
		Deduplicate: true,
		HTML:        "<b>Hello</b>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rich.ID == plain.ID || rich.Kind != KindRichText || rich.HTML != "<b>Hello</b>" {
		t.Fatalf("expected separate rich_text item with HTML preserved, got id=%d (plain=%d), kind=%q, html=%q", rich.ID, plain.ID, rich.Kind, rich.HTML)
	}

	items, err := st.List("", KindRichText, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 rich_text item, got %d, err=%v", len(items), err)
	}
	if items[0].HTML != "<b>Hello</b>" || items[0].Preview != "Hello" {
		t.Fatalf("unexpected rich item fields: html=%q preview=%q", items[0].HTML, items[0].Preview)
	}
}

func TestTagsCRUDAndFilter(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a, err := st.UpsertText("alpha snippet")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.UpsertText("beta snippet")
	if err != nil {
		t.Fatal(err)
	}

	tags, err := st.UpdateTags(a.ID, []string{" 工作 ", "代码", "工作", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 || tags[0] != "工作" || tags[1] != "代码" {
		t.Fatalf("unexpected normalized tags: %#v", tags)
	}
	if _, err := st.UpdateTags(b.ID, []string{"工作"}); err != nil {
		t.Fatal(err)
	}

	allTags, err := st.ListAllTags()
	if err != nil {
		t.Fatal(err)
	}
	if len(allTags) != 2 || allTags[0] != "工作" || allTags[1] != "代码" {
		t.Fatalf("expected allTags ordered by frequency [工作 代码], got %#v", allTags)
	}

	got, err := st.List("#代码", "", 10)
	if err != nil || len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("expected #代码 filter to return item a only, got %+v err=%v", got, err)
	}
	got, err = st.List("#工作 beta", "", 10)
	if err != nil || len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("expected #工作 beta filter to return item b only, got %+v err=%v", got, err)
	}
}

func TestDetectTextKind(t *testing.T) {
	cases := []struct {
		text string
		want ClipKind
	}{
		{"https://github.com/egoist/mygo", KindURL},
		{"www.example.com/docs", KindURL},
		{"func main() {\n\treturn 1;\n}", KindCode},
		{`{"name": "mytiez", "version": 1}`, KindCode},
		{"<div>hello</div>", KindCode},
		{"今天下午三点开会讨论需求", KindText},
		{"访问 https://example.com 查看详情", KindText},
	}
	for _, tc := range cases {
		if got := DetectTextKind(tc.text); got != tc.want {
			t.Errorf("DetectTextKind(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}

	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	u, err := st.UpsertText("https://example.org")
	if err != nil || u.Kind != KindURL {
		t.Fatalf("expected KindURL, got %+v err=%v", u, err)
	}
	c, err := st.UpsertText("package main\nimport \"fmt\"\nfunc main() {}")
	if err != nil || c.Kind != KindCode {
		t.Fatalf("expected KindCode, got %+v err=%v", c, err)
	}
}

func TestListSummariesAndGetByID(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	longText := string(bytes.Repeat([]byte("a"), 2048))
	if _, err := st.UpsertText(longText); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("short"); err != nil {
		t.Fatal(err)
	}

	summaries, err := st.ListSummaries("", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 2 {
		t.Fatalf("expected 2 summaries, got %d", len(summaries))
	}
	if summaries[0].Text != "short" {
		t.Fatalf("expected short text kept in summary, got %q", summaries[0].Text)
	}
	if summaries[1].Text != "" || summaries[1].Preview == "" {
		t.Fatalf("expected large text omitted in summary with preview kept, got text=%d preview=%d", len(summaries[1].Text), len(summaries[1].Preview))
	}

	full, err := st.GetByID(summaries[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.Text != longText {
		t.Fatalf("expected full text length %d, got %d", len(longText), len(full.Text))
	}
}

func TestPinyinSearch(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for _, txt := range []string{"微信聊天记录", "重庆火锅", "Go语言入门", "plain english"} {
		if _, err := st.UpsertText(txt); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		query string
		want  string
	}{
		{"weixin", "微信聊天记录"},
		{"wx", "微信聊天记录"},
		{"weix", "微信聊天记录"},
		{"chongqing", "重庆火锅"},
		{"cq", "重庆火锅"},
		{"goyy", "Go语言入门"},
		{"goyuyan", "Go语言入门"},
		{"english", "plain english"},
	}
	for _, tc := range cases {
		items, err := st.ListSummaries(tc.query, "", 10)
		if err != nil {
			t.Fatalf("query %q failed: %v", tc.query, err)
		}
		if len(items) == 0 || items[0].Text != tc.want {
			t.Fatalf("query %q: expected %q, got %+v", tc.query, tc.want, items)
		}
	}
}

func TestPrivacyDetectionAndMasking(t *testing.T) {
	kinds := DefaultPrivacyKinds()
	if !ContainsSensitiveInfo("13800138000", kinds, "") {
		t.Fatal("expected phone detected")
	}
	if !ContainsSensitiveInfo("11010519900307123X", kinds, "") {
		t.Fatal("expected idcard detected")
	}
	if !ContainsSensitiveInfo("alice@example.com", kinds, "") {
		t.Fatal("expected email detected")
	}
	if !ContainsSensitiveInfo("sk-1234567890abcdefghijklmnop", kinds, "") {
		t.Fatal("expected secret detected")
	}
	if ContainsSensitiveInfo("https://example.com", kinds, "") {
		t.Fatal("url should not be detected unless enabled")
	}
	if !ContainsSensitiveInfo("https://example.com", []string{"url"}, "") {
		t.Fatal("expected url detected when enabled")
	}
	if !ContainsSensitiveInfo("Abc123!@#", []string{"password"}, "") {
		t.Fatal("expected strong password detected")
	}
	if !ContainsSensitiveInfo("CUSTOM-998877", nil, "^CUSTOM-\\d+$") {
		t.Fatal("expected custom regex detected")
	}
	if ContainsSensitiveInfo("data:image/png;base64,13800138000", AllPrivacyKinds, "") {
		t.Fatal("data URL should be ignored")
	}

	if !HasSensitiveTag([]string{"密码"}) || !HasSensitiveTag([]string{"Sensitive"}) {
		t.Fatal("expected HasSensitiveTag true for sensitive/密码")
	}

	if got := MaskSensitiveText("13800138000", 3, 4, false); got != "138••••••8000" {
		t.Fatalf("unexpected masked phone: %q", got)
	}
	if got := MaskSensitiveText("alice@example.com", 2, 2, false); got != "al••••••@example.com" {
		t.Fatalf("unexpected masked email keep domain: %q", got)
	}
	if got := MaskSensitiveText("alice@example.com", 2, 2, true); got != "al••••••@•••.com" {
		t.Fatalf("unexpected masked email mask domain: %q", got)
	}
	if got := MaskSensitiveText("Ab1!", 3, 3, false); got != "••••••••" {
		t.Fatalf("expected short secret fully masked, got %q", got)
	}

	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	it, err := st.SaveText("13800138000", SaveOptions{Deduplicate: true, Tags: []string{SensitiveTag}})
	if err != nil {
		t.Fatal(err)
	}
	if !HasSensitiveTag(it.Tags) {
		t.Fatalf("expected saved item tagged sensitive, got %+v", it.Tags)
	}
}

func TestListSummariesRichTextAndLargePinyin(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	richHTML := `<b>重点</b>内容`
	if _, err := st.SaveText("重点内容", SaveOptions{HTML: richHTML}); err != nil {
		t.Fatal(err)
	}
	summaries, err := st.ListSummaries("", KindRichText, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 || summaries[0].HTML != richHTML {
		t.Fatalf("expected rich_text summary HTML %q, got %+v", richHTML, summaries)
	}

	largeText := strings.Repeat("a", 1100) + " 微信支付"
	if _, err := st.SaveText(largeText, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	hits, err := st.ListSummaries("wxzf", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Kind != KindText {
		t.Fatalf("expected pinyin search to match large text, got %+v", hits)
	}
	if hits[0].Text != "" {
		t.Fatalf("expected large text cleared in summary result, got len=%d", len(hits[0].Text))
	}
}

func TestConcurrentSaveDeduplicate(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const workers = 24
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := st.SaveText("快速Ctrl+C内容", SaveOptions{
				Deduplicate: true,
				HTML:        "<b>快速Ctrl+C内容</b>",
				SourceApp:   "zen.exe",
			}); err != nil {
				errs <- err
			}
		}()
	}
	pngData := makeTestPNG(t, color.RGBA{R: 12, G: 34, B: 56, A: 255})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := st.SaveImage(pngData, SaveOptions{
				Deduplicate: true,
				SourceApp:   "zen.exe",
			}); err != nil {
				errs <- err
			}
		}()
	}

	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	items, err := st.List("", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected exactly 2 deduplicated items (1 rich_text + 1 image), got %d: %+v", len(items), items)
	}
}

func TestSensitiveEncryptionLifecycle(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI encryption is Windows-only")
	}
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	secretText := "sk-live-secret-99887766"
	secretHTML := "<code>sk-live-secret-99887766</code>"
	it, err := st.SaveText(secretText, SaveOptions{
		Deduplicate: true,
		HTML:        secretHTML,
		Tags:        []string{SensitiveTag},
	})
	if err != nil {
		t.Fatal(err)
	}
	if it.Text != secretText || it.HTML != secretHTML {
		t.Fatalf("expected returned item decrypted, got text=%q html=%q", it.Text, it.HTML)
	}

	var rawText, rawHTML, rawPreview string
	if err := st.db.QueryRow(`SELECT text_content, html_content, preview FROM clip_items WHERE id = ?`, it.ID).Scan(&rawText, &rawHTML, &rawPreview); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rawText, EncryptPrefix) || !strings.HasPrefix(rawHTML, EncryptPrefix) || !strings.HasPrefix(rawPreview, EncryptPrefix) {
		t.Fatalf("expected raw DB fields encrypted with %q, got text=%q html=%q preview=%q", EncryptPrefix, rawText, rawHTML, rawPreview)
	}
	if strings.Contains(rawText, secretText) || strings.Contains(rawPreview, secretText) {
		t.Fatal("raw DB fields must not contain plaintext")
	}

	got, err := st.GetByID(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != secretText || got.HTML != secretHTML || got.Preview != secretText {
		t.Fatalf("expected GetByID decrypted, got %+v", got)
	}

	// Plain keyword & ASCII search should both match encrypted sensitive items.
	hits, err := st.ListSummaries("998877", "", 20)
	if err != nil || len(hits) != 1 || hits[0].ID != it.ID {
		t.Fatalf("expected ASCII search to hit encrypted item, hits=%+v err=%v", hits, err)
	}
	hitsCN, err := st.ListSummaries("sk-live", "", 20)
	if err != nil || len(hitsCN) != 1 || hitsCN[0].ID != it.ID {
		t.Fatalf("expected keyword search to hit encrypted item, hits=%+v err=%v", hitsCN, err)
	}

	// Removing sensitive tag should decrypt fields in DB.
	if _, err := st.UpdateTags(it.ID, []string{"work"}); err != nil {
		t.Fatal(err)
	}
	if err := st.db.QueryRow(`SELECT text_content, html_content, preview FROM clip_items WHERE id = ?`, it.ID).Scan(&rawText, &rawHTML, &rawPreview); err != nil {
		t.Fatal(err)
	}
	if rawText != secretText || rawHTML != secretHTML || rawPreview != secretText {
		t.Fatalf("expected plaintext after removing sensitive tag, got text=%q html=%q preview=%q", rawText, rawHTML, rawPreview)
	}

	// Adding sensitive tag back should re-encrypt fields in DB.
	if _, err := st.UpdateTags(it.ID, []string{"work", SensitiveTag}); err != nil {
		t.Fatal(err)
	}
	if err := st.db.QueryRow(`SELECT text_content, html_content, preview FROM clip_items WHERE id = ?`, it.ID).Scan(&rawText, &rawHTML, &rawPreview); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rawText, EncryptPrefix) || !strings.HasPrefix(rawHTML, EncryptPrefix) || !strings.HasPrefix(rawPreview, EncryptPrefix) {
		t.Fatalf("expected re-encrypted fields after adding sensitive tag, got text=%q", rawText)
	}

	// Updating non-sensitive tags on an already-sensitive row should not rewrite encrypted columns.
	prevRawText, prevRawHTML, prevRawPreview := rawText, rawHTML, rawPreview
	if _, err := st.UpdateTags(it.ID, []string{"work", "pinned-note", SensitiveTag}); err != nil {
		t.Fatal(err)
	}
	if err := st.db.QueryRow(`SELECT text_content, html_content, preview FROM clip_items WHERE id = ?`, it.ID).Scan(&rawText, &rawHTML, &rawPreview); err != nil {
		t.Fatal(err)
	}
	if rawText != prevRawText || rawHTML != prevRawHTML || rawPreview != prevRawPreview {
		t.Fatal("expected already-encrypted columns to stay untouched when updating non-sensitive tags")
	}
}

func TestUpdateTagsNonSensitiveFastPathAndMissingID(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	largeText := strings.Repeat("hello-world-", 1024)
	largeHTML := "<p>" + strings.Repeat("rich-content-", 1024) + "</p>"
	it, err := st.SaveText(largeText, SaveOptions{HTML: largeHTML, Tags: []string{"alpha"}})
	if err != nil {
		t.Fatal(err)
	}

	tags, err := st.UpdateTags(it.ID, []string{"alpha", "beta"})
	if err != nil {
		t.Fatalf("UpdateTags normal item: %v", err)
	}
	if !slices.Equal(tags, []string{"alpha", "beta"}) {
		t.Fatalf("unexpected tags: %v", tags)
	}

	got, err := st.GetByID(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != largeText || got.HTML != largeHTML || !slices.Equal(got.Tags, []string{"alpha", "beta"}) {
		t.Fatalf("expected content preserved and tags updated, got tags=%v len(text)=%d len(html)=%d", got.Tags, len(got.Text), len(got.HTML))
	}

	if _, err := st.UpdateTags(999999, []string{"missing"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows for missing ID, got %v", err)
	}
}

func TestStoreSearchTagExactAndBeyond1000(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Verify UpdateTags on missing ID returns sql.ErrNoRows.
	if _, err := st.UpdateTags(999999, []string{"work"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows for missing ID, got %v", err)
	}

	// Verify SQL wildcard chars in tags are matched literally via json_each.
	it1, err := st.SaveText("tag literal item", SaveOptions{Tags: []string{"work_1", "100%"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveText("tag similar item", SaveOptions{Tags: []string{"workA1", "1000"}}); err != nil {
		t.Fatal(err)
	}
	hits, err := st.ListSummaries("#work_1", "", 10)
	if err != nil || len(hits) != 1 || hits[0].ID != it1.ID {
		t.Fatalf("expected exact #work_1 tag match, got %+v err=%v", hits, err)
	}
	hitsPct, err := st.ListSummaries("#100%", "", 10)
	if err != nil || len(hitsPct) != 1 || hitsPct[0].ID != it1.ID {
		t.Fatalf("expected exact #100%% tag match, got %+v err=%v", hitsPct, err)
	}

	// Insert > 1000 newer items and ensure oldest item remains searchable.
	target, err := st.SaveText("古老的微信账单记录", SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli() + 10000
	for i := 0; i < 1050; i++ {
		txt := fmt.Sprintf("filler entry %d", i)
		if _, err := tx.Exec(`
INSERT INTO clip_items (kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, byte_size, pinned, tags_json, created_at, updated_at)
VALUES ('text', ?, ?, '', '', '[]', ?, 'test', '', 16, 0, '[]', ?, ?)
`, hashBytes([]byte(txt)), txt, txt, now+int64(i), now+int64(i)); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	pyHits, err := st.ListSummaries("wxzd", "", 20)
	if err != nil || len(pyHits) != 1 || pyHits[0].ID != target.ID {
		t.Fatalf("expected pinyin search to find item beyond 1000 rows, got %+v err=%v", pyHits, err)
	}
}

func TestDPAPICorruptPayloadErrors(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI encryption is Windows-only")
	}
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	it, err := st.SaveText("corrupt-check", SaveOptions{Tags: []string{SensitiveTag}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE clip_items SET text_content = 'dpapi:!!!invalid-base64!!!' WHERE id = ?`, it.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetByID(it.ID); err == nil {
		t.Fatal("expected GetByID to return error on corrupted DPAPI payload")
	}
	if _, err := st.UpdateTags(it.ID, []string{"plain"}); err == nil {
		t.Fatal("expected UpdateTags to return error when decrypting corrupted DPAPI payload")
	}
}

func TestPinyinPolyphoneMemoAndInvalidRegexLines(t *testing.T) {
	// Polyphonic dense string with long mismatched ASCII query should return rapidly.
	text := strings.Repeat("长乐朝阳重行", 80)
	query := strings.Repeat("czx", 18) + "zzz"
	if matchPinyin(text, query) {
		t.Fatal("expected mismatched polyphonic query to return false")
	}

	invalid := InvalidCustomRuleLines("^valid-\\d+$\n# comment\n[unclosed\n\n(?invalid)")
	if len(invalid) != 2 || invalid[0] != 3 || invalid[1] != 5 {
		t.Fatalf("expected invalid line numbers [3, 5], got %v", invalid)
	}
}


func TestReorderPinnedPersistence(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a, _ := st.SaveText("pin-a", SaveOptions{})
	b, _ := st.SaveText("pin-b", SaveOptions{})
	c, _ := st.SaveText("pin-c", SaveOptions{})
	unpinned, _ := st.SaveText("unpinned", SaveOptions{})

	// Pinning a, b, c places the most recently pinned item first: [c, b, a].
	for _, id := range []int64{a.ID, b.ID, c.ID} {
		if pinned, err := st.TogglePin(id); err != nil || !pinned {
			t.Fatalf("pin %d: pinned=%v err=%v", id, pinned, err)
		}
	}

	// Reorder full pinned list to [a, c, b].
	if err := st.ReorderPinned([]int64{a.ID, c.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	got, err := st.ListSummaries("", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].ID != a.ID || got[1].ID != c.ID || got[2].ID != b.ID || got[3].ID != unpinned.ID {
		t.Fatalf("unexpected order after full reorder: got=[%d,%d,%d,%d], want=[%d,%d,%d,%d]",
			got[0].ID, got[1].ID, got[2].ID, got[3].ID, a.ID, c.ID, b.ID, unpinned.ID)
	}

	// Subset reorder (e.g. under a filter showing only [a, b]) swaps their slots while keeping c in place -> [b, c, a].
	if err := st.ReorderPinned([]int64{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	got, err = st.ListSummaries("", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ID != b.ID || got[1].ID != c.ID || got[2].ID != a.ID {
		t.Fatalf("unexpected order after subset reorder: got=[%d,%d,%d], want=[%d,%d,%d]",
			got[0].ID, got[1].ID, got[2].ID, b.ID, c.ID, a.ID)
	}
}

func TestMakeTextPreviewPreservesLineBreaks(t *testing.T) {
	if got := makeTextPreview("line 1\n\nline 2\r\nline 3"); got != "line 1\nline 2\nline 3" {
		t.Fatalf("makeTextPreview = %q, want %q", got, "line 1\nline 2\nline 3")
	}
	if got := makeTextPreview("l1\nl2\nl3\nl4\nl5\nl6"); got != "l1\nl2\nl3\nl4\nl5" {
		t.Fatalf("makeTextPreview line cap = %q, want 5 lines", got)
	}
	if got := makeTextPreview("  \n  first  \n  second  "); got != "first\n  second" {
		t.Fatalf("makeTextPreview trim = %q, want %q", got, "first\n  second")
	}
	exact220 := strings.Repeat("你", 220)
	if got := makeTextPreview(exact220); got != exact220 {
		t.Fatalf("makeTextPreview exact 220 runes should not truncate")
	}
	if got := makeTextPreview(exact220 + "多"); got != exact220+"…" {
		t.Fatalf("makeTextPreview 221 runes = %q, want truncated with ellipsis", got)
	}
}

func TestResolveDefaultDataDirPortable(t *testing.T) {
	fallbackDir := filepath.Join(t.TempDir(), "localappdata", "MyTieZ")
	fallback := func() (string, error) { return fallbackDir, nil }

	// Normal mode without marker or --portable uses fallback.
	normalRoot := t.TempDir()
	normalExe := filepath.Join(normalRoot, "MyTieZ.exe")
	got, err := resolveDefaultDataDir(normalExe, nil, fallback)
	if err != nil {
		t.Fatal(err)
	}
	if got != fallbackDir {
		t.Fatalf("normal mode = %q, want %q", got, fallbackDir)
	}

	// Adjacent data directory triggers portable mode.
	dataRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(dataRoot, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = resolveDefaultDataDir(filepath.Join(dataRoot, "MyTieZ.exe"), nil, fallback)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dataRoot, "data"); got != want {
		t.Fatalf("adjacent data dir = %q, want %q", got, want)
	}

	// Marker files (portable / .portable) trigger portable mode.
	for _, marker := range []string{"portable", ".portable"} {
		markerRoot := t.TempDir()
		if err := os.WriteFile(filepath.Join(markerRoot, marker), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err = resolveDefaultDataDir(filepath.Join(markerRoot, "MyTieZ.exe"), nil, fallback)
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(markerRoot, "data"); got != want {
			t.Fatalf("marker %q = %q, want %q", marker, got, want)
		}
	}

	// Directory named "portable" should not be treated as a marker file.
	dirMarkerRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirMarkerRoot, "portable"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = resolveDefaultDataDir(filepath.Join(dirMarkerRoot, "MyTieZ.exe"), nil, fallback)
	if err != nil {
		t.Fatal(err)
	}
	if got != fallbackDir {
		t.Fatalf("portable directory = %q, want fallback %q", got, fallbackDir)
	}

	// --portable CLI flag triggers portable mode even without markers.
	got, err = resolveDefaultDataDir(normalExe, []string{"--portable"}, fallback)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(normalRoot, "data"); got != want {
		t.Fatalf("--portable flag = %q, want %q", got, want)
	}
}

func TestStoreUpdateText(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	it, err := st.SaveText("initial plain text", SaveOptions{Tags: []string{"work"}})
	if err != nil {
		t.Fatal(err)
	}
	rev0 := st.Revision()
	tagRev0 := st.TagRevision()

	// Update to sensitive code text: recomputes kind, hash, preview, byte_size, and adds sensitive tag + encryption.
	secretCode := "const token = \"sk-live-1234567890abcdef123456\";"
	opts := UpdateTextOptions{
		PrivacyProtection: true,
		PrivacyKinds:      DefaultPrivacyKinds(),
	}
	updated, err := st.UpdateText(it.ID, secretCode, opts)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Kind != KindCode || updated.Hash != TextContentHash(secretCode, "") || updated.ByteSize != int64(len(secretCode)) {
		t.Fatalf("unexpected updated metadata: %+v", updated)
	}
	if !HasSensitiveTag(updated.Tags) || !slices.Contains(updated.Tags, "work") {
		t.Fatalf("expected sensitive + work tags, got %v", updated.Tags)
	}
	if st.Revision() == rev0 || st.TagRevision() == tagRev0 {
		t.Fatalf("expected revision and tagRevision bumped")
	}
	if runtime.GOOS == "windows" {
		var rawText string
		if err := st.db.QueryRow(`SELECT text_content FROM clip_items WHERE id = ?`, it.ID).Scan(&rawText); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(rawText, EncryptPrefix) {
			t.Fatalf("expected sensitive updated text encrypted in DB, got %q", rawText)
		}
	}

	// Update back to non-sensitive URL: removes auto sensitive tag, keeps user tag, decrypts DB storage.
	urlText := "https://example.com/clean-doc"
	updated2, err := st.UpdateText(it.ID, urlText, opts)
	if err != nil {
		t.Fatal(err)
	}
	if updated2.Kind != KindURL || updated2.Hash != TextContentHash(urlText, "") || HasSensitiveTag(updated2.Tags) || !slices.Contains(updated2.Tags, "work") {
		t.Fatalf("unexpected non-sensitive updated item: %+v", updated2)
	}
	var rawText string
	if err := st.db.QueryRow(`SELECT text_content FROM clip_items WHERE id = ?`, it.ID).Scan(&rawText); err != nil {
		t.Fatal(err)
	}
	if rawText != urlText {
		t.Fatalf("expected plaintext stored after removing sensitive content, got %q", rawText)
	}

	// Reject empty text and non-text kinds (files / rich text).
	if _, err := st.UpdateText(it.ID, "   \n", opts); err == nil {
		t.Fatalf("expected error on whitespace-only text")
	}
	rich, err := st.SaveText("rich", SaveOptions{HTML: "<p><b>rich</b></p>"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateText(rich.ID, "edited", opts); err == nil {
		t.Fatalf("expected error editing rich_text item")
	}
	fileIt, err := st.UpsertFiles([]string{filepath.Join(t.TempDir(), "a.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateText(fileIt.ID, "edited", opts); err == nil {
		t.Fatalf("expected error editing file item")
	}
}

func TestThemeSettingNormalizationAndPersistence(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	def, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if def.Theme != "default" {
		t.Fatalf("expected default theme %q, got %q", "default", def.Theme)
	}

	cases := []struct {
		raw  string
		want string
	}{
		{"default", "default"},
		{"  MICA ", "mica"},
		{"acrylic", "acrylic"},
		{"  SAKURA ", "sakura"},
		{"aurora", "aurora"},
		{"cyberpunk", "cyberpunk"},
		{"gold", "gold"},
		{"mono", "mono"},
		{"matcha", "matcha"},
		{"terminal", "terminal"},
		{"walnut", "default"},
		{"mochi", "default"},
		{"", "default"},
		{"unknown-theme", "default"},
	}
	for _, tc := range cases {
		if got := NormalizeThemeID(tc.raw); got != tc.want {
			t.Fatalf("NormalizeThemeID(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	for _, id := range []string{"mica", "acrylic", "sakura"} {
		cfg := def
		cfg.Theme = id
		if err := st.SaveSettings(cfg); err != nil {
			t.Fatal(err)
		}
		loaded, err := st.LoadSettings()
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Theme != id {
			t.Fatalf("expected persisted theme %q, got %q", id, loaded.Theme)
		}
	}

	// Unknown theme persisted in JSON normalizes back to "default" on LoadSettings.
	if _, err := st.db.Exec(`UPDATE app_settings SET value = ? WHERE key = 'config'`, `{"theme":"nonexistent"}`); err != nil {
		t.Fatal(err)
	}
	loadedUnknown, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loadedUnknown.Theme != "default" {
		t.Fatalf("expected unknown stored theme normalized to %q, got %q", "default", loadedUnknown.Theme)
	}

	// Custom theme present under baseDir/themes/<id>/theme.json is preserved by LoadSettings.
	customDir := filepath.Join(st.BaseDir(), "themes", "paper-mint")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(customDir, "theme.json"), []byte(`{"id":"paper-mint","name":"Paper Mint"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE app_settings SET value = ? WHERE key = 'config'`, `{"theme":"paper-mint"}`); err != nil {
		t.Fatal(err)
	}
	loadedCustom, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loadedCustom.Theme != "paper-mint" {
		t.Fatalf("expected installed custom theme %q preserved, got %q", "paper-mint", loadedCustom.Theme)
	}
}

func TestMultiDimensionalSortAndUsageTracking(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Seed 4 items with distinct created_at, updated_at, last_used_at, and use_count.
	// Pinned item should always stay first regardless of sort mode.
	pinnedItem, err := st.UpsertText("pinned-item")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePin(pinnedItem.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)

	firstCreated, err := st.UpsertText("first-created")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)

	secondCreated, err := st.UpsertText("second-created")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)

	thirdCreated, err := st.UpsertText("third-created")
	if err != nil {
		t.Fatal(err)
	}

	// Re-copying firstCreated via deduplication bumps updated_at and increments use_count once.
	time.Sleep(5 * time.Millisecond)
	dupFirst, err := st.UpsertText("first-created")
	if err != nil {
		t.Fatal(err)
	}
	if dupFirst.ID != firstCreated.ID || dupFirst.UseCount != 1 {
		t.Fatalf("expected deduplicated item UseCount=1, got %+v", dupFirst)
	}

	// RecordUse on secondCreated twice (without moving to top) and once on thirdCreated (moving to top).
	if err := st.RecordUse(secondCreated.ID, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := st.RecordUse(secondCreated.ID, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := st.RecordUse(thirdCreated.ID, true); err != nil {
		t.Fatal(err)
	}
	// Now:
	// - updated_at (activity): thirdCreated > firstCreated > secondCreated
	// - created_at (created):  thirdCreated > secondCreated > firstCreated
	// - last_used_at:          thirdCreated > secondCreated > firstCreated(0)
	// - use_count:             secondCreated(2) > thirdCreated(1) == firstCreated(1), tie broken by updated_at: thirdCreated > firstCreated
	// Let's also record one more use on firstCreated without moving to top, then secondCreated last so each dimension differs!
	time.Sleep(5 * time.Millisecond)
	if err := st.RecordUse(secondCreated.ID, false); err != nil {
		t.Fatal(err)
	}
	// Now:
	// - activity (updated_at):   pinned, thirdCreated, firstCreated, secondCreated
	// - created (created_at):    pinned, thirdCreated, secondCreated, firstCreated
	// - last_used (last_used_at): pinned, secondCreated, thirdCreated, firstCreated(0)
	// - usage (use_count):       pinned, secondCreated(3), thirdCreated(1, newer updated_at), firstCreated(1, older updated_at)

	textsFor := func(mode SortMode) []string {
		items, err := st.ListSummariesSorted("", "", 20, mode)
		if err != nil {
			t.Fatalf("ListSummariesSorted(%s): %v", mode, err)
		}
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = it.Text
		}
		return out
	}

	wantActivity := []string{"pinned-item", "third-created", "first-created", "second-created"}
	if got := textsFor(SortActivity); !slices.Equal(got, wantActivity) {
		t.Fatalf("SortActivity = %v, want %v", got, wantActivity)
	}
	wantCreated := []string{"pinned-item", "third-created", "second-created", "first-created"}
	if got := textsFor(SortCreated); !slices.Equal(got, wantCreated) {
		t.Fatalf("SortCreated = %v, want %v", got, wantCreated)
	}
	wantLastUsed := []string{"pinned-item", "second-created", "third-created", "first-created"}
	if got := textsFor(SortLastUsed); !slices.Equal(got, wantLastUsed) {
		t.Fatalf("SortLastUsed = %v, want %v", got, wantLastUsed)
	}
	wantUsage := []string{"pinned-item", "second-created", "third-created", "first-created"}
	if got := textsFor(SortUsage); !slices.Equal(got, wantUsage) {
		t.Fatalf("SortUsage = %v, want %v", got, wantUsage)
	}

	// Verify Settings persistence and normalization for SortMode.
	cfg := DefaultSettings()
	cfg.SortMode = SortUsage
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SortMode != SortUsage {
		t.Fatalf("expected persisted SortMode=%q, got %q", SortUsage, loaded.SortMode)
	}
	if got := NormalizeSortMode("unknown"); got != SortActivity {
		t.Fatalf("NormalizeSortMode(unknown) = %q, want %q", got, SortActivity)
	}
}

func TestNormalizeQuickPasteModifier(t *testing.T) {
	if got := normalizeQuickPasteModifier("cmd"); got != "none" {
		t.Fatalf("expected cmd cleared, got %q", got)
	}
	for _, valid := range []string{"none", "alt", "ctrl"} {
		if got := normalizeQuickPasteModifier(valid); got != valid {
			t.Fatalf("expected %q preserved, got %q", valid, got)
		}
	}
	if got := normalizeQuickPasteModifier("invalid"); got != "none" {
		t.Fatalf("expected invalid modifier reset to none, got %q", got)
	}
}

func TestCountPinnedAndPinnedItemAt(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Unpinned items must not be counted or returned by PinnedItemAt.
	u1, err := st.UpsertText("unpinned one")
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.UpsertText("unpinned two")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := st.CountPinned(); err != nil || n != 0 {
		t.Fatalf("CountPinned = (%d, %v), want (0, nil)", n, err)
	}
	if _, err := st.PinnedItemAt(0); err == nil {
		t.Fatal("expected error when no items are pinned")
	}
	if _, err := st.PinnedItemAt(-1); err == nil {
		t.Fatal("expected error for negative index")
	}

	// Pinning puts the most recently pinned item at index 0.
	if _, err := st.TogglePin(u1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePin(u2.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := st.CountPinned(); err != nil || n != 2 {
		t.Fatalf("CountPinned = (%d, %v), want (2, nil)", n, err)
	}
	got0, err := st.PinnedItemAt(0)
	if err != nil || got0.ID != u2.ID || got0.Text != "unpinned two" {
		t.Fatalf("PinnedItemAt(0) = (%+v, %v), want ID=%d", got0, err, u2.ID)
	}
	got1, err := st.PinnedItemAt(1)
	if err != nil || got1.ID != u1.ID || got1.Text != "unpinned one" {
		t.Fatalf("PinnedItemAt(1) = (%+v, %v), want ID=%d", got1, err, u1.ID)
	}
	if _, err := st.PinnedItemAt(2); err == nil {
		t.Fatal("expected error for out-of-range pinned index")
	}

	// ReorderPinned updates the slot mapping returned by PinnedItemAt.
	if err := st.ReorderPinned([]int64{u1.ID, u2.ID}); err != nil {
		t.Fatal(err)
	}
	got0, err = st.PinnedItemAt(0)
	if err != nil || got0.ID != u1.ID {
		t.Fatalf("after reorder, PinnedItemAt(0) = (%+v, %v), want ID=%d", got0, err, u1.ID)
	}
	got1, err = st.PinnedItemAt(1)
	if err != nil || got1.ID != u2.ID {
		t.Fatalf("after reorder, PinnedItemAt(1) = (%+v, %v), want ID=%d", got1, err, u2.ID)
	}
}

func TestClearKindsAndFilteredPreservesPinnedAndTagged(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Helper to produce valid distinct 1x1 PNG payloads.
	makePNG := func(seed byte) []byte {
		return append([]byte{
			0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
			0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
			0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
			0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
			0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
			0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
			0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
			0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
			0x42, 0x60, 0x82,
		}, seed)
	}

	pinnedText, err := st.UpsertText("pinned alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePin(pinnedText.ID); err != nil {
		t.Fatal(err)
	}
	taggedText, err := st.UpsertText("tagged alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTags(taggedText.ID, []string{"keep"}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertText("plain alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveText("rich beta", SaveOptions{HTML: "<p>rich beta</p>"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("https://example.com/alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("func alpha() { return 1; }"); err != nil {
		t.Fatal(err)
	}

	pinnedImg, err := st.UpsertImage(makePNG(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePin(pinnedImg.ID); err != nil {
		t.Fatal(err)
	}
	dropImg, err := st.UpsertImage(makePNG(2))
	if err != nil {
		t.Fatal(err)
	}
	dropFile, err := st.UpsertFiles([]string{filepath.Join(t.TempDir(), "alpha.txt")})
	if err != nil {
		t.Fatal(err)
	}

	counts, err := st.CountClearableByKind()
	if err != nil {
		t.Fatal(err)
	}
	if counts[KindText] != 1 || counts[KindRichText] != 1 || counts[KindURL] != 1 || counts[KindCode] != 1 || counts[KindImage] != 1 || counts[KindFile] != 1 {
		t.Fatalf("unexpected clearable counts: %+v", counts)
	}

	// Filtered count with #tag must be 0 because tagged items are preserved.
	if n, err := st.CountClearableFiltered("#keep", ""); err != nil || n != 0 {
		t.Fatalf("expected 0 clearable for #tag filter, got %d err=%v", n, err)
	}
	if n, err := st.ClearFiltered("#keep", ""); err != nil || n != 0 {
		t.Fatalf("expected 0 cleared for #tag filter, got %d err=%v", n, err)
	}

	// Filtered count and clear by keyword + kind: only plain text matching "alpha".
	if n, err := st.CountClearableFiltered("alpha", KindText); err != nil || n != 1 {
		t.Fatalf("expected 1 clearable matching (alpha, KindText), got %d err=%v", n, err)
	}
	if n, err := st.ClearFiltered("alpha", KindText); err != nil || n != 1 {
		t.Fatalf("expected 1 cleared for (alpha, KindText), got %d err=%v", n, err)
	}

	// Clear all remaining text-category items (rich_text, url, code); pinned/tagged text must stay.
	if n, err := st.ClearKinds(TextKinds...); err != nil || n != 3 {
		t.Fatalf("expected 3 text-category items cleared, got %d err=%v", n, err)
	}

	// Clear all images; unpinned image file should be removed from disk while pinned image stays.
	if n, err := st.ClearKinds(KindImage); err != nil || n != 1 {
		t.Fatalf("expected 1 image cleared, got %d err=%v", n, err)
	}
	if _, err := os.Stat(dropImg.ImagePath); !os.IsNotExist(err) {
		t.Fatalf("expected unpinned cleared image file removed, err=%v", err)
	}
	if _, err := os.Stat(pinnedImg.ImagePath); err != nil {
		t.Fatalf("expected pinned image file kept, err=%v", err)
	}

	// File item and pinned/tagged items must still exist.
	items, err := st.List("", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("expected 4 items remaining (2 text kept + 1 pinned img + 1 file), got %d: %+v", len(items), items)
	}
	if n, err := st.ClearKinds(KindFile); err != nil || n != 1 {
		t.Fatalf("expected 1 file item cleared (%d), got %d err=%v", dropFile.ID, n, err)
	}
	items, err = st.List("", "", 20)
	if err != nil || len(items) != 3 {
		t.Fatalf("expected 3 pinned/tagged items remaining, got %d err=%v", len(items), err)
	}
}

func TestClearUndoRestoreAndDiscard(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	makePNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}

	txt, err := st.UpsertText("undoable text")
	if err != nil {
		t.Fatal(err)
	}
	img, err := st.UpsertImage(makePNG)
	if err != nil {
		t.Fatal(err)
	}

	batch, err := st.ClearKindsForUndo(KindImage)
	if err != nil {
		t.Fatal(err)
	}
	if batch.Count() != 1 {
		t.Fatalf("expected 1 item in undo batch, got %d", batch.Count())
	}
	// Image file must stay on disk while undo window is active.
	if _, err := os.Stat(img.ImagePath); err != nil {
		t.Fatalf("expected image file preserved before discard, err=%v", err)
	}
	if err := st.RestoreUndoBatch(batch); err != nil {
		t.Fatal(err)
	}
	restored, err := st.GetByID(img.ID)
	if err != nil || restored.ImagePath != img.ImagePath {
		t.Fatalf("expected restored image item id=%d, got %+v err=%v", img.ID, restored, err)
	}

	// Clearing and discarding removes the orphan image file.
	batch2, err := st.ClearKindsForUndo(KindImage)
	if err != nil {
		t.Fatal(err)
	}
	st.DiscardUndoBatch(batch2)
	if _, err := os.Stat(img.ImagePath); !os.IsNotExist(err) {
		t.Fatalf("expected orphan image file removed on discard, err=%v", err)
	}
	if _, err := st.GetByID(txt.ID); err != nil {
		t.Fatalf("expected untouched text item preserved, err=%v", err)
	}

	// Concurrent re-save of the same image while discarding an undo batch must not leave a dangling file reference.
	for i := 0; i < 20; i++ {
		saved, err := st.UpsertImage(makePNG)
		if err != nil {
			t.Fatal(err)
		}
		b, err := st.ClearKindsForUndo(KindImage)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Add(2)
		var resaved ClipItem
		var saveErr error
		go func() {
			defer wg.Done()
			st.DiscardUndoBatch(b)
		}()
		go func() {
			defer wg.Done()
			resaved, saveErr = st.UpsertImage(makePNG)
		}()
		wg.Wait()
		if saveErr != nil {
			t.Fatalf("iter %d: UpsertImage failed: %v", i, saveErr)
		}
		if resaved.ImagePath != saved.ImagePath {
			t.Fatalf("iter %d: unexpected image path %q != %q", i, resaved.ImagePath, saved.ImagePath)
		}
		if _, err := os.Stat(resaved.ImagePath); err != nil {
			t.Fatalf("iter %d: expected re-saved image file present on disk, err=%v", i, err)
		}
	}
}

func TestMigrateLegacyClipItemsOriginColumns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mytiez.db")

	// Simulate a legacy v0.2.1 database without origin_device_id / origin_device_name columns.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	const legacySchema = `
CREATE TABLE clip_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL,
	content_hash TEXT NOT NULL,
	text_content TEXT NOT NULL DEFAULT '',
	html_content TEXT NOT NULL DEFAULT '',
	image_path TEXT NOT NULL DEFAULT '',
	files_json TEXT NOT NULL DEFAULT '[]',
	preview TEXT NOT NULL DEFAULT '',
	source_app TEXT NOT NULL DEFAULT '',
	source_path TEXT NOT NULL DEFAULT '',
	byte_size INTEGER NOT NULL DEFAULT 0,
	pinned INTEGER NOT NULL DEFAULT 0,
	pin_order INTEGER NOT NULL DEFAULT 0,
	tags_json TEXT NOT NULL DEFAULT '[]',
	use_count INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0
);
INSERT INTO clip_items (kind, content_hash, text_content, preview, source_app, created_at, updated_at)
VALUES ('text', 'legacy-hash-1', 'legacy note', 'legacy note', 'notepad.exe', 1700000000000, 1700000000000);
`
	if _, err := rawDB.Exec(legacySchema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed legacy db: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatal(err)
	}

	// OpenStore must migrate the table cleanly and preserve legacy items as local items.
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore on legacy db: %v", err)
	}
	items, err := st.List("", "", 10)
	if err != nil {
		_ = st.Close()
		t.Fatalf("List after migration: %v", err)
	}
	if len(items) != 1 || items[0].Text != "legacy note" || items[0].OriginDeviceID != "" || items[0].OriginDeviceName != "" {
		_ = st.Close()
		t.Fatalf("unexpected migrated items: %+v", items)
	}
	if latest, err := st.LatestLocalID(true); err != nil || latest != items[0].ID {
		_ = st.Close()
		t.Fatalf("LatestLocalID = (%d, %v), want (%d, nil)", latest, err, items[0].ID)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Re-opening must be idempotent.
	st2, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("re-open migrated db: %v", err)
	}
	defer st2.Close()
	if saved, err := st2.SaveText("remote item", SaveOptions{OriginDeviceID: "peer-1", OriginDeviceName: "Mac"}); err != nil || saved.OriginDeviceID != "peer-1" {
		t.Fatalf("save remote item after migration: item=%+v err=%v", saved, err)
	}
}
