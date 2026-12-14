package computer

import (
	"fmt"
	"math"
	"strings"
)

// Point represents a 2D pixel coordinate.
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Rect represents an axis-aligned rectangle in pixel coordinates.
type Rect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (r Rect) Right() int  { return r.Left + r.Width }
func (r Rect) Bottom() int { return r.Top + r.Height }

func (r Rect) Contains(x, y int) bool {
	return x >= r.Left && x < r.Right() && y >= r.Top && y < r.Bottom()
}

func (r Rect) Expanded(pad int) Rect {
	return Rect{
		Left:   r.Left - pad,
		Top:    r.Top - pad,
		Width:  r.Width + pad*2,
		Height: r.Height + pad*2,
	}
}

// MonitorInfo describes one display attached to the desktop.
type MonitorInfo struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Primary  bool   `json:"primary"`
	Bounds   Rect   `json:"bounds"`
	WorkArea Rect   `json:"work_area"`
}

// WindowInfo describes one visible top-level desktop window.
type WindowInfo struct {
	Handle    string `json:"handle"`
	Title     string `json:"title"`
	Process   string `json:"process"`
	PID       uint32 `json:"pid"`
	Monitor   int    `json:"monitor"`
	Bounds    Rect   `json:"bounds"`
	Active    bool   `json:"active"`
	Minimized bool   `json:"minimized"`
}

// MonitorIndexForPoint returns the index of the monitor containing (x, y), or the nearest monitor if outside bounds.
func MonitorIndexForPoint(monitors []MonitorInfo, x, y int) int {
	if len(monitors) == 0 {
		return 0
	}
	for _, m := range monitors {
		if m.Bounds.Contains(x, y) {
			return m.Index
		}
	}
	bestIdx := monitors[0].Index
	bestDist := math.MaxFloat64
	for _, m := range monitors {
		cx := float64(m.Bounds.Left) + float64(m.Bounds.Width)/2.0
		cy := float64(m.Bounds.Top) + float64(m.Bounds.Height)/2.0
		d := math.Hypot(float64(x)-cx, float64(y)-cy)
		if d < bestDist {
			bestDist = d
			bestIdx = m.Index
		}
	}
	return bestIdx
}

// CoordSpace maps between screenshot image pixels, physical screen pixels, and Win32 virtual desktop coordinates.
type CoordSpace struct {
	MonitorIndex int
	OriginX      int
	OriginY      int
	PhysWidth    int
	PhysHeight   int
	ImageWidth   int
	ImageHeight  int
	VirtLeft     int
	VirtTop      int
	VirtWidth    int
	VirtHeight   int
}

// ImageToPhysical maps an image-space pixel coordinate into physical desktop pixels.
func (c CoordSpace) ImageToPhysical(x, y int) (int, int) {
	if c.ImageWidth <= 0 || c.ImageHeight <= 0 || c.PhysWidth <= 0 || c.PhysHeight <= 0 {
		return x, y
	}
	cx := clampInt(x, 0, c.ImageWidth-1)
	cy := clampInt(y, 0, c.ImageHeight-1)
	// Map pixel center in image space to pixel center in physical space for best sub-pixel accuracy.
	px := c.OriginX + int(math.Floor((float64(cx)+0.5)*float64(c.PhysWidth)/float64(c.ImageWidth)))
	py := c.OriginY + int(math.Floor((float64(cy)+0.5)*float64(c.PhysHeight)/float64(c.ImageHeight)))
	px = clampInt(px, c.OriginX, c.OriginX+c.PhysWidth-1)
	py = clampInt(py, c.OriginY, c.OriginY+c.PhysHeight-1)
	return px, py
}

