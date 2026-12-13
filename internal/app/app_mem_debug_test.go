package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mytiez/internal/store"

	"github.com/egoist/mygo/ui"
)

func TestResolveMemDebugConfig(t *testing.T) {
	cases := []struct {
		name         string
		isDev        bool
		args         []string
		env          string
		wantAddr     string
		wantFallback bool
	}{
		{name: "dev default", isDev: true, wantAddr: defaultMemDebugAddr, wantFallback: true},
		{name: "prod default", isDev: false, wantAddr: ""},
		{name: "prod ignores env", isDev: false, env: "1", wantAddr: ""},
		{name: "prod ignores cli", isDev: false, args: []string{"--pprof=127.0.0.1:8088"}, wantAddr: ""},
		{name: "dev env 1", isDev: true, env: "1", wantAddr: defaultMemDebugAddr, wantFallback: true},
		{name: "dev env port", isDev: true, env: ":7070", wantAddr: "127.0.0.1:7070", wantFallback: false},
		{name: "dev env ipv6 loopback", isDev: true, env: "[::1]:7071", wantAddr: "[::1]:7071", wantFallback: false},
		{name: "dev env off", isDev: true, env: "0", wantAddr: ""},
		{name: "dev cli overrides env off", isDev: true, env: "0", args: []string{"--pprof"}, wantAddr: defaultMemDebugAddr, wantFallback: true},
		{name: "dev cli explicit addr", isDev: true, args: []string{"--pprof=127.0.0.1:8088"}, wantAddr: "127.0.0.1:8088", wantFallback: false},
		{name: "dev cli off overrides dev", isDev: true, args: []string{"--pprof=off"}, wantAddr: ""},
		{name: "dev rejects non-loopback env", isDev: true, env: "0.0.0.0:6060", wantAddr: defaultMemDebugAddr, wantFallback: true},
		{name: "dev rejects lan cli", isDev: true, args: []string{"--pprof=192.168.1.10:6060"}, wantAddr: defaultMemDebugAddr, wantFallback: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotAddr, gotFallback := resolveMemDebugConfig(tc.isDev, tc.args, tc.env)
			if gotAddr != tc.wantAddr || gotFallback != tc.wantFallback {
				t.Fatalf("resolveMemDebugConfig(%v, %v, %q) = (%q, %v), want (%q, %v)",
					tc.isDev, tc.args, tc.env, gotAddr, gotFallback, tc.wantAddr, tc.wantFallback)
			}
		})
	}
}

func TestMemDebugHTTPHandlers(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	a.items = []store.ClipItem{{ID: 1, Kind: store.KindText, Text: "hello"}}
	a.thumbs.put("img-1.png", &ui.Bitmap{})
	a.richCache.spans = map[int64][]ui.Span{1: {{Text: "rich"}}}

	h := a.newMemDebugHandler()

	// Text breakdown
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/mem", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /debug/mem status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Go Runtime Memory", "HeapAlloc", "ThumbsCache:", "Items: 1"} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in /debug/mem output, got:\n%s", want, body)
		}
	}

	// JSON + gc=1
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/mem?format=json&gc=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /debug/mem?format=json&gc=1 status = %d", rec.Code)
	}
	var report memReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode JSON report: %v", err)
	}
	if report.Before == nil || report.Action != "gc+freeos" {
		t.Fatalf("expected before sample and gc+freeos action, got before=%v action=%q", report.Before != nil, report.Action)
	}
	if report.After.Go.HeapAllocBytes == 0 || !report.App.Sampled || report.App.ItemsCount != 1 || report.App.ThumbsCount != 1 || report.App.RichSpanCacheCount != 1 {
		t.Fatalf("unexpected report counters: %+v", report)
	}

	// Invalid/negative trim params must not sample Before or set Action.
	for _, path := range []string{"/debug/mem?format=json&trim=off", "/debug/mem?format=json&trim=unknown"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d", path, rec.Code)
		}
		var rep memReport
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatalf("decode JSON report for %s: %v", path, err)
		}
		if rep.Before != nil || rep.Action != "" {
			t.Fatalf("expected no before sample or action for %s, got before=%v action=%q", path, rep.Before != nil, rep.Action)
		}
	}

	// Non-GET/HEAD methods are rejected.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/debug/mem", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /debug/mem status = %d, want 405", rec.Code)
	}

	// pprof index & heap text
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /debug/pprof/ status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/heap?debug=1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "heap profile:") {
		t.Fatalf("unexpected /debug/pprof/heap?debug=1 status=%d", rec.Code)
	}
}

