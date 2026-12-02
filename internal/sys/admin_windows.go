//go:build windows

package sys

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	elevatedWaitFlagPrefix        = "--wait-pid="
	elevatedWaitTimeout           = 10 * time.Second
	elevatedTaskName              = `MyTieZ\ElevatedAutostart`
	elevatedLoginArg              = "--mygo-opened-at-login"
	installElevatedAutostartArg   = "--install-elevated-autostart"
	uninstallElevatedAutostartArg = "--uninstall-elevated-autostart"
	elevatedHelperTimeout         = 60 * time.Second
	seeMaskNoCloseProcess         = 0x00000040
	swHide                        = 0
)

var (
	shell32                      = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW            = shell32.NewProc("ShellExecuteW")
	procShellExecuteExW          = shell32.NewProc("ShellExecuteExW")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

type shellExecuteInfoW struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	_            uint32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	_            uint32
	hIcon        uintptr
	hProcess     windows.Handle
}

// IsAdmin reports whether the current process is running with elevated privileges.
func IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// PrepareElevatedRestart waits for the previous instance to exit before
// acquiring the single-instance lock so an elevated restart never forwards
// to a shutting-down instance and exits.
func PrepareElevatedRestart() {
	waitPID, cleaned := extractWaitPID(os.Args)
	os.Args = cleaned
	if waitPID > 0 && waitPID != os.Getpid() {
		waitForProcessExit(waitPID, elevatedWaitTimeout)
	}
}

func waitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 || timeout <= 0 {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_, _ = windows.WaitForSingleObject(h, uint32(timeout.Milliseconds()))
}

func buildRestartAdminArgs(pid int, origArgs []string) []string {
	args := make([]string, 0, len(origArgs)+1)
	skipNext := false
	for _, a := range origArgs {
		if skipNext {
			skipNext = false
			continue
		}
		if a == "--wait-pid" {
			skipNext = true
			continue
		}
		if strings.HasPrefix(a, elevatedWaitFlagPrefix) {
			continue
		}
		args = append(args, a)
	}
	args = append(args, elevatedWaitFlagPrefix+strconv.Itoa(pid))
	return args
}

func extractWaitPID(args []string) (int, []string) {
	if len(args) == 0 {
		return 0, args
	}
	cleaned := make([]string, 0, len(args))
	cleaned = append(cleaned, args[0])
	waitPID := 0
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--wait-pid" {
			if i+1 < len(args) {
				if pid, err := strconv.Atoi(args[i+1]); err == nil && pid > 0 {
					waitPID = pid
				}
				i++
			}
			continue
		}
		if raw, ok := strings.CutPrefix(arg, elevatedWaitFlagPrefix); ok {
			if pid, err := strconv.Atoi(raw); err == nil && pid > 0 {
				waitPID = pid
			}
			continue
		}
		cleaned = append(cleaned, arg)
	}
	return waitPID, cleaned
}

// RestartAsAdmin launches a new elevated instance of the current executable via UAC.
func RestartAsAdmin() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verbPtr, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params := windows.ComposeCommandLine(buildRestartAdminArgs(os.Getpid(), os.Args[1:]))
	paramsPtr, err := syscall.UTF16PtrFromString(params)
	if err != nil {
		return err
	}
	dirPtr, err := syscall.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}
	// Pass foreground activation rights before launching so the elevated instance can raise its panel.
	const asfwAny = ^uint32(0)
	procAllowSetForegroundWindow.Call(uintptr(asfwAny))
	const swShowNormal = 1
	r, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(paramsPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		swShowNormal,
	)
	if r <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return callErr
		}
		return fmt.Errorf("ShellExecuteW failed with code %d", r)
	}
	return nil
}

// ElevatedAutoStartSupported reports whether elevated logon autostart is available on this OS.
func ElevatedAutoStartSupported() bool { return true }

// HandleElevatedAutostartCLI executes the elevated Task Scheduler install/uninstall
// helper when invoked with internal CLI flags, before single-instance locking or UI startup.
func HandleElevatedAutostartCLI() (handled bool, exitCode int) {
	return handleElevatedAutostartArgs(os.Args[1:], installElevatedAutoStartTask, uninstallElevatedAutoStartTask)
}

func handleElevatedAutostartArgs(args []string, installFn, uninstallFn func() error) (bool, int) {
	switch {
	case slices.Contains(args, installElevatedAutostartArg):
		if err := installFn(); err != nil {
			return true, 1
		}
		return true, 0
	case slices.Contains(args, uninstallElevatedAutostartArg):
		if err := uninstallFn(); err != nil {
			return true, 1
		}
		return true, 0
	default:
		return false, 0
	}
}

