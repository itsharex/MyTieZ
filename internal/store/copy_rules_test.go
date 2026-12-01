package store

import (
	"slices"
	"testing"
)

func TestMatchAppCopyRule(t *testing.T) {
	cases := []struct {
		name       string
		rule       AppCopyRule
		sourceApp  string
		sourcePath string
		want       bool
	}{
		{
			name:       "disabled rule never matches",
			rule:       AppCopyRule{Enabled: false, AppName: "KeePass.exe", Action: AppCopyActionIgnore},
			sourceApp:  "KeePass.exe",
			sourcePath: `C:\Program Files\KeePass\KeePass.exe`,
			want:       false,
		},
		{
			name:       "name match case-insensitive without exe suffix",
			rule:       AppCopyRule{Enabled: true, AppName: "keepass", Action: AppCopyActionIgnore},
			sourceApp:  "KeePass.exe",
			sourcePath: `C:\Program Files\KeePass\KeePass.exe`,
			want:       true,
		},
		{
			name:       "full path match wins and differentiates directories",
			rule:       AppCopyRule{Enabled: true, AppName: "code.exe", AppPath: `C:\Tools\Code.exe`, Action: AppCopyActionIgnore},
			sourceApp:  "Code.exe",
			sourcePath: `D:\Other\Code.exe`,
			want:       false,
		},
		{
			name:       "full path match case-insensitive",
			rule:       AppCopyRule{Enabled: true, AppName: "code.exe", AppPath: `C:\Tools\Code.exe`, Action: AppCopyActionIgnore},
			sourceApp:  "Code.exe",
			sourcePath: `c:\tools\code.exe`,
			want:       true,
		},
		{
			name:       "unknown source never matches name rule",
			rule:       AppCopyRule{Enabled: true, AppName: "Unknown", Action: AppCopyActionIgnore},
			sourceApp:  "Unknown",
			sourcePath: "",
			want:       false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchAppCopyRule(tc.rule, tc.sourceApp, tc.sourcePath); got != tc.want {
				t.Fatalf("MatchAppCopyRule() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEvaluateCopySource(t *testing.T) {
	rules := []AppCopyRule{
		{ID: "r1", Enabled: true, AppName: "chrome.exe", Action: AppCopyActionClean, CleanupRules: `utm_\w+=\w+ => `},
		{ID: "r2", Enabled: true, AppName: "KeePass.exe", Action: AppCopyActionIgnore},
		{ID: "r3", Enabled: true, AppName: "chrome", Action: AppCopyActionClean, CleanupRules: `\s+$ => `},
	}

	if ignored, raws := EvaluateCopySource(false, rules, "KeePass.exe", ""); ignored || len(raws) != 0 {
		t.Fatalf("disabled copy rules should not evaluate: ignored=%v raws=%v", ignored, raws)
	}
	if ignored, raws := EvaluateCopySource(true, rules, "KeePass.exe", ""); !ignored || len(raws) != 0 {
		t.Fatalf("expected KeePass.exe to be ignored: ignored=%v raws=%v", ignored, raws)
	}
	ignored, raws := EvaluateCopySource(true, rules, "CHROME.EXE", "")
	if ignored {
		t.Fatalf("chrome.exe should not be ignored")
	}
	if len(raws) != 2 {
		t.Fatalf("expected 2 cleanup rule blocks for chrome, got %d", len(raws))
	}
}

func TestParseAndApplyCleanupRules(t *testing.T) {
	raw := `
# comment line
(?i)(token\s*[:=]\s*)\S+ => $1[REDACTED]
\r?\n => \t
broken_line_without_arrow
[unclosed_regex => x
`
	rules, invalid := ParseCleanupRules(raw)
	if len(rules) != 2 {
		t.Fatalf("expected 2 valid rules, got %d", len(rules))
	}
	if !slices.Equal(invalid, []int{5, 6}) {
		t.Fatalf("invalid lines = %v, want [5 6]", invalid)
	}

	out, changed := ApplyCleanupRules("token=abc123\nnext", raw)
	if !changed {
		t.Fatalf("expected changed=true")
	}
	if out != "token=[REDACTED]\tnext" {
		t.Fatalf("out = %q, want %q", out, "token=[REDACTED]\tnext")
	}

	// Empty replacement deletes matched segment.
	out2, changed2 := ApplyCleanupRules("https://example.com/?a=1&utm_source=foo", `&utm_[^=&]+=[^&]* => `)
	if !changed2 || out2 != "https://example.com/?a=1" {
		t.Fatalf("out2 = %q (changed=%v), want https://example.com/?a=1", out2, changed2)
	}

	// No match leaves text unchanged.
	out3, changed3 := ApplyCleanupRules("plain text", `foo => bar`)
	if changed3 || out3 != "plain text" {
		t.Fatalf("expected unchanged text, got %q changed=%v", out3, changed3)
	}
}

func TestCopyRulesSettingsPersistence(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := DefaultSettings()
	cfg.CopyRulesEnabled = true
	cfg.CleanupRules = `foo => bar`
	cfg.AppCopyRules = []AppCopyRule{
		{Enabled: true, AppName: "KeePass.exe", Action: "invalid_action"},
		{Enabled: true, AppPath: `C:\Apps\WeChat.exe`, Action: AppCopyActionClean, CleanupRules: `a => b`},
	}
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	loaded, err := st.LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if !loaded.CopyRulesEnabled || loaded.CleanupRules != `foo => bar` {
		t.Fatalf("unexpected loaded copy rules settings: %+v", loaded)
	}
	if len(loaded.AppCopyRules) != 2 {
		t.Fatalf("expected 2 normalized app rules, got %d", len(loaded.AppCopyRules))
	}
	if loaded.AppCopyRules[0].Action != AppCopyActionIgnore || loaded.AppCopyRules[0].ID == "" {
		t.Fatalf("expected normalized action=ignore and non-empty ID, got %+v", loaded.AppCopyRules[0])
	}
	if loaded.AppCopyRules[1].AppName != "WeChat.exe" {
		t.Fatalf("expected derived AppName WeChat.exe, got %q", loaded.AppCopyRules[1].AppName)
	}
}
