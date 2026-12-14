//go:build windows

package computer

import (
	"errors"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procGetSystemMetrics            = modUser32.NewProc("GetSystemMetrics")
	procGetDC                       = modUser32.NewProc("GetDC")
	procReleaseDC                   = modUser32.NewProc("ReleaseDC")
	procGetCursorPos                = modUser32.NewProc("GetCursorPos")
	procSendInput                   = modUser32.NewProc("SendInput")
	procMapVirtualKeyW              = modUser32.NewProc("MapVirtualKeyW")
	procEnumDisplayMonitors         = modUser32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW             = modUser32.NewProc("GetMonitorInfoW")
	procEnumWindows                 = modUser32.NewProc("EnumWindows")
	procIsWindowVisible             = modUser32.NewProc("IsWindowVisible")
	procIsIconic                    = modUser32.NewProc("IsIconic")
	procGetWindowTextLengthW        = modUser32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW              = modUser32.NewProc("GetWindowTextW")
	procGetWindowRect               = modUser32.NewProc("GetWindowRect")
	procGetForegroundWindow         = modUser32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId    = modUser32.NewProc("GetWindowThreadProcessId")
	procSetForegroundWindow         = modUser32.NewProc("SetForegroundWindow")
	procShowWindow                  = modUser32.NewProc("ShowWindow")
	procBringWindowToTop            = modUser32.NewProc("BringWindowToTop")
	procAttachThreadInput           = modUser32.NewProc("AttachThreadInput")
	procGetWindowLongW              = modUser32.NewProc("GetWindowLongW")
	procSetProcessDpiAwarenessCtx   = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procGetWindow                   = modUser32.NewProc("GetWindow")
	procCreateCompatibleDC          = modGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC                    = modGdi32.NewProc("DeleteDC")
	procCreateDIBSection            = modGdi32.NewProc("CreateDIBSection")
	procSelectObject                = modGdi32.NewProc("SelectObject")
	procDeleteObject                = modGdi32.NewProc("DeleteObject")
	procBitBlt                      = modGdi32.NewProc("BitBlt")
	procOpenProcess                 = modKernel32.NewProc("OpenProcess")
	procCloseHandle                 = modKernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW  = modKernel32.NewProc("QueryFullProcessImageNameW")
	procGetCurrentThreadId          = modKernel32.NewProc("GetCurrentThreadId")
	procDwmGetWindowAttribute       = modDwmapi.NewProc("DwmGetWindowAttribute")
	procDwmFlush                    = modDwmapi.NewProc("DwmFlush")
)

const (
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
	smCXScreen        = 0
	smCYScreen        = 1

	srcCopy    = 0x00CC0020
	captureBlt = 0x40000000
	biRGB      = 0
	dibRGB     = 0

	inputMouse    = 0
	inputKeyboard = 1

	mouseEventfMove        = 0x0001
	mouseEventfLeftDown    = 0x0002
	mouseEventfLeftUp      = 0x0004
	mouseEventfRightDown   = 0x0008
	mouseEventfRightUp     = 0x0010
	mouseEventfMiddleDown  = 0x0020
	mouseEventfMiddleUp    = 0x0040
	mouseEventfWheel       = 0x0800
	mouseEventfHWheel      = 0x1000
	mouseEventfVirtualDesk = 0x4000
	mouseEventfAbsolute    = 0x8000

	keyEventfExtendedKey = 0x0001
	keyEventfKeyUp       = 0x0002
	keyEventfUnicode     = 0x0004

	wheelDelta = 120

	monitorInfoPrimary = 0x00000001

	gwlExStyle      = -20
	wsExToolWindow  = 0x00000080
	gwOwner         = 4
	dwmwaCloaked    = 14

	swRestore  = 9
	swMinimize = 6
	swMaximize = 3

	processQueryLimitedInformation = 0x1000
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
	szDevice  [32]uint16
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	_           uint32 // 64-bit alignment padding before uintptr
	dwExtraInfo uintptr
}

type mouseInputEvent struct {
	typ uint32
	_   uint32
	mi  mouseInput
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	_           uint32
	dwExtraInfo uintptr
	_           [8]byte // pad union to match MOUSEINPUT (32 bytes)
}

