package computer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type runState struct {
	runID   string
	chatID  string
	label   string
	dir     string
	shotSeq int
	space   CoordSpace
	hasSpace bool
	onStop  func()
}

// StatusSnapshot describes the current active Computer Use state for UI badges and banners.
type StatusSnapshot struct {
	Active bool   `json:"active"`
	RunID  string `json:"runId,omitempty"`
	ChatID string `json:"chatId,omitempty"`
	Action string `json:"action,omitempty"`
}

// Manager coordinates per-run Computer Use state, serializes desktop input across runs,
// manages temporary screenshot files, and drives the always-on-top on-screen overlay.
type Manager struct {
	mu       sync.Mutex
	actionMu sync.Mutex // Serializes actual mouse/keyboard/capture actions so concurrent runs never fight.
	runs     map[string]*runState
	order    []string
	overlay  *Overlay
	onChange func(StatusSnapshot)
	headless bool // Disables native Win32 overlay creation (used in unit tests).
}

// NewManager creates a Computer Use manager with an optional status-change callback.
func NewManager(onChange func(StatusSnapshot)) *Manager {
	m := &Manager{
		runs:     make(map[string]*runState),
		onChange: onChange,
	}
	m.overlay = newOverlay(m.StopAll)
	return m
}

// SetHeadless disables the native desktop overlay (intended for automated tests).
func (m *Manager) SetHeadless(headless bool) {
	m.mu.Lock()
	m.headless = headless
	m.mu.Unlock()
}

// BeginRun activates Computer Use for a run, prepares its screenshot directory, and shows the on-screen overlay.
func (m *Manager) BeginRun(baseDataDir, runID, chatID, label string, onStop func()) string {
	if strings.TrimSpace(runID) == "" {
		return ""
	}
	root := strings.TrimSpace(baseDataDir)
	if root == "" {
		root = os.TempDir()
	}
	runDir := filepath.Join(root, "computer-use", runID)
	_ = os.MkdirAll(runDir, 0o755)

	m.mu.Lock()
	m.runs[runID] = &runState{
		runID:  runID,
		chatID: chatID,
		label:  strings.TrimSpace(label),
		dir:    runDir,
		onStop: onStop,
	}
	m.order = append(m.order, runID)
	headless := m.headless
	snap := StatusSnapshot{Active: true, RunID: runID, ChatID: chatID, Action: "Active"}
	cb := m.onChange
	m.mu.Unlock()

	if !headless {
		m.overlay.Show("Ready")
	}
	if cb != nil {
		cb(snap)
	}
	return runDir
}

// EndRun deactivates Computer Use for a run, removes its temporary screenshots, and hides the overlay when idle.
func (m *Manager) EndRun(runID string) {
	m.mu.Lock()
	rs, ok := m.runs[runID]
	if ok {
		delete(m.runs, runID)
		filtered := m.order[:0]
		for _, id := range m.order {
			if id != runID {
				filtered = append(filtered, id)
			}
		}
		m.order = filtered
	}
	remaining := len(m.runs)
	var nextSnap StatusSnapshot
	if remaining > 0 {
		last := m.runs[m.order[len(m.order)-1]]
		nextSnap = StatusSnapshot{Active: true, RunID: last.runID, ChatID: last.chatID, Action: "Active"}
	}
	headless := m.headless
	cb := m.onChange
	m.mu.Unlock()

	if ok && rs.dir != "" {
		_ = os.RemoveAll(rs.dir)
	}
	if remaining == 0 && !headless {
		m.overlay.Hide()
	}
	if cb != nil {
		cb(nextSnap)
	}
}

// IsRunActive reports whether Computer Use is enabled for runID.
func (m *Manager) IsRunActive(runID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.runs[runID]
	return ok
}

// AnyActive reports whether any Computer Use run is currently active.
func (m *Manager) AnyActive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.runs) > 0
}

