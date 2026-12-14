package computer

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

func TestCoordSpaceMappingAndMultiMonitor(t *testing.T) {
	// Secondary monitor to the left of primary: [-1920, 0, 1920x1080], virtual screen [-1920, 0, 4480x1440].
	space := CoordSpace{
		MonitorIndex: 1,
		OriginX:      -1920,
		OriginY:      0,
		PhysWidth:    1920,
		PhysHeight:   1080,
		ImageWidth:   1280,
		ImageHeight:  720,
		VirtLeft:     -1920,
		VirtTop:      0,
		VirtWidth:    4480,
		VirtHeight:   1440,
	}

	px, py := space.ImageToPhysical(0, 0)
	if px != -1920 || py != 0 {
		t.Fatalf("top-left got (%d,%d), want (-1920,0)", px, py)
	}

	px, py = space.ImageToPhysical(640, 360)
	if px != -960 || py != 540 {
		t.Fatalf("center got (%d,%d), want (-960,540)", px, py)
	}

	ix, iy := space.PhysicalToImage(-960, 540)
	if ix != 640 || iy != 360 {
		t.Fatalf("round-trip got (%d,%d), want (640,360)", ix, iy)
	}

	ax, ay := space.PhysicalToAbsolute(-1920, 0)
	if ax != 0 || ay != 0 {
		t.Fatalf("virtual top-left got (%d,%d), want (0,0)", ax, ay)
	}
	ax, ay = space.PhysicalToAbsolute(2559, 1439)
	if ax != 65535 || ay != 65535 {
		t.Fatalf("virtual bottom-right got (%d,%d), want (65535,65535)", ax, ay)
	}
}

func TestParseKeyCombo(t *testing.T) {
	cases := []struct {
		combo   string
		wantVKs []uint16
	}{
		{"enter", []uint16{0x0D}},
		{"ctrl+c", []uint16{0x11, 'C'}},
		{"ctrl+shift+s", []uint16{0x11, 0x10, 'S'}},
		{"alt+tab", []uint16{0x12, 0x09}},
		{"win+r", []uint16{0x5B, 'R'}},
		{"ctrl++", []uint16{0x11, 0xBB}},
		{"f5", []uint16{0x74}},
		{"pageup", []uint16{0x21}},
	}
	for _, tc := range cases {
		specs, err := ParseKeyCombo(tc.combo)
		if err != nil {
			t.Fatalf("ParseKeyCombo(%q) unexpected error: %v", tc.combo, err)
		}
		if len(specs) != len(tc.wantVKs) {
			t.Fatalf("ParseKeyCombo(%q) len=%d, want %d", tc.combo, len(specs), len(tc.wantVKs))
		}
		for i, want := range tc.wantVKs {
			if specs[i].VK != want {
				t.Fatalf("ParseKeyCombo(%q)[%d].VK=0x%X, want 0x%X", tc.combo, i, specs[i].VK, want)
			}
		}
	}

	if _, err := ParseKeyCombo("ctrl+notakey"); err == nil {
		t.Fatal("expected error for unknown key")
	}
}

func TestImageResizeCursorAndGrid(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			src.SetRGBA(x, y, color.RGBA{20, 40, 60, 255})
		}
	}
	dst := resizeRGBA(src, 100, 50)
	if dst.Bounds().Dx() != 100 || dst.Bounds().Dy() != 50 {
		t.Fatalf("unexpected resized bounds: %v", dst.Bounds())
	}
	drawCoordGrid(dst, 25)
	drawCursorMarker(dst, 50, 25)

	tmp := filepath.Join(t.TempDir(), "shot.jpg")
	b64, saved, err := encodeScreenshot(dst, tmp)
	if err != nil {
		t.Fatalf("encodeScreenshot failed: %v", err)
	}
	if b64 == "" || saved != tmp {
		t.Fatalf("expected non-empty b64 and saved path %q, got %q", tmp, saved)
	}
	if _, err := os.Stat(tmp); err != nil {
		t.Fatalf("expected screenshot file to exist: %v", err)
	}
}

func TestManagerLifecycleAndStopAll(t *testing.T) {
	var lastSnap StatusSnapshot
	mgr := NewManager(func(s StatusSnapshot) { lastSnap = s })
	mgr.SetHeadless(true)
	defer mgr.Close()

	var stopped atomic.Bool
	base := t.TempDir()
	dir := mgr.BeginRun(base, "run-1", "chat-1", "test", func() {
		stopped.Store(true)
	})
	if !mgr.IsRunActive("run-1") || !mgr.AnyActive() || !lastSnap.Active {
		t.Fatal("expected run-1 to be active")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("expected run dir %q to exist: %v", dir, err)
	}

	mgr.StopAll()
	if !stopped.Load() {
		t.Fatal("expected StopAll to invoke onStop callback")
	}

	mgr.EndRun("run-1")
	if mgr.IsRunActive("run-1") || mgr.AnyActive() || lastSnap.Active {
		t.Fatal("expected run-1 to be inactive after EndRun")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected run dir %q to be cleaned up", dir)
	}
}

