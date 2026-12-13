package app

import (
	"bufio"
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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mytiez/internal/sys"
)

const (
	defaultMemDebugAddr  = "127.0.0.1:6060"
	memDebugAddrFileName = "pprof.addr"
	memDebugSubdirName   = "mem-debug"
	memRingCapacity      = 7200  // 2 hours at 1s interval in memory
	memMaxFileLines      = 28800 // ~8 hours per JSONL file (~6 MiB)
	memMaxSessionFiles   = 10    // keep latest 10 session files on disk
	memFlushEverySamples = 5     // periodic flush interval to minimize disk I/O
	memMaxEventLabelLen  = 120
	memJumpThreshold     = 4 << 20 // 4 MiB/s jump highlight threshold
)

var memDebugSampleInterval = time.Second

type memDebugState struct {
	listener net.Listener
	server   *http.Server
	addr     string
	addrFile string
	stopCh   chan struct{}
	stopOnce sync.Once
	rec      *memRecorder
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
	Time      string              `json:"time"`
	PID       int                 `json:"pid"`
	UptimeSec float64             `json:"uptime_sec"`
	ListenURL string              `json:"listen_url,omitempty"`
	LogFile   string              `json:"log_file,omitempty"`
	Action    string              `json:"action,omitempty"`
	Before    *memSample          `json:"before,omitempty"`
	After     memSample           `json:"after"`
	App       appMemorySnapshot   `json:"app"`
	Timeline  *memTimelineSummary `json:"timeline,omitempty"`
}

// memAppCounters holds lightweight UI-owned counters pushed on lifecycle events
// so the 1s background sampler never wakes the UI thread or interrupts frameIdle.
type memAppCounters struct {
	PanelVisible           bool
	ItemsCount             int
	ThumbsCount            int
	ThumbsBytes            int64
	WidePreviewImagesCount int
	WidePreviewImagesBytes int64
	OpenStickersCount      int
}

// memTimelinePoint is one 1-second (or lifecycle-event) sample persisted as JSONL.
type memTimelinePoint struct {
	TimeUnixMs       int64   `json:"t"`
	UptimeSec        float64 `json:"up"`
	WorkingSetBytes  uint64  `json:"ws"`
	PrivateCommit    uint64  `json:"priv"`
	GoActiveSys      uint64  `json:"go_sys"`
	HeapAlloc        uint64  `json:"heap"`
	HeapRetained     uint64  `json:"heap_ret"`
	NativeApprox     uint64  `json:"native"`
	HeapObjects      uint64  `json:"objs"`
	Goroutines       int     `json:"g"`
	NumGC            uint32  `json:"gc"`
	PanelVisible     bool    `json:"vis,omitempty"`
	ItemsCount       int     `json:"items,omitempty"`
	ThumbsCount      int     `json:"thumbs,omitempty"`
	ThumbsBytes      int64   `json:"thumbs_b,omitempty"`
	WidePreviewBytes int64   `json:"wide_b,omitempty"`
	OpenStickers     int     `json:"stickers,omitempty"`
	Event            string  `json:"ev,omitempty"`
}

type memSessionInfo struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	ModTime   string `json:"mod_time"`
	Current   bool   `json:"current,omitempty"`
}

type memHistoryPayload struct {
	Session   string             `json:"session"`
	Current   bool               `json:"current"`
	PID       int                `json:"pid"`
	GOOS      string             `json:"goos"`
	Interval  float64            `json:"interval_sec"`
	LogFile   string             `json:"log_file,omitempty"`
	ListenURL string             `json:"listen_url,omitempty"`
	Points    []memTimelinePoint `json:"points"`
	Sessions  []memSessionInfo   `json:"sessions,omitempty"`
}

type memMetricRange struct {
	StartBytes uint64 `json:"start_bytes"`
	PeakBytes  uint64 `json:"peak_bytes"`
	PeakTime   string `json:"peak_time,omitempty"`
	NowBytes   uint64 `json:"now_bytes"`
	DeltaBytes int64  `json:"delta_bytes"`
}

type memHiddenDrift struct {
	Available       bool   `json:"available"`
	FirstTime       string `json:"first_time,omitempty"`
	LastTime        string `json:"last_time,omitempty"`
	FirstPrivBytes  uint64 `json:"first_priv_bytes"`
	LastPrivBytes   uint64 `json:"last_priv_bytes"`
	DeltaPrivBytes  int64  `json:"delta_priv_bytes"`
	FirstHeapBytes  uint64 `json:"first_heap_bytes"`
	LastHeapBytes   uint64 `json:"last_heap_bytes"`
	DeltaHeapBytes  int64  `json:"delta_heap_bytes"`
	FirstNative     uint64 `json:"first_native_bytes"`
	LastNative      uint64 `json:"last_native_bytes"`
	DeltaNative     int64  `json:"delta_native_bytes"`
	WindowDurationS float64 `json:"window_duration_sec"`
}

