//go:build darwin && !ios

package sys

import (
	"errors"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego/objc"
)

const (
	kVKANSIV                         uint16 = 0x09
	kCGEventFlagMaskCommand          uint64 = 1 << 20
	kCGHIDEventTap                   uint32 = 0
	kCGEventSourceStateHIDSystemState int32  = 1
)

var axPrompted atomic.Bool

// CancelGameModePaste is a no-op on macOS.
func CancelGameModePaste() {}

// SendPasteWith posts a synthetic Cmd+V keystroke via CoreGraphics on macOS.
func SendPasteWith(method, text string, isTextKind bool) error {
	if err := ensureDarwinLibs(); err != nil {
		return err
	}
	if axIsProcessTrusted == nil || cgEventSourceCreate == nil || cgEventCreateKeyboardEvent == nil || cgEventSetFlags == nil || cgEventPost == nil || cfRelease == nil {
		return errors.New("macOS CoreGraphics/ApplicationServices symbols unavailable")
	}

	if !axIsProcessTrusted() {
		if axPrompted.CompareAndSwap(false, true) && axIsProcessTrustedWithOptions != nil {
			withAutoreleasePool(func() {
				key := axTrustedCheckPromptKey
				if key == 0 {
					key = goToNSString("AXTrustedCheckOptionPrompt")
				}
				dictCls := cachedClass("NSDictionary")
				numCls := cachedClass("NSNumber")
				if dictCls != 0 && numCls != 0 && key != 0 {
					yes := objcSend(objc.ID(numCls), cachedSel("numberWithBool:"), 1)
					dict := objcSend(objc.ID(dictCls), cachedSel("dictionaryWithObject:forKey:"), uintptr(yes), uintptr(key))
					if dict != 0 {
						axIsProcessTrustedWithOptions(uintptr(dict))
					}
				}
			})
		}
		return ErrAccessibilityPermission
	}

	src := cgEventSourceCreate(kCGEventSourceStateHIDSystemState)
	if src != 0 {
		defer cfRelease(src)
	}
	down := cgEventCreateKeyboardEvent(src, kVKANSIV, true)
	if down == 0 {
		return errors.New("CGEventCreateKeyboardEvent keydown returned nil")
	}
	defer cfRelease(down)

	up := cgEventCreateKeyboardEvent(src, kVKANSIV, false)
	if up == 0 {
		return errors.New("CGEventCreateKeyboardEvent keyup returned nil")
	}
	defer cfRelease(up)

	cgEventSetFlags(down, kCGEventFlagMaskCommand)
	cgEventSetFlags(up, kCGEventFlagMaskCommand)

	cgEventPost(kCGHIDEventTap, down)
	time.Sleep(15 * time.Millisecond)
	cgEventPost(kCGHIDEventTap, up)
	return nil
}