// IsElevatedAutoStartEnabled reports whether the Windows Task Scheduler logon task exists.
func IsElevatedAutoStartEnabled() bool {
	cmd := exec.Command("schtasks", "/Query", "/TN", elevatedTaskName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

// SetElevatedAutoStart creates or deletes the Windows Task Scheduler HighestAvailable
// logon task. When not currently elevated, it runs a hidden elevated helper via UAC.
func SetElevatedAutoStart(enabled bool) error {
	if IsAdmin() {
		if enabled {
			return installElevatedAutoStartTask()
		}
		return uninstallElevatedAutoStartTask()
	}
	if !enabled && !IsElevatedAutoStartEnabled() {
		return nil
	}
	return runElevatedAutostartHelper(enabled)
}

func currentWindowsUserID() string {
	if u, err := user.Current(); err == nil && strings.TrimSpace(u.Username) != "" {
		return u.Username
	}
	name := strings.TrimSpace(os.Getenv("USERNAME"))
	domain := strings.TrimSpace(os.Getenv("USERDOMAIN"))
	if domain != "" && name != "" {
		return domain + `\` + name
	}
	return name
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func buildElevatedAutostartTaskXML(exePath, workDir, userID string) string {
	exe := xmlEscape(exePath)
	dir := xmlEscape(workDir)
	uid := xmlEscape(userID)
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>%s</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>%s</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>false</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>4</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>%s</Arguments>
      <WorkingDirectory>%s</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`, uid, uid, exe, elevatedLoginArg, dir)
}

func encodeUTF16LEWithBOM(s string) []byte {
	units := utf16.Encode([]rune(s))
	buf := make([]byte, 2+len(units)*2)
	buf[0] = 0xFF
	buf[1] = 0xFE
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[2+i*2:], u)
	}
	return buf
}

func installElevatedAutoStartTask() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	userID := currentWindowsUserID()
	if userID == "" {
		return fmt.Errorf("cannot determine current Windows user")
	}
	xmlText := buildElevatedAutostartTaskXML(exe, filepath.Dir(exe), userID)
	f, err := os.CreateTemp("", "mytiez-autostart-*.xml")
	if err != nil {
		return err
	}
	xmlPath := f.Name()
	defer func() { _ = os.Remove(xmlPath) }()
	if _, err := f.Write(encodeUTF16LEWithBOM(xmlText)); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	cmd := exec.Command("schtasks", "/Create", "/TN", elevatedTaskName, "/XML", xmlPath, "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("schtasks create failed: %w (%s)", err, msg)
		}
		return fmt.Errorf("schtasks create failed: %w", err)
	}
	return nil
}

func uninstallElevatedAutoStartTask() error {
	if !IsElevatedAutoStartEnabled() {
		return nil
	}
	cmd := exec.Command("schtasks", "/Delete", "/TN", elevatedTaskName, "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("schtasks delete failed: %w (%s)", err, msg)
		}
		return fmt.Errorf("schtasks delete failed: %w", err)
	}
	return nil
}

func runElevatedAutostartHelper(install bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	arg := uninstallElevatedAutostartArg
	if install {
		arg = installElevatedAutostartArg
	}
	verbPtr, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	paramsPtr, err := syscall.UTF16PtrFromString(arg)
	if err != nil {
		return err
	}
	dirPtr, err := syscall.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}

	info := shellExecuteInfoW{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		lpDirectory:  dirPtr,
		nShow:        swHide,
	}
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if r == 0 || info.hProcess == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return callErr
		}
		return fmt.Errorf("administrator approval was canceled or elevation failed")
	}
	defer func() { _ = windows.CloseHandle(info.hProcess) }()

	wait, err := windows.WaitForSingleObject(info.hProcess, uint32(elevatedHelperTimeout.Milliseconds()))
	if err != nil {
		return err
	}
	if wait == uint32(windows.WAIT_TIMEOUT) {
		return fmt.Errorf("timed out waiting for elevated autostart helper")
	}
	if wait != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("elevated autostart helper wait failed (%d)", wait)
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &exitCode); err != nil {
		return err
	}
	if exitCode != 0 {
		return fmt.Errorf("elevated autostart helper exited with code %d", exitCode)
	}
	return nil
}
