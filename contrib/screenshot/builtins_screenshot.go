//go:build b_screenshot
// +build b_screenshot

// Package screenshot exposes bindings for github.com/kbinani/screenshot.
//
// Build Rye with the b_screenshot tag (and b_contrib) to enable these builtins:
//
//	go build -tags "b_contrib,b_screenshot" .
package screenshot

import (
	"bytes"
	"image"
	"image/png"
	"os"

	screenshotlib "github.com/kbinani/screenshot"
	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
)

const imageKind = "screenshot-image"

// rectToDict converts an image.Rectangle into a Rye dict with x, y, width and height.
func rectToDict(r image.Rectangle) env.Dict {
	return *env.NewDict(map[string]any{
		"x":      *env.NewInteger(int64(r.Min.X)),
		"y":      *env.NewInteger(int64(r.Min.Y)),
		"width":  *env.NewInteger(int64(r.Dx())),
		"height": *env.NewInteger(int64(r.Dy())),
	})
}

// objectToInt extracts an int from a Rye integer/decimal or a raw Go numeric value.
func objectToInt(obj any) (int, bool) {
	switch v := obj.(type) {
	case env.Integer:
		return int(v.Value), true
	case env.Decimal:
		return int(v.Value), true
	case int:
		return v, true
	case int32:
		return int(v), true
	case int64:
		return int(v), true
	case uint:
		return int(v), true
	case uint32:
		return int(v), true
	case uint64:
		return int(v), true
	case float64:
		return int(v), true
	}
	return 0, false
}

// rectFromObject parses a rectangle from a Rye dict {x y width height} or a
// block {x y width height}.
func rectFromObject(obj env.Object) (image.Rectangle, bool) {
	switch v := obj.(type) {
	case env.Dict:
		x, okX := objectToInt(v.Data["x"])
		y, okY := objectToInt(v.Data["y"])
		width, okW := objectToInt(v.Data["width"])
		height, okH := objectToInt(v.Data["height"])
		if !okW {
			width, okW = objectToInt(v.Data["w"])
		}
		if !okH {
			height, okH = objectToInt(v.Data["h"])
		}
		if okX && okY && okW && okH {
			return image.Rect(x, y, x+width, y+height), true
		}
	case env.Block:
		if v.Series.Len() != 4 {
			return image.Rectangle{}, false
		}
		x, okX := objectToInt(v.Series.Get(0))
		y, okY := objectToInt(v.Series.Get(1))
		width, okW := objectToInt(v.Series.Get(2))
		height, okH := objectToInt(v.Series.Get(3))
		if okX && okY && okW && okH {
			return image.Rect(x, y, x+width, y+height), true
		}
	}
	return image.Rectangle{}, false
}

// imageFromObject extracts the wrapped *image.RGBA from a Rye native.
func imageFromObject(obj env.Object) (*image.RGBA, bool) {
	nat, ok := obj.(env.Native)
	if !ok {
		return nil, false
	}
	img, ok := nat.Value.(*image.RGBA)
	return img, ok
}

func pathFromObject(obj env.Object) (string, bool) {
	switch v := obj.(type) {
	case env.String:
		return v.Value, true
	case env.Uri:
		return v.GetPath(), true
	}
	return "", false
}

func captureResult(ps *env.ProgramState, img *image.RGBA, err error, name string) env.Object {
	if err != nil {
		return evaldo.MakeBuiltinError(ps, err.Error(), name)
	}
	return *env.NewNative(ps.Idx, img, imageKind)
}

