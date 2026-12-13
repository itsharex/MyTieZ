package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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
