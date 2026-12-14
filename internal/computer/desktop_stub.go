//go:build !windows

package computer

import "errors"

var errUnsupportedPlatform = errors.New("computer use is only supported on Windows")

type Overlay struct{}

func newOverlay(onStop func()) *Overlay      { return &Overlay{} }
func (o *Overlay) Show(action string)        {}
func (o *Overlay) SetAction(action string)   {}
func (o *Overlay) PulseAt(px, py int)        {}
func (o *Overlay) DodgeIfNear(px, py int)    {}
func (o *Overlay) SetCaptureHidden(hidden bool) {}
func (o *Overlay) Hide()                        {}
func (o *Overlay) Close()                    {}
func (o *Overlay) IsExcludedFromCapture() bool { return true }

func ListMonitors() []MonitorInfo { return nil }
func DefaultCoordSpace() CoordSpace {
	return CoordSpace{PhysWidth: 1280, PhysHeight: 720, ImageWidth: 1280, ImageHeight: 720, VirtWidth: 1280, VirtHeight: 720}
}
func CaptureScreen(opts CaptureOptions, prevSpace *CoordSpace) (CaptureResult, error) {
	return CaptureResult{}, errUnsupportedPlatform
}
func MovePhysical(space CoordSpace, px, py int) error { return errUnsupportedPlatform }
func ClickPhysical(space CoordSpace, px, py int, button string, clicks int, modifiers []string) error {
	return errUnsupportedPlatform
}
func DragPhysical(space CoordSpace, x1, y1, x2, y2 int, button string, durationMs int) error {
	return errUnsupportedPlatform
}
func ScrollPhysical(space CoordSpace, px, py int, direction string, amount int) error {
	return errUnsupportedPlatform
}
func TypeText(text string, pressEnter bool) error        { return errUnsupportedPlatform }
func PressKeyCombo(combo string, repeat int) error       { return errUnsupportedPlatform }
func ActiveWindowInfo() *WindowInfo                      { return nil }
func ListWindows() []WindowInfo                          { return nil }
func WindowAction(action, query, handle string) (WindowInfo, error) {
	return WindowInfo{}, errUnsupportedPlatform
}
