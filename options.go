package dxgicap

import (
	"fmt"
	"image"
	"time"
)

type Option func(*Options)

type Options struct {
	Engine          Engine
	Backend         Backend
	Cursor          CursorMode
	Timeout         time.Duration
	SnapshotTimeout time.Duration
	Region          *image.Rectangle
	AutoRecover     bool
}

type CursorMode int

const (
	CursorNone CursorMode = iota
	CursorMetadata
	CursorComposited
)

type StreamOption func(*StreamOptions)

type StreamOptions struct {
	MaxFPS      int
	FramePolicy FramePolicy
}

type FramePolicy int

const (
	FrameEventDriven FramePolicy = iota
	FrameConstantRate
)

func defaultOptions() Options {
	return Options{
		Engine:          EngineAuto,
		Backend:         BackendAuto,
		Cursor:          CursorMetadata,
		Timeout:         100 * time.Millisecond,
		SnapshotTimeout: 2 * time.Second,
	}
}

func (o *Options) apply(opts ...Option) {
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}
}

func (o Options) validateOpen() error {
	switch o.Engine {
	case EngineAuto, EngineDXGI:
	case EngineWGC:
		return fmt.Errorf("%w: Windows Graphics Capture engine is not implemented", ErrUnsupported)
	default:
		return fmt.Errorf("%w: engine %q", ErrUnsupported, o.Engine)
	}

	switch o.Cursor {
	case CursorNone, CursorMetadata:
		return nil
	case CursorComposited:
		return fmt.Errorf("%w: cursor compositing is not implemented", ErrUnsupported)
	default:
		return fmt.Errorf("%w: cursor mode %d", ErrUnsupported, o.Cursor)
	}
}

func WithEngine(engine Engine) Option {
	return func(o *Options) {
		o.Engine = engine
	}
}

func WithBackend(backend Backend) Option {
	return func(o *Options) {
		o.Backend = backend
	}
}

func WithCursor(mode CursorMode) Option {
	return func(o *Options) {
		o.Cursor = mode
	}
}

func WithTimeout(timeout time.Duration) Option {
	return func(o *Options) {
		o.Timeout = timeout
	}
}

func WithSnapshotTimeout(timeout time.Duration) Option {
	return func(o *Options) {
		o.SnapshotTimeout = timeout
	}
}

func WithRegion(rect image.Rectangle) Option {
	return func(o *Options) {
		o.Region = cloneRect(rect)
	}
}

func WithAutoRecover(enabled bool) Option {
	return func(o *Options) {
		o.AutoRecover = enabled
	}
}

func defaultStreamOptions() StreamOptions {
	return StreamOptions{
		MaxFPS:      60,
		FramePolicy: FrameEventDriven,
	}
}

func WithMaxFPS(maxFPS int) StreamOption {
	return func(o *StreamOptions) {
		o.MaxFPS = maxFPS
	}
}

func WithFramePolicy(policy FramePolicy) StreamOption {
	return func(o *StreamOptions) {
		o.FramePolicy = policy
	}
}
