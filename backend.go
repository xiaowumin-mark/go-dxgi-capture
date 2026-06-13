package dxgicap

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
)

type backendDriver interface {
	name() Backend
	available() bool
	displays(context.Context) ([]Display, error)
	open(context.Context, captureTarget, Options) (captureSession, error)
}

type captureSession interface {
	display() Display
	acquire(context.Context) (*Frame, error)
	close() error
}

type captureTarget struct {
	displayID DisplayID
	windowID  WindowID
	primary   bool
	region    *image.Rectangle
}

var (
	driversMu sync.RWMutex
	drivers   = map[Backend]backendDriver{}
)

func registerBackend(driver backendDriver) {
	if driver == nil {
		panic("dxgicap: nil backend driver")
	}
	if driver.name() == "" || driver.name() == BackendAuto {
		panic("dxgicap: invalid backend driver name")
	}

	driversMu.Lock()
	defer driversMu.Unlock()
	drivers[driver.name()] = driver
}

func AvailableBackends() []Backend {
	driversMu.RLock()
	defer driversMu.RUnlock()

	out := make([]Backend, 0, len(drivers))
	for _, name := range backendPreference() {
		driver, ok := drivers[name]
		if ok && driver.available() {
			out = append(out, name)
		}
	}
	return out
}

func selectBackend(requested Backend) (backendDriver, error) {
	driversMu.RLock()
	defer driversMu.RUnlock()

	if requested == "" {
		requested = BackendAuto
	}

	if requested != BackendAuto {
		driver, ok := drivers[requested]
		if !ok || !driver.available() {
			return nil, fmt.Errorf("%w: %s", ErrBackendUnavailable, requested)
		}
		return driver, nil
	}

	for _, name := range backendPreference() {
		driver, ok := drivers[name]
		if ok && driver.available() {
			return driver, nil
		}
	}

	return nil, ErrBackendUnavailable
}

func backendPreference() []Backend {
	return []Backend{BackendNative, BackendCGO}
}

func displaysWithOptions(ctx context.Context, opts Options) ([]Display, error) {
	driver, err := selectBackend(opts.Backend)
	if err != nil {
		return nil, err
	}

	displays, err := driver.displays(ctx)
	if err != nil {
		return nil, wrapError("displays", driver.name(), err)
	}
	return displays, nil
}

func openWithOptions(ctx context.Context, target captureTarget, opts Options) (*Capturer, error) {
	if err := opts.validateOpen(); err != nil {
		return nil, err
	}

	driver, err := selectBackend(opts.Backend)
	if err != nil {
		return nil, err
	}

	session, err := driver.open(ctx, target, opts)
	if err != nil {
		return nil, wrapError("open", driver.name(), err)
	}
	if session == nil {
		return nil, wrapError("open", driver.name(), errors.New("backend returned nil session"))
	}

	c := &Capturer{
		backend: driver.name(),
		display: session.display(),
		target:  target,
		options: opts,
		session: session,
	}
	return c, nil
}