func TestStartAndStopMemDebugServer(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	origIsDev := isDevFn
	t.Cleanup(func() { isDevFn = origIsDev })

	// Production mode must not start even with MYTIEZ_PPROF set.
	isDevFn = func() bool { return false }
	t.Setenv("MYTIEZ_PPROF", "127.0.0.1:0")
	a := newClipApp(st, nil)
	a.startMemDebugServer()
	if a.memDebug.listener != nil || a.memDebug.addr != "" {
		t.Fatalf("expected memDebug disabled in non-dev mode, got addr=%q", a.memDebug.addr)
	}

	// Dev mode starts, serves concurrent requests safely, and stops cleanly.
	isDevFn = func() bool { return true }
	a.startMemDebugServer()
	defer a.stopMemDebugServer()

	if a.memDebug.addr == "" {
		t.Fatal("expected memDebug server to bind an address")
	}
	addrFile := filepath.Join(st.BaseDir(), memDebugAddrFileName)
	raw, err := os.ReadFile(addrFile)
	if err != nil {
		t.Fatalf("read pprof.addr: %v", err)
	}
	if strings.TrimSpace(string(raw)) != "http://"+a.memDebug.addr {
		t.Fatalf("unexpected pprof.addr content: %q", string(raw))
	}

	url := "http://" + a.memDebug.addr + "/debug/mem?format=json"
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, reqErr := http.Get(url)
			if reqErr == nil {
				resp.Body.Close()
			}
		}()
	}

	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET /debug/mem: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /debug/mem status = %d", resp.StatusCode)
	}

	a.stopMemDebugServer()
	wg.Wait()
	if _, err := os.Stat(addrFile); !os.IsNotExist(err) {
		t.Fatalf("expected pprof.addr removed on stop, stat err=%v", err)
	}
}

