package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"log"
	"strings"
	"sync"
	"time"

	dxgicap "github.com/xiaowumin-mark/go-dxgi-capture"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const appTitle = "DXGI Capture Preview"

type targetMode int

const (
	modeScreen targetMode = iota
	modeWindow
)

type captureFrame struct {
	img     *image.RGBA
	texture *ebiten.Image
	pointer dxgicap.PointerInfo
	name    string
	backend dxgicap.Backend
	err     error
}

type captureRequest struct {
	mode       targetMode
	showCursor bool
	backend    dxgicap.Backend
	window     dxgicap.Window
	hasWindow  bool
}

type app struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	pending *captureFrame
	current *captureFrame

	mode        targetMode
	showCursor  bool
	windowIndex int
	windows     []dxgicap.Window

	captureCancel context.CancelFunc
	status        string
	backend       dxgicap.Backend
	texture       *ebiten.Image
	textureSize   image.Point
}

func main() {
	backend := flag.String("backend", string(dxgicap.BackendAuto), "capture backend: auto, native, or cgo")
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := &app{
		ctx:        ctx,
		cancel:     cancel,
		mode:       modeScreen,
		showCursor: true,
		backend:    dxgicap.Backend(*backend),
	}
	app.refreshWindows()
	app.restartCapture()

	ebiten.SetWindowTitle(appTitle)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetWindowSize(1280, 720)

	if err := ebiten.RunGame(app); err != nil && !errors.Is(err, ebiten.Termination) {
		log.Fatal(err)
	}
}

func (a *app) Update() error {
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		a.stopCapture()
		a.cancel()
		return ebiten.Termination
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		if a.mode == modeScreen {
			a.mode = modeWindow
		} else {
			a.mode = modeScreen
		}
		a.restartCapture()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyM) {
		a.showCursor = !a.showCursor
		a.restartCapture()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyR) {
		a.refreshWindows()
		a.restartCapture()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyArrowRight) {
		a.selectWindow(1)
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyArrowLeft) {
		a.selectWindow(-1)
	}

	a.mu.Lock()
	if a.pending != nil {
		if a.pending.img != nil {
			a.updateTexture(a.pending)
			a.current = a.pending
		} else if a.current == nil {
			a.current = a.pending
		}
		a.pending = nil
	}
	current := a.current
	status := a.status
	a.mu.Unlock()

	title := appTitle
	title += " [" + string(a.activeBackend(current)) + "]"
	if current != nil && current.name != "" {
		title += " - " + current.name
	}
	if status != "" {
		title += " - " + status
	}
	if !a.showCursor {
		title += " - cursor off"
	}
	ebiten.SetWindowTitle(title)
	return nil
}

func (a *app) Draw(screen *ebiten.Image) {
	screen.Fill(color.RGBA{R: 14, G: 17, B: 22, A: 255})

	a.mu.Lock()
	current := a.current
	a.mu.Unlock()
	if current == nil || current.texture == nil {
		drawStatus(screen, a.statusText(current, "waiting for first frame"))
		return
	}

	sw, sh := screen.Bounds().Dx(), screen.Bounds().Dy()
	iw, ih := current.texture.Bounds().Dx(), current.texture.Bounds().Dy()
	if iw <= 0 || ih <= 0 {
		return
	}

	scale := min(float64(sw)/float64(iw), float64(sh)/float64(ih))
	w := float64(iw) * scale
	h := float64(ih) * scale
	x := (float64(sw) - w) / 2
	y := (float64(sh) - h) / 2

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(x, y)
	screen.DrawImage(current.texture, op)

	if a.showCursor && current.pointer.Visible {
		px := x + float64(current.pointer.Position.X)*scale
		py := y + float64(current.pointer.Position.Y)*scale
		drawCursorMarker(screen, px, py)
	}

	status := a.statusText(current, "")
	if status != "" {
		drawStatus(screen, status)
	}
}

func (a *app) Layout(outsideWidth, outsideHeight int) (int, int) {
	if outsideWidth <= 0 || outsideHeight <= 0 {
		return 1280, 720
	}
	return outsideWidth, outsideHeight
}

func (a *app) refreshWindows() {
	windows, err := dxgicap.Windows(a.ctx)
	if err != nil {
		a.setStatus(err.Error())
		return
	}

	filtered := windows[:0]
	for _, window := range windows {
		if strings.Contains(window.Title, appTitle) {
			continue
		}
		filtered = append(filtered, window)
	}
	a.windows = filtered
	if a.windowIndex >= len(a.windows) {
		a.windowIndex = max(0, len(a.windows)-1)
	}
}

func (a *app) selectWindow(delta int) {
	if len(a.windows) == 0 {
		a.refreshWindows()
	}
	if len(a.windows) == 0 {
		a.setStatus("no windows")
		return
	}
	a.windowIndex = (a.windowIndex + delta + len(a.windows)) % len(a.windows)
	a.mode = modeWindow
	a.restartCapture()
}

func (a *app) restartCapture() {
	a.stopCapture()

	request := a.captureRequest()
	ctx, cancel := context.WithCancel(a.ctx)
	a.captureCancel = cancel
	go a.captureLoop(ctx, request)
}

func (a *app) stopCapture() {
	if a.captureCancel != nil {
		a.captureCancel()
		a.captureCancel = nil
	}
}