// PhysicalToImage maps physical desktop coordinates back into the screenshot's image space.
func (c CoordSpace) PhysicalToImage(px, py int) (int, int) {
	if c.ImageWidth <= 0 || c.ImageHeight <= 0 || c.PhysWidth <= 0 || c.PhysHeight <= 0 {
		return px, py
	}
	ix := int(math.Floor(float64(px-c.OriginX) * float64(c.ImageWidth) / float64(c.PhysWidth)))
	iy := int(math.Floor(float64(py-c.OriginY) * float64(c.ImageHeight) / float64(c.PhysHeight)))
	return ix, iy
}

// PhysicalToAbsolute converts physical desktop coordinates to Win32 MOUSEEVENTF_ABSOLUTE|MOUSEEVENTF_VIRTUALDESK space [0..65535].
func (c CoordSpace) PhysicalToAbsolute(px, py int) (int32, int32) {
	vw := c.VirtWidth
	vh := c.VirtHeight
	if vw <= 1 {
		vw = max(c.PhysWidth, 2)
	}
	if vh <= 1 {
		vh = max(c.PhysHeight, 2)
	}
	nx := math.Round(float64(px-c.VirtLeft) * 65535.0 / float64(vw-1))
	ny := math.Round(float64(py-c.VirtTop) * 65535.0 / float64(vh-1))
	return int32(clampInt(int(nx), 0, 65535)), int32(clampInt(int(ny), 0, 65535))
}

// CaptureOptions configures a desktop screenshot capture.
type CaptureOptions struct {
	Monitor  int   // 0 = primary monitor, 1..N = monitor index, -1 = full virtual desktop
	Region   *Rect // Optional sub-region in current image coordinates for zoomed inspection
	Grid     bool  // Draw a subtle labeled coordinate grid on the returned screenshot
	MaxWidth int   // Target max image width (default 1280)
	SavePath string
}

// CaptureResult holds the encoded screenshot, disk path, and screen metadata returned to the agent.
type CaptureResult struct {
	ImageBase64    string        `json:"-"`
	MimeType       string        `json:"-"`
	ImagePath      string        `json:"screenshot_path,omitempty"`
	ImageWidth     int           `json:"image_width"`
	ImageHeight    int           `json:"image_height"`
	ScreenWidth    int           `json:"screen_width"`
	ScreenHeight   int           `json:"screen_height"`
	OriginX        int           `json:"origin_x"`
	OriginY        int           `json:"origin_y"`
	Monitor        int           `json:"monitor"`
	Monitors       []MonitorInfo `json:"monitors,omitempty"`
	Cursor         Point         `json:"cursor"`
	CursorPhysical Point         `json:"cursor_physical"`
	ActiveWindow   *WindowInfo   `json:"active_window,omitempty"`
	Space          CoordSpace    `json:"-"`
}

// ScaledDimensions computes aspect-ratio-preserving target dimensions capped at maxWidth.
func ScaledDimensions(srcW, srcH, maxWidth int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return 0, 0
	}
	if maxWidth <= 0 {
		maxWidth = 1280
	}
	if srcW <= maxWidth {
		return srcW, srcH
	}
	dstW := maxWidth
	dstH := int(math.Round(float64(srcH) * float64(dstW) / float64(srcW)))
	if dstH < 1 {
		dstH = 1
	}
	return dstW, dstH
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// KeySpec represents a single Windows virtual-key code and whether KEYEVENTF_EXTENDEDKEY is required.
type KeySpec struct {
	VK       uint16
	Extended bool
}