func TestMemDebugRecorderPersistenceAndExports(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	origIsDev := isDevFn
	origInterval := memDebugSampleInterval
	t.Cleanup(func() {
		isDevFn = origIsDev
		memDebugSampleInterval = origInterval
	})

	// Production mode must not create mem-debug directory or recorder.
	isDevFn = func() bool { return false }
	aProd := newClipApp(st, nil)
	aProd.startMemDebugServer()
	if aProd.memDebug.rec != nil {
		t.Fatalf("expected no memRecorder in non-dev mode")
	}
	if _, err := os.Stat(filepath.Join(st.BaseDir(), memDebugSubdirName)); !os.IsNotExist(err) {
		t.Fatalf("expected no mem-debug directory in non-dev mode, err=%v", err)
	}

	// Dev mode starts 1s-style background sampler (accelerated in test), persists JSONL, and serves chart/exports.
	isDevFn = func() bool { return true }
	memDebugSampleInterval = 25 * time.Millisecond
	t.Setenv("MYTIEZ_PPROF", "127.0.0.1:0")

	a := newClipApp(st, nil)
	a.items = []store.ClipItem{{ID: 1, Kind: store.KindText, Text: "sample"}}
	a.thumbs.put("t1.png", &ui.Bitmap{})
	a.startMemDebugServer()
	defer a.stopMemDebugServer()

	if a.memDebug.rec == nil {
		t.Fatal("expected memRecorder created in dev mode")
	}
	sessionName, logPath := a.memDebug.rec.currentInfo()
	if !isValidMemSessionName(sessionName) || logPath == "" {
		t.Fatalf("unexpected session info: name=%q path=%q", sessionName, logPath)
	}

	// Wait briefly for a couple of periodic samples and push a lifecycle event.
	time.Sleep(80 * time.Millisecond)
	a.recordMemDebugEvent("show")
	time.Sleep(40 * time.Millisecond)

	h := a.newMemDebugHandler()

	// Manual mark endpoint records immediately.
	markRec := httptest.NewRecorder()
	h.ServeHTTP(markRec, httptest.NewRequest(http.MethodPost, "/debug/mem/mark?label=open+wide+image", nil))
	if markRec.Code != http.StatusOK {
		t.Fatalf("POST /debug/mem/mark status = %d, body=%s", markRec.Code, markRec.Body.String())
	}
	var marked memTimelinePoint
	if err := json.Unmarshal(markRec.Body.Bytes(), &marked); err != nil {
		t.Fatalf("decode mark response: %v", err)
	}
	if marked.Event != "mark:open wide image" {
		t.Fatalf("unexpected mark event %q", marked.Event)
	}

	// History JSON endpoint returns collected points and rejects path traversal.
	histRec := httptest.NewRecorder()
	h.ServeHTTP(histRec, httptest.NewRequest(http.MethodGet, "/debug/mem/history", nil))
	if histRec.Code != http.StatusOK {
		t.Fatalf("GET /debug/mem/history status = %d", histRec.Code)
	}
	var hist memHistoryPayload
	if err := json.Unmarshal(histRec.Body.Bytes(), &hist); err != nil {
		t.Fatalf("decode history payload: %v", err)
	}
	if len(hist.Points) < 2 || hist.Session != sessionName || !hist.Current {
		t.Fatalf("unexpected history payload: pts=%d session=%q current=%v", len(hist.Points), hist.Session, hist.Current)
	}
	hasMark := false
	for _, p := range hist.Points {
		if p.Event == "mark:open wide image" {
			hasMark = true
			break
		}
	}
	if !hasMark {
		t.Fatalf("expected manual mark in history points")
	}

	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, httptest.NewRequest(http.MethodGet, "/debug/mem/history?session=../mytiez.db", nil))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for path traversal session, got %d", badRec.Code)
	}

	// Default /debug/mem embeds persisted 1s timeline summary for one-shot agent diagnosis.
	memRec := httptest.NewRecorder()
	h.ServeHTTP(memRec, httptest.NewRequest(http.MethodGet, "/debug/mem", nil))
	if memRec.Code != http.StatusOK || !strings.Contains(memRec.Body.String(), "[5] Persisted 1s Timeline Summary") {
		t.Fatalf("expected timeline summary in /debug/mem output, status=%d", memRec.Code)
	}

	// Summary endpoint (text + json + path-traversal rejection).
	sumTextRec := httptest.NewRecorder()
	h.ServeHTTP(sumTextRec, httptest.NewRequest(http.MethodGet, "/debug/mem/summary", nil))
	if sumTextRec.Code != http.StatusOK || !strings.Contains(sumTextRec.Body.String(), "PrivateCommit:") {
		t.Fatalf("unexpected /debug/mem/summary text: status=%d", sumTextRec.Code)
	}

	sumJSONRec := httptest.NewRecorder()
	h.ServeHTTP(sumJSONRec, httptest.NewRequest(http.MethodGet, "/debug/mem/summary?format=json", nil))
	if sumJSONRec.Code != http.StatusOK {
		t.Fatalf("GET /debug/mem/summary?format=json status = %d", sumJSONRec.Code)
	}
	var sum memTimelineSummary
	if err := json.Unmarshal(sumJSONRec.Body.Bytes(), &sum); err != nil {
		t.Fatalf("decode summary JSON: %v", err)
	}
	if sum.Samples < 2 || sum.Session != sessionName || len(sum.TopEventDeltas) == 0 {
		t.Fatalf("unexpected summary JSON: samples=%d session=%q events=%d", sum.Samples, sum.Session, len(sum.TopEventDeltas))
	}

	badSum := httptest.NewRecorder()
	h.ServeHTTP(badSum, httptest.NewRequest(http.MethodGet, "/debug/mem/summary?session=../mytiez.db", nil))
	if badSum.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for path traversal summary session, got %d", badSum.Code)
	}

	a.stopMemDebugServer()
	diskPts, err := readMemSessionFile(logPath, 0, 0)
	if err != nil || len(diskPts) < 2 {
		t.Fatalf("expected persisted JSONL points on disk after stop, err=%v count=%d", err, len(diskPts))
	}
}

