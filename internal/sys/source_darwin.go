//go:build darwin && !ios

package sys

import "os"

// CaptureClipboardSource returns the localized app name and .app bundle path of
// the current frontmost macOS application when it is not this process.
func CaptureClipboardSource() (string, string) {
	pid, name, path := frontmostAppInfo()
	if pid <= 0 || int(pid) == os.Getpid() || (name == "" && path == "") {
		return "Unknown", ""
	}
	if name == "" {
		name = "Unknown"
	}
	return name, path
}
