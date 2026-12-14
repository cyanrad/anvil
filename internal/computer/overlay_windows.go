//go:build windows

package computer

import (
	"math"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	procRegisterClassExW          = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW           = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow             = modUser32.NewProc("DestroyWindow")
	procShowWindowOverlay         = modUser32.NewProc("ShowWindow")
	procSetWindowPos              = modUser32.NewProc("SetWindowPos")
	procUpdateLayeredWindow       = modUser32.NewProc("UpdateLayeredWindow")
	procDefWindowProcW            = modUser32.NewProc("DefWindowProcW")
	procGetMessageW               = modUser32.NewProc("GetMessageW")
	procTranslateMessage          = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW          = modUser32.NewProc("DispatchMessageW")
	procPostMessageW              = modUser32.NewProc("PostMessageW")
	procSendMessageW              = modUser32.NewProc("SendMessageW")
	procPostQuitMessage           = modUser32.NewProc("PostQuitMessage")
	procSetTimer                  = modUser32.NewProc("SetTimer")
	procKillTimer                 = modUser32.NewProc("KillTimer")
	procSetWindowDisplayAffinity  = modUser32.NewProc("SetWindowDisplayAffinity")
	procRegisterHotKey            = modUser32.NewProc("RegisterHotKey")
	procUnregisterHotKey          = modUser32.NewProc("UnregisterHotKey")
	procLoadCursorW               = modUser32.NewProc("LoadCursorW")
	procSetCursor                 = modUser32.NewProc("SetCursor")
	procTrackMouseEvent           = modUser32.NewProc("TrackMouseEvent")
	procDrawTextW                 = modUser32.NewProc("DrawTextW")
	procGetModuleHandleW          = modKernel32.NewProc("GetModuleHandleW")
	procCreateFontW               = modGdi32.NewProc("CreateFontW")
	procSetTextColor              = modGdi32.NewProc("SetTextColor")
	procSetBkMode                 = modGdi32.NewProc("SetBkMode")
)

const (
	wsPopup = 0x80000000

	wsExTopmost     = 0x00000008
	wsExTransparent = 0x00000020
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	swHide           = 0
	swShowNoActivate = 4

	hwndTopmost    = ^uintptr(0) // (HWND)-1
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoActivate  = 0x0010
	swpShowWindow  = 0x0040

	ulwAlpha   = 0x00000002
	acSrcOver  = 0x00
	acSrcAlpha = 0x01

	wdaExcludeFromCapture = 0x00000011

	wmDestroy       = 0x0002
	wmMouseActivate = 0x0021
	wmSetCursor     = 0x0020
	wmTimer         = 0x0113
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmMouseLeave    = 0x02A3
	wmHotKey        = 0x0312
	wmApp           = 0x8000
	wmOverlaySync   = wmApp + 1
	wmOverlayPulse  = wmApp + 2
	wmOverlayDodge  = wmApp + 3
	wmOverlayQuit   = wmApp + 4
	wmOverlayCapHide = wmApp + 5

	maNoActivate = 3

	idcArrow = 32512
	idcHand  = 32649

	tmeLeave = 0x00000002

	modAlt     = 0x0001
	modControl = 0x0002
	vkEscape   = 0x1B
	hotKeyStop = 1

	timerAnimate = 1
	timerRipple  = 2

	dtSingleLine = 0x00000020
	dtVCenter    = 0x00000004
	dtLeft       = 0x00000000
	dtCenter     = 0x00000001
	dtEndEllipsis = 0x00008000
	dtNoPrefix   = 0x00000800

	transparentBk   = 1
	antialiasedQual = 4

	borderThickness = 12
	pillWidth       = 138
	pillHeight      = 32
	pillMarginY     = 10
	rippleSize      = 76
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type winSize struct {
	CX, CY int32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type trackMouseEventStruct struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

type borderStrip struct {
	hwnd uintptr
	side int // 0=top, 1=bottom, 2=left, 3=right
	rect Rect
	buf  []byte
}

// Overlay displays an always-on-top glowing screen edge frame, action click ripples, and a compact
// dark-metal status pill with a clickable STOP button (and Ctrl+Alt+Esc global kill-switch) so the
// user always knows when an agent is controlling the computer, even when Steel is minimized.
type Overlay struct {
	mu           sync.Mutex
	started      bool
	readyCh      chan struct{}
	pillHwnd     uintptr
	rippleHwnd   uintptr
	strips       []borderStrip
	visible      bool
	statusText   string
	pillAtBottom bool
	pillRect     Rect
	stopHover    bool
	trackingLeave bool
	onStop       func()
	phase        float64
	rippleActive bool
	rippleX      int
	rippleY      int
	rippleStart  time.Time
	fontTitle    uintptr
	fontBody     uintptr
	fontStop     uintptr
	excludedOK   bool
}

var (
	overlayInstMu sync.Mutex
	overlayInst   *Overlay
)

func newOverlay(onStop func()) *Overlay {
	return &Overlay{
		readyCh:    make(chan struct{}),
		statusText: "Active",
		onStop:     onStop,
	}
}

func (o *Overlay) ensureStarted() {
	o.mu.Lock()
	if o.started {
		ch := o.readyCh
		o.mu.Unlock()
		<-ch
		return
	}
	o.started = true
	ch := o.readyCh
	o.mu.Unlock()

	overlayInstMu.Lock()
	overlayInst = o
	overlayInstMu.Unlock()

	go o.runLoop()
	<-ch
}

// Show displays or updates the always-on-top indicator with the current action text.
func (o *Overlay) Show(action string) {
	o.ensureStarted()
	o.mu.Lock()
	o.visible = true
	if strings.TrimSpace(action) != "" {
		o.statusText = strings.TrimSpace(action)
	}
	hwnd := o.pillHwnd
	o.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmOverlaySync, 1, 0)
	}
}