type memEventDelta struct {
	Time          string `json:"time"`
	UptimeSec     float64 `json:"uptime_sec"`
	Event         string `json:"event"`
	PrevPrivBytes uint64 `json:"prev_priv_bytes"`
	PrivBytes     uint64 `json:"priv_bytes"`
	DeltaPriv     int64  `json:"delta_priv_bytes"`
	DeltaHeap     int64  `json:"delta_heap_bytes"`
	DeltaNative   int64  `json:"delta_native_bytes"`
	PanelVisible  bool   `json:"panel_visible"`
	OpenStickers  int    `json:"open_stickers"`
	CacheBytes    int64  `json:"cache_bytes"`
}

type memSpikeJump struct {
	Time         string  `json:"time"`
	UptimeSec    float64 `json:"uptime_sec"`
	PrevPriv     uint64  `json:"prev_priv_bytes"`
	PrivBytes    uint64  `json:"priv_bytes"`
	DeltaPriv    int64   `json:"delta_priv_bytes"`
	DeltaGoSys   int64   `json:"delta_go_sys_bytes"`
	DeltaHeap    int64   `json:"delta_heap_bytes"`
	DeltaNative  int64   `json:"delta_native_bytes"`
	PanelVisible bool    `json:"panel_visible"`
	OpenStickers int     `json:"open_stickers"`
	Event        string  `json:"event,omitempty"`
}

// memTimelineSummary condenses a 1s JSONL session into leak-diagnosis metrics
// designed for fast reading by agents (baseline drift, peaks, event deltas, spikes).
type memTimelineSummary struct {
	Session          string           `json:"session"`
	LogFile          string           `json:"log_file,omitempty"`
	Samples          int              `json:"samples"`
	DurationSec      float64          `json:"duration_sec"`
	StartTime        string           `json:"start_time,omitempty"`
	EndTime          string           `json:"end_time,omitempty"`
	PrivateCommit    memMetricRange   `json:"private_commit"`
	WorkingSet       memMetricRange   `json:"working_set"`
	NativeApprox     memMetricRange   `json:"native_approx"`
	GoActiveSys      memMetricRange   `json:"go_active_sys"`
	HeapAlloc        memMetricRange   `json:"heap_alloc"`
	GoroutinesMin    int              `json:"goroutines_min"`
	GoroutinesMax    int              `json:"goroutines_max"`
	GoroutinesNow    int              `json:"goroutines_now"`
	OpenStickersPeak int              `json:"open_stickers_peak"`
	CachePeakBytes   int64            `json:"cache_peak_bytes"`
	HiddenBaseline   memHiddenDrift   `json:"hidden_baseline"`
	TopEventDeltas   []memEventDelta  `json:"top_event_deltas,omitempty"`
	RecentEvents     []memEventDelta  `json:"recent_events,omitempty"`
	TopJumps         []memSpikeJump   `json:"top_jumps,omitempty"`
	Sessions         []memSessionInfo `json:"sessions,omitempty"`
}

type memRecorder struct {
	mu           sync.Mutex
	dir          string
	startedAt    time.Time
	pid          int
	file         *os.File
	bw           *bufio.Writer
	sessionName  string
	filePath     string
	fileLines    int
	pendingFlush int
	ring         []memTimelinePoint
	ringHead     int
	ringCount    int
	counters     memAppCounters
	closed       bool
	eventCh      chan string
	doneCh       chan struct{}
	started      bool
}

func newMemRecorder(baseDir string, startedAt time.Time) *memRecorder {
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	r := &memRecorder{
		startedAt: startedAt,
		pid:       os.Getpid(),
		ring:      make([]memTimelinePoint, memRingCapacity),
		eventCh:   make(chan string, 32),
	}
	if baseDir != "" {
		dir := filepath.Join(baseDir, memDebugSubdirName)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			r.dir = dir
			r.openNewFileLocked(startedAt)
		} else {
			log.Printf("create mem-debug dir %s: %v", dir, err)
		}
	}
	return r
}

func (r *memRecorder) openNewFileLocked(now time.Time) {
	if r.dir == "" {
		return
	}
	if r.bw != nil {
		_ = r.bw.Flush()
		r.bw = nil
	}
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
	baseName := fmt.Sprintf("mem-%s-pid%d", now.Format("20060102-150405"), r.pid)
	name := baseName + ".jsonl"
	path := filepath.Join(r.dir, name)
	for suffix := 1; suffix < 100; suffix++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		name = fmt.Sprintf("%s-%d.jsonl", baseName, suffix)
		path = filepath.Join(r.dir, name)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("open mem-debug log %s: %v", path, err)
		return
	}
	r.file = f
	r.bw = bufio.NewWriterSize(f, 8*1024)
	r.sessionName = name
	r.filePath = path
	r.fileLines = 0
	r.pendingFlush = 0
	pruneOldMemSessionFiles(r.dir, memMaxSessionFiles, name)
}

