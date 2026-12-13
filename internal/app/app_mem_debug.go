package app

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	// Importing net/http/pprof registers handlers on http.DefaultServeMux via init();
	// this app never serves http.DefaultServeMux and mounts pprof routes on an isolated ServeMux.
	"net/http/pprof"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"time"

	"mytiez/internal/sys"
)

const (
	defaultMemDebugAddr  = "127.0.0.1:6060"
	memDebugAddrFileName = "pprof.addr"
)

type memDebugState struct {
	listener net.Listener
	server   *http.Server
	addr     string
	addrFile string
	stopCh   chan struct{}
	stopOnce sync.Once
}

type memTrimAction uint8

const (
	trimNone memTrimAction = iota
	trimIdle
	trimActive
)

type goMemoryStats struct {
	GoActiveSysBytes    uint64  `json:"go_active_sys_bytes"`
	SysBytes            uint64  `json:"sys_bytes"`
	HeapAllocBytes      uint64  `json:"heap_alloc_bytes"`
	HeapInuseBytes      uint64  `json:"heap_inuse_bytes"`
	HeapIdleBytes       uint64  `json:"heap_idle_bytes"`
	HeapReleasedBytes   uint64  `json:"heap_released_bytes"`
	HeapRetainedBytes   uint64  `json:"heap_retained_bytes"`
	HeapObjects         uint64  `json:"heap_objects"`
	StackInuseBytes     uint64  `json:"stack_inuse_bytes"`
	StackSysBytes       uint64  `json:"stack_sys_bytes"`
	MSpanInuseBytes     uint64  `json:"mspan_inuse_bytes"`
	MSpanSysBytes       uint64  `json:"mspan_sys_bytes"`
	MCacheInuseBytes    uint64  `json:"mcache_inuse_bytes"`
	MCacheSysBytes      uint64  `json:"mcache_sys_bytes"`
	BuckHashSysBytes    uint64  `json:"buck_hash_sys_bytes"`
	GCSysBytes          uint64  `json:"gc_sys_bytes"`
	OtherSysBytes       uint64  `json:"other_sys_bytes"`
	RuntimeMetaSysBytes uint64  `json:"runtime_meta_sys_bytes"`
	Goroutines          int     `json:"goroutines"`
	NumGC               uint32  `json:"num_gc"`
	NextGCBytes         uint64  `json:"next_gc_bytes"`
	GCCPUFraction       float64 `json:"gc_cpu_fraction"`
	GOGCPercent         int64   `json:"gogc_percent"`
	GOMEMLIMITBytes     int64   `json:"gomemlimit_bytes"`
}

type memSample struct {
	OS                      sys.ProcessMemoryStats `json:"os"`
	Go                      goMemoryStats          `json:"go"`
	NativeCommitApproxBytes uint64                 `json:"native_commit_approx_bytes"`
}

type appMemorySnapshot struct {
	Sampled                 bool   `json:"sampled"`
	TimedOut                bool   `json:"timed_out,omitempty"`
	PanelVisible            bool   `json:"panel_visible"`
	ItemsCount              int    `json:"items_count"`
	SearchHitsCount         int    `json:"search_hits_count"`
	LoadedRevision          uint64 `json:"loaded_revision"`
	ThumbsCount             int    `json:"thumbs_count"`
	ThumbsBytes             int64  `json:"thumbs_bytes"`
	ThumbsFailedCount       int    `json:"thumbs_failed_count"`
	AppIconsCount           int    `json:"app_icons_count"`
	AppIconsBytes           int64  `json:"app_icons_bytes"`
	AppIconsFailedCount     int    `json:"app_icons_failed_count"`
	WidePreviewImagesCount  int    `json:"wide_preview_images_count"`
	WidePreviewImagesBytes  int64  `json:"wide_preview_images_bytes"`
	WidePreviewImgDimsCount int    `json:"wide_preview_img_dims_count"`
	WidePreviewHydratedID   int64  `json:"wide_preview_hydrated_id"`
	RichSpanCacheCount      int    `json:"rich_span_cache_count"`
	RenderOverflowCount     int    `json:"render_overflow_count"`
	RenderRelTimeCount      int    `json:"render_rel_time_count"`
	TagAllCount             int    `json:"tag_all_count"`
	TagWidthCacheCount      int    `json:"tag_width_cache_count"`
	TagMetaCacheCount       int    `json:"tag_meta_cache_count"`
	OpenStickersCount       int    `json:"open_stickers_count"`
}

