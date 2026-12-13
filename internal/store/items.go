package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// UpdateTextOptions controls sensitive-content re-detection during UpdateText.
type UpdateTextOptions struct {
	PrivacyProtection  bool
	PrivacyKinds       []string
	PrivacyCustomRules string
}

func (s *Store) UpsertText(text string) (ClipItem, error) {
	return s.SaveText(text, SaveOptions{Deduplicate: true})
}

func (s *Store) UpsertImage(pngData []byte) (ClipItem, error) {
	return s.SaveImage(pngData, SaveOptions{Deduplicate: true})
}

func (s *Store) UpsertFiles(paths []string) (ClipItem, error) {
	return s.SaveFiles(paths, SaveOptions{Deduplicate: true})
}

func (s *Store) SaveText(text string, opts SaveOptions) (ClipItem, error) {
	if strings.TrimSpace(text) == "" {
		return ClipItem{}, fmt.Errorf("empty text")
	}
	kind := DetectTextKind(text)
	if opts.HTML != "" {
		kind = KindRichText
	}
	hash := opts.PrecomputedHash
	if hash == "" {
		hash = TextContentHash(text, opts.HTML)
	}
	return s.save(ClipItem{
		Kind:     kind,
		Hash:     hash,
		Text:     text,
		HTML:     opts.HTML,
		Preview:  makeTextPreview(text),
		ByteSize: int64(len(text) + len(opts.HTML)),
	}, opts, nil)
}

func (s *Store) SaveImage(pngData []byte, opts SaveOptions) (ClipItem, error) {
	if len(pngData) == 0 {
		return ClipItem{}, fmt.Errorf("empty image")
	}
	h := opts.PrecomputedHash
	if h == "" {
		h = hashBytes(pngData)
	}
	imgPath := filepath.Join(s.imageDir, h+".png")
	preview := formatBytes(int64(len(pngData)))
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(pngData)); err == nil {
		preview = fmt.Sprintf("%d × %d · %s", cfg.Width, cfg.Height, formatBytes(int64(len(pngData))))
	}
	return s.save(ClipItem{
		Kind:      KindImage,
		Hash:      h,
		ImagePath: imgPath,
		Preview:   preview,
		ByteSize:  int64(len(pngData)),
	}, opts, pngData)
}

func (s *Store) SaveFiles(paths []string, opts SaveOptions) (ClipItem, error) {
	clean := cleanFilePaths(paths)
	if len(clean) == 0 {
		return ClipItem{}, fmt.Errorf("empty file list")
	}
	h := opts.PrecomputedHash
	if h == "" {
		var err error
		h, err = FilesContentHash(clean)
		if err != nil {
			return ClipItem{}, err
		}
	}
	names := make([]string, 0, len(clean))
	for _, p := range clean {
		names = append(names, filepath.Base(p))
	}
	return s.save(ClipItem{
		Kind:     KindFile,
		Hash:     h,
		Files:    clean,
		Preview:  strings.Join(names, ", "),
		ByteSize: int64(len(clean)),
	}, opts, nil)
}

