//go:build !windows && !(darwin && !ios)

package sys

func CaptureClipboardSource() (string, string) {
	return "Unknown", ""
}