// Status returns the current Computer Use status snapshot.
func (m *Manager) Status() StatusSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.order) == 0 {
		return StatusSnapshot{}
	}
	last := m.runs[m.order[len(m.order)-1]]
	if last == nil {
		return StatusSnapshot{}
	}
	return StatusSnapshot{Active: true, RunID: last.runID, ChatID: last.chatID, Action: "Active"}
}

// StopAll invokes the cancel callback for every active Computer Use run (triggered by the overlay STOP button or Ctrl+Alt+Esc).
func (m *Manager) StopAll() {
	m.mu.Lock()
	callbacks := make([]func(), 0, len(m.runs))
	for _, rs := range m.runs {
		if rs.onStop != nil {
			callbacks = append(callbacks, rs.onStop)
		}
	}
	headless := m.headless
	m.mu.Unlock()

	if !headless {
		m.overlay.Hide()
	}
	for _, fn := range callbacks {
		fn()
	}
}

// Close tears down the overlay and cleans up any remaining temp directories.
func (m *Manager) Close() {
	m.mu.Lock()
	dirs := make([]string, 0, len(m.runs))
	for _, rs := range m.runs {
		if rs.dir != "" {
			dirs = append(dirs, rs.dir)
		}
	}
	clear(m.runs)
	m.order = nil
	headless := m.headless
	m.mu.Unlock()

	if !headless {
		m.overlay.Close()
	}
	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
}

func (m *Manager) setAction(runID, action string) {
	m.mu.Lock()
	rs := m.runs[runID]
	headless := m.headless
	cb := m.onChange
	var chatID string
	if rs != nil {
		chatID = rs.chatID
	}
	m.mu.Unlock()

	if !headless {
		m.overlay.SetAction(action)
	}
	if cb != nil && rs != nil {
		cb(StatusSnapshot{Active: true, RunID: runID, ChatID: chatID, Action: action})
	}
}

func (m *Manager) resolveSpace(runID string) (CoordSpace, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rs := m.runs[runID]
	if rs == nil {
		return CoordSpace{}, "", fmt.Errorf("computer use is not active for this run")
	}
	if !rs.hasSpace {
		rs.space = DefaultCoordSpace()
		rs.hasSpace = true
	}
	return rs.space, rs.dir, nil
}

func (m *Manager) nextShotPath(runID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	rs := m.runs[runID]
	if rs == nil || rs.dir == "" {
		return ""
	}
	rs.shotSeq++
	return filepath.Join(rs.dir, fmt.Sprintf("screen-%03d.jpg", rs.shotSeq))
}

func (m *Manager) updateSpace(runID string, space CoordSpace) {
	m.mu.Lock()
	if rs := m.runs[runID]; rs != nil {
		rs.space = space
		rs.hasSpace = true
	}
	m.mu.Unlock()
}

func (m *Manager) captureInternal(ctx context.Context, runID string, opts CaptureOptions) (CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return CaptureResult{}, err
	}
	m.mu.Lock()
	rs := m.runs[runID]
	var prev *CoordSpace
	if rs != nil && rs.hasSpace {
		cp := rs.space
		prev = &cp
	}
	headless := m.headless
	m.mu.Unlock()

	if rs == nil {
		return CaptureResult{}, fmt.Errorf("computer use is not active for this run")
	}

	opts.SavePath = m.nextShotPath(runID)

	// On Windows builds where WDA_EXCLUDEFROMCAPTURE is not accepted on layered windows,
	// synchronously hide the overlay windows and flush one DWM frame before BitBlt so the
	// border and status pill never leak into the agent's screenshots.
	tempHid := false
	if !headless && !m.overlay.IsExcludedFromCapture() {
		m.overlay.SetCaptureHidden(true)
		tempHid = true
	}
	res, err := CaptureScreen(opts, prev)
	if tempHid && m.AnyActive() {
		m.overlay.SetCaptureHidden(false)
	}
	if err != nil {
		return CaptureResult{}, err
	}
	// Only update the run's active click coordinate space on full-monitor / full-desktop captures
	// (or region captures so immediate clicks inside a zoomed region also map accurately!).
	m.updateSpace(runID, res.Space)
	return res, nil
}

