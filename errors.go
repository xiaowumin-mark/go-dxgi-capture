package dxgicap

import (
	"errors"
	"fmt"
)

var (
	ErrBackendUnavailable = errors.New("dxgicap: backend unavailable")
	ErrDisplayNotFound    = errors.New("dxgicap: display not found")
	ErrTimeout            = errors.New("dxgicap: timeout")
	ErrAccessLost         = errors.New("dxgicap: access lost")
	ErrClosed             = errors.New("dxgicap: capturer closed")
	ErrUnsupported        = errors.New("dxgicap: unsupported")
	ErrInvalidRegion      = errors.New("dxgicap: invalid region")
	ErrWindowNotFound     = errors.New("dxgicap: window not found")
	ErrWindowUnavailable  = errors.New("dxgicap: window unavailable")
)

type Error struct {
	Op      string
	Backend Backend
	Err     error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Backend != "" {
		return fmt.Sprintf("dxgicap: %s using %s: %v", e.Op, e.Backend, e.Err)
	}
	return fmt.Sprintf("dxgicap: %s: %v", e.Op, e.Err)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func wrapError(op string, backend Backend, err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	return &Error{Op: op, Backend: backend, Err: err}
}

type HRESULT uint32

func (h HRESULT) Error() string {
	return fmt.Sprintf("HRESULT 0x%08X", uint32(h))
}

func hresultError(hr uintptr) error {
	return HRESULT(uint32(hr))
}