// SetAction updates the live action text shown in the floating status pill.
func (o *Overlay) SetAction(action string) {
	o.mu.Lock()
	if !o.visible {
		o.mu.Unlock()
		return
	}
	if strings.TrimSpace(action) != "" {
		o.statusText = strings.TrimSpace(action)
	}
	hwnd := o.pillHwnd
	o.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmOverlaySync, 1, 0)
	}
}

// PulseAt flashes an expanding click ripple at physical desktop coordinates (px, py).
func (o *Overlay) PulseAt(px, py int) {
	o.mu.Lock()
	if !o.visible || o.pillHwnd == 0 {
		o.mu.Unlock()
		return
	}
	o.rippleActive = true
	o.rippleX = px
	o.rippleY = py
	o.rippleStart = time.Now()
	hwnd := o.pillHwnd
	o.mu.Unlock()
	procPostMessageW.Call(hwnd, wmOverlayPulse, 0, 0)
}

// DodgeIfNear moves the floating status pill to the opposite vertical edge if a target click/drag
// coordinate lands near the pill so the agent never accidentally hits the STOP button.
func (o *Overlay) DodgeIfNear(px, py int) {
	o.mu.Lock()
	if !o.visible || o.pillHwnd == 0 {
		o.mu.Unlock()
		return
	}
	pr := o.pillRect.Expanded(28)
	if !pr.Contains(px, py) {
		o.mu.Unlock()
		return
	}
	o.pillAtBottom = !o.pillAtBottom
	hwnd := o.pillHwnd
	o.mu.Unlock()
	procPostMessageW.Call(hwnd, wmOverlayDodge, 0, 0)
	time.Sleep(25 * time.Millisecond)
}

// SetCaptureHidden synchronously conceals/restores the overlay windows during a BitBlt capture
// and flushes one DWM frame so the border and floating chip never appear in agent screenshots.
func (o *Overlay) SetCaptureHidden(hidden bool) {
	o.mu.Lock()
	if !o.started || !o.visible || o.pillHwnd == 0 {
		o.mu.Unlock()
		return
	}
	hwnd := o.pillHwnd
	o.mu.Unlock()
	wp := uintptr(0)
	if hidden {
		wp = 1
	}
	procSendMessageW.Call(hwnd, wmOverlayCapHide, wp, 0)
	if hidden && procDwmFlush.Find() == nil {
		procDwmFlush.Call()
	}
}

// Hide conceals the border frame, ripple, and status pill immediately.
func (o *Overlay) Hide() {
	o.mu.Lock()
	if !o.started {
		o.mu.Unlock()
		return
	}
	o.visible = false
	o.rippleActive = false
	o.pillAtBottom = false
	hwnd := o.pillHwnd
	o.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmOverlaySync, 0, 0)
	}
}

