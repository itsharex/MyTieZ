//go:build !windows

package sys

import "fmt"

// IsAdmin reports whether the current process is running with elevated privileges.
func IsAdmin() bool { return false }

// PrepareElevatedRestart is a no-op outside Windows.
func PrepareElevatedRestart() {}

// RestartAsAdmin is only supported on Windows.
func RestartAsAdmin() error {
	return fmt.Errorf("restart as admin is only supported on Windows")
}

// ElevatedAutoStartSupported reports whether elevated logon autostart is available on this OS.
func ElevatedAutoStartSupported() bool { return false }

// HandleElevatedAutostartCLI is a no-op outside Windows.
func HandleElevatedAutostartCLI() (handled bool, exitCode int) { return false, 0 }

// IsElevatedAutoStartEnabled always returns false outside Windows.
func IsElevatedAutoStartEnabled() bool { return false }

// SetElevatedAutoStart is only supported on Windows.
func SetElevatedAutoStart(bool) error {
	return fmt.Errorf("elevated autostart is only supported on Windows")
}
