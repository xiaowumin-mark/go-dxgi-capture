//go:build !windows

package dxgicap

import "context"

func windows(context.Context) ([]Window, error) {
	return nil, ErrUnsupported
}

func windowByID(context.Context, WindowID) (Window, error) {
	return Window{}, ErrUnsupported
}
