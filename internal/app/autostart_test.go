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
	a.showSettings = true
	a.expanded.general = true
	a.settings.AutoStart = true

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.Advance(250 * time.Millisecond)

	// 1. Enable elevated autostart -> installs task and disables standard autostart.
	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsElevatedAutostart())); err != nil {
		t.Fatalf("click elevated autostart switch: %v", err)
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

	// 2. Enable standard autostart while elevated is on -> uninstalls elevated first, then enables standard.
	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsAutostart())); err != nil {
		t.Fatalf("click standard autostart switch: %v", err)
	}
	if a.settings.ElevatedAutoStart || !a.settings.AutoStart {
		t.Fatalf("expected ElevatedAutoStart=false and AutoStart=true, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
	if len(*elevCalls) != 2 || (*elevCalls)[1] || len(*stdCalls) != 2 || !(*stdCalls)[1] {
		t.Fatalf("expected elev=[true false] std=[false true], got elev=%v std=%v", *elevCalls, *stdCalls)
	}

	// 3. Failure (e.g. UAC canceled) when turning elevated on -> rolls back switch, keeps standard autostart intact, sets error toast.
	*elevErr = errors.New("uac canceled")
	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsElevatedAutostart())); err != nil {
		t.Fatalf("click elevated autostart switch (failing): %v", err)
	}
	if a.settings.ElevatedAutoStart || !a.settings.AutoStart {
		t.Fatalf("expected rollback ElevatedAutoStart=false and AutoStart=true, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
	if a.pickingApp || a.elevatedAutoStartBusy {
		t.Fatalf("expected busy flags cleared after error")
	}

	// 4. Failure removing elevated task when switching back to standard -> keeps elevated on and standard off.
	*elevErr = nil
	a.settings.ElevatedAutoStart = true
	a.settings.AutoStart = false
	*elevErr = errors.New("delete refused")
	tt.Frame()
	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsAutostart())); err != nil {
		t.Fatalf("click standard autostart switch (elevated delete fails): %v", err)
	}
	if !a.settings.ElevatedAutoStart || a.settings.AutoStart {
		t.Fatalf("expected rollback to ElevatedAutoStart=true AutoStart=false, got elev=%v std=%v", a.settings.ElevatedAutoStart, a.settings.AutoStart)
	}
}