type keybdInputEvent struct {
	typ uint32
	_   uint32
	ki  keybdInput
}

var dpiOnce sync.Once

func ensureDPIAwareness() {
	dpiOnce.Do(func() {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 == (HANDLE)-4
		if procSetProcessDpiAwarenessCtx.Find() == nil {
			neg4 := ^uintptr(3)
			_, _, _ = procSetProcessDpiAwarenessCtx.Call(neg4)
		}
	})
}

func virtualScreenRect() Rect {
	ensureDPIAwareness()
	left, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	top, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	width, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	height, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	w := int(int32(width))
	h := int(int32(height))
	if w <= 0 || h <= 0 {
		cw, _, _ := procGetSystemMetrics.Call(smCXScreen)
		ch, _, _ := procGetSystemMetrics.Call(smCYScreen)
		return Rect{Left: 0, Top: 0, Width: int(int32(cw)), Height: int(int32(ch))}
	}
	return Rect{
		Left:   int(int32(left)),
		Top:    int(int32(top)),
		Width:  w,
		Height: h,
	}
}

func getCursorPos() Point {
	ensureDPIAwareness()
	var pt winPoint
	r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return Point{}
	}
	return Point{X: int(pt.X), Y: int(pt.Y)}
}

// ListMonitors enumerates all connected Windows displays in physical pixels, placing the primary monitor at index 0.
func ListMonitors() []MonitorInfo {
	ensureDPIAwareness()
	var raw []MonitorInfo
	cb := syscall.NewCallback(func(hMon uintptr, hdc uintptr, lprc uintptr, lparam uintptr) uintptr {
		var mi monitorInfoExW
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		if r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			name := syscall.UTF16ToString(mi.szDevice[:])
			raw = append(raw, MonitorInfo{
				Name:    name,
				Primary: (mi.dwFlags & monitorInfoPrimary) != 0,
				Bounds: Rect{
					Left:   int(mi.rcMonitor.Left),
					Top:    int(mi.rcMonitor.Top),
					Width:  int(mi.rcMonitor.Right - mi.rcMonitor.Left),
					Height: int(mi.rcMonitor.Bottom - mi.rcMonitor.Top),
				},
				WorkArea: Rect{
					Left:   int(mi.rcWork.Left),
					Top:    int(mi.rcWork.Top),
					Width:  int(mi.rcWork.Right - mi.rcWork.Left),
					Height: int(mi.rcWork.Bottom - mi.rcWork.Top),
				},
			})
		}
		return 1
	})
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, cb, 0)

	if len(raw) == 0 {
		vr := virtualScreenRect()
		return []MonitorInfo{{Index: 0, Name: "DISPLAY0", Primary: true, Bounds: vr, WorkArea: vr}}
	}

	// Put the primary monitor first so monitor=0 always targets the user's primary display.
	out := make([]MonitorInfo, 0, len(raw))
	for _, m := range raw {
		if m.Primary {
			out = append(out, m)
		}
	}
	for _, m := range raw {
		if !m.Primary {
			out = append(out, m)
		}
	}
	for i := range out {
		out[i].Index = i
	}
	return out
}

// DefaultCoordSpace returns the default coordinate space for the primary monitor at default maxWidth (1280).
func DefaultCoordSpace() CoordSpace {
	monitors := ListMonitors()
	vr := virtualScreenRect()
	m := monitors[0]
	imgW, imgH := ScaledDimensions(m.Bounds.Width, m.Bounds.Height, 1280)
	return CoordSpace{
		MonitorIndex: 0,
		OriginX:      m.Bounds.Left,
		OriginY:      m.Bounds.Top,
		PhysWidth:    m.Bounds.Width,
		PhysHeight:   m.Bounds.Height,
		ImageWidth:   imgW,
		ImageHeight:  imgH,
		VirtLeft:     vr.Left,
		VirtTop:      vr.Top,
		VirtWidth:    vr.Width,
		VirtHeight:   vr.Height,
	}
}