// ParseKeyCombo parses a key or hotkey chord such as "enter", "ctrl+c", "ctrl+shift+s", "alt+tab", or "win+r".
func ParseKeyCombo(combo string) ([]KeySpec, error) {
	trimmed := strings.TrimSpace(combo)
	if trimmed == "" {
		return nil, fmt.Errorf("key combo is required")
	}

	// Support literal "+" as the final key (e.g. "ctrl++" or "+").
	rawTokens := splitKeyTokens(trimmed)
	if len(rawTokens) == 0 {
		return nil, fmt.Errorf("invalid key combo %q", combo)
	}

	specs := make([]KeySpec, 0, len(rawTokens))
	for _, tok := range rawTokens {
		spec, ok := lookupKey(tok)
		if !ok {
			return nil, fmt.Errorf("unknown key %q in combo %q", tok, combo)
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func splitKeyTokens(combo string) []string {
	if combo == "+" {
		return []string{"+"}
	}
	var out []string
	var cur strings.Builder
	for i := 0; i < len(combo); i++ {
		ch := combo[i]
		if ch == '+' {
			if cur.Len() > 0 {
				out = append(out, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
			// A "+" immediately following a separator (like "ctrl++") represents the literal plus key.
			if i == len(combo)-1 {
				out = append(out, "+")
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func lookupKey(token string) (KeySpec, bool) {
	k := strings.ToLower(strings.TrimSpace(token))
	if k == "" {
		return KeySpec{}, false
	}
	// Single ASCII letters and digits.
	if len(k) == 1 {
		b := k[0]
		if b >= 'a' && b <= 'z' {
			return KeySpec{VK: uint16(b - 'a' + 'A')}, true
		}
		if b >= '0' && b <= '9' {
			return KeySpec{VK: uint16(b)}, true
		}
	}

	switch k {
	case "ctrl", "control", "lctrl", "leftctrl":
		return KeySpec{VK: 0x11}, true // VK_CONTROL
	case "rctrl", "rightctrl":
		return KeySpec{VK: 0xA3, Extended: true}, true
	case "alt", "option", "menu", "lalt":
		return KeySpec{VK: 0x12}, true // VK_MENU
	case "ralt", "altgr":
		return KeySpec{VK: 0xA5, Extended: true}, true
	case "shift", "lshift":
		return KeySpec{VK: 0x10}, true // VK_SHIFT
	case "rshift":
		return KeySpec{VK: 0xA1}, true
	case "win", "windows", "meta", "super", "cmd", "command", "lwin":
		return KeySpec{VK: 0x5B, Extended: true}, true // VK_LWIN
	case "rwin":
		return KeySpec{VK: 0x5C, Extended: true}, true

	case "enter", "return", "ret":
		return KeySpec{VK: 0x0D}, true
	case "tab":
		return KeySpec{VK: 0x09}, true
	case "esc", "escape":
		return KeySpec{VK: 0x1B}, true
	case "space", "spacebar", " ":
		return KeySpec{VK: 0x20}, true
	case "backspace", "bs", "back":
		return KeySpec{VK: 0x08}, true
	case "delete", "del":
		return KeySpec{VK: 0x2E, Extended: true}, true
	case "insert", "ins":
		return KeySpec{VK: 0x2D, Extended: true}, true

	case "up", "arrowup", "arrow_up":
		return KeySpec{VK: 0x26, Extended: true}, true
	case "down", "arrowdown", "arrow_down":
		return KeySpec{VK: 0x28, Extended: true}, true
	case "left", "arrowleft", "arrow_left":
		return KeySpec{VK: 0x25, Extended: true}, true
	case "right", "arrowright", "arrow_right":
		return KeySpec{VK: 0x27, Extended: true}, true

	case "home":
		return KeySpec{VK: 0x24, Extended: true}, true
	case "end":
		return KeySpec{VK: 0x23, Extended: true}, true
	case "pageup", "page_up", "pgup", "prior":
		return KeySpec{VK: 0x21, Extended: true}, true
	case "pagedown", "page_down", "pgdn", "pgdown", "next":
		return KeySpec{VK: 0x22, Extended: true}, true

	case "capslock", "caps_lock", "caps":
		return KeySpec{VK: 0x14}, true
	case "numlock", "num_lock":
		return KeySpec{VK: 0x90, Extended: true}, true
	case "scrolllock", "scroll_lock":
		return KeySpec{VK: 0x91}, true
	case "printscreen", "print_screen", "prtsc", "snapshot":
		return KeySpec{VK: 0x2C, Extended: true}, true
	case "pause", "break":
		return KeySpec{VK: 0x13}, true
	case "apps", "contextmenu", "context_menu":
		return KeySpec{VK: 0x5D, Extended: true}, true

	case "f1":
		return KeySpec{VK: 0x70}, true
	case "f2":
		return KeySpec{VK: 0x71}, true
	case "f3":
		return KeySpec{VK: 0x72}, true
	case "f4":
		return KeySpec{VK: 0x73}, true
	case "f5":
		return KeySpec{VK: 0x74}, true
	case "f6":
		return KeySpec{VK: 0x75}, true
	case "f7":
		return KeySpec{VK: 0x76}, true
	case "f8":
		return KeySpec{VK: 0x77}, true
	case "f9":
		return KeySpec{VK: 0x78}, true
	case "f10":
		return KeySpec{VK: 0x79}, true
	case "f11":
		return KeySpec{VK: 0x7A}, true
	case "f12":
		return KeySpec{VK: 0x7B}, true
	case "f13":
		return KeySpec{VK: 0x7C}, true
	case "f14":
		return KeySpec{VK: 0x7D}, true
	case "f15":
		return KeySpec{VK: 0x7E}, true
	case "f16":
		return KeySpec{VK: 0x7F}, true
	case "f17":
		return KeySpec{VK: 0x80}, true
	case "f18":
		return KeySpec{VK: 0x81}, true
	case "f19":
		return KeySpec{VK: 0x82}, true
	case "f20":
		return KeySpec{VK: 0x83}, true
	case "f21":
		return KeySpec{VK: 0x84}, true
	case "f22":
		return KeySpec{VK: 0x85}, true
	case "f23":
		return KeySpec{VK: 0x86}, true
	case "f24":
		return KeySpec{VK: 0x87}, true

	case "+", "=", "plus", "equal", "equals":
		return KeySpec{VK: 0xBB}, true // VK_OEM_PLUS
	case "-", "_", "minus", "dash", "hyphen":
		return KeySpec{VK: 0xBD}, true // VK_OEM_MINUS
	case ",", "comma":
		return KeySpec{VK: 0xBC}, true // VK_OEM_COMMA
	case ".", "period", "dot":
		return KeySpec{VK: 0xBE}, true // VK_OEM_PERIOD
	case ";", "semicolon":
		return KeySpec{VK: 0xBA}, true // VK_OEM_1
	case "/", "slash":
		return KeySpec{VK: 0xBF}, true // VK_OEM_2
	case "`", "~", "grave", "backtick", "tilde":
		return KeySpec{VK: 0xC0}, true // VK_OEM_3
	case "[", "bracketleft", "lbracket":
		return KeySpec{VK: 0xDB}, true // VK_OEM_4
	case "\\", "backslash":
		return KeySpec{VK: 0xDC}, true // VK_OEM_5
	case "]", "bracketright", "rbracket":
		return KeySpec{VK: 0xDD}, true // VK_OEM_6
	case "'", "quote", "apostrophe":
		return KeySpec{VK: 0xDE}, true // VK_OEM_7

	case "volumeup", "volume_up":
		return KeySpec{VK: 0xAF, Extended: true}, true
	case "volumedown", "volume_down":
		return KeySpec{VK: 0xAE, Extended: true}, true
	case "volumemute", "volume_mute", "mute":
		return KeySpec{VK: 0xAD, Extended: true}, true
	case "mediaplaypause", "playpause", "play_pause":
		return KeySpec{VK: 0xB3, Extended: true}, true
	case "medianext", "nexttrack":
		return KeySpec{VK: 0xB0, Extended: true}, true
	case "mediaprev", "prevtrack":
		return KeySpec{VK: 0xB1, Extended: true}, true
	}

	return KeySpec{}, false
}
