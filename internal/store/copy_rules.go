package store

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const (
	AppCopyActionIgnore = "ignore"
	AppCopyActionClean  = "clean"
)

// CommonPasswordManagerApps lists well-known password managers for one-click
// ignore-list onboarding.
var CommonPasswordManagerApps = []string{
	"KeePass.exe",
	"KeePassXC.exe",
	"1Password.exe",
	"Bitwarden.exe",
}

// AppCopyRule defines a per-application clipboard capture rule.
// Action is either AppCopyActionIgnore (skip recording all formats) or
// AppCopyActionClean (apply app-specific regex replacements to captured text).
type AppCopyRule struct {
	ID           string `json:"id"`
	Enabled      bool   `json:"enabled"`
	AppName      string `json:"app_name"`
	AppPath      string `json:"app_path"`
	Action       string `json:"action"`
	CleanupRules string `json:"cleanup_rules"`
}

// CleanupRule is a single compiled regex replacement line ("regex => replacement").
type CleanupRule struct {
	Re          *regexp.Regexp
	Replacement string
}

type cleanupCacheEntry struct {
	rules   []CleanupRule
	invalid []int
}

var (
	cleanupCacheMu sync.RWMutex
	cleanupCache   = make(map[string]cleanupCacheEntry)
)

// NormalizeAppCopyRules trims fields, normalizes actions, and guarantees each
// rule has a unique non-empty ID.
func NormalizeAppCopyRules(rules []AppCopyRule) []AppCopyRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]AppCopyRule, 0, len(rules))
	seenID := make(map[string]struct{}, len(rules))
	for i, r := range rules {
		r.AppName = strings.TrimSpace(r.AppName)
		r.AppPath = strings.TrimSpace(r.AppPath)
		if r.AppName == "" && r.AppPath != "" {
			r.AppName = filepath.Base(r.AppPath)
		}
		if r.AppName == "" && r.AppPath == "" {
			continue
		}
		if r.Action != AppCopyActionClean {
			r.Action = AppCopyActionIgnore
		}
		id := strings.TrimSpace(r.ID)
		if id == "" {
			id = fmt.Sprintf("rule-%d", i+1)
		}
		baseID := id
		for suffix := 2; ; suffix++ {
			if _, dup := seenID[id]; !dup {
				break
			}
			id = fmt.Sprintf("%s-%d", baseID, suffix)
		}
		seenID[id] = struct{}{}
		r.ID = id
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// MatchAppCopyRule reports whether a clipboard source matches an enabled rule.
// When rule.AppPath is set and sourcePath is available, normalized full paths
// must match; otherwise comparison falls back to case-insensitive executable
// names (matching both with and without ".exe").
func MatchAppCopyRule(rule AppCopyRule, sourceApp, sourcePath string) bool {
	if !rule.Enabled {
		return false
	}
	rulePath := normalizeRulePath(rule.AppPath)
	srcPath := normalizeRulePath(sourcePath)
	if rulePath != "" && srcPath != "" {
		return rulePath == srcPath
	}

	ruleName := normalizeAppName(rule.AppName)
	if ruleName == "" && rulePath != "" {
		ruleName = normalizeAppName(filepath.Base(rule.AppPath))
	}
	srcName := normalizeAppName(sourceApp)
	if srcName == "" && srcPath != "" {
		srcName = normalizeAppName(filepath.Base(sourcePath))
	}
	if ruleName == "" || srcName == "" || srcName == "unknown" {
		return false
	}
	return ruleName == srcName
}

func normalizeRulePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return strings.ToLower(filepath.Clean(p))
}

// SameAppCopyRuleName reports whether two executable/application names refer to
// the same app after case-folding and stripping ".exe"/".app" suffixes.
func SameAppCopyRuleName(a, b string) bool {
	na := normalizeAppName(a)
	return na != "" && na == normalizeAppName(b)
}

func normalizeAppName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return ""
	}
	name = strings.TrimSuffix(name, ".exe")
	name = strings.TrimSuffix(name, ".app")
	return strings.TrimSpace(name)
}

// EvaluateCopySource evaluates per-app rules in order for a clipboard source.
// If any matching rule has action "ignore", ignored is true and no cleanup
// rules are returned. Otherwise all matching "clean" rules' raw strings are
// returned in order.
func EvaluateCopySource(enabled bool, appRules []AppCopyRule, sourceApp, sourcePath string) (ignored bool, appCleanupRaws []string) {
	if !enabled || len(appRules) == 0 {
		return false, nil
	}
	for _, r := range appRules {
		if !MatchAppCopyRule(r, sourceApp, sourcePath) {
			continue
		}
		if r.Action == AppCopyActionIgnore {
			return true, nil
		}
		if r.Action == AppCopyActionClean && strings.TrimSpace(r.CleanupRules) != "" {
			appCleanupRaws = append(appCleanupRaws, r.CleanupRules)
		}
	}
	return false, appCleanupRaws
}

// ParseCleanupRules parses newline-separated rules in "regex => replacement"
// format. Blank lines and "#" comments are ignored. Invalid lines (missing
// "=>", empty pattern, or invalid regex) are reported as 1-based line numbers.
func ParseCleanupRules(raw string) ([]CleanupRule, []int) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	cleanupCacheMu.RLock()
	if entry, ok := cleanupCache[raw]; ok {
		cleanupCacheMu.RUnlock()
		return entry.rules, entry.invalid
	}
	cleanupCacheMu.RUnlock()

	var rules []CleanupRule
	var invalid []int
	for i, rawLine := range strings.Split(raw, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		pattern, repl, ok := strings.Cut(line, "=>")
		if !ok {
			invalid = append(invalid, i+1)
			continue
		}
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			invalid = append(invalid, i+1)
			continue
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			invalid = append(invalid, i+1)
			continue
		}
		// Strip at most one separator space right after "=>" so users can write
		// "foo => bar" naturally while still preserving intentional leading spaces
		// or empty replacements ("foo => ").
		repl = strings.TrimPrefix(repl, " ")
		rules = append(rules, CleanupRule{
			Re:          re,
			Replacement: unescapeCleanupReplacement(repl),
		})
	}

	cleanupCacheMu.Lock()
	if len(cleanupCache) >= 32 {
		clear(cleanupCache)
	}
	cleanupCache[raw] = cleanupCacheEntry{rules: rules, invalid: invalid}
	cleanupCacheMu.Unlock()
	return rules, invalid
}

// InvalidCleanupRuleLines returns 1-based line numbers of malformed cleanup rules.
func InvalidCleanupRuleLines(raw string) []int {
	_, invalid := ParseCleanupRules(raw)
	return invalid
}

// ApplyCleanupRules applies global cleanup rules followed by any app-specific
// cleanup rules to text. It returns the resulting text and whether text changed.
func ApplyCleanupRules(text string, globalRaw string, appRaws ...string) (string, bool) {
	if text == "" {
		return text, false
	}
	cur := text
	applyRaw := func(raw string) {
		if strings.TrimSpace(raw) == "" {
			return
		}
		rules, _ := ParseCleanupRules(raw)
		for _, r := range rules {
			cur = r.Re.ReplaceAllString(cur, r.Replacement)
		}
	}
	applyRaw(globalRaw)
	for _, raw := range appRaws {
		applyRaw(raw)
	}
	return cur, cur != text
}

func unescapeCleanupReplacement(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case 'r':
				b.WriteByte('\r')
				i++
				continue
			case 't':
				b.WriteByte('\t')
				i++
				continue
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