// CaptureScreen captures the requested monitor, virtual desktop, or zoomed sub-region into a JPEG + optional disk file.
func CaptureScreen(opts CaptureOptions, prevSpace *CoordSpace) (CaptureResult, error) {
	ensureDPIAwareness()
	monitors := ListMonitors()
	vr := virtualScreenRect()

	var target Rect
	monIdx := opts.Monitor
	if monIdx < 0 {
		target = vr
	} else {
		if monIdx >= len(monitors) {
			monIdx = 0
		}
		target = monitors[monIdx].Bounds
	}

	if opts.Region != nil && opts.Region.Width > 0 && opts.Region.Height > 0 {
		base := DefaultCoordSpace()
		if prevSpace != nil && prevSpace.PhysWidth > 0 && prevSpace.ImageWidth > 0 {
			base = *prevSpace
		}
		x1, y1 := base.ImageToPhysical(opts.Region.Left, opts.Region.Top)
		x2, y2 := base.ImageToPhysical(opts.Region.Right()-1, opts.Region.Bottom()-1)
		if x2 < x1 {
			x1, x2 = x2, x1
		}
		if y2 < y1 {
			y1, y2 = y2, y1
		}
		w := max(x2-x1+1, 16)
		h := max(y2-y1+1, 16)
		target = Rect{Left: x1, Top: y1, Width: w, Height: h}
	}

	if target.Width <= 0 || target.Height <= 0 {
		return CaptureResult{}, errors.New("invalid screen capture bounds")
	}

	rgba, err := bitBltRGBA(target)
	if err != nil {
		return CaptureResult{}, err
	}

	maxW := opts.MaxWidth
	if maxW <= 0 {
		maxW = 1280
	}
	if opts.Region != nil && opts.MaxWidth <= 0 {
		// Preserve native resolution on zoomed region crops up to 1600px wide for sharp text reading.
		maxW = 1600
	}
	dstW, dstH := ScaledDimensions(target.Width, target.Height, maxW)
	scaled := resizeRGBA(rgba, dstW, dstH)

	space := CoordSpace{
		MonitorIndex: monIdx,
		OriginX:      target.Left,
		OriginY:      target.Top,
		PhysWidth:    target.Width,
		PhysHeight:   target.Height,
		ImageWidth:   dstW,
		ImageHeight:  dstH,
		VirtLeft:     vr.Left,
		VirtTop:      vr.Top,
		VirtWidth:    vr.Width,
		VirtHeight:   vr.Height,
	}

	cursorPhys := getCursorPos()
	cursorImgX, cursorImgY := space.PhysicalToImage(cursorPhys.X, cursorPhys.Y)
	if opts.Grid {
		drawCoordGrid(scaled, 100)
	}
	if cursorImgX >= 0 && cursorImgX < dstW && cursorImgY >= 0 && cursorImgY < dstH {
		drawCursorMarker(scaled, cursorImgX, cursorImgY)
	}

	b64, savedPath, err := encodeScreenshot(scaled, opts.SavePath)
	if err != nil {
		return CaptureResult{}, err
	}

	activeWin := ActiveWindowInfo()
	return CaptureResult{
		ImageBase64:    b64,
		MimeType:       "image/jpeg",
		ImagePath:      savedPath,
		ImageWidth:     dstW,
		ImageHeight:    dstH,
		ScreenWidth:    target.Width,
		ScreenHeight:   target.Height,
		OriginX:        target.Left,
		OriginY:        target.Top,
		Monitor:        monIdx,
		Monitors:       monitors,
		Cursor:         Point{X: cursorImgX, Y: cursorImgY},
		CursorPhysical: cursorPhys,
		ActiveWindow:   activeWin,
		Space:          space,
	}, nil
}

