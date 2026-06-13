package dxgicap

import (
	"context"
	"errors"
	"image"
	"sync"
)

type Backend string

const (
	BackendAuto   Backend = "auto"
	BackendNative Backend = "native"
	BackendCGO    Backend = "cgo"
)

type DisplayID string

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

type Capturer struct {
	mu      sync.Mutex
	backend Backend
	display Display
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