// Close tears down the overlay windows and stops its OS message loop.
func (o *Overlay) Close() {
	o.mu.Lock()
	if !o.started {
		o.mu.Unlock()
		return
	}
	hwnd := o.pillHwnd
	o.visible = false
	o.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmOverlayQuit, 0, 0)
	}
}

// IsExcludedFromCapture reports whether Windows accepted WDA_EXCLUDEFROMCAPTURE on the overlay windows.
func (o *Overlay) IsExcludedFromCapture() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.excludedOK
}

func (o *Overlay) runLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ensureDPIAwareness()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	borderClass, _ := syscall.UTF16PtrFromString("SteelComputerBorderOverlay")
	pillClass, _ := syscall.UTF16PtrFromString("SteelComputerPillOverlay")

	cursorArrow, _, _ := procLoadCursorW.Call(0, idcArrow)
	borderProc := syscall.NewCallback(borderWndProc)
	pillProc := syscall.NewCallback(pillWndProc)

	bc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   borderProc,
		hInstance:     hInst,
		hCursor:       cursorArrow,
		lpszClassName: borderClass,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&bc)))

	pc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   pillProc,
		hInstance:     hInst,
		hCursor:       cursorArrow,
		lpszClassName: pillClass,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&pc)))

	o.fontTitle = createOverlayFont("Segoe UI", 12, 600)
	o.fontBody = createOverlayFont("Segoe UI", 12, 400)
	o.fontStop = createOverlayFont("Segoe UI", 11, 600)

	// Create top-center interactive status pill (no WS_EX_TRANSPARENT so STOP is clickable, WS_EX_NOACTIVATE so focus is never stolen).
	pillEx := uintptr(wsExTopmost | wsExLayered | wsExToolWindow | wsExNoActivate)
	pillHwnd, _, _ := procCreateWindowExW.Call(
		pillEx,
		uintptr(unsafe.Pointer(pillClass)),
		0,
		wsPopup,
		0, 0, pillWidth, pillHeight,
		0, 0, hInst, 0,
	)

	// Create click-through ripple window (88x88, hidden until an action occurs).
	passEx := uintptr(wsExTopmost | wsExLayered | wsExTransparent | wsExToolWindow | wsExNoActivate)
	rippleHwnd, _, _ := procCreateWindowExW.Call(
		passEx,
		uintptr(unsafe.Pointer(borderClass)),
		0,
		wsPopup,
		0, 0, rippleSize, rippleSize,
		0, 0, hInst, 0,
	)

	o.mu.Lock()
	o.pillHwnd = pillHwnd
	o.rippleHwnd = rippleHwnd
	o.mu.Unlock()

	close(o.readyCh)

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	o.destroyBorderStrips()
	if rippleHwnd != 0 {
		procDestroyWindow.Call(rippleHwnd)
	}
	if pillHwnd != 0 {
		procUnregisterHotKey.Call(pillHwnd, hotKeyStop)
		procDestroyWindow.Call(pillHwnd)
	}
	for _, f := range []uintptr{o.fontTitle, o.fontBody, o.fontStop} {
		if f != 0 {
			procDeleteObject.Call(f)
		}
	}
}

func setExcludeFromCapture(hwnd uintptr) bool {
	if hwnd == 0 || procSetWindowDisplayAffinity.Find() != nil {
		return false
	}
	r, _, _ := procSetWindowDisplayAffinity.Call(hwnd, wdaExcludeFromCapture)
	return r != 0
}

func createOverlayFont(face string, height int32, weight int32) uintptr {
	facePtr, _ := syscall.UTF16PtrFromString(face)
	h, _, _ := procCreateFontW.Call(
		uintptr(uint32(-height)), // negative = exact character pixel height
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		0, // DEFAULT_CHARSET
		0, 0,
		antialiasedQual,
		0,
		uintptr(unsafe.Pointer(facePtr)),
	)
	return h
}

func (o *Overlay) destroyBorderStrips() {
	for _, s := range o.strips {
		if s.hwnd != 0 {
			procDestroyWindow.Call(s.hwnd)
		}
	}
	o.strips = nil
}

