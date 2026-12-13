package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

type ClipKind string

const (
	KindText     ClipKind = "text"
	KindRichText ClipKind = "rich_text"
	KindURL      ClipKind = "url"
	KindCode     ClipKind = "code"
	KindImage    ClipKind = "image"
	KindFile     ClipKind = "file"
)

type SortMode string

const (
	SortActivity SortMode = "activity"
	SortCreated  SortMode = "created"
	SortLastUsed SortMode = "last_used"
	SortUsage    SortMode = "usage"
)

// NormalizeSortMode maps persisted or empty sort settings to a valid SortMode.
func NormalizeSortMode(raw string) SortMode {
	switch SortMode(strings.TrimSpace(raw)) {
	case SortCreated:
		return SortCreated
	case SortLastUsed:
		return SortLastUsed
	case SortUsage:
		return SortUsage
	default:
		return SortActivity
	}
}

type ClipItem struct {
	ID         int64
	Kind       ClipKind
	Hash       string
	Text       string
	HTML       string
	ImagePath  string
	Files      []string
	Preview    string
	SourceApp        string
	SourcePath       string
	OriginDeviceID   string
	OriginDeviceName string
	ByteSize         int64
	Pinned     bool
	Tags       []string
	UseCount   int
	CreatedAt  time.Time
	UpdatedAt  time.Time
	LastUsedAt time.Time
}

type SaveOptions struct {
	Deduplicate      bool
	MaxHistory       int
	SourceApp        string
	SourcePath       string
	OriginDeviceID   string
	OriginDeviceName string
	HTML             string
	Tags             []string
	PrecomputedHash  string
}

type Store struct {
	db          *sql.DB
	baseDir     string
	imageDir    string
	writeMu     sync.Mutex
	revision    atomic.Uint64
	tagRevision atomic.Uint64
}

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func (s *Store) Revision() uint64 {
	if s == nil {
		return 0
	}
	return s.revision.Load()
}

func (s *Store) TagRevision() uint64 {
	if s == nil {
		return 0
	}
	return s.tagRevision.Load()
}

func (s *Store) bumpRevision(tagsChanged bool) {
	if s == nil {
		return
	}
	s.revision.Add(1)
	if tagsChanged {
		s.tagRevision.Add(1)
	}
}

func defaultDataDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	return resolveDefaultDataDir(exe, os.Args[1:], standardDataDir)
}

func standardDataDir() (string, error) {
	return standardDataDirForOS(runtime.GOOS, os.UserConfigDir, os.UserCacheDir)
}

func standardDataDirForOS(goos string, userConfigDir, userCacheDir func() (string, error)) (string, error) {
	primary, fallback := userCacheDir, userConfigDir
	if goos == "darwin" {
		primary, fallback = userConfigDir, userCacheDir
	}
	base, err := primary()
	if err != nil || base == "" {
		base, err = fallback()
		if err != nil {
			return "", err
		}
	}
	if base == "" {
		return "", fmt.Errorf("empty user data directory")
	}
	return filepath.Join(base, "MyTieZ"), nil
}

// resolveDefaultDataDir switches to <exeDir>/data when running in portable mode
// (indicated by --portable, an adjacent data directory, or a portable marker file).
func resolveDefaultDataDir(exePath string, args []string, fallback func() (string, error)) (string, error) {
	if exePath != "" {
		if real, err := filepath.EvalSymlinks(exePath); err == nil {
			exePath = real
		}
		exeDir := filepath.Dir(exePath)
		if isPortableMode(exeDir, args) {
			return filepath.Join(exeDir, "data"), nil
		}
	}
	return fallback()
}

