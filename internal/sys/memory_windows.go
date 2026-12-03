//go:build windows

package sys

import (
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess    = kernel32.NewProc("GetCurrentProcess")
	procGetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
	procSetProcessWorkingSet = kernel32.NewProc("SetProcessWorkingSetSize")
)

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

const (
	// MemoryTrimThresholdBytes is the total working set size threshold (128 MB)
	// below which the 5s hidden-panel release leaves caches and physical pages untouched.
	MemoryTrimThresholdBytes = 128 << 20
	// Active/short-hide trim keeps a 48-80 MB soft working set target so hot code,
	// shared system DLLs, and GPU/font pages stay resident without page-fault thrash.
	memoryActiveSoftMinBytes = 48 << 20
	memoryActiveSoftMaxBytes = 80 << 20
	// Idle-unload trim (after 10m hidden) uses a 32-64 MB soft working set target
	// aligned with the unloaded process's natural total working set.
	memoryIdleSoftMinBytes = 32 << 20
	memoryIdleSoftMaxBytes = 64 << 20
)

// WorkingSetBytes returns the current physical working set size of the process in bytes.
func WorkingSetBytes() uintptr {
	proc, _, _ := procGetCurrentProcess.Call()
	if proc == 0 {
		return 0
	}
	var pmc processMemoryCounters
	pmc.cb = uint32(unsafe.Sizeof(pmc))
	ok, _, _ := procGetProcessMemoryInfo.Call(proc, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb))
	if ok == 0 {
		return 0
	}
	return pmc.workingSetSize
}

// TrimMemory gently trims excess physical pages when the total working set exceeds 128 MB,
// keeping a 48-80 MB soft working set target to avoid aggressive page-out thrashing.
func TrimMemory() bool {
	return trimWorkingSetAbove(MemoryTrimThresholdBytes, memoryActiveSoftMinBytes, memoryActiveSoftMaxBytes)
}

// TrimIdleMemory trims excess physical pages when the app has been hidden and
// unloaded for an idle period, using the 64 MB idle soft ceiling as threshold.
func TrimIdleMemory() bool {
	return trimWorkingSetAbove(memoryIdleSoftMaxBytes, memoryIdleSoftMinBytes, memoryIdleSoftMaxBytes)
}

func trimWorkingSetAbove(threshold, softMin, softMax uintptr) bool {
	proc, _, _ := procGetCurrentProcess.Call()
	if proc == 0 {
		return false
	}
	var pmc processMemoryCounters
	pmc.cb = uint32(unsafe.Sizeof(pmc))
	ok, _, _ := procGetProcessMemoryInfo.Call(proc, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb))
	if ok == 0 || pmc.workingSetSize <= threshold {
		return false
	}
	_, _, _ = procSetProcessWorkingSet.Call(proc, softMin, softMax)
	return true
}