func (o *Overlay) rebuildBorderStrips() {
	o.destroyBorderStrips()
	hInst, _, _ := procGetModuleHandleW.Call(0)
	borderClass, _ := syscall.UTF16PtrFromString("SteelComputerBorderOverlay")
	passEx := uintptr(wsExTopmost | wsExLayered | wsExTransparent | wsExToolWindow | wsExNoActivate)

	monitors := ListMonitors()
	for _, m := range monitors {
		b := m.Bounds
		if b.Width <= 0 || b.Height <= 0 {
			continue
		}
		specs := []struct {
			side int
			rect Rect
		}{
			{0, Rect{Left: b.Left, Top: b.Top, Width: b.Width, Height: borderThickness}},
			{1, Rect{Left: b.Left, Top: b.Bottom() - borderThickness, Width: b.Width, Height: borderThickness}},
			{2, Rect{Left: b.Left, Top: b.Top + borderThickness, Width: borderThickness, Height: max(b.Height-borderThickness*2, 1)}},
			{3, Rect{Left: b.Right() - borderThickness, Top: b.Top + borderThickness, Width: borderThickness, Height: max(b.Height-borderThickness*2, 1)}},
		}
		for _, sp := range specs {
			hwnd, _, _ := procCreateWindowExW.Call(
				passEx,
				uintptr(unsafe.Pointer(borderClass)),
				0,
				wsPopup,
				uintptr(sp.rect.Left), uintptr(sp.rect.Top),
				uintptr(sp.rect.Width), uintptr(sp.rect.Height),
				0, 0, hInst, 0,
			)
			if hwnd != 0 {
				o.strips = append(o.strips, borderStrip{hwnd: hwnd, side: sp.side, rect: sp.rect})
			}
		}
	}
}

func (o *Overlay) positionPill() {
	monitors := ListMonitors()
	m := monitors[0]
	// Place the floating status chip on the monitor containing the active foreground window
	// so multi-monitor users always see it on the display they are currently looking at.
	if active := ActiveWindowInfo(); active != nil && active.Monitor >= 0 && active.Monitor < len(monitors) {
		m = monitors[active.Monitor]
	}
	area := m.WorkArea
	if area.Width <= 0 || area.Height <= 0 {
		area = m.Bounds
	}
	o.mu.Lock()
	bottom := o.pillAtBottom
	hwnd := o.pillHwnd
	o.mu.Unlock()

	x := area.Left + (area.Width-pillWidth)/2
	y := area.Top + pillMarginY
	if bottom {
		y = area.Bottom() - pillHeight - 12
	}
	o.mu.Lock()
	o.pillRect = Rect{Left: x, Top: y, Width: pillWidth, Height: pillHeight}
	o.mu.Unlock()

	if hwnd != 0 {
		procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), pillWidth, pillHeight, swpNoActivate)
	}
}