func isPortableMode(exeDir string, args []string) bool {
	if slices.Contains(args, "--portable") {
		return true
	}
	if info, err := os.Stat(filepath.Join(exeDir, "data")); err == nil && info.IsDir() {
		return true
	}
	for _, marker := range []string{"portable", ".portable"} {
		if info, err := os.Stat(filepath.Join(exeDir, marker)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func OpenStore(baseDir string) (*Store, error) {
	if baseDir == "" {
		var err error
		baseDir, err = defaultDataDir()
		if err != nil {
			return nil, err
		}
	}
	imageDir := filepath.Join(baseDir, "images")
	if err := os.MkdirAll(imageDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(baseDir, "mytiez.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	pragmas := []string{
		`PRAGMA journal_mode=WAL;`,
		`PRAGMA busy_timeout=5000;`,
		`PRAGMA synchronous=NORMAL;`,
		`PRAGMA cache_size=-2048;`,
		`PRAGMA temp_store=MEMORY;`,
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, err
		}
	}

	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	st := &Store{db: db, baseDir: baseDir, imageDir: imageDir}
	st.revision.Store(1)
	st.tagRevision.Store(1)
	return st, nil
}

func initSchema(db *sql.DB) error {
	const schema = `
CREATE TABLE IF NOT EXISTS clip_items (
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
	origin_device_id TEXT NOT NULL DEFAULT '',
	origin_device_name TEXT NOT NULL DEFAULT '',
	byte_size INTEGER NOT NULL DEFAULT 0,
	pinned INTEGER NOT NULL DEFAULT 0,
	pin_order INTEGER NOT NULL DEFAULT 0,
	tags_json TEXT NOT NULL DEFAULT '[]',
	use_count INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS app_settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	if err := ensureClipItemsColumns(db); err != nil {
		return err
	}
	const indexes = `
CREATE INDEX IF NOT EXISTS idx_clip_items_order ON clip_items(pinned DESC, pin_order ASC, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_clip_items_order_id ON clip_items(pinned DESC, pin_order ASC, updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_clip_items_kind_order ON clip_items(kind, pinned DESC, pin_order ASC, updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_clip_items_unpinned_recent ON clip_items(updated_at DESC, id DESC) WHERE pinned = 0;
CREATE INDEX IF NOT EXISTS idx_clip_items_kind_hash ON clip_items(kind, content_hash);
CREATE INDEX IF NOT EXISTS idx_clip_items_image_path ON clip_items(image_path) WHERE image_path != '';
CREATE INDEX IF NOT EXISTS idx_clip_items_tags ON clip_items(tags_json) WHERE tags_json != '[]' AND tags_json != '';
`
	_, err := db.Exec(indexes)
	return err
}

func ensureClipItemsColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(clip_items)`)
	if err != nil {
		return err
	}
	existing := make(map[string]struct{})
	for rows.Next() {
		var (
			cid         int
			name, ctype string
			notNull     int
			dfltValue   sql.NullString
			pk          int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		existing[name] = struct{}{}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	migrations := []struct {
		col string
		ddl string
	}{
		{"origin_device_id", `ALTER TABLE clip_items ADD COLUMN origin_device_id TEXT NOT NULL DEFAULT ''`},
		{"origin_device_name", `ALTER TABLE clip_items ADD COLUMN origin_device_name TEXT NOT NULL DEFAULT ''`},
	}
	for _, m := range migrations {
		if _, ok := existing[m.col]; ok {
			continue
		}
		if _, err := db.Exec(m.ddl); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) BaseDir() string {
	if s == nil {
		return ""
	}
	return s.baseDir
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// ShrinkMemory asks SQLite to release unused page cache memory.
func (s *Store) ShrinkMemory() {
	if s == nil || s.db == nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, _ = s.db.Exec(`PRAGMA shrink_memory;`)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRawItem(r rowScanner) (ClipItem, error) {
	var it ClipItem
	var kindStr, filesJSON, tagsJSON string
	var pinnedInt int
	var createdMs, updatedMs, lastUsedMs int64
	if err := r.Scan(
		&it.ID,
		&kindStr,
		&it.Hash,
		&it.Text,
		&it.HTML,
		&it.ImagePath,
		&filesJSON,
		&it.Preview,
		&it.SourceApp,
		&it.SourcePath,
		&it.OriginDeviceID,
		&it.OriginDeviceName,
		&it.ByteSize,
		&pinnedInt,
		&tagsJSON,
		&createdMs,
		&updatedMs,
		&it.UseCount,
		&lastUsedMs,
	); err != nil {
		return ClipItem{}, err
	}
	it.Kind = ClipKind(kindStr)
	it.Pinned = pinnedInt != 0
	it.CreatedAt = time.UnixMilli(createdMs)
	it.UpdatedAt = time.UnixMilli(updatedMs)
	if lastUsedMs > 0 {
		it.LastUsedAt = time.UnixMilli(lastUsedMs)
	}
	if filesJSON != "" && filesJSON != "[]" {
		_ = json.Unmarshal([]byte(filesJSON), &it.Files)
	}
	if tagsJSON != "" && tagsJSON != "[]" {
		_ = json.Unmarshal([]byte(tagsJSON), &it.Tags)
	}
	return it, nil
}

func scanItem(r rowScanner) (ClipItem, error) {
	it, err := scanRawItem(r)
	if err != nil {
		return ClipItem{}, err
	}
	if err := decryptItemFields(&it); err != nil {
		return ClipItem{}, err
	}
	return it, nil
}

func encryptSensitiveFields(text, html, preview string, sensitive bool) (string, string, string, error) {
	fn := decryptString
	if sensitive {
		fn = encryptString
	}
	outText, err := fn(text)
	if err != nil {
		return "", "", "", err
	}
	outHTML, err := fn(html)
	if err != nil {
		return "", "", "", err
	}
	outPreview, err := fn(preview)
	if err != nil {
		return "", "", "", err
	}
	return outText, outHTML, outPreview, nil
}

func decryptItemFields(it *ClipItem) error {
	if it == nil {
		return nil
	}
	var err error
	if it.Text, err = decryptString(it.Text); err != nil {
		return err
	}
	if it.HTML, err = decryptString(it.HTML); err != nil {
		return err
	}
	if it.Preview, err = decryptString(it.Preview); err != nil {
		return err
	}
	return nil
}
