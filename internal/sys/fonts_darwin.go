//go:build darwin && !ios

package sys

import (
	"strings"

	"github.com/ebitengine/purego/objc"
)

// LocalizedFontNames resolves macOS AppKit localized display names for the
// given font family names using [NSFontManager localizedNameForFamily:face:].
// Only families whose localized name differs from the raw family name are
// included in the returned map.
func LocalizedFontNames(families []string) map[string]string {
	if len(families) == 0 || ensureDarwinLibs() != nil {
		return nil
	}
	var out map[string]string
	withAutoreleasePool(func() {
		cls := cachedClass("NSFontManager")
		if cls == 0 {
			return
		}
		fm := objcSend(objc.ID(cls), cachedSel("sharedFontManager"))
		if fm == 0 {
			return
		}
		sel := cachedSel("localizedNameForFamily:face:")
		for _, fam := range families {
			if fam == "" {
				continue
			}
			nsFam := goToNSString(fam)
			if nsFam == 0 {
				continue
			}
			loc := strings.TrimSpace(nsStringToGo(objcSend(fm, sel, uintptr(nsFam), 0)))
			if loc != "" && !strings.EqualFold(loc, fam) {
				if out == nil {
					out = make(map[string]string)
				}
				out[fam] = loc
			}
		}
	})
	return out
}