func (o *Overlay) syncVisibility(show bool) {
	if show {
		if len(o.strips) == 0 {
			o.rebuildBorderStrips()
		}
		o.positionPill()
		o.renderBorders()
		o.renderPill()
		allExcluded := true
		for _, s := range o.strips {
			procShowWindowOverlay.Call(s.hwnd, swShowNoActivate)
			procSetWindowPos.Call(s.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
			if !setExcludeFromCapture(s.hwnd) {
				allExcluded = false
			}
		}
		procShowWindowOverlay.Call(o.pillHwnd, swShowNoActivate)
		procSetWindowPos.Call(o.pillHwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
		if !setExcludeFromCapture(o.pillHwnd) {
			allExcluded = false
		}
		_ = setExcludeFromCapture(o.rippleHwnd)
		o.mu.Lock()
		o.excludedOK = allExcluded
		o.mu.Unlock()
		procRegisterHotKey.Call(o.pillHwnd, hotKeyStop, modControl|modAlt, vkEscape)
	} else {
		procKillTimer.Call(o.pillHwnd, timerAnimate)
		procKillTimer.Call(o.pillHwnd, timerRipple)
		procUnregisterHotKey.Call(o.pillHwnd, hotKeyStop)
		procShowWindowOverlay.Call(o.pillHwnd, swHide)
		procShowWindowOverlay.Call(o.rippleHwnd, swHide)
		for _, s := range o.strips {
			procShowWindowOverlay.Call(s.hwnd, swHide)
		}
		o.destroyBorderStrips()
	}
}

func stopButtonRect() Rect {
	return Rect{Left: pillWidth - 32, Top: 5, Width: 22, Height: pillHeight - 10}
}

func borderWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if msg == wmMouseActivate {
		return maNoActivate
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func pillWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	overlayInstMu.Lock()
	o := overlayInst
	overlayInstMu.Unlock()
	if o == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmMouseActivate:
		return maNoActivate

	case wmOverlaySync:
		o.syncVisibility(wParam != 0)
		return 0

	case wmOverlayDodge:
		o.positionPill()
		o.renderPill()
		return 0

	case wmOverlayCapHide:
		cmd := uintptr(swShowNoActivate)
		if wParam != 0 {
			cmd = swHide
		}
		for _, s := range o.strips {
			procShowWindowOverlay.Call(s.hwnd, cmd)
		}
		procShowWindowOverlay.Call(o.pillHwnd, cmd)
		if wParam != 0 {
			procShowWindowOverlay.Call(o.rippleHwnd, swHide)
		}
		return 0

	case wmOverlayPulse:
		o.renderRipple()
		procSetTimer.Call(hwnd, timerRipple, 25, 0)
		return 0

	case wmOverlayQuit:
		o.syncVisibility(false)
		procPostQuitMessage.Call(0)
		return 0

	case wmTimer:
		if wParam == timerAnimate {
			o.phase += 0.24
			if o.phase > math.Pi*2 {
				o.phase -= math.Pi * 2
			}
			o.renderPill()
		} else if wParam == timerRipple {
			if !o.renderRipple() {
				procKillTimer.Call(hwnd, timerRipple)
				procShowWindowOverlay.Call(o.rippleHwnd, swHide)
			}
		}
		return 0

	case wmHotKey:
		if wParam == hotKeyStop {
			o.triggerStop()
		}
		return 0

	case wmMouseMove:
		x := int(int16(lParam & 0xFFFF))
		y := int(int16((lParam >> 16) & 0xFFFF))
		hover := stopButtonRect().Contains(x, y)
		o.mu.Lock()
		changed := hover != o.stopHover
		o.stopHover = hover
		needTrack := !o.trackingLeave
		o.trackingLeave = true
		o.mu.Unlock()
		if needTrack {
			tme := trackMouseEventStruct{
				cbSize:    uint32(unsafe.Sizeof(trackMouseEventStruct{})),
				dwFlags:   tmeLeave,
				hwndTrack: hwnd,
			}
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		}
		if changed {
			o.renderPill()
		}
		return 0

	case wmMouseLeave:
		o.mu.Lock()
		changed := o.stopHover
		o.stopHover = false
		o.trackingLeave = false
		o.mu.Unlock()
		if changed {
			o.renderPill()
		}
		return 0

	case wmSetCursor:
		o.mu.Lock()
		hover := o.stopHover
		o.mu.Unlock()
		if hover {
			cur, _, _ := procLoadCursorW.Call(0, idcHand)
			procSetCursor.Call(cur)
		} else {
			cur, _, _ := procLoadCursorW.Call(0, idcArrow)
			procSetCursor.Call(cur)
		}
		return 1

	case wmLButtonDown:
		x := int(int16(lParam & 0xFFFF))
		y := int(int16((lParam >> 16) & 0xFFFF))
		if stopButtonRect().Contains(x, y) {
			o.triggerStop()
		}
		return 0

	case wmDestroy:
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (o *Overlay) triggerStop() {
	o.mu.Lock()
	cb := o.onStop
	o.mu.Unlock()
	if cb != nil {
		go cb()
	}
}

func (o *Overlay) renderBorders() {
	// Subtle Steel-blue (#60a5fa) 2px rim hairline with a soft 10px feathered inward glow.
	// Rendered once when shown (no 20fps full-monitor re-uploads).
	for idx := range o.strips {
		s := &o.strips[idx]
		w, h := s.rect.Width, s.rect.Height
		if w <= 0 || h <= 0 {
			continue
		}
		need := w * h * 4
		if len(s.buf) != need {
			s.buf = make([]byte, need)
		}
		buf := s.buf
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				var dist int
				switch s.side {
				case 0: // top
					dist = y
				case 1: // bottom
					dist = h - 1 - y
				case 2: // left
					dist = x
				case 3: // right
					dist = w - 1 - x
				}
				var alpha float64
				r, g, b := uint8(96), uint8(165), uint8(250) // #60a5fa
				if dist == 0 {
					r, g, b = 147, 197, 253 // #93c5fd crisp outer edge
					alpha = 185
				} else if dist == 1 {
					alpha = 120
				} else {
					t := 1.0 - float64(dist-1)/float64(borderThickness-1)
					if t < 0 {
						t = 0
					}
					alpha = 52 * t * t
				}
				a := uint8(clampInt(int(alpha+0.5), 0, 255))
				setPremulBGRA(buf, w, x, y, r, g, b, a)
			}
		}
		updateLayeredFromBGRA(s.hwnd, s.rect.Left, s.rect.Top, w, h, buf)
	}
}

func (o *Overlay) renderRipple() bool {
	o.mu.Lock()
	active := o.rippleActive
	rx, ry := o.rippleX, o.rippleY
	elapsed := time.Since(o.rippleStart)
	o.mu.Unlock()

	const dur = 400 * time.Millisecond
	if !active || elapsed >= dur {
		o.mu.Lock()
		o.rippleActive = false
		o.mu.Unlock()
		return false
	}

	progress := float64(elapsed) / float64(dur)
	eased := 1 - math.Pow(1-progress, 3)
	radius := 6.0 + eased*26.0
	fade := 1.0 - progress
	center := float64(rippleSize) / 2.0

	buf := make([]byte, rippleSize*rippleSize*4)
	for y := 0; y < rippleSize; y++ {
		for x := 0; x < rippleSize; x++ {
			d := math.Hypot(float64(x)-center, float64(y)-center)
			ringDist := math.Abs(d - radius)
			var a float64
			if ringDist < 2.6 {
				a = (1.0 - ringDist/2.6) * 215.0 * fade
			}
			if d < 3.2 {
				centerAlpha := (1.0 - d/3.2) * 185.0 * fade
				if centerAlpha > a {
					a = centerAlpha
				}
			}
			if a > 1 {
				setPremulBGRA(buf, rippleSize, x, y, 147, 197, 253, uint8(clampInt(int(a+0.5), 0, 255)))
			}
		}
	}

	left := rx - rippleSize/2
	top := ry - rippleSize/2
	procShowWindowOverlay.Call(o.rippleHwnd, swShowNoActivate)
	updateLayeredFromBGRA(o.rippleHwnd, left, top, rippleSize, rippleSize, buf)
	procSetWindowPos.Call(o.rippleHwnd, hwndTopmost, uintptr(left), uintptr(top), rippleSize, rippleSize, swpNoActivate)
	return true
}

func (o *Overlay) renderPill() {
	o.mu.Lock()
	status := o.statusText
	hover := o.stopHover
	rect := o.pillRect
	phase := o.phase
	o.mu.Unlock()

	buf := o.renderPillBGRA(status, hover, phase)
	updateLayeredFromBGRA(o.pillHwnd, rect.Left, rect.Top, pillWidth, pillHeight, buf)
}

func (o *Overlay) renderPillBGRA(status string, hover bool, phase float64) []byte {
	w, h := pillWidth, pillHeight
	buf := make([]byte, w*h*4)
	radius := 8.0

	// 1. Compact carved dark-metal card matching Steel's recessed aesthetic:
	//    matte #16161b body, #09090b outer bevel, subtle metallic hairline & top lip.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sdf := roundedRectSDF(float64(x)+0.5, float64(y)+0.5, float64(w), float64(h), radius)
			if sdf > 1.0 {
				continue
			}
			cov := clampFloat(1.0-sdf, 0, 1)
			if sdf > -1.0 {
				setPremulBGRA(buf, w, x, y, 9, 9, 11, uint8(clampInt(int(cov*242+0.5), 0, 255)))
			} else if sdf > -2.0 {
				r, g, b := uint8(48), uint8(48), uint8(56)
				if y <= 2 {
					r, g, b = 58, 58, 68
				}
				setPremulBGRA(buf, w, x, y, r, g, b, uint8(clampInt(int(cov*246+0.5), 0, 255)))
			} else {
				setPremulBGRA(buf, w, x, y, 22, 22, 27, uint8(clampInt(int(cov*246+0.5), 0, 255)))
			}
		}
	}

	// 2. Centered label: "Computer Use" (no blue dot, no extra status clutter).
	drawAlphaText(buf, w, h, o.fontTitle, "Computer Use", Rect{Left: 16, Top: 0, Width: 88, Height: h}, dtSingleLine|dtVCenter|dtLeft|dtNoPrefix, 228, 228, 231)

	// 3. Icon-only etched red stop button matching Home.svelte's .stop-btn (.stop-groove / .stop-leds):
	//    recessed dark top shadow + subtle lower bevel + crisp 10x10 rounded red square (glowing on hover).
	sb := stopButtonRect()
	cx := float64(sb.Left) + float64(sb.Width)/2.0
	cy := float64(sb.Top) + float64(sb.Height)/2.0
	const sqSize = 10.0
	const sqRadius = 2.0

	for y := sb.Top - 3; y < sb.Bottom()+3; y++ {
		if y < 0 || y >= h {
			continue
		}
		for x := sb.Left - 3; x < sb.Right()+3; x++ {
			if x < 0 || x >= w {
				continue
			}
			lx := float64(x) + 0.5 - (cx - sqSize/2.0)
			ly := float64(y) + 0.5 - (cy - sqSize/2.0)

			// Etched groove shadow 1px above and subtle bevel lip 1px below.
			sdfAbove := roundedRectSDF(lx, ly+1.0, sqSize, sqSize, sqRadius)
			if sdfAbove <= 0.6 && sdfAbove > -1.8 {
				cov := clampFloat(1.0-math.Abs(sdfAbove+0.5), 0, 1)
				blendPremulBGRA(buf, w, x, y, 0, 0, 0, uint8(cov*190))
			}
			sdfBelow := roundedRectSDF(lx, ly-0.8, sqSize, sqSize, sqRadius)
			if sdfBelow <= 0.4 && sdfBelow > -1.4 {
				cov := clampFloat(1.0-math.Abs(sdfBelow+0.4), 0, 1)
				blendPremulBGRA(buf, w, x, y, 255, 255, 255, uint8(cov*34))
			}

			sdf := roundedRectSDF(lx, ly, sqSize, sqSize, sqRadius)
			// Soft LED glow halo when hovered.
			if hover && sdf > 0 && sdf < 5.0 {
				t := 1.0 - sdf/5.0
				blendPremulBGRA(buf, w, x, y, 248, 113, 113, uint8(t*t*125))
			}
			if sdf > 1.0 {
				continue
			}
			cov := clampFloat(1.0-sdf, 0, 1)
			if sdf > -1.55 {
				// Crisp etched red outline (#f87171 idle, #fca5a5 hover).
				if hover {
					blendPremulBGRA(buf, w, x, y, 252, 165, 165, uint8(cov*255))
				} else {
					blendPremulBGRA(buf, w, x, y, 248, 113, 113, uint8(cov*215))
				}
			} else {
				// Subtle translucent red interior fill (recessed etched look).
				if hover {
					blendPremulBGRA(buf, w, x, y, 248, 113, 113, uint8(cov*88))
				} else {
					blendPremulBGRA(buf, w, x, y, 248, 113, 113, uint8(cov*44))
				}
			}
		}
	}

	return buf
}