func (s *Store) save(item ClipItem, opts SaveOptions, imageData []byte) (ClipItem, error) {
	now := time.Now().UnixMilli()
	filesJSON := "[]"
	if len(item.Files) > 0 {
		b, err := json.Marshal(item.Files)
		if err != nil {
			return ClipItem{}, err
		}
		filesJSON = string(b)
	}
	sourceApp := strings.TrimSpace(opts.SourceApp)
	if sourceApp == "" {
		sourceApp = "Unknown"
	}
	sourcePath := strings.TrimSpace(opts.SourcePath)
	originDeviceID := strings.TrimSpace(opts.OriginDeviceID)
	originDeviceName := strings.TrimSpace(opts.OriginDeviceName)

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if len(imageData) > 0 && item.ImagePath != "" {
		if _, err := os.Stat(item.ImagePath); os.IsNotExist(err) {
			if err := os.WriteFile(item.ImagePath, imageData, 0o644); err != nil {
				return ClipItem{}, err
			}
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return ClipItem{}, err
	}
	defer func() { _ = tx.Rollback() }()

	saved := ClipItem{
		Kind:             item.Kind,
		Hash:             item.Hash,
		Text:             item.Text,
		HTML:             item.HTML,
		ImagePath:        item.ImagePath,
		Preview:          item.Preview,
		SourceApp:        sourceApp,
		SourcePath:       sourcePath,
		OriginDeviceID:   originDeviceID,
		OriginDeviceName: originDeviceName,
		ByteSize:         item.ByteSize,
		UpdatedAt:        time.UnixMilli(now),
	}
	if len(item.Files) > 0 {
		saved.Files = append([]string(nil), item.Files...)
	}

	var targetID int64
	if opts.Deduplicate {
		var existingID, existingCreatedMs, existingLastUsedMs int64
		var existingPinned, existingUseCount int
		var existingApp, existingPath, existingOriginID, existingOriginName, existingTagsJSON string
		err := tx.QueryRow(`
SELECT id, source_app, source_path, origin_device_id, origin_device_name, tags_json, created_at, pinned, use_count, last_used_at FROM clip_items WHERE kind = ? AND content_hash = ? ORDER BY updated_at DESC, id DESC LIMIT 1
`, string(item.Kind), item.Hash).Scan(&existingID, &existingApp, &existingPath, &existingOriginID, &existingOriginName, &existingTagsJSON, &existingCreatedMs, &existingPinned, &existingUseCount, &existingLastUsedMs)
		if err == nil {
			keepApp, keepPath := sourceApp, sourcePath
			if keepApp == "" && existingApp != "" {
				keepApp = existingApp
			}
			if keepPath == "" && existingPath != "" {
				keepApp, keepPath = existingApp, existingPath
			}
			keepOriginID, keepOriginName := existingOriginID, existingOriginName
			mergedTagsJSON := existingTagsJSON
			var mergedTags []string
			if existingTagsJSON != "" && existingTagsJSON != "[]" {
				_ = json.Unmarshal([]byte(existingTagsJSON), &mergedTags)
			}
			if len(opts.Tags) > 0 {
				mergedTags = normalizeTags(append(mergedTags, opts.Tags...))
				if b, err := json.Marshal(mergedTags); err == nil {
					mergedTagsJSON = string(b)
				}
			}
			storeText, storeHTML, storePreview, err := encryptSensitiveFields(item.Text, item.HTML, item.Preview, HasSensitiveTag(mergedTags))
			if err != nil {
				return ClipItem{}, err
			}
			if _, err := tx.Exec(`
UPDATE clip_items
SET text_content = ?, html_content = ?, image_path = ?, files_json = ?, preview = ?, source_app = ?, source_path = ?, origin_device_id = ?, origin_device_name = ?, byte_size = ?, tags_json = ?, updated_at = ?, use_count = use_count + 1
WHERE id = ?
`, storeText, storeHTML, item.ImagePath, filesJSON, storePreview, keepApp, keepPath, keepOriginID, keepOriginName, item.ByteSize, mergedTagsJSON, now, existingID); err != nil {
				return ClipItem{}, err
			}
			targetID = existingID
			saved.ID = existingID
			saved.SourceApp = keepApp
			saved.SourcePath = keepPath
			saved.OriginDeviceID = keepOriginID
			saved.OriginDeviceName = keepOriginName
			saved.Pinned = existingPinned != 0
			saved.UseCount = existingUseCount + 1
			saved.CreatedAt = time.UnixMilli(existingCreatedMs)
			if existingLastUsedMs > 0 {
				saved.LastUsedAt = time.UnixMilli(existingLastUsedMs)
			}
			if len(mergedTags) > 0 {
				saved.Tags = mergedTags
			}
		} else if err != sql.ErrNoRows {
			return ClipItem{}, err
		}
	}

	if targetID == 0 {
		tagsJSON := "[]"
		cleanTags := normalizeTags(opts.Tags)
		if len(cleanTags) > 0 {
			if b, err := json.Marshal(cleanTags); err == nil {
				tagsJSON = string(b)
			}
		}
		storeText, storeHTML, storePreview, err := encryptSensitiveFields(item.Text, item.HTML, item.Preview, HasSensitiveTag(cleanTags))
		if err != nil {
			return ClipItem{}, err
		}
		res, err := tx.Exec(`
INSERT INTO clip_items (kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?)
`, string(item.Kind), item.Hash, storeText, storeHTML, item.ImagePath, filesJSON, storePreview, sourceApp, sourcePath, originDeviceID, originDeviceName, item.ByteSize, tagsJSON, now, now)
		if err != nil {
			return ClipItem{}, err
		}
		targetID, err = res.LastInsertId()
		if err != nil {
			return ClipItem{}, err
		}
		saved.ID = targetID
		saved.CreatedAt = time.UnixMilli(now)
		if len(cleanTags) > 0 {
			saved.Tags = cleanTags
		}
	}

	var orphanPaths []string
	var deleted int64
	if opts.MaxHistory > 0 {
		var err error
		orphanPaths, deleted, err = enforceLimitExec(tx, opts.MaxHistory)
		if err != nil {
			return ClipItem{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return ClipItem{}, err
	}
	s.removeOrphanImages(orphanPaths)
	s.bumpRevision(len(opts.Tags) > 0 || deleted > 0)
	return saved, nil
}

// GetByID returns the full clipboard item for id, including complete text and HTML.
func (s *Store) GetByID(id int64) (ClipItem, error) {
	row := s.db.QueryRow(`
SELECT id, kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at
FROM clip_items WHERE id = ?
`, id)
	return scanItem(row)
}

// LatestItem returns the most recently updated clipboard item regardless of pin state.
func (s *Store) LatestItem() (ClipItem, error) {
	row := s.db.QueryRow(`
SELECT id, kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at
FROM clip_items
ORDER BY updated_at DESC, id DESC
LIMIT 1
`)
	return scanItem(row)
}

// LatestLocalID returns the highest ID among syncable locally-originated items, or 0 if none exist.
func (s *Store) LatestLocalID(includeImages bool) (int64, error) {
	var id int64
	query := `SELECT COALESCE(MAX(id), 0) FROM clip_items WHERE origin_device_id = '' AND kind != ?`
	var err error
	if includeImages {
		err = s.db.QueryRow(query, string(KindFile)).Scan(&id)
	} else {
		err = s.db.QueryRow(query+` AND kind != ?`, string(KindFile), string(KindImage)).Scan(&id)
	}
	return id, err
}

// ListLocalSinceID returns up to limit syncable locally-originated items with id > afterID in ascending ID order.
// Items synced from remote LAN peers (origin_device_id != '') and unsyncable kinds are excluded.
func (s *Store) ListLocalSinceID(afterID int64, limit int, includeImages bool) ([]ClipItem, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	var (
		rows *sql.Rows
		err  error
	)
	if includeImages {
		rows, err = s.db.Query(`
SELECT id, kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at
FROM clip_items
WHERE id > ? AND origin_device_id = '' AND kind != ?
ORDER BY id ASC
LIMIT ?
`, afterID, string(KindFile), limit)
	} else {
		rows, err = s.db.Query(`
SELECT id, kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at
FROM clip_items
WHERE id > ? AND origin_device_id = '' AND kind != ? AND kind != ?
ORDER BY id ASC
LIMIT ?
`, afterID, string(KindFile), string(KindImage), limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClipItem
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			continue
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// CountPinned returns the number of pinned clipboard items.
func (s *Store) CountPinned() (int, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM clip_items WHERE pinned = 1`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// PinnedItemAt returns the 0-based index-th pinned clipboard item in canonical pin order
// (pin_order ASC, updated_at DESC, id DESC). Returns sql.ErrNoRows if index < 0 or fewer
// than index+1 items are pinned.
func (s *Store) PinnedItemAt(index int) (ClipItem, error) {
	if index < 0 {
		return ClipItem{}, sql.ErrNoRows
	}
	row := s.db.QueryRow(`
SELECT id, kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at
FROM clip_items
WHERE pinned = 1
ORDER BY pin_order ASC, updated_at DESC, id DESC
LIMIT 1 OFFSET ?
`, index)
	return scanItem(row)
}

func (s *Store) List(query string, kind ClipKind, limit int) ([]ClipItem, error) {
	return s.listItems(query, kind, limit, false, SortActivity)
}

// ListSorted returns matching full items ordered by sortMode.
func (s *Store) ListSorted(query string, kind ClipKind, limit int, sortMode SortMode) ([]ClipItem, error) {
	return s.listItems(query, kind, limit, false, sortMode)
}

// ListSummaries returns matching items for UI list display without loading
// large text/HTML payloads into memory.
func (s *Store) ListSummaries(query string, kind ClipKind, limit int) ([]ClipItem, error) {
	return s.listItems(query, kind, limit, true, SortActivity)
}

// ListSummariesSorted returns matching item summaries ordered by sortMode.
func (s *Store) ListSummariesSorted(query string, kind ClipKind, limit int, sortMode SortMode) ([]ClipItem, error) {
	return s.listItems(query, kind, limit, true, sortMode)
}

func orderByClause(sortMode SortMode) string {
	switch NormalizeSortMode(string(sortMode)) {
	case SortCreated:
		return "ORDER BY pinned DESC, CASE WHEN pinned = 1 THEN pin_order ELSE 0 END ASC, CASE WHEN pinned = 0 THEN (CASE WHEN created_at > 0 THEN created_at ELSE updated_at END) ELSE 0 END DESC, updated_at DESC, id DESC"
	case SortLastUsed:
		return "ORDER BY pinned DESC, CASE WHEN pinned = 1 THEN pin_order ELSE 0 END ASC, CASE WHEN pinned = 0 THEN last_used_at ELSE 0 END DESC, updated_at DESC, id DESC"
	case SortUsage:
		return "ORDER BY pinned DESC, CASE WHEN pinned = 1 THEN pin_order ELSE 0 END ASC, CASE WHEN pinned = 0 THEN use_count ELSE 0 END DESC, updated_at DESC, id DESC"
	default:
		return "ORDER BY pinned DESC, pin_order ASC, updated_at DESC, id DESC"
	}
}

// TextKinds lists all text-based clipboard item kinds.
var TextKinds = []ClipKind{KindText, KindRichText, KindURL, KindCode}

const unpinnedUntaggedWhere = "pinned = 0 AND (tags_json IS NULL OR tags_json = '' OR tags_json = '[]')"

func buildSearchWhere(baseConds []string, baseArgs []any, query string, kind ClipKind) (where string, args []any, kw string, pinyinSearch bool) {
	conds := append([]string(nil), baseConds...)
	args = append([]any(nil), baseArgs...)
	if kind != "" {
		conds = append(conds, "kind = ?")
		args = append(args, string(kind))
	}
	tagFilters, kw := splitQueryTags(query)
	for _, tag := range tagFilters {
		conds = append(conds, "EXISTS (SELECT 1 FROM json_each(tags_json) WHERE value = ?)")
		args = append(args, tag)
	}
	pinyinSearch = isASCIIAlphaNum(kw)
	if kw != "" && !pinyinSearch {
		like := "%" + escapeLike(kw) + "%"
		conds = append(conds, "((text_content LIKE ? ESCAPE '\\' OR preview LIKE ? ESCAPE '\\' OR files_json LIKE ? ESCAPE '\\' OR source_app LIKE ? ESCAPE '\\' OR tags_json LIKE ? ESCAPE '\\') OR text_content LIKE ? OR preview LIKE ?)")
		encPrefixLike := EncryptPrefix + "%"
		args = append(args, like, like, like, like, like, encPrefixLike, encPrefixLike)
	}
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	return where, args, kw, pinyinSearch
}

func itemMatchesSearchLower(it ClipItem, lowerKW string, pinyinSearch bool) bool {
	if lowerKW == "" {
		return true
	}
	if pinyinSearch {
		return itemMatchesKeywordLower(it, lowerKW)
	}
	return itemMatchesPlainKeywordLower(it, lowerKW)
}

func (s *Store) listItems(query string, kind ClipKind, limit int, summary bool, sortMode SortMode) ([]ClipItem, error) {
	if limit <= 0 {
		limit = 200
	}
	where, args, kw, pinyinSearch := buildSearchWhere(nil, nil, query, kind)
	lowerKW := strings.ToLower(kw)
	limitClause := ""
	if !pinyinSearch && kw == "" {
		limitClause = "\nLIMIT ?"
		args = append(args, limit)
	}

	deferHTML := kw != ""
	htmlCol := "html_content"
	if deferHTML {
		htmlCol = "''"
	} else if summary {
		htmlCol = "CASE WHEN kind = 'rich_text' THEN (CASE WHEN substr(html_content, 1, 6) = 'dpapi:' THEN html_content ELSE substr(html_content, 1, 8192) END) ELSE '' END"
	}

	cols := "id, kind, content_hash, text_content, " + htmlCol + ", image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at"
	if summary {
		textCol := "CASE WHEN substr(text_content, 1, 6) = 'dpapi:' OR length(text_content) <= 1024 THEN text_content ELSE '' END"
		if pinyinSearch || kw != "" {
			// 关键词/拼音搜索时加密字段需完整取出以便解密后匹配，未加密字段限制在 8192 字符以内
			textCol = "CASE WHEN substr(text_content, 1, 6) = 'dpapi:' THEN text_content ELSE substr(text_content, 1, 8192) END"
		}
		cols = "id, kind, content_hash, " + textCol + ", " + htmlCol + ", image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at"
	}

	rows, err := s.db.Query(`
SELECT `+cols+`
FROM clip_items
`+where+`
`+orderByClause(sortMode)+limitClause, args...)
	if err != nil {
		return nil, err
	}

	items := make([]ClipItem, 0, min(limit, 64))
	var richIdx []int
	for rows.Next() {
		it, err := scanRawItem(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		// 过滤阶段先仅解密 Text 与 Preview，避免对未命中的富文本条目做无谓的 HTML DPAPI 解密
		if it.Text, err = decryptString(it.Text); err != nil {
			continue
		}
		if it.Preview, err = decryptString(it.Preview); err != nil {
			continue
		}
		if !itemMatchesSearchLower(it, lowerKW, pinyinSearch) {
			continue
		}
		if !deferHTML {
			if it.HTML, err = decryptString(it.HTML); err != nil {
				continue
			}
			if summary && it.Kind == KindRichText && len(it.HTML) > 8192 && utf8.RuneCountInString(it.HTML) > 8192 {
				it.HTML = truncateRunes(it.HTML, 8192)
			}
		} else if it.Kind == KindRichText {
			richIdx = append(richIdx, len(items))
		}
		if summary && len(it.Text) > 1024 && utf8.RuneCountInString(it.Text) > 1024 {
			it.Text = ""
		}
		items = append(items, it)
		if len(items) >= limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Batch-hydrate HTML only for matched rich_text rows to avoid scanning MBs of HTML blobs during search.
	if deferHTML && len(richIdx) > 0 {
		items, err = s.hydrateMatchedRichHTML(items, richIdx, summary)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *Store) hydrateMatchedRichHTML(items []ClipItem, richIdx []int, summary bool) ([]ClipItem, error) {
	htmlCol := "html_content"
	if summary {
		htmlCol = "CASE WHEN substr(html_content, 1, 6) = 'dpapi:' THEN html_content ELSE substr(html_content, 1, 8192) END"
	}
	htmlByID := make(map[int64]string, len(richIdx))
	badIDs := make(map[int64]struct{})
	const chunkSize = 500
	for start := 0; start < len(richIdx); start += chunkSize {
		chunk := richIdx[start:min(start+chunkSize, len(richIdx))]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, idx := range chunk {
			args[i] = items[idx].ID
		}
		rows, err := s.db.Query(`SELECT id, `+htmlCol+` FROM clip_items WHERE id IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var rawHTML string
			if err := rows.Scan(&id, &rawHTML); err != nil {
				_ = rows.Close()
				return nil, err
			}
			dec, err := decryptString(rawHTML)
			if err != nil {
				badIDs[id] = struct{}{}
				continue
			}
			if summary && len(dec) > 8192 && utf8.RuneCountInString(dec) > 8192 {
				dec = truncateRunes(dec, 8192)
			}
			htmlByID[id] = dec
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	if len(badIDs) == 0 {
		for _, idx := range richIdx {
			items[idx].HTML = htmlByID[items[idx].ID]
		}
		return items, nil
	}
	out := items[:0]
	for _, it := range items {
		if _, bad := badIDs[it.ID]; bad {
			continue
		}
		if it.Kind == KindRichText {
			it.HTML = htmlByID[it.ID]
		}
		out = append(out, it)
	}
	return out, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func itemMatchesPlainKeyword(it ClipItem, kw string) bool {
	return itemMatchesPlainKeywordLower(it, strings.ToLower(kw))
}

func itemMatchesPlainKeywordLower(it ClipItem, lowerKW string) bool {
	if isPureASCII(lowerKW) {
		if containsASCIIFold(it.Preview, lowerKW) ||
			containsASCIIFold(it.SourceApp, lowerKW) {
			return true
		}
		for _, tag := range it.Tags {
			if containsASCIIFold(tag, lowerKW) {
				return true
			}
		}
		for _, f := range it.Files {
			if containsASCIIFold(f, lowerKW) {
				return true
			}
		}
		return it.Text != "" && it.Text != it.Preview && containsASCIIFold(it.Text, lowerKW)
	}
	if strings.Contains(strings.ToLower(it.Preview), lowerKW) ||
		strings.Contains(strings.ToLower(it.SourceApp), lowerKW) {
		return true
	}
	for _, tag := range it.Tags {
		if strings.Contains(strings.ToLower(tag), lowerKW) {
			return true
		}
	}
	for _, f := range it.Files {
		if strings.Contains(strings.ToLower(f), lowerKW) {
			return true
		}
	}
	return it.Text != "" && it.Text != it.Preview && strings.Contains(strings.ToLower(it.Text), lowerKW)
}

func (s *Store) TouchItem(id int64) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.db.Exec(`UPDATE clip_items SET updated_at = ? WHERE id = ?`, time.Now().UnixMilli(), id); err != nil {
		return err
	}
	s.bumpRevision(false)
	return nil
}

// RecordUse increments use_count and sets last_used_at, optionally updating
// updated_at when MoveToTopOnPaste is enabled.
func (s *Store) RecordUse(id int64, touchUpdatedAt bool) error {
	now := time.Now().UnixMilli()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var err error
	if touchUpdatedAt {
		_, err = s.db.Exec(
			`UPDATE clip_items SET use_count = use_count + 1, last_used_at = ?, updated_at = ? WHERE id = ?`,
			now, now, id,
		)
	} else {
		_, err = s.db.Exec(
			`UPDATE clip_items SET use_count = use_count + 1, last_used_at = ? WHERE id = ?`,
			now, id,
		)
	}
	if err != nil {
		return err
	}
	s.bumpRevision(false)
	return nil
}

// UpdateText updates the text content of an existing plain-text, URL, or code item,
// recomputing its kind, content_hash, preview, byte_size, and sensitive encryption state.
func (s *Store) UpdateText(id int64, newText string, opts UpdateTextOptions) (ClipItem, error) {
	if id <= 0 {
		return ClipItem{}, fmt.Errorf("invalid item id")
	}
	if strings.TrimSpace(newText) == "" {
		return ClipItem{}, fmt.Errorf("empty text")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return ClipItem{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var curKindStr, tagsJSON, sourceApp, sourcePath string
	var pinnedInt, useCount int
	var createdMs, updatedMs, lastUsedMs int64
	if err := tx.QueryRow(`
SELECT kind, tags_json, source_app, source_path, pinned, created_at, updated_at, use_count, last_used_at
FROM clip_items WHERE id = ?
`, id).Scan(&curKindStr, &tagsJSON, &sourceApp, &sourcePath, &pinnedInt, &createdMs, &updatedMs, &useCount, &lastUsedMs); err != nil {
		return ClipItem{}, err
	}

	curKind := ClipKind(curKindStr)
	switch curKind {
	case KindText, KindURL, KindCode:
	default:
		return ClipItem{}, fmt.Errorf("cannot edit text of %s item", curKind)
	}

	var curTags []string
	if tagsJSON != "" && tagsJSON != "[]" {
		_ = json.Unmarshal([]byte(tagsJSON), &curTags)
	}
	nextTags := normalizeTags(curTags)
	if opts.PrivacyProtection {
		if ContainsSensitiveInfo(newText, opts.PrivacyKinds, opts.PrivacyCustomRules) {
			if !slices.Contains(nextTags, SensitiveTag) {
				nextTags = normalizeTags(append(nextTags, SensitiveTag))
			}
		} else {
			filtered := make([]string, 0, len(nextTags))
			for _, t := range nextTags {
				if strings.EqualFold(strings.TrimSpace(t), SensitiveTag) {
					continue
				}
				filtered = append(filtered, t)
			}
			nextTags = filtered
		}
	}
	tagsChanged := !slices.Equal(normalizeTags(curTags), nextTags)

	nextTagsJSON := "[]"
	if len(nextTags) > 0 {
		b, err := json.Marshal(nextTags)
		if err != nil {
			return ClipItem{}, err
		}
		nextTagsJSON = string(b)
	}

	newKind := DetectTextKind(newText)
	newHash := TextContentHash(newText, "")
	newPreview := makeTextPreview(newText)
	newByteSize := int64(len(newText))
	storeText, storeHTML, storePreview, err := encryptSensitiveFields(newText, "", newPreview, HasSensitiveTag(nextTags))
	if err != nil {
		return ClipItem{}, err
	}

	if _, err := tx.Exec(`
UPDATE clip_items
SET kind = ?, content_hash = ?, text_content = ?, html_content = ?, preview = ?, byte_size = ?, tags_json = ?
WHERE id = ?
`, string(newKind), newHash, storeText, storeHTML, storePreview, newByteSize, nextTagsJSON, id); err != nil {
		return ClipItem{}, err
	}

	if err := tx.Commit(); err != nil {
		return ClipItem{}, err
	}
	s.bumpRevision(tagsChanged)

	var lastUsedAt time.Time
	if lastUsedMs > 0 {
		lastUsedAt = time.UnixMilli(lastUsedMs)
	}
	return ClipItem{
		ID:         id,
		Kind:       newKind,
		Hash:       newHash,
		Text:       newText,
		Preview:    newPreview,
		SourceApp:  sourceApp,
		SourcePath: sourcePath,
		ByteSize:   newByteSize,
		Pinned:     pinnedInt != 0,
		Tags:       nextTags,
		UseCount:   useCount,
		CreatedAt:  time.UnixMilli(createdMs),
		UpdatedAt:  time.UnixMilli(updatedMs),
		LastUsedAt: lastUsedAt,
	}, nil
}

func (s *Store) SetPinned(id int64, wantPinned bool) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var pinned int
	if err := s.db.QueryRow(`SELECT pinned FROM clip_items WHERE id = ?`, id).Scan(&pinned); err != nil {
		return err
	}
	if (pinned != 0) == wantPinned {
		return nil
	}
	if wantPinned {
		if _, err := s.db.Exec(
			`UPDATE clip_items SET pinned = 1, pin_order = COALESCE((SELECT MIN(pin_order) FROM clip_items WHERE pinned = 1), 0) - 1 WHERE id = ?`,
			id,
		); err != nil {
			return err
		}
	} else {
		if _, err := s.db.Exec(`UPDATE clip_items SET pinned = 0, pin_order = 0 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	s.bumpRevision(false)
	return nil
}

// FindIDByHashes finds the most recently updated item matching kind and any of the candidate hashes.
func (s *Store) FindIDByHashes(kind ClipKind, hashes []string) (int64, error) {
	if s == nil || s.db == nil || len(hashes) == 0 {
		return 0, sql.ErrNoRows
	}
	args := make([]any, 0, len(hashes)+1)
	placeholders := make([]string, 0, len(hashes))
	for _, h := range hashes {
		if h == "" {
			continue
		}
		placeholders = append(placeholders, "?")
		args = append(args, h)
	}
	if len(placeholders) == 0 {
		return 0, sql.ErrNoRows
	}
	var query string
	if kind == KindImage || kind == KindFile {
		query = `SELECT id FROM clip_items WHERE content_hash IN (` + strings.Join(placeholders, ",") + `) AND kind = ? ORDER BY updated_at DESC, id DESC LIMIT 1`
		args = append(args, string(kind))
	} else {
		query = `SELECT id FROM clip_items WHERE content_hash IN (` + strings.Join(placeholders, ",") + `) AND kind IN ('text','url','code','rich_text') ORDER BY updated_at DESC, id DESC LIMIT 1`
	}
	var id int64
	if err := s.db.QueryRow(query, args...).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) TogglePin(id int64) (bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var pinned int
	if err := s.db.QueryRow(`SELECT pinned FROM clip_items WHERE id = ?`, id).Scan(&pinned); err != nil {
		return false, err
	}
	if pinned == 0 {
		if _, err := s.db.Exec(
			`UPDATE clip_items SET pinned = 1, pin_order = COALESCE((SELECT MIN(pin_order) FROM clip_items WHERE pinned = 1), 0) - 1 WHERE id = ?`,
			id,
		); err != nil {
			return false, err
		}
		s.bumpRevision(false)
		return true, nil
	}
	if _, err := s.db.Exec(`UPDATE clip_items SET pinned = 0, pin_order = 0 WHERE id = ?`, id); err != nil {
		return false, err
	}
	s.bumpRevision(false)
	return false, nil
}

// ReorderPinned persists the relative order of the given pinned item IDs while
// preserving the slots of any pinned items not included in orderedIDs (e.g. when
// dragging inside a filtered view).
func (s *Store) ReorderPinned(orderedIDs []int64) error {
	if len(orderedIDs) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.Query(`SELECT id FROM clip_items WHERE pinned = 1 ORDER BY pin_order ASC, updated_at DESC, id DESC`)
	if err != nil {
		return err
	}
	var allPinned []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		allPinned = append(allPinned, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	subset := make(map[int64]struct{}, len(orderedIDs))
	for _, id := range orderedIDs {
		subset[id] = struct{}{}
	}
	orderedIdx := 0
	for i, id := range allPinned {
		if _, ok := subset[id]; ok && orderedIdx < len(orderedIDs) {
			allPinned[i] = orderedIDs[orderedIdx]
			orderedIdx++
		}
	}

	stmt, err := tx.Prepare(`UPDATE clip_items SET pin_order = ? WHERE id = ? AND pinned = 1`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, id := range allPinned {
		if _, err := stmt.Exec(i+1, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.bumpRevision(false)
	return nil
}

func (s *Store) Delete(id int64) error {
	return s.deleteItemsWhere("id = ?", id)
}

func (s *Store) ClearUnpinned() error {
	_, err := s.ClearKinds()
	return err
}

type clearUndoRow struct {
	id          int64
	kind        string
	contentHash string
	textContent string
	htmlContent string
	imagePath   string
	filesJSON   string
	preview     string
	sourceApp        string
	sourcePath       string
	originDeviceID   string
	originDeviceName string
	byteSize         int64
	pinned      int
	pinOrder    int64
	tagsJSON    string
	useCount    int
	createdAt   int64
	updatedAt   int64
	lastUsedAt  int64
}

// ClearUndoBatch holds rows removed by a clear operation and deferred orphan
// image paths so the clear can be undone before those files are deleted.
type ClearUndoBatch struct {
	rows         []clearUndoRow
	orphanImages []string
}

// Count returns the number of cleared rows captured in the batch.
func (b *ClearUndoBatch) Count() int {
	if b == nil {
		return 0
	}
	return len(b.rows)
}

func kindsClearWhere(kinds ...ClipKind) (string, []any) {
	if len(kinds) == 0 {
		return unpinnedUntaggedWhere, nil
	}
	placeholders := strings.Repeat("?,", len(kinds)-1) + "?"
	args := make([]any, len(kinds))
	for i, k := range kinds {
		args[i] = string(k)
	}
	return unpinnedUntaggedWhere + " AND kind IN (" + placeholders + ")", args
}

// ClearKinds deletes all unpinned, untagged items, optionally restricted to the given kinds.
// Pinned and tagged items are always preserved.
func (s *Store) ClearKinds(kinds ...ClipKind) (int64, error) {
	where, args := kindsClearWhere(kinds...)
	return s.deleteItemsWhereCount(where, args...)
}

// ClearKindsForUndo deletes unpinned, untagged items (optionally restricted to kinds)
// and returns a ClearUndoBatch that can restore them or discard deferred image cleanup.
func (s *Store) ClearKindsForUndo(kinds ...ClipKind) (*ClearUndoBatch, error) {
	where, args := kindsClearWhere(kinds...)
	return s.deleteItemsForUndo(where, args...)
}

// CountClearableByKind returns the count of unpinned, untagged items grouped by kind.
func (s *Store) CountClearableByKind() (map[ClipKind]int, error) {
	rows, err := s.db.Query(`SELECT kind, COUNT(*) FROM clip_items WHERE ` + unpinnedUntaggedWhere + ` GROUP BY kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[ClipKind]int)
	for rows.Next() {
		var kindStr string
		var cnt int
		if err := rows.Scan(&kindStr, &cnt); err != nil {
			return nil, err
		}
		counts[ClipKind(kindStr)] = cnt
	}
	return counts, rows.Err()
}

// CountClearableFiltered returns the number of unpinned, untagged items matching query and kind.
func (s *Store) CountClearableFiltered(query string, kind ClipKind) (int, error) {
	if strings.TrimSpace(query) == "" {
		counts, err := s.CountClearableByKind()
		if err != nil {
			return 0, err
		}
		if kind != "" {
			return counts[kind], nil
		}
		total := 0
		for _, n := range counts {
			total += n
		}
		return total, nil
	}
	ids, err := s.findClearableFilteredIDs(query, kind)
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

// ClearFiltered deletes all unpinned, untagged items matching query and kind.
// Pinned and tagged items are always preserved.
func (s *Store) ClearFiltered(query string, kind ClipKind) (int64, error) {
	if strings.TrimSpace(query) == "" {
		if kind == "" {
			return s.ClearKinds()
		}
		return s.ClearKinds(kind)
	}
	ids, err := s.findClearableFilteredIDs(query, kind)
	if err != nil {
		return 0, err
	}
	return s.deleteItemsByIDs(ids)
}

// ClearFilteredForUndo deletes all unpinned, untagged items matching query and kind
// and returns a ClearUndoBatch for temporary undo restoration.
func (s *Store) ClearFilteredForUndo(query string, kind ClipKind) (*ClearUndoBatch, error) {
	if strings.TrimSpace(query) == "" {
		if kind == "" {
			return s.ClearKindsForUndo()
		}
		return s.ClearKindsForUndo(kind)
	}
	ids, err := s.findClearableFilteredIDs(query, kind)
	if err != nil {
		return nil, err
	}
	return s.deleteItemsByIDsForUndo(ids)
}

func (s *Store) findClearableFilteredIDs(query string, kind ClipKind) ([]int64, error) {
	tagFilters, _ := splitQueryTags(query)
	if len(tagFilters) > 0 {
		// Tagged items are never cleared, so any #tag filter has 0 clearable matches.
		return nil, nil
	}
	where, args, kw, pinyinSearch := buildSearchWhere([]string{unpinnedUntaggedWhere}, nil, query, kind)
	lowerKW := strings.ToLower(kw)
	textCol := "''"
	if kw != "" {
		textCol = "CASE WHEN substr(text_content, 1, 6) = 'dpapi:' THEN text_content ELSE substr(text_content, 1, 8192) END"
	}
	cols := "id, kind, content_hash, " + textCol + ", '', image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, tags_json, created_at, updated_at, use_count, last_used_at"
	rows, err := s.db.Query(`SELECT `+cols+` FROM clip_items `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		it, err := scanRawItem(rows)
		if err != nil {
			return nil, err
		}
		if it.Text, err = decryptString(it.Text); err != nil {
			continue
		}
		if it.Preview, err = decryptString(it.Preview); err != nil {
			continue
		}
		if !itemMatchesSearchLower(it, lowerKW, pinyinSearch) {
			continue
		}
		ids = append(ids, it.ID)
	}
	return ids, rows.Err()
}

func idChunkWhereAndArgs(chunk []int64) (string, []any) {
	placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
	args := make([]any, len(chunk))
	for i, id := range chunk {
		args[i] = id
	}
	return unpinnedUntaggedWhere + " AND id IN (" + placeholders + ")", args
}

func selectUndoRowsExec(exec sqlExecer, where string, args ...any) ([]clearUndoRow, error) {
	rows, err := exec.Query(`
SELECT id, kind, content_hash, text_content, html_content, image_path, files_json, preview, source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, pin_order, tags_json, use_count, created_at, updated_at, last_used_at
FROM clip_items WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []clearUndoRow
	for rows.Next() {
		var r clearUndoRow
		if err := rows.Scan(
			&r.id, &r.kind, &r.contentHash, &r.textContent, &r.htmlContent,
			&r.imagePath, &r.filesJSON, &r.preview, &r.sourceApp, &r.sourcePath,
			&r.originDeviceID, &r.originDeviceName,
			&r.byteSize, &r.pinned, &r.pinOrder, &r.tagsJSON, &r.useCount,
			&r.createdAt, &r.updatedAt, &r.lastUsedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func collectUndoImagePaths(rows []clearUndoRow) []string {
	var paths []string
	var seen map[string]struct{}
	for _, r := range rows {
		if r.imagePath == "" {
			continue
		}
		if seen == nil {
			seen = make(map[string]struct{})
		}
		if _, dup := seen[r.imagePath]; dup {
			continue
		}
		seen[r.imagePath] = struct{}{}
		paths = append(paths, r.imagePath)
	}
	return paths
}

func (s *Store) deleteItemsForUndo(where string, args ...any) (*ClearUndoBatch, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	undoRows, err := selectUndoRowsExec(tx, where, args...)
	if err != nil {
		return nil, err
	}
	if len(undoRows) == 0 {
		return &ClearUndoBatch{}, nil
	}
	res, err := tx.Exec(`DELETE FROM clip_items WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	deleted, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if deleted > 0 {
		s.bumpRevision(false)
	}
	return &ClearUndoBatch{rows: undoRows, orphanImages: collectUndoImagePaths(undoRows)}, nil
}

func (s *Store) deleteItemsByIDs(ids []int64) (int64, error) {
	batch, err := s.deleteItemsByIDsForUndo(ids)
	if err != nil {
		return 0, err
	}
	n := int64(batch.Count())
	s.DiscardUndoBatch(batch)
	return n, nil
}

func (s *Store) deleteItemsByIDsForUndo(ids []int64) (*ClearUndoBatch, error) {
	if len(ids) == 0 {
		return &ClearUndoBatch{}, nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var undoRows []clearUndoRow
	var totalDeleted int64
	const chunkSize = 500
	for start := 0; start < len(ids); start += chunkSize {
		chunk := ids[start:min(start+chunkSize, len(ids))]
		where, args := idChunkWhereAndArgs(chunk)
		chunkRows, err := selectUndoRowsExec(tx, where, args...)
		if err != nil {
			return nil, err
		}
		if len(chunkRows) == 0 {
			continue
		}
		undoRows = append(undoRows, chunkRows...)
		res, err := tx.Exec(`DELETE FROM clip_items WHERE `+where, args...)
		if err != nil {
			return nil, err
		}
		deleted, _ := res.RowsAffected()
		totalDeleted += deleted
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if totalDeleted > 0 {
		s.bumpRevision(false)
	}
	return &ClearUndoBatch{rows: undoRows, orphanImages: collectUndoImagePaths(undoRows)}, nil
}

// RestoreUndoBatch re-inserts all rows captured in batch into the store.
func (s *Store) RestoreUndoBatch(batch *ClearUndoBatch) error {
	if batch == nil || len(batch.rows) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
INSERT OR IGNORE INTO clip_items (
	id, kind, content_hash, text_content, html_content, image_path, files_json, preview,
	source_app, source_path, origin_device_id, origin_device_name, byte_size, pinned, pin_order, tags_json, use_count,
	created_at, updated_at, last_used_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, r := range batch.rows {
		if _, err := stmt.Exec(
			r.id, r.kind, r.contentHash, r.textContent, r.htmlContent,
			r.imagePath, r.filesJSON, r.preview, r.sourceApp, r.sourcePath,
			r.originDeviceID, r.originDeviceName,
			r.byteSize, r.pinned, r.pinOrder, r.tagsJSON, r.useCount,
			r.createdAt, r.updatedAt, r.lastUsedAt,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	batch.rows = nil
	batch.orphanImages = nil
	s.bumpRevision(false)
	return nil
}

// DiscardUndoBatch removes deferred orphan image files that are no longer referenced.
func (s *Store) DiscardUndoBatch(batch *ClearUndoBatch) {
	if batch == nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if len(batch.orphanImages) > 0 {
		s.removeOrphanImages(batch.orphanImages)
	}
	batch.rows = nil
	batch.orphanImages = nil
}

func (s *Store) ClearAll() error {
	return s.deleteItemsWhere("1 = 1")
}

// EnforceLimit trims unpinned items beyond maxHistory (keeping pinned items untouched).
func (s *Store) EnforceLimit(maxHistory int) error {
	if maxHistory <= 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	paths, deleted, err := enforceLimitExec(s.db, maxHistory)
	if err != nil {
		return err
	}
	s.removeOrphanImages(paths)
	if deleted > 0 {
		s.bumpRevision(true)
	}
	return nil
}

func enforceLimitExec(exec sqlExecer, maxHistory int) ([]string, int64, error) {
	if maxHistory <= 0 {
		return nil, 0, nil
	}
	rows, err := exec.Query(`
SELECT id, image_path FROM clip_items
WHERE pinned = 0
ORDER BY updated_at DESC, id DESC
LIMIT -1 OFFSET ?
`, maxHistory)
	if err != nil {
		return nil, 0, err
	}
	var ids []int64
	var paths []string
	var seenPaths map[string]struct{}
	for rows.Next() {
		var id int64
		var imgPath string
		if err := rows.Scan(&id, &imgPath); err != nil {
			_ = rows.Close()
			return nil, 0, err
		}
		ids = append(ids, id)
		if imgPath != "" {
			if seenPaths == nil {
				seenPaths = make(map[string]struct{})
			}
			if _, dup := seenPaths[imgPath]; !dup {
				seenPaths[imgPath] = struct{}{}
				paths = append(paths, imgPath)
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, 0, err
	}
	_ = rows.Close()

	if len(ids) == 0 {
		return nil, 0, nil
	}

	var totalDeleted int64
	const chunkSize = 500
	for start := 0; start < len(ids); start += chunkSize {
		chunk := ids[start:min(start+chunkSize, len(ids))]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		res, err := exec.Exec(`DELETE FROM clip_items WHERE id IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, 0, err
		}
		n, _ := res.RowsAffected()
		totalDeleted += n
	}
	return paths, totalDeleted, nil
}

func (s *Store) deleteItemsWhere(where string, args ...any) error {
	_, err := s.deleteItemsWhereCount(where, args...)
	return err
}

func (s *Store) deleteItemsWhereCount(where string, args ...any) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	paths, deleted, err := deleteItemsWhereExec(s.db, where, args...)
	if err != nil {
		return 0, err
	}
	s.removeOrphanImages(paths)
	if deleted > 0 {
		s.bumpRevision(true)
	}
	return deleted, nil
}

func deleteItemsWhereExec(exec sqlExecer, where string, args ...any) ([]string, int64, error) {
	rows, err := exec.Query(`SELECT DISTINCT image_path FROM clip_items WHERE `+where+` AND image_path != ''`, args...)
	if err != nil {
		return nil, 0, err
	}
	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err == nil && p != "" {
			paths = append(paths, p)
		}
	}
	_ = rows.Close()

	res, err := exec.Exec(`DELETE FROM clip_items WHERE `+where, args...)
	if err != nil {
		return nil, 0, err
	}
	n, _ := res.RowsAffected()
	return paths, n, nil
}

func (s *Store) removeOrphanImages(paths []string) {
	for _, p := range paths {
		s.removeOrphanImage(p)
	}
}

// ThumbPath returns the on-disk thumbnail cache path corresponding to imagePath.
func ThumbPath(imagePath string) string {
	if imagePath == "" {
		return ""
	}
	base := filepath.Base(imagePath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(imagePath), "thumbs", stem+".png")
}

func (s *Store) removeOrphanImage(imgPath string) {
	if imgPath == "" {
		return
	}
	var exists int
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM clip_items WHERE image_path = ? LIMIT 1)`, imgPath).Scan(&exists); err == nil && exists == 0 {
		_ = os.Remove(imgPath)
		if tp := ThumbPath(imgPath); tp != "" {
			_ = os.Remove(tp)
		}
	}
}
