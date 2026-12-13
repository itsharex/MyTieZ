package app

import (
	"errors"
	"testing"
	"time"

	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func stubAutoStartHooks(t *testing.T) (stdCalls, elevCalls *[]bool, setStdErr, setElevErr *error) {
	t.Helper()
	withCurrentOS(t, "windows")
	var std, elev []bool
	var stdErr, elevErr error
	var stdState bool

	origOpen := openAtLoginFn
	origSetStd := setOpenAtLoginFn
	origSupported := elevatedAutoStartSupportedFn
	origIsElev := isElevatedAutoStartEnabledFn
	origSetElev := setElevatedAutoStartFn

	openAtLoginFn = func() bool { return stdState }
	setOpenAtLoginFn = func(on bool) error {
		std = append(std, on)
		if stdErr != nil {
			return stdErr
		}
		stdState = on
		return nil
	}
	elevatedAutoStartSupportedFn = func() bool { return true }
	isElevatedAutoStartEnabledFn = func() bool { return false }
	setElevatedAutoStartFn = func(on bool) error {
		elev = append(elev, on)
		return elevErr
	}

	t.Cleanup(func() {
		openAtLoginFn = origOpen
		setOpenAtLoginFn = origSetStd
		elevatedAutoStartSupportedFn = origSupported
		isElevatedAutoStartEnabledFn = origIsElev
		setElevatedAutoStartFn = origSetElev
	})
	return &std, &elev, &stdErr, &elevErr
}

func TestElevatedAutoStartMutualExclusionAndRollback(t *testing.T) {
	stdCalls, elevCalls, _, elevErr := stubAutoStartHooks(t)
	msgs := locales.In("zh-Hans")

	st, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	a.expanded.general = true
	a.settings.AutoStart = true

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.Advance(250 * time.Millisecond)

	// 1. Switch to admin autostart -> installs task and disables standard autostart.
	if err := tt.Click(msgs.SettingsAutostartAdminA11y()); err != nil {
		t.Fatalf("click admin autostart option: %v", err)
	}
	if !a.settings.ElevatedAutoStart || a.settings.AutoStart {
		t.Fatalf("expected ElevatedAutoStart=true and AutoStart=false, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
	if len(*elevCalls) != 1 || !(*elevCalls)[0] || len(*stdCalls) != 1 || (*stdCalls)[0] {
		t.Fatalf("expected elev=[true] std=[false], got elev=%v std=%v", *elevCalls, *stdCalls)
	}
	if loaded, err := st.LoadSettings(); err != nil || !loaded.ElevatedAutoStart || loaded.AutoStart {
		t.Fatalf("expected persisted ElevatedAutoStart=true AutoStart=false, err=%v cfg=%+v", err, loaded)
	}

	// 2. Switch to standard autostart while elevated is on -> uninstalls elevated first, then enables standard.
	if err := tt.Click(msgs.SettingsAutostartStandardA11y()); err != nil {
		t.Fatalf("click standard autostart option: %v", err)
	}
	if a.settings.ElevatedAutoStart || !a.settings.AutoStart {
		t.Fatalf("expected ElevatedAutoStart=false and AutoStart=true, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
	if len(*elevCalls) != 2 || (*elevCalls)[1] || len(*stdCalls) != 2 || !(*stdCalls)[1] {
		t.Fatalf("expected elev=[true false] std=[false true], got elev=%v std=%v", *elevCalls, *stdCalls)
	}

	// 3. Failure (e.g. UAC canceled) when turning elevated on -> rolls back, keeps standard autostart intact, clears busy flags.
	*elevErr = errors.New("uac canceled")
	if err := tt.Click(msgs.SettingsAutostartAdminA11y()); err != nil {
		t.Fatalf("click admin autostart option (failing): %v", err)
	}
	if a.settings.ElevatedAutoStart || !a.settings.AutoStart {
		t.Fatalf("expected rollback ElevatedAutoStart=false and AutoStart=true, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
	if a.panelWin.pickingApp || a.adminOps.autoStartBusy {
		t.Fatalf("expected busy flags cleared after error")
	}

	// 4. Failure removing elevated task when switching back to standard -> keeps elevated on and standard off.
	*elevErr = nil
	a.settings.ElevatedAutoStart = true
	a.settings.AutoStart = false
	*elevErr = errors.New("delete refused")
	tt.Frame()
	if err := tt.Click(msgs.SettingsAutostartStandardA11y()); err != nil {
		t.Fatalf("click standard autostart option (elevated delete fails): %v", err)
	}
	if !a.settings.ElevatedAutoStart || a.settings.AutoStart {
		t.Fatalf("expected rollback to ElevatedAutoStart=true AutoStart=false, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}

	// 5. Switch to Off -> removes elevated task and leaves both off.
	*elevErr = nil
	tt.Frame()
	if err := tt.Click(msgs.SettingsAutostartOffA11y()); err != nil {
		t.Fatalf("click off autostart option: %v", err)
	}
	if a.settings.ElevatedAutoStart || a.settings.AutoStart {
		t.Fatalf("expected both off after clicking Off, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
}

func TestSetAutoStartModeOffClearsBothWhenCoexisting(t *testing.T) {
	stdCalls, elevCalls, stdErr, _ := stubAutoStartHooks(t)

	st, a := newTestAppWithStore(t)
	a.settings.AutoStart = true
	a.settings.ElevatedAutoStart = true

	// Switching to Off while both standard and elevated flags are set clears both.
	a.setAutoStartMode("off")
	if a.settings.ElevatedAutoStart || a.settings.AutoStart {
		t.Fatalf("expected both autostart modes disabled, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
	if len(*elevCalls) != 1 || (*elevCalls)[0] || len(*stdCalls) != 1 || (*stdCalls)[0] {
		t.Fatalf("expected elev=[false] std=[false], got elev=%v std=%v", *elevCalls, *stdCalls)
	}
	if loaded, err := st.LoadSettings(); err != nil || loaded.ElevatedAutoStart || loaded.AutoStart {
		t.Fatalf("expected persisted both off, err=%v cfg=%+v", err, loaded)
	}

	// If disabling the coexisting standard autostart fails, keep AutoStart=true and report status.
	a.settings.AutoStart = true
	a.settings.ElevatedAutoStart = true
	*stdErr = errors.New("registry denied")
	a.setAutoStartMode("off")
	if a.settings.ElevatedAutoStart || !a.settings.AutoStart {
		t.Fatalf("expected ElevatedAutoStart=false and AutoStart=true on std error, got elev=%v std=%v",
			a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
	if a.toast.message == "" {
		t.Fatalf("expected error status toast when disabling coexisting standard autostart fails")
	}
}
