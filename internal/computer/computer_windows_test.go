package computer

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsStructsAndLiveCapture(t *testing.T) {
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