func bitBltRGBA(rect Rect) (*image.RGBA, error) {
	hdcScreen, _, err := procGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, fmt.Errorf("GetDC failed: %w", err)
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, err := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed: %w", err)
	}
	defer procDeleteDC.Call(hdcMem)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(rect.Width)
	bi.bmiHeader.biHeight = -int32(rect.Height) // top-down DIB
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	hBmp, _, err := procCreateDIBSection.Call(
		hdcMem,
		uintptr(unsafe.Pointer(&bi)),
		dibRGB,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hBmp == 0 || bits == nil {
		return nil, fmt.Errorf("CreateDIBSection failed: %w", err)
	}
	defer procDeleteObject.Call(hBmp)

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBmp)
	defer procSelectObject.Call(hdcMem, oldObj)

	ok, _, err := procBitBlt.Call(
		hdcMem,
		0,
		0,
		uintptr(rect.Width),
		uintptr(rect.Height),
		hdcScreen,
		uintptr(rect.Left),
		uintptr(rect.Top),
		srcCopy|captureBlt,
	)
	if ok == 0 {
		return nil, fmt.Errorf("BitBlt failed: %w", err)
	}

	byteLen := rect.Width * rect.Height * 4
	src := unsafe.Slice((*byte)(bits), byteLen)
	img := image.NewRGBA(image.Rect(0, 0, rect.Width, rect.Height))
	// Convert BGRA -> RGBA with opaque alpha.
	for i := 0; i < byteLen; i += 4 {
		img.Pix[i] = src[i+2]
		img.Pix[i+1] = src[i+1]
		img.Pix[i+2] = src[i]
		img.Pix[i+3] = 255
	}
	return img, nil
}

func sendMouseEvents(events ...mouseInputEvent) error {
	if len(events) == 0 {
		return nil
	}
	sent, _, err := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
	if int(sent) != len(events) {
		return fmt.Errorf("SendInput mouse sent %d/%d: %w", sent, len(events), err)
	}
	return nil
}

func sendKeyEvents(events ...keybdInputEvent) error {
	if len(events) == 0 {
		return nil
	}
	sent, _, err := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
	if int(sent) != len(events) {
		return fmt.Errorf("SendInput keyboard sent %d/%d: %w", sent, len(events), err)
	}
	return nil
}

func mouseMoveAbs(absX, absY int32) error {
	return sendMouseEvents(mouseInputEvent{
		typ: inputMouse,
		mi: mouseInput{
			dx:      absX,
			dy:      absY,
			dwFlags: mouseEventfMove | mouseEventfAbsolute | mouseEventfVirtualDesk,
		},
	})
}

func mouseButtonFlags(button string) (uint32, uint32, error) {
	switch strings.ToLower(strings.TrimSpace(button)) {
	case "", "left":
		return mouseEventfLeftDown, mouseEventfLeftUp, nil
	case "right":
		return mouseEventfRightDown, mouseEventfRightUp, nil
	case "middle":
		return mouseEventfMiddleDown, mouseEventfMiddleUp, nil
	default:
		return 0, 0, fmt.Errorf("unsupported mouse button %q (use left, right, or middle)", button)
	}
}

// MovePhysical moves the cursor to physical desktop coordinates (px, py).
func MovePhysical(space CoordSpace, px, py int) error {
	ensureDPIAwareness()
	ax, ay := space.PhysicalToAbsolute(px, py)
	return mouseMoveAbs(ax, ay)
}

// ClickPhysical moves to physical coordinates (px, py) and clicks the requested button `clicks` times with optional modifiers.
func ClickPhysical(space CoordSpace, px, py int, button string, clicks int, modifiers []string) error {
	ensureDPIAwareness()
	downFlag, upFlag, err := mouseButtonFlags(button)
	if err != nil {
		return err
	}
	if clicks <= 0 {
		clicks = 1
	}
	if clicks > 3 {
		clicks = 3
	}

	var modSpecs []KeySpec
	for _, m := range modifiers {
		parsed, err := ParseKeyCombo(m)
		if err != nil {
			return err
		}
		modSpecs = append(modSpecs, parsed...)
	}

	ax, ay := space.PhysicalToAbsolute(px, py)
	if err := mouseMoveAbs(ax, ay); err != nil {
		return err
	}
	time.Sleep(15 * time.Millisecond)

	for _, spec := range modSpecs {
		_ = sendKeySpec(spec, false)
	}
	if len(modSpecs) > 0 {
		time.Sleep(15 * time.Millisecond)
	}
	defer func() {
		for i := len(modSpecs) - 1; i >= 0; i-- {
			_ = sendKeySpec(modSpecs[i], true)
		}
	}()

	for i := 0; i < clicks; i++ {
		if err := sendMouseEvents(
			mouseInputEvent{typ: inputMouse, mi: mouseInput{dx: ax, dy: ay, dwFlags: downFlag | mouseEventfAbsolute | mouseEventfVirtualDesk}},
			mouseInputEvent{typ: inputMouse, mi: mouseInput{dx: ax, dy: ay, dwFlags: upFlag | mouseEventfAbsolute | mouseEventfVirtualDesk}},
		); err != nil {
			return err
		}
		if i < clicks-1 {
			time.Sleep(45 * time.Millisecond)
		}
	}
	return nil
}

