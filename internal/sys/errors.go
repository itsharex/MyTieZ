package sys

import "errors"

// ErrAccessibilityPermission indicates macOS Accessibility permission is required
// before synthetic keyboard events can be posted.
var ErrAccessibilityPermission = errors.New("accessibility permission required")