func TestWindowsStructsAndLiveCapture(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	if got := unsafe.Sizeof(mouseInputEvent{}); got != 40 {
		t.Fatalf("mouseInputEvent size = %d, want 40", got)
	}
	if got := unsafe.Sizeof(keybdInputEvent{}); got != 40 {
		t.Fatalf("keybdInputEvent size = %d, want 40", got)
	}

	monitors := ListMonitors()
	if len(monitors) == 0 {
		t.Fatal("expected at least one monitor")
	}
	if !monitors[0].Primary {
		t.Fatalf("expected monitor 0 to be primary, got %+v", monitors[0])
	}

	mgr := NewManager(nil)
	mgr.SetHeadless(true)
	defer mgr.Close()
	mgr.BeginRun(t.TempDir(), "cap-1", "chat-1", "test", nil)
	defer mgr.EndRun("cap-1")

	res, err := mgr.Screenshot(context.Background(), "cap-1", CaptureOptions{Monitor: 0, Grid: true})
	if err != nil {
		t.Fatalf("Screenshot failed: %v", err)
	}
	if res.ImageBase64 == "" || res.ImageWidth <= 0 || res.ImageHeight <= 0 {
		t.Fatalf("invalid screenshot result: %+v", res)
	}
	if _, err := os.Stat(res.ImagePath); err != nil {
		t.Fatalf("expected screenshot file on disk: %v", err)
	}
	if wins := ListWindows(); len(wins) == 0 {
		t.Log("warning: ListWindows returned 0 visible windows in this session")
	}

	// Verify real Win32 overlay creation, WDA_EXCLUDEFROMCAPTURE, ripple, and clean hide/close.
	ov := newOverlay(nil)
	ov.Show("Clicking (640, 360)")
	time.Sleep(80 * time.Millisecond)
	if !ov.IsExcludedFromCapture() {
		t.Log("WDA_EXCLUDEFROMCAPTURE not reported active on this OS build")
	}
	ov.PulseAt(400, 300)
	time.Sleep(40 * time.Millisecond)

	if outDir := os.Getenv("STEEL_VISUAL_OUT"); outDir != "" {
		_ = os.MkdirAll(outDir, 0o755)
		savePillPreview(t, ov, filepath.Join(outDir, "pill-preview.png"))
		if raw, err := os.ReadFile(res.ImagePath); err == nil {
			_ = os.WriteFile(filepath.Join(outDir, "grid-preview.jpg"), raw, 0o644)
		}
	}

	ov.Hide()
	time.Sleep(30 * time.Millisecond)
	ov.Close()
}

func savePillPreview(t *testing.T, ov *Overlay, outPath string) {
	t.Helper()
	idle := ov.renderPillBGRA("Clicking (640, 360)", false, 0.5)
	hover := ov.renderPillBGRA("Typing \"hello world\"...", true, 1.2)

	canvasW := pillWidth + 48
	canvasH := pillHeight*2 + 64
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	// Top half light gray backdrop, bottom half dark backdrop so we can inspect edges against both!
	for y := 0; y < canvasH; y++ {
		bg := color.RGBA{235, 238, 242, 255}
		if y >= canvasH/2 {
			bg = color.RGBA{24, 24, 27, 255}
		}
		for x := 0; x < canvasW; x++ {
			canvas.SetRGBA(x, y, bg)
		}
	}
	compositePremulBGRA(canvas, idle, 24, 16, pillWidth, pillHeight)
	compositePremulBGRA(canvas, hover, 24, canvasH/2+16, pillWidth, pillHeight)

	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create pill preview: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, canvas); err != nil {
		t.Fatalf("encode pill preview: %v", err)
	}
}

func compositePremulBGRA(dst *image.RGBA, src []byte, ox, oy, w, h int) {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := (y*w + x) * 4
			sb := float64(src[si])
			sg := float64(src[si+1])
			sr := float64(src[si+2])
			sa := float64(src[si+3]) / 255.0
			inv := 1.0 - sa
			di := dst.PixOffset(ox+x, oy+y)
			dst.Pix[di] = uint8(clampInt(int(sr+float64(dst.Pix[di])*inv+0.5), 0, 255))
			dst.Pix[di+1] = uint8(clampInt(int(sg+float64(dst.Pix[di+1])*inv+0.5), 0, 255))
			dst.Pix[di+2] = uint8(clampInt(int(sb+float64(dst.Pix[di+2])*inv+0.5), 0, 255))
			dst.Pix[di+3] = 255
		}
	}
}
