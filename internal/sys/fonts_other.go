//go:build !darwin || ios

package sys

// LocalizedFontNames is only needed on macOS where CoreText enumerates
// unlocalized family names; other platforms already return localized names.
func LocalizedFontNames([]string) map[string]string {
	return nil
}
