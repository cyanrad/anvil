package computer

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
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
