package dxgicap

import (
	"context"
	"errors"
	"image"
	"sync"
	"time"
)

type Backend string

const (
	BackendAuto   Backend = "auto"
	BackendNative Backend = "native"
	BackendCGO    Backend = "cgo"
)

type Engine string

const (
	EngineAuto Engine = "auto"
	EngineDXGI Engine = "dxgi"
	EngineWGC  Engine = "wgc"
)

type DisplayID string

type WindowID uintptr

type Display struct {
	ID          DisplayID
	Name        string
	AdapterName string
	AdapterLUID uint64

	OutputIndex int
	Bounds      image.Rectangle
	Rotation    Rotation
	Primary     bool
}

type Window struct {
	ID          WindowID
	Title       string
	ClassName   string
	ProcessID   uint32
	ProcessName string

	Bounds     image.Rectangle
	ClientArea image.Rectangle
	Visible    bool
	Minimized  bool
}

type Rotation int

const (
	RotationUnspecified Rotation = iota
	RotationIdentity
	RotationRotate90
	RotationRotate180
	RotationRotate270
)

func Displays(ctx context.Context, opts ...Option) ([]Display, error) {
	options := defaultOptions()
	options.apply(opts...)
	return displaysWithOptions(ctx, options)
}

func Windows(ctx context.Context) ([]Window, error) {
	return windows(ctx)
}

func OpenPrimary(ctx context.Context, opts ...Option) (*Capturer, error) {
	options := defaultOptions()
	options.apply(opts...)
	return openWithOptions(ctx, captureTarget{primary: true, region: options.Region}, options)
}

func OpenDisplay(ctx context.Context, id DisplayID, opts ...Option) (*Capturer, error) {
	options := defaultOptions()
	options.apply(opts...)
	return openWithOptions(ctx, captureTarget{displayID: id, region: options.Region}, options)
}

func OpenRegion(ctx context.Context, id DisplayID, rect image.Rectangle, opts ...Option) (*Capturer, error) {
	options := defaultOptions()
	options.apply(opts...)
	options.Region = cloneRect(rect)
	return openWithOptions(ctx, captureTarget{displayID: id, region: options.Region}, options)
}

func OpenWindow(ctx context.Context, id WindowID, opts ...Option) (*Capturer, error) {
	options := defaultOptions()
	options.apply(opts...)
	if options.Engine == EngineWGC {
		return nil, wrapError("open window", options.Backend, ErrUnsupported)
	}

	window, err := findWindow(ctx, id)
	if err != nil {
		return nil, err
	}
	if window.Minimized {
		return nil, ErrWindowUnavailable
	}

	displays, err := displaysWithOptions(ctx, options)
	if err != nil {
		return nil, err
	}
	display, region, ok := windowDisplayRegion(window, displays)
	if !ok {
		return nil, ErrDisplayNotFound
	}
	options.Region = cloneRect(region)

	c, err := openWithOptions(ctx, captureTarget{
		displayID: display.ID,
		windowID:  id,
		region:    options.Region,
	}, options)
	if err != nil {
		return nil, err
	}
	c.window = window
	return c, nil
}

type Capturer struct {
	mu      sync.Mutex
	backend Backend
	display Display
	window  Window
	target  captureTarget
	options Options
	session captureSession
	closed  bool
}