type memReport struct {
	Time      string            `json:"time"`
	PID       int               `json:"pid"`
	UptimeSec float64           `json:"uptime_sec"`
	ListenURL string            `json:"listen_url,omitempty"`
	Action    string            `json:"action,omitempty"`
	Before    *memSample        `json:"before,omitempty"`
	After     memSample         `json:"after"`
	App       appMemorySnapshot `json:"app"`
}

func validateLoopbackAddr(raw string) (string, bool) {
	if strings.HasPrefix(raw, ":") {
		raw = "127.0.0.1" + raw
	}
	host, portStr, err := net.SplitHostPort(raw)
	if err != nil {
		return "", false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return "", false
	}
	if !strings.EqualFold(host, "localhost") {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return "", false
		}
	}
	return net.JoinHostPort(host, portStr), true
}

func parseMemDebugSetting(raw string) (addr string, disabled bool, allowFallback bool, valid bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", false, false, false
	}
	switch strings.ToLower(v) {
	case "0", "false", "off", "no":
		return "", true, false, true
	case "1", "true", "on", "yes":
		return defaultMemDebugAddr, false, true, true
	}
	normalized, ok := validateLoopbackAddr(v)
	if !ok {
		return "", false, false, false
	}
	return normalized, false, false, true
}

func resolveMemDebugConfig(isDev bool, args []string, envVal string) (addr string, allowFallback bool) {
	if !isDev {
		return "", false
	}
	var (
		disabled bool
		set      bool
	)
	applySetting := func(raw string, source string) {
		a, dis, fallback, ok := parseMemDebugSetting(raw)
		if !ok {
			if strings.TrimSpace(raw) != "" {
				log.Printf("ignore invalid %s memory debug address %q (loopback host:port required)", source, raw)
			}
			return
		}
		addr, disabled, allowFallback, set = a, dis, fallback, true
	}

	if strings.TrimSpace(envVal) != "" {
		applySetting(envVal, "MYTIEZ_PPROF")
	}
	for _, arg := range args {
		if arg == "--pprof" {
			addr, disabled, allowFallback, set = defaultMemDebugAddr, false, true, true
			continue
		}
		if raw, ok := strings.CutPrefix(arg, "--pprof="); ok {
			applySetting(raw, "--pprof")
		}
	}
	if set {
		if disabled {
			return "", false
		}
		return addr, allowFallback
	}
	return defaultMemDebugAddr, true
}

func listenMemDebug(addr string, allowFallback bool) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil || !allowFallback || addr == "127.0.0.1:0" {
		return ln, err
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func (a *clipApp) startMemDebugServer() {
	if a == nil || a.memDebug.listener != nil {
		return
	}
	addr, allowFallback := resolveMemDebugConfig(isDevFn(), os.Args[1:], os.Getenv("MYTIEZ_PPROF"))
	if addr == "" {
		return
	}
	ln, err := listenMemDebug(addr, allowFallback)
	if err != nil {
		log.Printf("start memory debug server: %v", err)
		return
	}

	actualAddr := ln.Addr().String()
	listenURL := "http://" + actualAddr
	startedAt := time.Now()
	stopCh := make(chan struct{})
	srv := &http.Server{
		Handler:           a.newMemDebugHandlerWithInfo(listenURL, startedAt, stopCh),
		ReadHeaderTimeout: 5 * time.Second,
	}

	a.memDebug = memDebugState{
		listener: ln,
		server:   srv,
		addr:     actualAddr,
		stopCh:   stopCh,
	}

	if a.store != nil && a.store.BaseDir() != "" {
		addrFile := filepath.Join(a.store.BaseDir(), memDebugAddrFileName)
		if err := os.WriteFile(addrFile, []byte(listenURL+"\n"), 0o600); err == nil {
			a.memDebug.addrFile = addrFile
		}
	}

	log.Printf("memory debug server listening at %s/debug/mem (pprof: %s/debug/pprof/)", listenURL, listenURL)
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("memory debug server stopped: %v", err)
		}
	}()
}