// DragPhysical smoothly drags the pointer from (x1, y1) to (x2, y2) in physical pixels.
func DragPhysical(space CoordSpace, x1, y1, x2, y2 int, button string, durationMs int) error {
	ensureDPIAwareness()
	downFlag, upFlag, err := mouseButtonFlags(button)
	if err != nil {
		return err
	}
	if durationMs <= 0 {
		durationMs = 260
	}
	if durationMs > 3000 {
		durationMs = 3000
	}

	ax1, ay1 := space.PhysicalToAbsolute(x1, y1)
	if err := mouseMoveAbs(ax1, ay1); err != nil {
		return err
	}
	time.Sleep(20 * time.Millisecond)
	if err := sendMouseEvents(mouseInputEvent{
		typ: inputMouse,
		mi:  mouseInput{dx: ax1, dy: ay1, dwFlags: downFlag | mouseEventfAbsolute | mouseEventfVirtualDesk},
	}); err != nil {
		return err
	}

	steps := 16
	stepDelay := time.Duration(durationMs/steps) * time.Millisecond
	if stepDelay < 8*time.Millisecond {
		stepDelay = 8 * time.Millisecond
	}
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		cx := int(math.Round(float64(x1) + float64(x2-x1)*t))
		cy := int(math.Round(float64(y1) + float64(y2-y1)*t))
		ax, ay := space.PhysicalToAbsolute(cx, cy)
		_ = mouseMoveAbs(ax, ay)
		time.Sleep(stepDelay)
	}

	ax2, ay2 := space.PhysicalToAbsolute(x2, y2)
	return sendMouseEvents(mouseInputEvent{
		typ: inputMouse,
		mi:  mouseInput{dx: ax2, dy: ay2, dwFlags: upFlag | mouseEventfAbsolute | mouseEventfVirtualDesk},
	})
}

// ScrollPhysical moves to (px, py) and scrolls by `amount` wheel notches in `direction` (up, down, left, right).
func ScrollPhysical(space CoordSpace, px, py int, direction string, amount int) error {
	ensureDPIAwareness()
	if amount <= 0 {
		amount = 3
	}
	if amount > 40 {
		amount = 40
	}

	var flag uint32
	var delta int32
	switch strings.ToLower(strings.TrimSpace(direction)) {
	case "", "down":
		flag = mouseEventfWheel
		delta = -int32(amount * wheelDelta)
	case "up":
		flag = mouseEventfWheel
		delta = int32(amount * wheelDelta)
	case "right":
		flag = mouseEventfHWheel
		delta = int32(amount * wheelDelta)
	case "left":
		flag = mouseEventfHWheel
		delta = -int32(amount * wheelDelta)
	default:
		return fmt.Errorf("unsupported scroll direction %q (use up, down, left, or right)", direction)
	}

	ax, ay := space.PhysicalToAbsolute(px, py)
	if err := mouseMoveAbs(ax, ay); err != nil {
		return err
	}
	time.Sleep(15 * time.Millisecond)

	return sendMouseEvents(mouseInputEvent{
		typ: inputMouse,
		mi: mouseInput{
			mouseData: uint32(delta),
			dwFlags:   flag,
		},
	})
}