func (c *Capturer) Display() Display {
	if c == nil {
		return Display{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.display
}

func (c *Capturer) Backend() Backend {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.backend
}

func (c *Capturer) Window() Window {
	if c == nil {
		return Window{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.window
}

func (c *Capturer) Acquire(ctx context.Context) (*Frame, error) {
	if c == nil {
		return nil, ErrClosed
	}

	c.mu.Lock()
	session := c.session
	closed := c.closed
	backend := c.backend
	options := c.options
	c.mu.Unlock()

	if closed || session == nil {
		return nil, ErrClosed
	}

	frame, err := session.acquire(ctx)
	if err != nil {
		if options.AutoRecover && errors.Is(err, ErrAccessLost) {
			return c.recoverAndAcquire(ctx)
		}
		return nil, wrapError("acquire", backend, err)
	}
	return frame, nil
}

func (c *Capturer) Snapshot(ctx context.Context) (*image.RGBA, error) {
	if c == nil {
		return nil, ErrClosed
	}

	c.mu.Lock()
	snapshotTimeout := c.options.SnapshotTimeout
	backend := c.backend
	c.mu.Unlock()

	if snapshotTimeout <= 0 {
		frame, err := c.Acquire(ctx)
		if err != nil {
			return nil, err
		}
		defer frame.Close()
		return frame.ToRGBA(nil), nil
	}

	ownDeadline := false
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, snapshotTimeout)
		defer cancel()
		ownDeadline = true
	}

	for {
		frame, err := c.Acquire(ctx)
		if err == nil {
			defer frame.Close()
			return frame.ToRGBA(nil), nil
		}
		if !errors.Is(err, ErrTimeout) {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			if ownDeadline && errors.Is(err, context.DeadlineExceeded) {
				return nil, wrapError("snapshot", backend, ErrTimeout)
			}
			return nil, err
		}
	}
}

func (c *Capturer) Close() error {
	if c == nil {
		return nil
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	session := c.session
	backend := c.backend
	c.session = nil
	c.mu.Unlock()

	if session == nil {
		return nil
	}
	if err := session.close(); err != nil {
		return wrapError("close", backend, err)
	}
	return nil
}

func (c *Capturer) NewReader(opts ...StreamOption) *FrameReader {
	options := defaultStreamOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	return &FrameReader{
		capturer: c,
		options:  options,
	}
}

func (c *Capturer) recoverAndAcquire(ctx context.Context) (*Frame, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrClosed
	}

	oldSession := c.session
	c.session = nil

	driver, err := selectBackend(c.backend)
	if err != nil {
		c.mu.Unlock()
		return nil, wrapError("recover", c.backend, err)
	}

	if oldSession != nil {
		_ = oldSession.close()
	}

	session, err := driver.open(ctx, c.target, c.options)
	if err != nil {
		c.mu.Unlock()
		return nil, wrapError("recover", c.backend, err)
	}

	c.session = session
	c.display = session.display()
	c.mu.Unlock()

	frame, err := session.acquire(ctx)
	if err != nil {
		return nil, wrapError("acquire", c.backend, err)
	}
	return frame, nil
}

func cloneRect(rect image.Rectangle) *image.Rectangle {
	r := rect
	return &r
}

func findWindow(ctx context.Context, id WindowID) (Window, error) {
	return windowByID(ctx, id)
}

func windowDisplayRegion(window Window, displays []Display) (Display, image.Rectangle, bool) {
	bestArea := 0
	var best Display
	var bestRect image.Rectangle
	for _, display := range displays {
		intersection := window.Bounds.Intersect(display.Bounds)
		if intersection.Empty() {
			continue
		}
		area := intersection.Dx() * intersection.Dy()
		if area <= bestArea {
			continue
		}
		bestArea = area
		best = display
		bestRect = intersection.Sub(display.Bounds.Min)
	}
	return best, bestRect, bestArea > 0
}

type FrameReader struct {
	mu       sync.Mutex
	capturer *Capturer
	options  StreamOptions
	last     *Frame
	sequence uint64
	nextTime time.Time
}

func (r *FrameReader) Next(ctx context.Context) (*Frame, error) {
	if r == nil || r.capturer == nil {
		return nil, ErrClosed
	}

	if err := r.wait(ctx); err != nil {
		return nil, err
	}

	frame, err := r.capturer.Acquire(ctx)
	if err != nil {
		if errors.Is(err, ErrTimeout) && r.options.FramePolicy == FrameConstantRate {
			if repeated := r.repeatLast(); repeated != nil {
				return repeated, nil
			}
			r.bumpAfterTimeout()
		}
		return nil, err
	}
	return r.remember(frame), nil
}

func (r *FrameReader) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last != nil {
		_ = r.last.Close()
		r.last = nil
	}
	return nil
}

func (r *FrameReader) wait(ctx context.Context) error {
	if r.options.MaxFPS <= 0 {
		return nil
	}

	r.mu.Lock()
	next := r.nextTime
	if next.IsZero() {
		r.nextTime = time.Now()
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	timer := time.NewTimer(time.Until(next))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *FrameReader) remember(frame *Frame) *Frame {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.sequence++
	frame.Sequence = r.sequence
	frame.Timestamp = time.Now()
	frame.Duration = r.frameDuration()
	frame.Repeated = false

	if r.last != nil {
		_ = r.last.Close()
	}
	r.last = cloneFrame(frame)
	r.bumpNext()
	return frame
}

func (r *FrameReader) repeatLast() *Frame {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.last == nil {
		return nil
	}
	r.sequence++
	frame := cloneFrame(r.last)
	frame.Sequence = r.sequence
	frame.Timestamp = time.Now()
	frame.Duration = r.frameDuration()
	frame.Repeated = true
	r.bumpNext()
	return frame
}

func (r *FrameReader) bumpAfterTimeout() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bumpNext()
}

func (r *FrameReader) bumpNext() {
	if r.options.MaxFPS <= 0 {
		return
	}
	duration := r.frameDuration()
	now := time.Now()
	if r.nextTime.IsZero() || r.nextTime.Before(now) {
		r.nextTime = now.Add(duration)
		return
	}
	r.nextTime = r.nextTime.Add(duration)
}

func (r *FrameReader) frameDuration() time.Duration {
	if r.options.MaxFPS <= 0 {
		return 0
	}
	return time.Second / time.Duration(r.options.MaxFPS)
}

func cloneFrame(frame *Frame) *Frame {
	if frame == nil {
		return nil
	}
	return &Frame{
		Bounds:     frame.Bounds,
		SourceRect: frame.SourceRect,
		Format:     frame.Format,
		Stride:     frame.Stride,
		Pix:        append([]byte(nil), frame.Pix...),

		AcquiredAt: frame.AcquiredAt,
		Timestamp:  frame.Timestamp,
		Duration:   frame.Duration,
		Sequence:   frame.Sequence,
		Repeated:   frame.Repeated,

		DirtyRects: append([]image.Rectangle(nil), frame.DirtyRects...),
		MoveRects:  append([]MoveRect(nil), frame.MoveRects...),
		Pointer:    frame.Pointer,
	}
}