// Screenshot captures the current screen (or monitor / zoomed region) for runID.
func (m *Manager) Screenshot(ctx context.Context, runID string, opts CaptureOptions) (CaptureResult, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	m.setAction(runID, "Capturing screen")
	return m.captureInternal(ctx, runID, opts)
}

// Click moves to image coordinates (x, y) and clicks, optionally capturing a fresh post-action screenshot.
func (m *Manager) Click(ctx context.Context, runID string, x, y int, button string, clicks int, modifiers []string, captureAfter bool) (*CaptureResult, Point, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, Point{}, err
	}
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, Point{}, err
	}
	px, py := space.ImageToPhysical(x, y)
	label := fmt.Sprintf("Clicking (%d, %d)", x, y)
	if clicks == 2 {
		label = fmt.Sprintf("Double-clicking (%d, %d)", x, y)
	} else if strings.EqualFold(button, "right") {
		label = fmt.Sprintf("Right-clicking (%d, %d)", x, y)
	}
	m.setAction(runID, label)
	if !m.isHeadless() {
		m.overlay.DodgeIfNear(px, py)
		m.overlay.PulseAt(px, py)
	}
	if err := ClickPhysical(space, px, py, button, clicks, modifiers); err != nil {
		return nil, Point{X: px, Y: py}, err
	}
	if !captureAfter {
		return nil, Point{X: px, Y: py}, nil
	}
	if err := sleepCtx(ctx, 85*time.Millisecond); err != nil {
		return nil, Point{X: px, Y: py}, err
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, Point{X: px, Y: py}, err
	}
	return &shot, Point{X: px, Y: py}, nil
}

// Move moves the cursor to image coordinates (x, y).
func (m *Manager) Move(ctx context.Context, runID string, x, y int, captureAfter bool) (*CaptureResult, Point, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, Point{}, err
	}
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, Point{}, err
	}
	px, py := space.ImageToPhysical(x, y)
	m.setAction(runID, fmt.Sprintf("Moving to (%d, %d)", x, y))
	if !m.isHeadless() {
		m.overlay.DodgeIfNear(px, py)
	}
	if err := MovePhysical(space, px, py); err != nil {
		return nil, Point{X: px, Y: py}, err
	}
	if !captureAfter {
		return nil, Point{X: px, Y: py}, nil
	}
	if err := sleepCtx(ctx, 60*time.Millisecond); err != nil {
		return nil, Point{X: px, Y: py}, err
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, Point{X: px, Y: py}, err
	}
	return &shot, Point{X: px, Y: py}, nil
}

// Drag drags smoothly from (x1, y1) to (x2, y2) in image coordinates.
func (m *Manager) Drag(ctx context.Context, runID string, x1, y1, x2, y2 int, button string, durationMs int, captureAfter bool) (*CaptureResult, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, err
	}
	px1, py1 := space.ImageToPhysical(x1, y1)
	px2, py2 := space.ImageToPhysical(x2, y2)
	m.setAction(runID, fmt.Sprintf("Dragging (%d,%d) -> (%d,%d)", x1, y1, x2, y2))
	if !m.isHeadless() {
		m.overlay.DodgeIfNear(px1, py1)
		m.overlay.DodgeIfNear(px2, py2)
		m.overlay.PulseAt(px1, py1)
	}
	if err := DragPhysical(space, px1, py1, px2, py2, button, durationMs); err != nil {
		return nil, err
	}
	if !m.isHeadless() {
		m.overlay.PulseAt(px2, py2)
	}
	if !captureAfter {
		return nil, nil
	}
	if err := sleepCtx(ctx, 90*time.Millisecond); err != nil {
		return nil, err
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, err
	}
	return &shot, nil
}