func sendKeySpec(spec KeySpec, keyUp bool) error {
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(spec.VK), 0)
	flags := uint32(0)
	if spec.Extended {
		flags |= keyEventfExtendedKey
	}
	if keyUp {
		flags |= keyEventfKeyUp
	}
	return sendKeyEvents(keybdInputEvent{
		typ: inputKeyboard,
		ki: keybdInput{
			wVk:     spec.VK,
			wScan:   uint16(scan),
			dwFlags: flags,
		},
	})
}

// TypeText injects Unicode text into the currently focused Windows control via KEYEVENTF_UNICODE.
func TypeText(text string, pressEnter bool) error {
	ensureDPIAwareness()
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	for _, r := range normalized {
		switch r {
		case '\n':
			if err := PressKeyCombo("enter", 1); err != nil {
				return err
			}
		case '\t':
			if err := PressKeyCombo("tab", 1); err != nil {
				return err
			}
		default:
			units := utf16.Encode([]rune{r})
			events := make([]keybdInputEvent, 0, len(units)*2)
			for _, u := range units {
				events = append(events, keybdInputEvent{
					typ: inputKeyboard,
					ki:  keybdInput{wScan: u, dwFlags: keyEventfUnicode},
				})
			}
			for _, u := range units {
				events = append(events, keybdInputEvent{
					typ: inputKeyboard,
					ki:  keybdInput{wScan: u, dwFlags: keyEventfUnicode | keyEventfKeyUp},
				})
			}
			if err := sendKeyEvents(events...); err != nil {
				return err
			}
		}
		time.Sleep(1 * time.Millisecond)
	}
	if pressEnter {
		time.Sleep(10 * time.Millisecond)
		return PressKeyCombo("enter", 1)
	}
	return nil
}