func (a *clipApp) stopMemDebugServer() {
	if a == nil {
		return
	}
	stopCh := a.memDebug.stopCh
	a.memDebug.stopOnce.Do(func() {
		if stopCh != nil {
			close(stopCh)
		}
	})
	if a.memDebug.server != nil {
		// Close immediately so app quit on the UI thread never blocks waiting for
		// long-lived debug/pprof requests or cross-waits with snapshotAppMemory.
		_ = a.memDebug.server.Close()
		a.memDebug.server = nil
	}
	if a.memDebug.listener != nil {
		_ = a.memDebug.listener.Close()
		a.memDebug.listener = nil
	}
	if a.memDebug.addrFile != "" {
		_ = os.Remove(a.memDebug.addrFile)
		a.memDebug.addrFile = ""
	}
	a.memDebug.addr = ""
	a.memDebug.stopCh = nil
}

func (a *clipApp) newMemDebugHandler() http.Handler {
	listenURL := ""
	if a != nil && a.memDebug.addr != "" {
		listenURL = "http://" + a.memDebug.addr
	}
	return a.newMemDebugHandlerWithInfo(listenURL, time.Time{}, nil)
}

func (a *clipApp) newMemDebugHandlerWithInfo(listenURL string, startedAt time.Time, stopCh <-chan struct{}) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/debug/mem", http.StatusTemporaryRedirect)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/debug/mem", func(w http.ResponseWriter, r *http.Request) {
		a.handleMemDebug(w, r, listenURL, startedAt, stopCh)
	})
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

func (a *clipApp) handleMemDebug(w http.ResponseWriter, r *http.Request, listenURL string, startedAt time.Time, stopCh <-chan struct{}) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	q := r.URL.Query()
	forceGC := parseBoolQueryParam(q.Get("gc"))
	trimAct := parseTrimAction(q.Get("trim"))
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))

	report := a.buildMemoryReport(forceGC, trimAct, listenURL, startedAt, stopCh)
	if format == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method == http.MethodHead {
			return
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(formatMemoryReportText(report)))
}

func parseBoolQueryParam(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func parseTrimAction(v string) memTrimAction {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "idle":
		return trimIdle
	case "1", "true", "yes", "on", "active":
		return trimActive
	default:
		return trimNone
	}
}

func (a *clipApp) buildMemoryReport(forceGC bool, trimAct memTrimAction, listenURL string, startedAt time.Time, stopCh <-chan struct{}) memReport {
	var (
		before *memSample
		action string
	)
	if forceGC || trimAct != trimNone {
		s := sampleProcessAndGoMemory()
		before = &s
	}

	var actions []string
	if forceGC {
		runtime.GC()
		debug.FreeOSMemory()
		actions = append(actions, "gc+freeos")
	}
	switch trimAct {
	case trimIdle:
		if a != nil && a.store != nil {
			a.store.ShrinkMemory()
		}
		sys.TrimIdleMemory()
		actions = append(actions, "shrink_sqlite+trim_idle")
	case trimActive:
		if a != nil && a.store != nil {
			a.store.ShrinkMemory()
		}
		sys.TrimMemory()
		actions = append(actions, "shrink_sqlite+trim_active")
	}
	if len(actions) > 0 {
		action = strings.Join(actions, ",")
	}

	after := sampleProcessAndGoMemory()
	appSnap := a.snapshotAppMemory(stopCh)

	var uptimeSec float64
	if !startedAt.IsZero() {
		uptimeSec = time.Since(startedAt).Seconds()
	}

	return memReport{
		Time:      time.Now().Format(time.RFC3339),
		PID:       os.Getpid(),
		UptimeSec: uptimeSec,
		ListenURL: listenURL,
		Action:    action,
		Before:    before,
		After:     after,
		App:       appSnap,
	}
}