func pruneOldMemSessionFiles(dir string, keep int, activeName string) {
	if dir == "" || keep <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fileItem struct {
		name string
		mod  time.Time
	}
	var files []fileItem
	for _, e := range entries {
		if e.IsDir() || !isValidMemSessionName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, fileItem{name: e.Name(), mod: info.ModTime()})
	}
	if len(files) <= keep {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		if !files[i].mod.Equal(files[j].mod) {
			return files[i].mod.After(files[j].mod)
		}
		return files[i].name > files[j].name
	})
	for _, f := range files[keep:] {
		if f.name == activeName {
			continue
		}
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}

func isValidMemSessionName(name string) bool {
	if name == "" || filepath.Base(name) != name {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	return strings.HasPrefix(name, "mem-") && strings.HasSuffix(name, ".jsonl")
}

func sanitizeMemEventLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s)
	runes := []rune(s)
	if len(runes) > memMaxEventLabelLen {
		s = string(runes[:memMaxEventLabelLen])
	}
	return s
}

func (r *memRecorder) start(stopCh <-chan struct{}, interval time.Duration) {
	if r == nil {
		return
	}
	if interval <= 0 {
		interval = time.Second
	}
	r.mu.Lock()
	if r.started || r.closed {
		r.mu.Unlock()
		return
	}
	r.started = true
	doneCh := make(chan struct{})
	r.doneCh = doneCh
	r.mu.Unlock()

	r.sample("start")

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case ev := <-r.eventCh:
				r.sample(ev)
			case <-ticker.C:
				r.sample("")
			}
		}
	}()
}

func (r *memRecorder) setCounters(c memAppCounters) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.counters = c
	r.mu.Unlock()
}

func (r *memRecorder) enqueueEvent(event string) {
	if r == nil {
		return
	}
	ev := sanitizeMemEventLabel(event)
	if ev == "" {
		return
	}
	select {
	case r.eventCh <- ev:
	default:
	}
}

func (r *memRecorder) sample(event string) memTimelinePoint {
	if r == nil {
		return memTimelinePoint{}
	}
	ev := sanitizeMemEventLabel(event)
	s := sampleProcessAndGoMemory()
	now := time.Now()

	r.mu.Lock()
	defer r.mu.Unlock()

	uptime := 0.0
	if !r.startedAt.IsZero() {
		uptime = math.Round(now.Sub(r.startedAt).Seconds()*100) / 100
		if uptime < 0 {
			uptime = 0
		}
	}
	pt := memTimelinePoint{
		TimeUnixMs:       now.UnixMilli(),
		UptimeSec:        uptime,
		WorkingSetBytes:  s.OS.WorkingSetBytes,
		PrivateCommit:    s.OS.PrivateCommitBytes,
		GoActiveSys:      s.Go.GoActiveSysBytes,
		HeapAlloc:        s.Go.HeapAllocBytes,
		HeapRetained:     s.Go.HeapRetainedBytes,
		NativeApprox:     s.NativeCommitApproxBytes,
		HeapObjects:      s.Go.HeapObjects,
		Goroutines:       s.Go.Goroutines,
		NumGC:            s.Go.NumGC,
		PanelVisible:     r.counters.PanelVisible,
		ItemsCount:       r.counters.ItemsCount,
		ThumbsCount:      r.counters.ThumbsCount,
		ThumbsBytes:      max(0, r.counters.ThumbsBytes),
		WidePreviewBytes: max(0, r.counters.WidePreviewImagesBytes),
		OpenStickers:     r.counters.OpenStickersCount,
		Event:            ev,
	}

	if len(r.ring) > 0 {
		idx := (r.ringHead + r.ringCount) % len(r.ring)
		r.ring[idx] = pt
		if r.ringCount < len(r.ring) {
			r.ringCount++
		} else {
			r.ringHead = (r.ringHead + 1) % len(r.ring)
		}
	}

	if !r.closed && r.bw != nil {
		if line, err := json.Marshal(pt); err == nil {
			_, _ = r.bw.Write(line)
			_ = r.bw.WriteByte('\n')
			r.fileLines++
			r.pendingFlush++
			if ev != "" || r.pendingFlush >= memFlushEverySamples {
				_ = r.bw.Flush()
				r.pendingFlush = 0
			}
			if r.fileLines >= memMaxFileLines {
				r.openNewFileLocked(now)
			}
		}
	}
	return pt
}

func (r *memRecorder) flush() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.bw != nil {
		_ = r.bw.Flush()
		r.pendingFlush = 0
	}
	r.mu.Unlock()
}

func (r *memRecorder) close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	doneCh := r.doneCh
	r.mu.Unlock()
	if doneCh != nil {
		<-doneCh
	}
	r.mu.Lock()
	r.closed = true
	if r.bw != nil {
		_ = r.bw.Flush()
		r.bw = nil
	}
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
	r.mu.Unlock()
}