// PressKeyCombo presses a single key or modifier chord (e.g. "ctrl+s", "alt+tab", "enter") `repeat` times.
func PressKeyCombo(combo string, repeat int) error {
	ensureDPIAwareness()
	specs, err := ParseKeyCombo(combo)
	if err != nil {
		return err
	}
	if repeat <= 0 {
		repeat = 1
	}
	if repeat > 50 {
		repeat = 50
	}

	for r := 0; r < repeat; r++ {
		for _, spec := range specs {
			if err := sendKeySpec(spec, false); err != nil {
				return err
			}
			time.Sleep(8 * time.Millisecond)
		}
		for i := len(specs) - 1; i >= 0; i-- {
			if err := sendKeySpec(specs[i], true); err != nil {
				return err
			}
			time.Sleep(8 * time.Millisecond)
		}
		if r < repeat-1 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	return nil
}

func isWindowCloaked(hwnd uintptr) bool {
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	return hr == 0 && cloaked != 0
}

func windowTitle(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func processNameForPID(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 512)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 {
		return ""
	}
	full := syscall.UTF16ToString(buf[:size])
	return filepath.Base(full)
}

func buildWindowInfo(hwnd uintptr, fg uintptr, monitors []MonitorInfo) WindowInfo {
	var rc winRect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	iconic, _, _ := procIsIconic.Call(hwnd)
	bounds := Rect{
		Left:   int(rc.Left),
		Top:    int(rc.Top),
		Width:  int(rc.Right - rc.Left),
		Height: int(rc.Bottom - rc.Top),
	}
	monIdx := MonitorIndexForPoint(monitors, bounds.Left+bounds.Width/2, bounds.Top+bounds.Height/2)
	return WindowInfo{
		Handle:    fmt.Sprintf("0x%x", hwnd),
		Title:     windowTitle(hwnd),
		Process:   processNameForPID(pid),
		PID:       pid,
		Monitor:   monIdx,
		Bounds:    bounds,
		Active:    hwnd == fg,
		Minimized: iconic != 0,
	}
}

// ActiveWindowInfo returns metadata for the currently focused foreground window.
func ActiveWindowInfo() *WindowInfo {
	ensureDPIAwareness()
	fg, _, _ := procGetForegroundWindow.Call(0)
	if fg == 0 {
		return nil
	}
	info := buildWindowInfo(fg, fg, ListMonitors())
	if info.Title == "" && info.Process == "" {
		return nil
	}
	return &info
}

// ListWindows returns visible top-level application windows (excluding tool/cloaked/untitled system windows).
func ListWindows() []WindowInfo {
	ensureDPIAwareness()
	fg, _, _ := procGetForegroundWindow.Call(0)
	monitors := ListMonitors()
	var out []WindowInfo

	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		if isWindowCloaked(hwnd) {
			return 1
		}
		exStyleIdx := int32(gwlExStyle)
		exStyle, _, _ := procGetWindowLongW.Call(hwnd, uintptr(exStyleIdx))
		if exStyle&wsExToolWindow != 0 {
			return 1
		}
		owner, _, _ := procGetWindow.Call(hwnd, gwOwner)
		if owner != 0 {
			return 1
		}
		title := windowTitle(hwnd)
		if title == "" {
			return 1
		}
		info := buildWindowInfo(hwnd, fg, monitors)
		if info.Bounds.Width <= 0 && info.Bounds.Height <= 0 && !info.Minimized {
			return 1
		}
		out = append(out, info)
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return out
}

func parseWindowHandle(handle string) (uintptr, bool) {
	s := strings.TrimSpace(handle)
	if s == "" {
		return 0, false
	}
	s = strings.TrimPrefix(strings.ToLower(s), "0x")
	v, err := strconv.ParseUint(s, 16, 64)
	if err != nil || v == 0 {
		return 0, false
	}
	return uintptr(v), true
}

// WindowAction performs "focus", "minimize", "maximize", or "restore" on a window matched by handle or title/process substring.
func WindowAction(action, query, handle string) (WindowInfo, error) {
	ensureDPIAwareness()
	windows := ListWindows()

	var target *WindowInfo
	var hwnd uintptr

	if h, ok := parseWindowHandle(handle); ok {
		hwnd = h
		for i := range windows {
			if strings.EqualFold(windows[i].Handle, fmt.Sprintf("0x%x", h)) {
				target = &windows[i]
				break
			}
		}
		if target == nil {
			fg, _, _ := procGetForegroundWindow.Call(0)
			info := buildWindowInfo(h, fg, ListMonitors())
			target = &info
		}
	} else {
		q := strings.ToLower(strings.TrimSpace(query))
		if q == "" {
			return WindowInfo{}, errors.New("window title/process query or handle is required")
		}
		for i := range windows {
			if strings.Contains(strings.ToLower(windows[i].Title), q) || strings.Contains(strings.ToLower(windows[i].Process), q) {
				target = &windows[i]
				hwnd, _ = parseWindowHandle(windows[i].Handle)
				break
			}
		}
	}

	if target == nil || hwnd == 0 {
		return WindowInfo{}, fmt.Errorf("no matching window found for %q", strings.TrimSpace(query+handle))
	}

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "focus":
		if target.Minimized {
			procShowWindow.Call(hwnd, swRestore)
		}
		// Briefly attach foreground thread input so Windows reliably grants foreground focus.
		fg, _, _ := procGetForegroundWindow.Call(0)
		fgThread, _, _ := procGetWindowThreadProcessId.Call(fg, 0)
		curThread, _, _ := procGetCurrentThreadId.Call()
		attached := false
		if fgThread != 0 && fgThread != curThread {
			r, _, _ := procAttachThreadInput.Call(curThread, fgThread, 1)
			attached = r != 0
		}
		procBringWindowToTop.Call(hwnd)
		procSetForegroundWindow.Call(hwnd)
		if attached {
			procAttachThreadInput.Call(curThread, fgThread, 0)
		}
	case "minimize":
		procShowWindow.Call(hwnd, swMinimize)
	case "maximize":
		procShowWindow.Call(hwnd, swMaximize)
	case "restore":
		procShowWindow.Call(hwnd, swRestore)
	default:
		return WindowInfo{}, fmt.Errorf("unsupported window action %q (use list, focus, minimize, maximize, or restore)", action)
	}

	time.Sleep(35 * time.Millisecond)
	fg, _, _ := procGetForegroundWindow.Call(0)
	return buildWindowInfo(hwnd, fg, ListMonitors()), nil
}