func TestSummarizeMemTimelineDriftAndSpikes(t *testing.T) {
	const mib = 1024 * 1024
	base := time.Date(2026, 12, 13, 19, 50, 0, 0, time.UTC).UnixMilli()
	pts := []memTimelinePoint{
		{TimeUnixMs: base, UptimeSec: 0, PrivateCommit: 100 * mib, WorkingSetBytes: 80 * mib, GoActiveSys: 12 * mib, HeapAlloc: 4 * mib, NativeApprox: 88 * mib, Goroutines: 6, Event: "start"},
		{TimeUnixMs: base + 5000, UptimeSec: 5, PrivateCommit: 120 * mib, WorkingSetBytes: 95 * mib, GoActiveSys: 20 * mib, HeapAlloc: 8 * mib, NativeApprox: 100 * mib, Goroutines: 9, PanelVisible: false},
		{TimeUnixMs: base + 10000, UptimeSec: 10, PrivateCommit: 170 * mib, WorkingSetBytes: 145 * mib, GoActiveSys: 35 * mib, HeapAlloc: 20 * mib, NativeApprox: 135 * mib, Goroutines: 12, PanelVisible: true, OpenStickers: 1, Event: "sticker_open"},
		{TimeUnixMs: base + 15000, UptimeSec: 15, PrivateCommit: 135 * mib, WorkingSetBytes: 105 * mib, GoActiveSys: 22 * mib, HeapAlloc: 9 * mib, NativeApprox: 113 * mib, Goroutines: 9, PanelVisible: false, OpenStickers: 0, Event: "sticker_close"},
	}
	sum := summarizeMemTimeline("mem-test.jsonl", "", pts, nil)
	if !sum.HiddenBaseline.Available || sum.HiddenBaseline.DeltaPrivBytes != 15*mib || sum.HiddenBaseline.DeltaNative != 13*mib {
		t.Fatalf("unexpected hidden baseline drift: %+v", sum.HiddenBaseline)
	}
	if sum.PrivateCommit.PeakBytes != 170*mib || sum.OpenStickersPeak != 1 {
		t.Fatalf("unexpected peak stats: privPeak=%d stickersPeak=%d", sum.PrivateCommit.PeakBytes, sum.OpenStickersPeak)
	}
	if len(sum.TopEventDeltas) == 0 || sum.TopEventDeltas[0].Event != "sticker_open" || sum.TopEventDeltas[0].DeltaPriv != 70*mib {
		t.Fatalf("unexpected top event delta: %+v", sum.TopEventDeltas)
	}
	if len(sum.TopJumps) < 2 || sum.TopJumps[0].DeltaPriv != 50*mib {
		t.Fatalf("unexpected top 1s jumps: %+v", sum.TopJumps)
	}
	text := formatTimelineSummaryText(sum)
	for _, want := range []string{"HiddenDrift", "Top Event Deltas", "Top 1s Jumps", "sticker_open"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in summary text:\n%s", want, text)
		}
	}
}

func TestPruneOldMemSessionFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i := 0; i < 6; i++ {
		name := fmt.Sprintf("mem-20261213-19000%d-pid1.jsonl", i)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}
	pruneOldMemSessionFiles(dir, 3, "mem-20261213-190005-pid1.jsonl")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 session files kept after prune, got %d", len(entries))
	}
}