func (r *memRecorder) currentInfo() (sessionName, filePath string) {
	if r == nil {
		return "", ""
	}
	r.mu.Lock()
	sessionName = r.sessionName
	filePath = r.filePath
	r.mu.Unlock()
	return sessionName, filePath
}

func (r *memRecorder) snapshotRing(sinceUnixMs int64, limit int) []memTimelinePoint {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ringCount == 0 {
		return nil
	}
	out := make([]memTimelinePoint, 0, r.ringCount)
	for i := 0; i < r.ringCount; i++ {
		pt := r.ring[(r.ringHead+i)%len(r.ring)]
		if sinceUnixMs > 0 && pt.TimeUnixMs <= sinceUnixMs {
			continue
		}
		out = append(out, pt)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (r *memRecorder) listSessions() []memSessionInfo {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	dir := r.dir
	cur := r.sessionName
	if r.bw != nil {
		_ = r.bw.Flush()
		r.pendingFlush = 0
	}
	r.mu.Unlock()

	if dir == "" {
		if cur == "" {
			cur = "live-memory"
		}
		return []memSessionInfo{{Name: cur, Current: true}}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type item struct {
		info memSessionInfo
		mod  time.Time
	}
	var list []item
	for _, e := range entries {
		if e.IsDir() || !isValidMemSessionName(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, item{
			info: memSessionInfo{
				Name:      e.Name(),
				SizeBytes: fi.Size(),
				ModTime:   fi.ModTime().Format(time.RFC3339),
				Current:   e.Name() == cur,
			},
			mod: fi.ModTime(),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].info.Current != list[j].info.Current {
			return list[i].info.Current
		}
		if !list[i].mod.Equal(list[j].mod) {
			return list[i].mod.After(list[j].mod)
		}
		return list[i].info.Name > list[j].info.Name
	})
	out := make([]memSessionInfo, len(list))
	for i, it := range list {
		out[i] = it.info
	}
	return out
}

func readMemSessionFile(path string, sinceUnixMs int64, limit int) ([]memTimelinePoint, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 512*1024)
	var pts []memTimelinePoint
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var pt memTimelinePoint
		if err := json.Unmarshal([]byte(line), &pt); err != nil {
			continue
		}
		if sinceUnixMs > 0 && pt.TimeUnixMs <= sinceUnixMs {
			continue
		}
		pts = append(pts, pt)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if limit > 0 && len(pts) > limit {
		pts = pts[len(pts)-limit:]
	}
	return pts, nil
}

func (r *memRecorder) loadSession(session string, sinceUnixMs int64, limit int) (pts []memTimelinePoint, resolvedName string, filePath string, isCurrent bool, err error) {
	if r == nil {
		return nil, "live-memory", "", true, nil
	}
	r.mu.Lock()
	dir := r.dir
	curName := r.sessionName
	curPath := r.filePath
	fileLines := r.fileLines
	ringCount := r.ringCount
	r.mu.Unlock()

	if session == "" || session == "current" || session == curName || (curName == "" && session == "live-memory") {
		if curName == "" {
			curName = "live-memory"
		}
		if sinceUnixMs == 0 && curPath != "" && fileLines > ringCount {
			r.flush()
			if diskPts, readErr := readMemSessionFile(curPath, sinceUnixMs, limit); readErr == nil {
				return diskPts, curName, curPath, true, nil
			}
		}
		return r.snapshotRing(sinceUnixMs, limit), curName, curPath, true, nil
	}

	if !isValidMemSessionName(session) {
		return nil, "", "", false, fmt.Errorf("invalid session name")
	}
	if dir == "" {
		return nil, "", "", false, os.ErrNotExist
	}
	target := filepath.Join(dir, session)
	pts, err = readMemSessionFile(target, sinceUnixMs, limit)
	if err != nil {
		return nil, "", "", false, err
	}
	return pts, session, target, false, nil
}

func summarizeMemTimeline(session, logFile string, pts []memTimelinePoint, sessions []memSessionInfo) *memTimelineSummary {
	sum := &memTimelineSummary{
		Session:  session,
		LogFile:  logFile,
		Samples:  len(pts),
		Sessions: sessions,
	}
	if len(pts) == 0 {
		return sum
	}
	first, last := pts[0], pts[len(pts)-1]
	sum.StartTime = time.UnixMilli(first.TimeUnixMs).Format("15:04:05")
	sum.EndTime = time.UnixMilli(last.TimeUnixMs).Format("15:04:05")
	if last.TimeUnixMs > first.TimeUnixMs {
		sum.DurationSec = math.Round(float64(last.TimeUnixMs-first.TimeUnixMs)/10.0) / 100.0
	}

	buildRange := func(get func(memTimelinePoint) uint64) memMetricRange {
		startV := get(first)
		nowV := get(last)
		peakV := startV
		peakTs := first.TimeUnixMs
		for _, p := range pts[1:] {
			v := get(p)
			if v > peakV {
				peakV = v
				peakTs = p.TimeUnixMs
			}
		}
		return memMetricRange{
			StartBytes: startV,
			PeakBytes:  peakV,
			PeakTime:   time.UnixMilli(peakTs).Format("15:04:05"),
			NowBytes:   nowV,
			DeltaBytes: int64(nowV) - int64(startV),
		}
	}

	sum.PrivateCommit = buildRange(func(p memTimelinePoint) uint64 { return p.PrivateCommit })
	sum.WorkingSet = buildRange(func(p memTimelinePoint) uint64 { return p.WorkingSetBytes })
	sum.NativeApprox = buildRange(func(p memTimelinePoint) uint64 { return p.NativeApprox })
	sum.GoActiveSys = buildRange(func(p memTimelinePoint) uint64 { return p.GoActiveSys })
	sum.HeapAlloc = buildRange(func(p memTimelinePoint) uint64 { return p.HeapAlloc })

	sum.GoroutinesMin = first.Goroutines
	sum.GoroutinesMax = first.Goroutines
	sum.GoroutinesNow = last.Goroutines

	var (
		firstHiddenIdx = -1
		lastHiddenIdx  = -1
		allEvents      []memEventDelta
		jumps          []memSpikeJump
		prevEvIdx      = -1
	)
	for i, p := range pts {
		if p.Goroutines < sum.GoroutinesMin {
			sum.GoroutinesMin = p.Goroutines
		}
		if p.Goroutines > sum.GoroutinesMax {
			sum.GoroutinesMax = p.Goroutines
		}
		if p.OpenStickers > sum.OpenStickersPeak {
			sum.OpenStickersPeak = p.OpenStickers
		}
		if cacheB := p.ThumbsBytes + p.WidePreviewBytes; cacheB > sum.CachePeakBytes {
			sum.CachePeakBytes = cacheB
		}
		// Hidden baseline excludes the initial "start" sample before first UI warmup
		// and focuses on settled hidden points (panel hidden, 0 stickers).
		if !p.PanelVisible && p.OpenStickers == 0 && p.Event != "start" {
			if firstHiddenIdx < 0 {
				firstHiddenIdx = i
			}
			lastHiddenIdx = i
		}
		if p.Event != "" {
			baseIdx := prevEvIdx
			if baseIdx < 0 && i > 0 {
				baseIdx = i - 1
			}
			var prev memTimelinePoint
			if baseIdx >= 0 {
				prev = pts[baseIdx]
			} else {
				prev = p
			}
			allEvents = append(allEvents, memEventDelta{
				Time:          time.UnixMilli(p.TimeUnixMs).Format("15:04:05"),
				UptimeSec:     p.UptimeSec,
				Event:         p.Event,
				PrevPrivBytes: prev.PrivateCommit,
				PrivBytes:     p.PrivateCommit,
				DeltaPriv:     int64(p.PrivateCommit) - int64(prev.PrivateCommit),
				DeltaHeap:     int64(p.HeapAlloc) - int64(prev.HeapAlloc),
				DeltaNative:   int64(p.NativeApprox) - int64(prev.NativeApprox),
				PanelVisible:  p.PanelVisible,
				OpenStickers:  p.OpenStickers,
				CacheBytes:    p.ThumbsBytes + p.WidePreviewBytes,
			})
			prevEvIdx = i
		}
		if i > 0 {
			prev := pts[i-1]
			dPriv := int64(p.PrivateCommit) - int64(prev.PrivateCommit)
			if dPriv >= memJumpThreshold || dPriv <= -memJumpThreshold {
				jumps = append(jumps, memSpikeJump{
					Time:         time.UnixMilli(p.TimeUnixMs).Format("15:04:05"),
					UptimeSec:    p.UptimeSec,
					PrevPriv:     prev.PrivateCommit,
					PrivBytes:    p.PrivateCommit,
					DeltaPriv:    dPriv,
					DeltaGoSys:   int64(p.GoActiveSys) - int64(prev.GoActiveSys),
					DeltaHeap:    int64(p.HeapAlloc) - int64(prev.HeapAlloc),
					DeltaNative:  int64(p.NativeApprox) - int64(prev.NativeApprox),
					PanelVisible: p.PanelVisible,
					OpenStickers: p.OpenStickers,
					Event:        p.Event,
				})
			}
		}
	}

	if firstHiddenIdx >= 0 && lastHiddenIdx > firstHiddenIdx {
		fh, lh := pts[firstHiddenIdx], pts[lastHiddenIdx]
		sum.HiddenBaseline = memHiddenDrift{
			Available:       true,
			FirstTime:       time.UnixMilli(fh.TimeUnixMs).Format("15:04:05"),
			LastTime:        time.UnixMilli(lh.TimeUnixMs).Format("15:04:05"),
			FirstPrivBytes:  fh.PrivateCommit,
			LastPrivBytes:   lh.PrivateCommit,
			DeltaPrivBytes:  int64(lh.PrivateCommit) - int64(fh.PrivateCommit),
			FirstHeapBytes:  fh.HeapAlloc,
			LastHeapBytes:   lh.HeapAlloc,
			DeltaHeapBytes:  int64(lh.HeapAlloc) - int64(fh.HeapAlloc),
			FirstNative:     fh.NativeApprox,
			LastNative:      lh.NativeApprox,
			DeltaNative:     int64(lh.NativeApprox) - int64(fh.NativeApprox),
			WindowDurationS: math.Round(float64(lh.TimeUnixMs-fh.TimeUnixMs)/10.0) / 100.0,
		}
	}

	if len(allEvents) > 0 {
		const maxRecent = 12
		if len(allEvents) > maxRecent {
			sum.RecentEvents = append([]memEventDelta(nil), allEvents[len(allEvents)-maxRecent:]...)
		} else {
			sum.RecentEvents = append([]memEventDelta(nil), allEvents...)
		}

		ranked := append([]memEventDelta(nil), allEvents...)
		sort.SliceStable(ranked, func(i, j int) bool {
			ai := ranked[i].DeltaPriv
			if ai < 0 {
				ai = -ai
			}
			aj := ranked[j].DeltaPriv
			if aj < 0 {
				aj = -aj
			}
			return ai > aj
		})
		const maxTopEvents = 8
		if len(ranked) > maxTopEvents {
			ranked = ranked[:maxTopEvents]
		}
		sum.TopEventDeltas = ranked
	}

	if len(jumps) > 0 {
		sort.SliceStable(jumps, func(i, j int) bool {
			ai := jumps[i].DeltaPriv
			if ai < 0 {
				ai = -ai
			}
			aj := jumps[j].DeltaPriv
			if aj < 0 {
				aj = -aj
			}
			return ai > aj
		})
		const maxTopJumps = 10
		if len(jumps) > maxTopJumps {
			jumps = jumps[:maxTopJumps]
		}
		sum.TopJumps = jumps
	}

	return sum
}

func formatSignedBytesIEC(d int64) string {
	if d >= 0 {
		return "+" + formatBytesIEC(uint64(d))
	}
	return "-" + formatBytesIEC(uint64(-d))
}

func formatTimelineSummaryText(sum *memTimelineSummary) string {
	if sum == nil {
		return "No timeline samples recorded.\n"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Session: %s  Samples: %d  Duration: %.1fs (%s -> %s)\n",
		sum.Session, sum.Samples, sum.DurationSec, sum.StartTime, sum.EndTime)
	if sum.LogFile != "" {
		fmt.Fprintf(&sb, "LogFile: %s\n", sum.LogFile)
	}
	if sum.Samples == 0 {
		return sb.String()
	}

	writeRange := func(label string, r memMetricRange) {
		fmt.Fprintf(&sb, "  %-14s start=%10s  peak=%10s (@%s)  now=%10s  (%s)\n",
			label+":", formatBytesIEC(r.StartBytes), formatBytesIEC(r.PeakBytes), r.PeakTime,
			formatBytesIEC(r.NowBytes), formatSignedBytesIEC(r.DeltaBytes))
	}
	writeRange("PrivateCommit", sum.PrivateCommit)
	writeRange("WorkingSet", sum.WorkingSet)
	writeRange("NativeApprox", sum.NativeApprox)
	writeRange("GoActiveSys", sum.GoActiveSys)
	writeRange("HeapAlloc", sum.HeapAlloc)
	fmt.Fprintf(&sb, "  Goroutines:    min=%d  max=%d  now=%d   OpenStickersPeak=%d   CachePeak=%s\n",
		sum.GoroutinesMin, sum.GoroutinesMax, sum.GoroutinesNow, sum.OpenStickersPeak,
		formatBytesIEC(uint64(max(0, sum.CachePeakBytes))))

	if hb := sum.HiddenBaseline; hb.Available {
		fmt.Fprintf(&sb, "  HiddenDrift (%.0fs, %s -> %s): Priv %s -> %s (%s) | Native %s | Heap %s\n",
			hb.WindowDurationS, hb.FirstTime, hb.LastTime,
			formatBytesIEC(hb.FirstPrivBytes), formatBytesIEC(hb.LastPrivBytes), formatSignedBytesIEC(hb.DeltaPrivBytes),
			formatSignedBytesIEC(hb.DeltaNative), formatSignedBytesIEC(hb.DeltaHeapBytes))
	}
	if len(sum.TopEventDeltas) > 0 {
		fmt.Fprintf(&sb, "  Top Event Deltas (by |dPriv|):\n")
		for _, e := range sum.TopEventDeltas {
			fmt.Fprintf(&sb, "    %s (+%5.1fs) %-18s Priv %10s (%9s) | Native %9s | Heap %9s | vis=%v st=%d\n",
				e.Time, e.UptimeSec, e.Event, formatBytesIEC(e.PrivBytes), formatSignedBytesIEC(e.DeltaPriv),
				formatSignedBytesIEC(e.DeltaNative), formatSignedBytesIEC(e.DeltaHeap), e.PanelVisible, e.OpenStickers)
		}
	}
	if len(sum.TopJumps) > 0 {
		fmt.Fprintf(&sb, "  Top 1s Jumps (|dPriv| >= 4 MiB):\n")
		for _, j := range sum.TopJumps {
			evTag := ""
			if j.Event != "" {
				evTag = " [" + j.Event + "]"
			}
			fmt.Fprintf(&sb, "    %s (+%5.1fs) Priv %10s -> %10s (%9s) | GoSys %9s | Native %9s | vis=%v st=%d%s\n",
				j.Time, j.UptimeSec, formatBytesIEC(j.PrevPriv), formatBytesIEC(j.PrivBytes), formatSignedBytesIEC(j.DeltaPriv),
				formatSignedBytesIEC(j.DeltaGoSys), formatSignedBytesIEC(j.DeltaNative), j.PanelVisible, j.OpenStickers, evTag)
		}
	}
	if len(sum.Sessions) > 1 {
		fmt.Fprintf(&sb, "  Persisted Sessions (%d):\n", len(sum.Sessions))
		for _, s := range sum.Sessions {
			mark := " "
			if s.Current {
				mark = "*"
			}
			fmt.Fprintf(&sb, "   %s %s (%s)\n", mark, s.Name, formatBytesIEC(uint64(max(0, s.SizeBytes))))
		}
	}
	return sb.String()
}

func (a *clipApp) syncMemDebugAppCounters() {
	if a == nil || a.memDebug.rec == nil {
		return
	}
	c := memAppCounters{
		ItemsCount:        len(a.items),
		OpenStickersCount: len(a.stickers.windows),
	}
	if a.panel != nil {
		c.PanelVisible = a.panel.IsVisible()
	}
	if a.thumbs != nil {
		c.ThumbsCount = len(a.thumbs.items)
		c.ThumbsBytes = a.thumbs.totalBytes
	}
	if a.widePreview.images != nil {
		c.WidePreviewImagesCount = len(a.widePreview.images.items)
		c.WidePreviewImagesBytes = a.widePreview.images.totalBytes
	}
	a.memDebug.rec.setCounters(c)
}

func (a *clipApp) recordMemDebugEvent(event string) {
	if a == nil || a.memDebug.rec == nil {
		return
	}
	a.syncMemDebugAppCounters()
	a.memDebug.rec.enqueueEvent(event)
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

	baseDir := ""
	if a.store != nil {
		baseDir = a.store.BaseDir()
	}
	rec := newMemRecorder(baseDir, startedAt)

	a.memDebug = memDebugState{
		listener: ln,
		addr:     actualAddr,
		stopCh:   stopCh,
		rec:      rec,
	}
	a.syncMemDebugAppCounters()
	rec.start(stopCh, memDebugSampleInterval)

	srv := &http.Server{
		Handler:           a.newMemDebugHandlerWithInfo(listenURL, startedAt, stopCh),
		ReadHeaderTimeout: 5 * time.Second,
	}
	a.memDebug.server = srv

	if baseDir != "" {
		addrFile := filepath.Join(baseDir, memDebugAddrFileName)
		if err := os.WriteFile(addrFile, []byte(listenURL+"\n"), 0o600); err == nil {
			a.memDebug.addrFile = addrFile
		}
	}

	_, logPath := rec.currentInfo()
	log.Printf("memory debug server listening at %s/debug/mem (summary: %s/debug/mem/summary, log: %s)", listenURL, listenURL, logPath)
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
	if a.memDebug.rec != nil {
		a.memDebug.rec.close()
		a.memDebug.rec = nil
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
	mux.HandleFunc("/debug/mem/summary", func(w http.ResponseWriter, r *http.Request) {
		a.handleMemSummary(w, r)
	})
	mux.HandleFunc("/debug/mem/history", func(w http.ResponseWriter, r *http.Request) {
		a.handleMemHistory(w, r, listenURL)
	})
	mux.HandleFunc("/debug/mem/mark", func(w http.ResponseWriter, r *http.Request) {
		a.handleMemMark(w, r)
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
	if report.Action != "" && a != nil && a.memDebug.rec != nil {
		a.memDebug.rec.sample(report.Action)
		report.Timeline = a.currentTimelineSummary()
	}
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

func (a *clipApp) currentTimelineSummary() *memTimelineSummary {
	if a == nil || a.memDebug.rec == nil {
		return nil
	}
	pts, name, filePath, _, err := a.memDebug.rec.loadSession("", 0, 0)
	if err != nil || len(pts) == 0 {
		return nil
	}
	return summarizeMemTimeline(name, filePath, pts, a.memDebug.rec.listSessions())
}

func (a *clipApp) handleMemSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	session := strings.TrimSpace(q.Get("session"))
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))

	var rec *memRecorder
	if a != nil {
		rec = a.memDebug.rec
	}
	pts, name, filePath, _, err := rec.loadSession(session, 0, 0)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sum := summarizeMemTimeline(name, filePath, pts, rec.listSessions())
	w.Header().Set("Cache-Control", "no-store")
	if format == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method == http.MethodHead {
			return
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sum)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(formatTimelineSummaryText(sum)))
}

func (a *clipApp) buildHistoryPayload(session string, sinceUnixMs int64, limit int, listenURL string) (memHistoryPayload, string, error) {
	var rec *memRecorder
	if a != nil {
		rec = a.memDebug.rec
	}
	pts, name, filePath, isCurrent, err := rec.loadSession(session, sinceUnixMs, limit)
	if err != nil {
		return memHistoryPayload{}, "", err
	}
	if pts == nil {
		pts = []memTimelinePoint{}
	}
	return memHistoryPayload{
		Session:   name,
		Current:   isCurrent,
		PID:       os.Getpid(),
		GOOS:      runtime.GOOS,
		Interval:  memDebugSampleInterval.Seconds(),
		LogFile:   filePath,
		ListenURL: listenURL,
		Points:    pts,
		Sessions:  rec.listSessions(),
	}, filePath, nil
}

func (a *clipApp) handleMemHistory(w http.ResponseWriter, r *http.Request, listenURL string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	session := strings.TrimSpace(q.Get("session"))
	since, _ := strconv.ParseInt(strings.TrimSpace(q.Get("since")), 10, 64)
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))

	payload, _, err := a.buildHistoryPayload(session, since, limit, listenURL)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func (a *clipApp) handleMemMark(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	label := sanitizeMemEventLabel(r.URL.Query().Get("label"))
	if label == "" {
		label = "manual"
	}
	ev := "mark:" + label
	var pt memTimelinePoint
	if a != nil && a.memDebug.rec != nil {
		pt = a.memDebug.rec.sample(ev)
	} else {
		s := sampleProcessAndGoMemory()
		pt = memTimelinePoint{
			TimeUnixMs:      time.Now().UnixMilli(),
			WorkingSetBytes: s.OS.WorkingSetBytes,
			PrivateCommit:   s.OS.PrivateCommitBytes,
			GoActiveSys:     s.Go.GoActiveSysBytes,
			HeapAlloc:       s.Go.HeapAllocBytes,
			HeapRetained:    s.Go.HeapRetainedBytes,
			NativeApprox:    s.NativeCommitApproxBytes,
			HeapObjects:     s.Go.HeapObjects,
			Goroutines:      s.Go.Goroutines,
			NumGC:           s.Go.NumGC,
			Event:           ev,
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(pt)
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
	var logFile string
	if a != nil && a.memDebug.rec != nil {
		_, logFile = a.memDebug.rec.currentInfo()
	}

	return memReport{
		Time:      time.Now().Format(time.RFC3339),
		PID:       os.Getpid(),
		UptimeSec: uptimeSec,
		ListenURL: listenURL,
		LogFile:   logFile,
		Action:    action,
		Before:    before,
		After:     after,
		App:       appSnap,
		Timeline:  a.currentTimelineSummary(),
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
	if a.memDebug.rec != nil {
		a.memDebug.rec.setCounters(memAppCounters{
			PanelVisible:           snap.PanelVisible,
			ItemsCount:             snap.ItemsCount,
			ThumbsCount:            snap.ThumbsCount,
			ThumbsBytes:            snap.ThumbsBytes,
			WidePreviewImagesCount: snap.WidePreviewImagesCount,
			WidePreviewImagesBytes: snap.WidePreviewImagesBytes,
			OpenStickersCount:      snap.OpenStickersCount,
		})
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
	if r.LogFile != "" {
		fmt.Fprintf(&sb, "Timeline Log: %s\n", r.LogFile)
	}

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

	if r.Timeline != nil && r.Timeline.Samples > 0 {
		fmt.Fprintf(&sb, "\n[5] Persisted 1s Timeline Summary\n")
		sb.WriteString(formatTimelineSummaryText(r.Timeline))
	}

	base := r.ListenURL
	if base == "" {
		base = "http://" + defaultMemDebugAddr
	}
	fmt.Fprintf(&sb, "\n[6] Useful Endpoints\n")
	fmt.Fprintf(&sb, "  Timeline Summary:        %s/debug/mem/summary  (?session=...&format=json)\n", base)
	fmt.Fprintf(&sb, "  Timeline History JSON:   %s/debug/mem/history  (?session=...&since=...&limit=...)\n", base)
	fmt.Fprintf(&sb, "  Add Event Marker:        %s/debug/mem/mark?label=step1\n", base)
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