func drawAlphaText(dst []byte, dstW, dstH int, font uintptr, text string, rect Rect, flags uint32, r, g, b uint8) {
	if rect.Width <= 0 || rect.Height <= 0 || text == "" {
		return
	}
	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return
	}
	defer procDeleteDC.Call(hdcMem)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(rect.Width)
	bi.bmiHeader.biHeight = -int32(rect.Height)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(hdcMem, uintptr(unsafe.Pointer(&bi)), dibRGB, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hBmp == 0 || bits == nil {
		return
	}
	defer procDeleteObject.Call(hBmp)

	oldBmp, _, _ := procSelectObject.Call(hdcMem, hBmp)
	defer procSelectObject.Call(hdcMem, oldBmp)

	var oldFont uintptr
	if font != 0 {
		oldFont, _, _ = procSelectObject.Call(hdcMem, font)
		defer procSelectObject.Call(hdcMem, oldFont)
	}

	procSetBkMode.Call(hdcMem, transparentBk)
	procSetTextColor.Call(hdcMem, 0x00FFFFFF) // white text on black DIB -> luminance equals alpha coverage

	utf16Text, err := syscall.UTF16FromString(text)
	if err != nil {
		return
	}
	rc := winRect{Left: 0, Top: 0, Right: int32(rect.Width), Bottom: int32(rect.Height)}
	procDrawTextW.Call(hdcMem, uintptr(unsafe.Pointer(&utf16Text[0])), uintptr(len(utf16Text)-1), uintptr(unsafe.Pointer(&rc)), uintptr(flags))

	src := unsafe.Slice((*byte)(bits), rect.Width*rect.Height*4)
	for y := 0; y < rect.Height; y++ {
		dy := rect.Top + y
		if dy < 0 || dy >= dstH {
			continue
		}
		for x := 0; x < rect.Width; x++ {
			dx := rect.Left + x
			if dx < 0 || dx >= dstW {
				continue
			}
			si := (y*rect.Width + x) * 4
			cov := src[si+1] // green channel of grayscale white text
			if cov == 0 {
				continue
			}
			blendPremulBGRA(dst, dstW, dx, dy, r, g, b, cov)
		}
	}
}

