//go:build darwin && !ios

package sys

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const nsUTF8StringEncoding = 4

var (
	darwinInitOnce sync.Once
	darwinInitErr  error

	msgSendAddr uintptr
	poolPushFn  uintptr
	poolPopFn   uintptr

	cfRelease                  func(cf uintptr)
	cgEventSourceCreate        func(stateID int32) uintptr
	cgEventSourceFlagsState    func(stateID int32) uint64
	cgEventCreateKeyboardEvent func(source uintptr, virtualKey uint16, keyDown bool) uintptr
	cgEventSetFlags            func(event uintptr, flags uint64)
	cgEventPost                func(tap uint32, event uintptr)

	axIsProcessTrusted            func() bool
	axIsProcessTrustedWithOptions func(options uintptr) bool
	axTrustedCheckPromptKey       objc.ID

	selMu    sync.RWMutex
	selCache = make(map[string]objc.SEL)
	clsCache = make(map[string]objc.Class)
)

func ensureDarwinLibs() error {
	darwinInitOnce.Do(func() {
		libObjC, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			darwinInitErr = fmt.Errorf("dlopen libobjc: %w", err)
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
			darwinInitErr = fmt.Errorf("dlopen Foundation: %w", err)
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
			darwinInitErr = fmt.Errorf("dlopen AppKit: %w", err)
			return
		}
		libCF, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			darwinInitErr = fmt.Errorf("dlopen CoreFoundation: %w", err)
			return
		}
		libCG, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			darwinInitErr = fmt.Errorf("dlopen CoreGraphics: %w", err)
			return
		}
		libAS, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			darwinInitErr = fmt.Errorf("dlopen ApplicationServices: %w", err)
			return
		}

		if msgSendAddr, err = purego.Dlsym(libObjC, "objc_msgSend"); err != nil {
			darwinInitErr = fmt.Errorf("dlsym objc_msgSend: %w", err)
			return
		}
		if poolPushFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPush"); err != nil {
			darwinInitErr = fmt.Errorf("dlsym objc_autoreleasePoolPush: %w", err)
			return
		}
		if poolPopFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPop"); err != nil {
			darwinInitErr = fmt.Errorf("dlsym objc_autoreleasePoolPop: %w", err)
			return
		}

		purego.RegisterLibFunc(&cfRelease, libCF, "CFRelease")
		purego.RegisterLibFunc(&cgEventSourceCreate, libCG, "CGEventSourceCreate")
		purego.RegisterLibFunc(&cgEventSourceFlagsState, libCG, "CGEventSourceFlagsState")
		purego.RegisterLibFunc(&cgEventCreateKeyboardEvent, libCG, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&cgEventSetFlags, libCG, "CGEventSetFlags")
		purego.RegisterLibFunc(&cgEventPost, libCG, "CGEventPost")

		purego.RegisterLibFunc(&axIsProcessTrusted, libAS, "AXIsProcessTrusted")
		purego.RegisterLibFunc(&axIsProcessTrustedWithOptions, libAS, "AXIsProcessTrustedWithOptions")
		if p, err := purego.Dlsym(libAS, "kAXTrustedCheckOptionPrompt"); err == nil && p != 0 {
			axTrustedCheckPromptKey = **(**objc.ID)(unsafe.Pointer(&p))
		}
	})
	return darwinInitErr
}

// withAutoreleasePool pins the goroutine to its OS thread so push/pop always
// execute on the same thread as required by the Objective-C runtime.
func withAutoreleasePool(fn func()) {
	if poolPushFn == 0 || poolPopFn == 0 {
		fn()
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool, _, _ := purego.SyscallN(poolPushFn)
	defer purego.SyscallN(poolPopFn, pool)
	fn()
}

func cachedSel(name string) objc.SEL {
	selMu.RLock()
	s, ok := selCache[name]
	selMu.RUnlock()
	if ok {
		return s
	}
	s = objc.RegisterName(name)
	selMu.Lock()
	selCache[name] = s
	selMu.Unlock()
	return s
}

func cachedClass(name string) objc.Class {
	selMu.RLock()
	c, ok := clsCache[name]
	selMu.RUnlock()
	if ok {
		return c
	}
	c = objc.GetClass(name)
	if c != 0 {
		selMu.Lock()
		clsCache[name] = c
		selMu.Unlock()
	}
	return c
}

//go:uintptrescapes
func objcSend(obj objc.ID, sel objc.SEL, args ...uintptr) objc.ID {
	if obj == 0 || sel == 0 || msgSendAddr == 0 {
		return 0
	}
	var a [12]uintptr
	a[0], a[1] = uintptr(obj), uintptr(sel)
	n := copy(a[2:], args)
	r, _, _ := purego.SyscallN(msgSendAddr, a[:n+2]...)
	return objc.ID(r)
}

func nsStringToGo(str objc.ID) string {
	if str == 0 {
		return ""
	}
	p := objcSend(str, cachedSel("UTF8String"))
	if p == 0 {
		return ""
	}
	n := int(objcSend(str, cachedSel("lengthOfBytesUsingEncoding:"), nsUTF8StringEncoding))
	if n <= 0 {
		return ""
	}
	return string(unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), n))
}

func goToNSString(s string) objc.ID {
	cls := cachedClass("NSString")
	if cls == 0 {
		return 0
	}
	b := unsafe.StringData(s)
	str := objcSend(
		objcSend(objc.ID(cls), cachedSel("alloc")),
		cachedSel("initWithBytes:length:encoding:"),
		uintptr(unsafe.Pointer(b)),
		uintptr(len(s)),
		nsUTF8StringEncoding,
	)
	runtime.KeepAlive(s)
	return objcSend(str, cachedSel("autorelease"))
}

func frontmostAppInfo() (pid int32, name, bundlePath string) {
	if ensureDarwinLibs() != nil {
		return 0, "", ""
	}
	withAutoreleasePool(func() {
		wsCls := cachedClass("NSWorkspace")
		if wsCls == 0 {
			return
		}
		ws := objcSend(objc.ID(wsCls), cachedSel("sharedWorkspace"))
		if ws == 0 {
			return
		}
		app := objcSend(ws, cachedSel("frontmostApplication"))
		if app == 0 {
			return
		}
		pid = int32(objcSend(app, cachedSel("processIdentifier")))
		name = nsStringToGo(objcSend(app, cachedSel("localizedName")))
		if url := objcSend(app, cachedSel("bundleURL")); url != 0 {
			bundlePath = nsStringToGo(objcSend(url, cachedSel("path")))
		}
		if bundlePath == "" {
			if url := objcSend(app, cachedSel("executableURL")); url != 0 {
				bundlePath = nsStringToGo(objcSend(url, cachedSel("path")))
			}
		}
		if name == "" && bundlePath != "" {
			name = filepath.Base(bundlePath)
		}
	})
	return pid, name, bundlePath
}