var Builtins_screenshot = map[string]*env.Builtin{

	//
	// ##### Screenshot ##### "Functions for capturing desktop screenshots"
	//

	// Tests:
	// equal { screenshot-num-active-displays |type? } 'integer
	// Returns:
	// * integer - number of active displays
	"screenshot-num-active-displays": {
		Argsn: 0,
		Doc:   "Returns the number of active displays.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewInteger(int64(screenshotlib.NumActiveDisplays()))
		},
	},

	// Tests:
	// equal { screenshot-display-bounds 0 |type? } 'dict
	// Args:
	// * display: display index (0 is the primary display)
	// Returns:
	// * dict { x y width height } - bounds of the display
	"screenshot-display-bounds": {
		Argsn: 1,
		Doc:   "Returns the bounds of a display as a dict { x y width height }. Display 0 is the primary display.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			idx, ok := objectToInt(arg0)
			if !ok {
				return evaldo.MakeArgError(ps, 1, []env.Type{env.IntegerType}, "screenshot-display-bounds")
			}
			return rectToDict(screenshotlib.GetDisplayBounds(idx))
		},
	},

	// Tests:
	// equal { screenshot-capture 0 0 10 10 |type? } 'native
	// Args:
	// * x: left coordinate
	// * y: top coordinate
	// * width: capture width
	// * height: capture height
	// Returns:
	// * native screenshot-image
	"screenshot-capture": {
		Argsn: 4,
		Doc:   "Captures a rectangular region of the desktop. Returns a screenshot-image native (or an error).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			x, okX := objectToInt(arg0)
			y, okY := objectToInt(arg1)
			width, okW := objectToInt(arg2)
			height, okH := objectToInt(arg3)
			if !okX {
				return evaldo.MakeArgError(ps, 1, []env.Type{env.IntegerType}, "screenshot-capture")
			}
			if !okY {
				return evaldo.MakeArgError(ps, 2, []env.Type{env.IntegerType}, "screenshot-capture")
			}
			if !okW {
				return evaldo.MakeArgError(ps, 3, []env.Type{env.IntegerType}, "screenshot-capture")
			}
			if !okH {
				return evaldo.MakeArgError(ps, 4, []env.Type{env.IntegerType}, "screenshot-capture")
			}
			img, err := screenshotlib.Capture(x, y, width, height)
			return captureResult(ps, img, err, "screenshot-capture")
		},
	},

	// Tests:
	// equal { screenshot-capture-rect { 0 0 10 10 } |type? } 'native
	// Args:
	// * rect: dict { x y width height } or block { x y width height }
	// Returns:
	// * native screenshot-image
	"screenshot-capture-rect": {
		Argsn: 1,
		Doc:   "Captures a rectangular region given as a dict { x y width height } or block { x y width height }. Returns a screenshot-image native (or an error).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			rect, ok := rectFromObject(arg0)
			if !ok {
				return evaldo.MakeBuiltinError(ps, "expected a dict { x y width height } or a block of 4 integers.", "screenshot-capture-rect")
			}
			img, err := screenshotlib.CaptureRect(rect)
			return captureResult(ps, img, err, "screenshot-capture-rect")
		},
	},

	// Tests:
	// equal { screenshot-capture-display 0 |type? } 'native
	// Args:
	// * display: display index (0 is the primary display)
	// Returns:
	// * native screenshot-image
	"screenshot-capture-display": {
		Argsn: 1,
		Doc:   "Captures a whole display. Display 0 is the primary display. Returns a screenshot-image native (or an error).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			idx, ok := objectToInt(arg0)
			if !ok {
				return evaldo.MakeArgError(ps, 1, []env.Type{env.IntegerType}, "screenshot-capture-display")
			}
			img, err := screenshotlib.CaptureDisplay(idx)
			return captureResult(ps, img, err, "screenshot-capture-display")
		},
	},

	// Tests:
	// equal { screenshot |type? } 'native
	// Returns:
	// * native screenshot-image of the primary display
	"screenshot": {
		Argsn: 0,
		Doc:   "Captures the whole primary display. Shorthand for screenshot-capture-display 0. Returns a screenshot-image native (or an error).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			img, err := screenshotlib.CaptureDisplay(0)
			return captureResult(ps, img, err, "screenshot")
		},
	},

	//
	// ##### Screenshot Image ##### "Methods for captured screenshot images"
	//

	// Tests:
	// equal { img .Width } 10
	// Args:
	// * image: screenshot-image native
	// Returns:
	// * integer - image width in pixels
	"screenshot-image//Width": {
		Argsn: 1,
		Doc:   "Returns the width of a screenshot-image in pixels.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			img, ok := imageFromObject(arg0)
			if !ok {
				return evaldo.MakeNativeArgError(ps, 1, []string{imageKind}, "screenshot-image//Width")
			}
			return *env.NewInteger(int64(img.Bounds().Dx()))
		},
	},

	// Tests:
	// equal { img .Height } 10
	// Args:
	// * image: screenshot-image native
	// Returns:
	// * integer - image height in pixels
	"screenshot-image//Height": {
		Argsn: 1,
		Doc:   "Returns the height of a screenshot-image in pixels.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			img, ok := imageFromObject(arg0)
			if !ok {
				return evaldo.MakeNativeArgError(ps, 1, []string{imageKind}, "screenshot-image//Height")
			}
			return *env.NewInteger(int64(img.Bounds().Dy()))
		},
	},

	// Tests:
	// equal { img .Bounds |-> "width" } 10
	// Args:
	// * image: screenshot-image native
	// Returns:
	// * dict { x y width height } - image bounds
	"screenshot-image//Bounds": {
		Argsn: 1,
		Doc:   "Returns the bounds of a screenshot-image as a dict { x y width height }.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			img, ok := imageFromObject(arg0)
			if !ok {
				return evaldo.MakeNativeArgError(ps, 1, []string{imageKind}, "screenshot-image//Bounds")
			}
			return rectToDict(img.Bounds())
		},
	},

	// Tests:
	// equal { img .Pixel 0 0 |-> "a" } 255
	// Args:
	// * image: screenshot-image native
	// * x: pixel x coordinate
	// * y: pixel y coordinate
	// Returns:
	// * dict { r g b a } - 8-bit color components
	"screenshot-image//Pixel": {
		Argsn: 3,
		Doc:   "Returns the color of a pixel as a dict { r g b a } with 8-bit components.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			img, ok := imageFromObject(arg0)
			if !ok {
				return evaldo.MakeNativeArgError(ps, 1, []string{imageKind}, "screenshot-image//Pixel")
			}
			x, okX := objectToInt(arg1)
			y, okY := objectToInt(arg2)
			if !okX {
				return evaldo.MakeArgError(ps, 2, []env.Type{env.IntegerType}, "screenshot-image//Pixel")
			}
			if !okY {
				return evaldo.MakeArgError(ps, 3, []env.Type{env.IntegerType}, "screenshot-image//Pixel")
			}
			if !image.Pt(x, y).In(img.Bounds()) {
				return evaldo.MakeBuiltinError(ps, "pixel coordinates are outside the image bounds.", "screenshot-image//Pixel")
			}
			r, g, b, a := img.At(x, y).RGBA()
			return *env.NewDict(map[string]any{
				"r": *env.NewInteger(int64(r >> 8)),
				"g": *env.NewInteger(int64(g >> 8)),
				"b": *env.NewInteger(int64(b >> 8)),
				"a": *env.NewInteger(int64(a >> 8)),
			})
		},
	},

	// Tests:
	// equal { img .Bytes |type? } 'bytes
	// Args:
	// * image: screenshot-image native
	// Returns:
	// * bytes - PNG-encoded image data
	"screenshot-image//Bytes": {
		Argsn: 1,
		Doc:   "Encodes a screenshot-image as PNG and returns it as bytes.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			img, ok := imageFromObject(arg0)
			if !ok {
				return evaldo.MakeNativeArgError(ps, 1, []string{imageKind}, "screenshot-image//Bytes")
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "screenshot-image//Bytes")
			}
			return *env.NewBytes(buf.Bytes())
		},
	},

	// Tests:
	// equal { img .Save "shot.png" |type? } 'native
	// Args:
	// * image: screenshot-image native
	// * path: output file path (string or file URI)
	// Returns:
	// * native screenshot-image (for chaining)
	"screenshot-image//Save": {
		Argsn: 2,
		Doc:   "Saves a screenshot-image to a PNG file. Returns the image for chaining.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			img, ok := imageFromObject(arg0)
			if !ok {
				return evaldo.MakeNativeArgError(ps, 1, []string{imageKind}, "screenshot-image//Save")
			}
			path, ok := pathFromObject(arg1)
			if !ok {
				return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType, env.UriType}, "screenshot-image//Save")
			}
			f, err := os.Create(path)
			if err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "screenshot-image//Save")
			}
			if err := png.Encode(f, img); err != nil {
				f.Close()
				return evaldo.MakeBuiltinError(ps, err.Error(), "screenshot-image//Save")
			}
			if err := f.Close(); err != nil {
				return evaldo.MakeBuiltinError(ps, err.Error(), "screenshot-image//Save")
			}
			return arg0
		},
	},
}