// Scroll scrolls at image coordinates (x, y).
func (m *Manager) Scroll(ctx context.Context, runID string, x, y int, direction string, amount int, captureAfter bool) (*CaptureResult, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, err
	}
	px, py := space.ImageToPhysical(x, y)
	if direction == "" {
		direction = "down"
	}
	m.setAction(runID, fmt.Sprintf("Scrolling %s", direction))
	if !m.isHeadless() {
		m.overlay.DodgeIfNear(px, py)
	}
	if err := ScrollPhysical(space, px, py, direction, amount); err != nil {
		return nil, err
	}
	if !captureAfter {
		return nil, nil
	}
	if err := sleepCtx(ctx, 80*time.Millisecond); err != nil {
		return nil, err
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, err
	}
	return &shot, nil
}

// TypeText types Unicode text into the active window.
func (m *Manager) TypeText(ctx context.Context, runID, text string, pressEnter, captureAfter bool) (*CaptureResult, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, err
	}
	preview := strings.TrimSpace(text)
	if len([]rune(preview)) > 22 {
		preview = string([]rune(preview)[:22]) + "…"
	}
	m.setAction(runID, fmt.Sprintf("Typing %q", preview))
	if err := TypeText(text, pressEnter); err != nil {
		return nil, err
	}
	if !captureAfter {
		return nil, nil
	}
	if err := sleepCtx(ctx, 80*time.Millisecond); err != nil {
		return nil, err
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, err
	}
	return &shot, nil
}

// KeyCombo presses a key or hotkey combination.
func (m *Manager) KeyCombo(ctx context.Context, runID, combo string, repeat int, captureAfter bool) (*CaptureResult, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, err
	}
	m.setAction(runID, fmt.Sprintf("Pressing %s", strings.ToUpper(strings.TrimSpace(combo))))
	if err := PressKeyCombo(combo, repeat); err != nil {
		return nil, err
	}
	if !captureAfter {
		return nil, nil
	}
	if err := sleepCtx(ctx, 85*time.Millisecond); err != nil {
		return nil, err
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, err
	}
	return &shot, nil
}

// Windows lists open windows or performs focus/minimize/maximize/restore on a target window.
func (m *Manager) Windows(ctx context.Context, runID, action, query, handle string, captureAfter bool) ([]WindowInfo, *WindowInfo, *CaptureResult, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, nil, nil, err
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if act == "" || act == "list" {
		m.setAction(runID, "Listing windows")
		return ListWindows(), nil, nil, nil
	}
	m.setAction(runID, fmt.Sprintf("Window %s", act))
	win, err := WindowAction(act, query, handle)
	if err != nil {
		return nil, nil, nil, err
	}
	if !captureAfter {
		return nil, &win, nil, nil
	}
	if err := sleepCtx(ctx, 80*time.Millisecond); err != nil {
		return nil, &win, nil, err
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, &win, nil, err
	}
	return nil, &win, &shot, nil
}

// Wait pauses for ms milliseconds (clamped to [50, 10000]) and optionally captures a screenshot.
func (m *Manager) Wait(ctx context.Context, runID string, ms int, captureAfter bool) (*CaptureResult, error) {
	m.actionMu.Lock()
	defer m.actionMu.Unlock()
	space, _, err := m.resolveSpace(runID)
	if err != nil {
		return nil, err
	}
	if ms < 50 {
		ms = 500
	}
	if ms > 10000 {
		ms = 10000
	}
	m.setAction(runID, fmt.Sprintf("Waiting %dms", ms))
	if err := sleepCtx(ctx, time.Duration(ms)*time.Millisecond); err != nil {
		return nil, err
	}
	if !captureAfter {
		return nil, nil
	}
	shot, err := m.captureInternal(ctx, runID, CaptureOptions{Monitor: space.MonitorIndex})
	if err != nil {
		return nil, err
	}
	return &shot, nil
}

func (m *Manager) isHeadless() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.headless
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