func sampleProcessAndGoMemory() memSample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	gogc, gomemlimit := readGCTuningMetrics()

	var heapRetained uint64
	if ms.HeapIdle > ms.HeapReleased {
		heapRetained = ms.HeapIdle - ms.HeapReleased
	}
	var goActiveSys uint64
	if ms.Sys > ms.HeapReleased {
		goActiveSys = ms.Sys - ms.HeapReleased
	}
	runtimeMeta := ms.MSpanSys + ms.MCacheSys + ms.BuckHashSys + ms.GCSys + ms.OtherSys

	osMem := sys.ProcessMemory()
	var nativeApprox uint64
	if osMem.PrivateCommitBytes > goActiveSys {
		nativeApprox = osMem.PrivateCommitBytes - goActiveSys
	}

	return memSample{
		OS: osMem,
		Go: goMemoryStats{
			GoActiveSysBytes:    goActiveSys,
			SysBytes:            ms.Sys,
			HeapAllocBytes:      ms.HeapAlloc,
			HeapInuseBytes:      ms.HeapInuse,
			HeapIdleBytes:       ms.HeapIdle,
			HeapReleasedBytes:   ms.HeapReleased,
			HeapRetainedBytes:   heapRetained,
			HeapObjects:         ms.HeapObjects,
			StackInuseBytes:     ms.StackInuse,
			StackSysBytes:       ms.StackSys,
			MSpanInuseBytes:     ms.MSpanInuse,
			MSpanSysBytes:       ms.MSpanSys,
			MCacheInuseBytes:    ms.MCacheInuse,
			MCacheSysBytes:      ms.MCacheSys,
			BuckHashSysBytes:    ms.BuckHashSys,
			GCSysBytes:          ms.GCSys,
			OtherSysBytes:       ms.OtherSys,
			RuntimeMetaSysBytes: runtimeMeta,
			Goroutines:          runtime.NumGoroutine(),
			NumGC:               ms.NumGC,
			NextGCBytes:         ms.NextGC,
			GCCPUFraction:       ms.GCCPUFraction,
			GOGCPercent:         gogc,
			GOMEMLIMITBytes:     gomemlimit,
		},
		NativeCommitApproxBytes: nativeApprox,
	}
}

func readGCTuningMetrics() (gogc int64, gomemlimit int64) {
	samples := []metrics.Sample{
		{Name: "/gc/gogc:percent"},
		{Name: "/gc/gomemlimit:bytes"},
	}
	metrics.Read(samples)
	gogc = -1
	gomemlimit = -1
	if samples[0].Value.Kind() == metrics.KindUint64 {
		v := samples[0].Value.Uint64()
		if v <= math.MaxInt64 {
			gogc = int64(v)
		}
	}
	if samples[1].Value.Kind() == metrics.KindUint64 {
		v := samples[1].Value.Uint64()
		if v <= math.MaxInt64 {
			gomemlimit = int64(v)
		}
	}
	return gogc, gomemlimit
}

func (a *clipApp) snapshotAppMemory(stopCh <-chan struct{}) appMemorySnapshot {
	if a == nil {
		return appMemorySnapshot{}
	}
	if stopCh != nil {
		select {
		case <-stopCh:
			return appMemorySnapshot{TimedOut: true}
		default:
		}
	}
	if a.panel == nil || !appIsReadyFn() {
		return a.readAppMemorySnapshot()
	}
	ch := make(chan appMemorySnapshot, 1)
	a.panel.Update(func() {
		ch <- a.readAppMemorySnapshot()
	})
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case snap := <-ch:
		return snap
	case <-stopCh:
		return appMemorySnapshot{TimedOut: true}
	case <-timer.C:
		return appMemorySnapshot{TimedOut: true}
	}
}

func (a *clipApp) readAppMemorySnapshot() appMemorySnapshot {
	snap := appMemorySnapshot{
		Sampled:                 true,
		ItemsCount:              len(a.items),
		SearchHitsCount:         len(a.search.hits),
		LoadedRevision:          a.loaded.revision,
		RichSpanCacheCount:      len(a.richCache.spans),
		RenderOverflowCount:     len(a.renderCache.overflow),
		RenderRelTimeCount:      len(a.renderCache.relTime),
		TagAllCount:             len(a.tags.all),
		TagWidthCacheCount:      len(a.tags.widthCache),
		TagMetaCacheCount:       len(a.tags.metaCache),
		WidePreviewImgDimsCount: len(a.widePreview.imgDims),
		WidePreviewHydratedID:   a.widePreview.hydratedID,
		OpenStickersCount:       len(a.stickers.windows),
	}
	if a.panel != nil {
		snap.PanelVisible = a.panel.IsVisible()
	}
	if a.thumbs != nil {
		snap.ThumbsCount = len(a.thumbs.items)
		snap.ThumbsBytes = a.thumbs.totalBytes
		snap.ThumbsFailedCount = len(a.thumbs.failed)
	}
	if a.appIcons != nil {
		snap.AppIconsCount = len(a.appIcons.items)
		snap.AppIconsBytes = a.appIcons.totalBytes
		snap.AppIconsFailedCount = len(a.appIcons.failed)
	}
	if a.widePreview.images != nil {
		snap.WidePreviewImagesCount = len(a.widePreview.images.items)
		snap.WidePreviewImagesBytes = a.widePreview.images.totalBytes
	}
	return snap
}