func (a *app) captureRequest() captureRequest {
	request := captureRequest{
		mode:       a.mode,
		showCursor: a.showCursor,
		backend:    a.backend,
	}
	if request.mode == modeWindow {
		if len(a.windows) == 0 {
			a.refreshWindows()
		}
		if len(a.windows) > 0 {
			if a.windowIndex >= len(a.windows) {
				a.windowIndex = 0
			}
			request.window = a.windows[a.windowIndex]
			request.hasWindow = true
		}
	}
	return request
}

func (a *app) captureLoop(ctx context.Context, request captureRequest) {
	capturer, name, err := a.openCapturer(ctx, request)
	if err != nil {
		a.publish(&captureFrame{name: name, backend: request.backend, err: err})
		a.setStatus(err.Error())
		return
	}
	defer capturer.Close()
	backend := capturer.Backend()

	if img, err := capturer.Snapshot(ctx); err == nil {
		a.publish(&captureFrame{img: img, name: name, backend: backend})
		a.setStatus("")
	} else if !errors.Is(err, dxgicap.ErrTimeout) && ctx.Err() == nil {
		a.publish(&captureFrame{name: name, backend: backend, err: err})
		a.setStatus(err.Error())
	}

	reader := capturer.NewReader(
		dxgicap.WithMaxFPS(30),
		dxgicap.WithFramePolicy(dxgicap.FrameConstantRate),
	)
	defer reader.Close()

	for {
		frame, err := reader.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, dxgicap.ErrTimeout) {
				continue
			}
			a.setStatus(err.Error())
			time.Sleep(250 * time.Millisecond)
			continue
		}

		img := frame.ToRGBA(nil)
		pointer := frame.Pointer
		frame.Close()
		a.publish(&captureFrame{img: img, pointer: pointer, name: name, backend: backend})
		a.setStatus("")
	}
}

func (a *app) openCapturer(ctx context.Context, request captureRequest) (*dxgicap.Capturer, string, error) {
	cursor := dxgicap.CursorNone
	if request.showCursor {
		cursor = dxgicap.CursorMetadata
	}
	options := []dxgicap.Option{
		dxgicap.WithCursor(cursor),
		dxgicap.WithTimeout(100 * time.Millisecond),
		dxgicap.WithSnapshotTimeout(2 * time.Second),
		dxgicap.WithAutoRecover(true),
		dxgicap.WithBackend(request.backend),
	}

	if request.mode == modeScreen {
		capturer, err := dxgicap.OpenPrimary(ctx, options...)
		return capturer, "Primary display", err
	}

	if !request.hasWindow {
		return nil, "Window", dxgicap.ErrWindowNotFound
	}
	window := request.window
	capturer, err := dxgicap.OpenWindow(ctx, window.ID, options...)
	name := window.Title
	if window.ProcessName != "" {
		name = fmt.Sprintf("%s (%s)", window.Title, window.ProcessName)
	}
	return capturer, name, err
}

func (a *app) publish(frame *captureFrame) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pending = frame
}

func (a *app) setStatus(status string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status = status
}

func (a *app) updateTexture(frame *captureFrame) {
	bounds := frame.img.Bounds()
	size := image.Point{X: bounds.Dx(), Y: bounds.Dy()}
	if a.texture == nil || a.textureSize != size {
		a.texture = ebiten.NewImage(size.X, size.Y)
		a.textureSize = size
	}
	a.texture.WritePixels(rgbaPixels(frame.img))
	frame.texture = a.texture
}

func (a *app) activeBackend(frame *captureFrame) dxgicap.Backend {
	if frame != nil && frame.backend != "" {
		return frame.backend
	}
	return a.backend
}

func (a *app) statusText(frame *captureFrame, fallback string) string {
	if frame != nil && frame.err != nil {
		if errors.Is(frame.err, dxgicap.ErrBackendUnavailable) && a.backend == dxgicap.BackendCGO {
			return "cgo backend unavailable. Build with -tags dxgicap_cgo."
		}
		return frame.err.Error()
	}

	a.mu.Lock()
	status := a.status
	a.mu.Unlock()
	if status != "" {
		return status
	}
	return fallback
}

func rgbaPixels(img *image.RGBA) []byte {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	rowBytes := width * 4
	if img.Stride == rowBytes && len(img.Pix) == rowBytes*height {
		return img.Pix
	}

	pixels := make([]byte, rowBytes*height)
	for y := 0; y < height; y++ {
		src := img.Pix[(y+bounds.Min.Y-img.Rect.Min.Y)*img.Stride+
			(bounds.Min.X-img.Rect.Min.X)*4:]
		copy(pixels[y*rowBytes:(y+1)*rowBytes], src[:rowBytes])
	}
	return pixels
}

func drawStatus(dst *ebiten.Image, text string) {
	if text == "" {
		return
	}
	const padding = 10
	lines := strings.Count(text, "\n") + 1
	width := float64(max(320, min(760, len(text)*7+padding*2)))
	height := float64(lines*16 + padding*2)
	ebitenutil.DrawRect(dst, 12, 12, width, height, color.RGBA{R: 0, G: 0, B: 0, A: 190})
	ebitenutil.DebugPrintAt(dst, text, 12+padding, 12+padding)
}

func drawCursorMarker(dst *ebiten.Image, x, y float64) {
	const size = 10
	ebitenutil.DrawLine(dst, x-size, y, x+size, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	ebitenutil.DrawLine(dst, x, y-size, x, y+size, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	ebitenutil.DrawLine(dst, x-size, y-1, x+size, y-1, color.RGBA{A: 255})
	ebitenutil.DrawLine(dst, x-1, y-size, x-1, y+size, color.RGBA{A: 255})
}
