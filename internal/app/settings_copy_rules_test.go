package app

import (
	"testing"

	"mytiez/internal/store"

	"github.com/egoist/mygo/ui"
)

func TestApplyCopyRulesToText(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := newClipApp(st, nil)
	a.settings.CopyRulesEnabled = true
	a.settings.CleanupRules = `(?i)secret=\S+ => secret=[MASK]`

	// Matching cleanup rule rewrites text and strips HTML so formatted paste
	// cannot leak original uncleaned text.
	text, htmlOut, skip := a.applyCopyRulesToText("key secret=xyz123", "<b>key secret=xyz123</b>", nil)
	if skip {
		t.Fatalf("expected skip=false")
	}
	if text != "key secret=[MASK]" {
		t.Fatalf("text = %q, want %q", text, "key secret=[MASK]")
	}
	if htmlOut != "" {
		t.Fatalf("expected HTML cleared after cleanup rewrite, got %q", htmlOut)
	}

	// Non-matching rule keeps original text and HTML intact.
	text2, htmlOut2, skip2 := a.applyCopyRulesToText("hello", "<b>hello</b>", nil)
	if skip2 || text2 != "hello" || htmlOut2 != "<b>hello</b>" {
		t.Fatalf("unexpected unchanged result: text=%q html=%q skip=%v", text2, htmlOut2, skip2)
	}

	// Rule that removes all content skips recording.
	_, _, skip3 := a.applyCopyRulesToText("secret=only", "", []string{`secret=\[MASK\] => `})
	if !skip3 {
		t.Fatalf("expected skip=true when cleaned text becomes empty")
	}
}

func TestCopyRulesUIManagementAndRender(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := newClipApp(st, nil)
	a.settingsPage.open = true
	a.expanded.privacy = true
	a.settings.CopyRulesEnabled = true
	a.expanded.copyRulesApps = true
	a.expanded.copyRulesCleanup = true

	a.addAppCopyRuleByName("KeePass.exe")
	a.addAppCopyRuleByName("keepass")     // duplicate should be ignored
	a.addAppCopyRuleByName("KEEPASS.EXE") // uppercase suffix duplicate should be ignored
	if len(a.settings.AppCopyRules) != 1 {
		t.Fatalf("expected 1 deduplicated rule, got %d", len(a.settings.AppCopyRules))
	}
	id := a.settings.AppCopyRules[0].ID
	a.toggleAppCopyRuleAction(id)
	if a.settings.AppCopyRules[0].Action != store.AppCopyActionClean {
		t.Fatalf("expected action switched to clean, got %q", a.settings.AppCopyRules[0].Action)
	}

	a.addCommonPasswordManagerRules()
	if len(a.settings.AppCopyRules) < len(store.CommonPasswordManagerApps) {
		t.Fatalf("expected common password managers added, got %d rules", len(a.settings.AppCopyRules))
	}

	tester := ui.NewTester(a.view, 400, 700)
	tester.Frame()
	a.deleteAppCopyRule(id)
	tester.Frame()
}