func formatBytesIEC(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	if b < unit*unit {
		return fmt.Sprintf("%.2f KiB", float64(b)/unit)
	}
	return fmt.Sprintf("%.2f MiB", float64(b)/(unit*unit))
}

func formatMemoryReportText(r memReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "MyTieZ Memory Composition Report\n")
	fmt.Fprintf(&sb, "================================\n")
	fmt.Fprintf(&sb, "Time: %s  PID: %d  Uptime: %.1fs", r.Time, r.PID, r.UptimeSec)
	if r.ListenURL != "" {
		fmt.Fprintf(&sb, "  Listen: %s", r.ListenURL)
	}
	sb.WriteByte('\n')

	hasOSMetrics := r.After.OS.WorkingSetBytes > 0 || r.After.OS.PrivateCommitBytes > 0
	if r.Before != nil {
		b, af := r.Before, &r.After
		fmt.Fprintf(&sb, "\n[0] Action Applied: %s\n", r.Action)
		fmt.Fprintf(&sb, "  HeapAlloc:       %s -> %s\n", formatBytesIEC(b.Go.HeapAllocBytes), formatBytesIEC(af.Go.HeapAllocBytes))
		fmt.Fprintf(&sb, "  HeapRetained:    %s -> %s\n", formatBytesIEC(b.Go.HeapRetainedBytes), formatBytesIEC(af.Go.HeapRetainedBytes))
		fmt.Fprintf(&sb, "  GoActiveSys:     %s -> %s\n", formatBytesIEC(b.Go.GoActiveSysBytes), formatBytesIEC(af.Go.GoActiveSysBytes))
		if hasOSMetrics {
			fmt.Fprintf(&sb, "  OS WorkingSet:   %s -> %s\n", formatBytesIEC(b.OS.WorkingSetBytes), formatBytesIEC(af.OS.WorkingSetBytes))
			fmt.Fprintf(&sb, "  OS PrivateCommit:%s -> %s\n", formatBytesIEC(b.OS.PrivateCommitBytes), formatBytesIEC(af.OS.PrivateCommitBytes))
		}
	}

	s := r.After
	fmt.Fprintf(&sb, "\n[1] OS Process Memory (%s)\n", runtime.GOOS)
	if hasOSMetrics {
		fmt.Fprintf(&sb, "  WorkingSet (total physical):   %10s  (peak %s)\n", formatBytesIEC(s.OS.WorkingSetBytes), formatBytesIEC(s.OS.PeakWorkingSetBytes))
		fmt.Fprintf(&sb, "  PrivateCommit (pagefile):      %10s  (peak %s)\n", formatBytesIEC(s.OS.PrivateCommitBytes), formatBytesIEC(s.OS.PeakCommitBytes))
	} else {
		fmt.Fprintf(&sb, "  (OS process counters unavailable on %s)\n", runtime.GOOS)
	}

	g := s.Go
	fmt.Fprintf(&sb, "\n[2] Go Runtime Memory (runtime.MemStats)\n")
	fmt.Fprintf(&sb, "  GoActiveSys (Sys - Released):  %10s  (total Sys: %s)\n", formatBytesIEC(g.GoActiveSysBytes), formatBytesIEC(g.SysBytes))
	fmt.Fprintf(&sb, "  HeapAlloc (live Go objects):   %10s  (objects: %d)\n", formatBytesIEC(g.HeapAllocBytes), g.HeapObjects)
	fmt.Fprintf(&sb, "  HeapInuse (live spans):        %10s\n", formatBytesIEC(g.HeapInuseBytes))
	fmt.Fprintf(&sb, "  HeapIdle  (idle spans):        %10s  (returned: %s, unreturned: %s)\n",
		formatBytesIEC(g.HeapIdleBytes), formatBytesIEC(g.HeapReleasedBytes), formatBytesIEC(g.HeapRetainedBytes))
	fmt.Fprintf(&sb, "  StackInuse / StackSys:         %10s / %s  (goroutines: %d)\n",
		formatBytesIEC(g.StackInuseBytes), formatBytesIEC(g.StackSysBytes), g.Goroutines)
	fmt.Fprintf(&sb, "  RuntimeMeta (total Sys):       %10s  (MSpan=%s, MCache=%s, GC=%s, BuckHash=%s, Other=%s)\n",
		formatBytesIEC(g.RuntimeMetaSysBytes),
		formatBytesIEC(g.MSpanSysBytes),
		formatBytesIEC(g.MCacheSysBytes),
		formatBytesIEC(g.GCSysBytes),
		formatBytesIEC(g.BuckHashSysBytes),
		formatBytesIEC(g.OtherSysBytes),
	)
	limitText := "unlimited"
	if g.GOMEMLIMITBytes >= 0 && g.GOMEMLIMITBytes < math.MaxInt64 {
		limitText = formatBytesIEC(uint64(g.GOMEMLIMITBytes))
	}
	fmt.Fprintf(&sb, "  GC: NumGC=%d  NextGC=%s  GOGC=%d  GOMEMLIMIT=%s  GCCPU=%.4f\n",
		g.NumGC, formatBytesIEC(g.NextGCBytes), g.GOGCPercent, limitText, g.GCCPUFraction)

	fmt.Fprintf(&sb, "\n[3] Non-Go / Native / GPU / SQLite Estimate\n")
	if hasOSMetrics {
		fmt.Fprintf(&sb, "  OS PrivateCommit - GoActiveSys: ~%s  (GPU/Fonts, SQLite, native libs)\n",
			formatBytesIEC(s.NativeCommitApproxBytes))
	} else {
		fmt.Fprintf(&sb, "  (requires OS PrivateCommit counters)\n")
	}

	a := r.App
	fmt.Fprintf(&sb, "\n[4] MyTieZ App Retained State & Caches\n")
	if a.TimedOut {
		fmt.Fprintf(&sb, "  (UI thread snapshot timed out)\n")
	} else {
		fmt.Fprintf(&sb, "  PanelVisible: %v   Items: %d   SearchHits: %d   LoadedRev: %d\n",
			a.PanelVisible, a.ItemsCount, a.SearchHitsCount, a.LoadedRevision)
		fmt.Fprintf(&sb, "  ThumbsCache:     %4d items / %10s  (failed: %d)\n",
			a.ThumbsCount, formatBytesIEC(uint64(max(0, a.ThumbsBytes))), a.ThumbsFailedCount)
		fmt.Fprintf(&sb, "  AppIconsCache:   %4d items / %10s  (failed: %d)\n",
			a.AppIconsCount, formatBytesIEC(uint64(max(0, a.AppIconsBytes))), a.AppIconsFailedCount)
		fmt.Fprintf(&sb, "  WidePreview:     %4d items / %10s  (imgDims: %d, hydratedID: %d)\n",
			a.WidePreviewImagesCount, formatBytesIEC(uint64(max(0, a.WidePreviewImagesBytes))), a.WidePreviewImgDimsCount, a.WidePreviewHydratedID)
		fmt.Fprintf(&sb, "  RichSpanCache:   %4d entries\n", a.RichSpanCacheCount)
		fmt.Fprintf(&sb, "  RenderCache:     overflow=%d, relTime=%d\n", a.RenderOverflowCount, a.RenderRelTimeCount)
		fmt.Fprintf(&sb, "  TagRenderCache:  all=%d, widthCache=%d, metaCache=%d\n", a.TagAllCount, a.TagWidthCacheCount, a.TagMetaCacheCount)
		fmt.Fprintf(&sb, "  OpenStickers:    %d\n", a.OpenStickersCount)
	}

	base := r.ListenURL
	if base == "" {
		base = "http://" + defaultMemDebugAddr
	}
	fmt.Fprintf(&sb, "\n[5] Useful Endpoints\n")
	fmt.Fprintf(&sb, "  GC + FreeOSMemory:       %s/debug/mem?gc=1\n", base)
	fmt.Fprintf(&sb, "  GC + Shrink + Trim:      %s/debug/mem?gc=1&trim=1\n", base)
	fmt.Fprintf(&sb, "  JSON report:             %s/debug/mem?format=json\n", base)
	fmt.Fprintf(&sb, "  pprof index:             %s/debug/pprof/\n", base)
	fmt.Fprintf(&sb, "  pprof heap (text):       %s/debug/pprof/heap?debug=1\n", base)
	fmt.Fprintf(&sb, "  pprof allocs (text):     %s/debug/pprof/allocs?debug=1\n", base)
	fmt.Fprintf(&sb, "  pprof goroutine (text):  %s/debug/pprof/goroutine?debug=1\n", base)
	fmt.Fprintf(&sb, "  go tool pprof:           go tool pprof -http=:8081 %s/debug/pprof/heap\n", base)
	return sb.String()
}
