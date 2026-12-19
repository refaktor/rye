//go:build !b_screenshot
// +build !b_screenshot

package screenshot

import (
	"github.com/refaktor/rye/env"
)

// Builtins_screenshot is empty when Rye is built without the b_screenshot tag.
var Builtins_screenshot = map[string]*env.Builtin{}