func updateLayeredFromBGRA(hwnd uintptr, left, top, width, height int, bgra []byte) {
	if hwnd == 0 || width <= 0 || height <= 0 {
		return
	}
	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return
	}
	defer procDeleteDC.Call(hdcMem)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(width)
	bi.bmiHeader.biHeight = -int32(height)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(hdcMem, uintptr(unsafe.Pointer(&bi)), dibRGB, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hBmp == 0 || bits == nil {
		return
	}
	defer procDeleteObject.Call(hBmp)

	dst := unsafe.Slice((*byte)(bits), len(bgra))
	copy(dst, bgra)

	oldBmp, _, _ := procSelectObject.Call(hdcMem, hBmp)
	defer procSelectObject.Call(hdcMem, oldBmp)

	dstPt := winPoint{X: int32(left), Y: int32(top)}
	srcPt := winPoint{X: 0, Y: 0}
	sz := winSize{CX: int32(width), CY: int32(height)}
	blend := blendFunction{
		BlendOp:             acSrcOver,
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         acSrcAlpha,
	}
	procUpdateLayeredWindow.Call(
		hwnd,
		hdcScreen,
		uintptr(unsafe.Pointer(&dstPt)),
		uintptr(unsafe.Pointer(&sz)),
		hdcMem,
		uintptr(unsafe.Pointer(&srcPt)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
}

func setPremulBGRA(buf []byte, strideW, x, y int, r, g, b, a uint8) {
	i := (y*strideW + x) * 4
	buf[i] = uint8((uint16(b)*uint16(a) + 127) / 255)
	buf[i+1] = uint8((uint16(g)*uint16(a) + 127) / 255)
	buf[i+2] = uint8((uint16(r)*uint16(a) + 127) / 255)
	buf[i+3] = a
}

func blendPremulBGRA(buf []byte, strideW, x, y int, r, g, b, a uint8) {
	if a == 0 {
		return
	}
	i := (y*strideW + x) * 4
	sa := float64(a) / 255.0
	inv := 1.0 - sa
	sr := float64(r) * sa
	sg := float64(g) * sa
	sb := float64(b) * sa
	db := float64(buf[i])
	dg := float64(buf[i+1])
	dr := float64(buf[i+2])
	da := float64(buf[i+3]) / 255.0
	outA := sa + da*inv
	buf[i] = uint8(clampInt(int(sb+db*inv+0.5), 0, 255))
	buf[i+1] = uint8(clampInt(int(sg+dg*inv+0.5), 0, 255))
	buf[i+2] = uint8(clampInt(int(sr+dr*inv+0.5), 0, 255))
	buf[i+3] = uint8(clampInt(int(outA*255.0+0.5), 0, 255))
}

func roundedRectSDF(px, py, w, h, radius float64) float64 {
	cx := w / 2.0
	cy := h / 2.0
	hx := cx - radius
	hy := cy - radius
	dx := math.Abs(px-cx) - hx
	dy := math.Abs(py-cy) - hy
	ox := math.Max(dx, 0)
	oy := math.Max(dy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(dx, dy), 0) - radius
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
