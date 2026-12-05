//go:build darwin && !ios

package sys

import (
	"os"
	"sync"

	"github.com/ebitengine/purego/objc"
)

const nsApplicationActivateIgnoringOtherApps = 1 << 1

var (
	frontMu      sync.Mutex
	lastFrontPID int32
)

// TrackForegroundWindow records the PID of the frontmost non-self application.
func TrackForegroundWindow() {
	pid, _, _ := frontmostAppInfo()
	if pid <= 0 || int(pid) == os.Getpid() {
		return
	}
	frontMu.Lock()
	lastFrontPID = pid
	frontMu.Unlock()
}

// RestoreForegroundWindow reactivates the previously tracked application.
func RestoreForegroundWindow() bool {
	if ensureDarwinLibs() != nil {
		return false
	}
	frontMu.Lock()
	pid := lastFrontPID
	frontMu.Unlock()
	if pid <= 0 {
		return false
	}
	var ok bool
	withAutoreleasePool(func() {
		cls := cachedClass("NSRunningApplication")
		if cls == 0 {
			return
		}
		app := objcSend(objc.ID(cls), cachedSel("runningApplicationWithProcessIdentifier:"), uintptr(pid))
		if app == 0 {
			return
		}
		ok = byte(objcSend(app, cachedSel("activateWithOptions:"), nsApplicationActivateIgnoringOtherApps)) != 0
	})
	return ok
}

// StartForegroundWatcher is currently a no-op stub on macOS; TrackForegroundWindow
// is invoked directly before showing the panel.
func StartForegroundWatcher() (func(), bool) { return func() {}, false }

// IsLeftMouseButtonDown is a no-op stub on macOS while edge docking is disabled.
func IsLeftMouseButtonDown() bool { return false }
