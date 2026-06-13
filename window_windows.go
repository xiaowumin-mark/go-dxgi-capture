//go:build windows

package dxgicap

import (
	"context"
	"image"
	"path/filepath"
	"syscall"
	"unsafe"
)

const processQueryLimitedInformation = 0x1000
const maxProcessPath = 32768

var (
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")

	procEnumWindows               = user32DLL.NewProc("EnumWindows")
	procGetWindowTextW            = user32DLL.NewProc("GetWindowTextW")
	procGetWindowTextLengthW      = user32DLL.NewProc("GetWindowTextLengthW")
	procGetClassNameW             = user32DLL.NewProc("GetClassNameW")
	procGetWindowThreadProcessID  = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetWindowRect             = user32DLL.NewProc("GetWindowRect")
	procGetClientRect             = user32DLL.NewProc("GetClientRect")
	procClientToScreen            = user32DLL.NewProc("ClientToScreen")
	procIsWindowVisible           = user32DLL.NewProc("IsWindowVisible")
	procIsIconic                  = user32DLL.NewProc("IsIconic")
	procOpenProcess               = kernel32DLL.NewProc("OpenProcess")
	procQueryFullProcessImageName = kernel32DLL.NewProc("QueryFullProcessImageNameW")
	procCloseHandle               = kernel32DLL.NewProc("CloseHandle")
)

func windows(ctx context.Context) ([]Window, error) {
	var out []Window
	var enumErr error

	callback := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		if err := ctx.Err(); err != nil {
			enumErr = err
			return 0
		}

		window := windowFromHWND(hwnd)
		if window.ID == 0 || window.Bounds.Empty() {
			return 1
		}
		if !window.Visible || window.Title == "" {
			return 1
		}

		out = append(out, window)
		return 1
	})

	ret, _, err := syscall.SyscallN(procEnumWindows.Addr(), callback, 0)
	if ret == 0 && enumErr != nil {
		return nil, enumErr
	}
	if ret == 0 && err != syscall.Errno(0) {
		return nil, err
	}
	return out, nil
}

func windowByID(ctx context.Context, id WindowID) (Window, error) {
	if err := ctx.Err(); err != nil {
		return Window{}, err
	}
	if id == 0 {
		return Window{}, ErrWindowNotFound
	}
	window := windowFromHWND(uintptr(id))
	if window.ID == 0 || window.Bounds.Empty() {
		return Window{}, ErrWindowNotFound
	}
	return window, nil
}

func windowFromHWND(hwnd uintptr) Window {
	var pid uint32
	syscall.SyscallN(
		procGetWindowThreadProcessID.Addr(),
		hwnd,
		uintptr(unsafe.Pointer(&pid)),
	)

	bounds := windowRect(hwnd)
	client := clientRect(hwnd)
	return Window{
		ID:          WindowID(hwnd),
		Title:       windowText(hwnd),
		ClassName:   windowClassName(hwnd),
		ProcessID:   pid,
		ProcessName: processName(pid),
		Bounds:      bounds,
		ClientArea:  client,
		Visible:     isWindowVisible(hwnd),
		Minimized:   isWindowMinimized(hwnd),
	}
}

func windowText(hwnd uintptr) string {
	length, _, _ := syscall.SyscallN(procGetWindowTextLengthW.Addr(), hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, int(length)+1)
	syscall.SyscallN(
		procGetWindowTextW.Addr(),
		hwnd,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	return syscall.UTF16ToString(buf)
}

func windowClassName(hwnd uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := syscall.SyscallN(
		procGetClassNameW.Addr(),
		hwnd,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func windowRect(hwnd uintptr) image.Rectangle {
	var rect winRect
	ret, _, _ := syscall.SyscallN(
		procGetWindowRect.Addr(),
		hwnd,
		uintptr(unsafe.Pointer(&rect)),
	)
	if ret == 0 {
		return image.Rectangle{}
	}
	return imageRectFromWinRect(rect)
}

func clientRect(hwnd uintptr) image.Rectangle {
	var rect winRect
	ret, _, _ := syscall.SyscallN(
		procGetClientRect.Addr(),
		hwnd,
		uintptr(unsafe.Pointer(&rect)),
	)
	if ret == 0 {
		return image.Rectangle{}
	}
	topLeft := winPoint{X: rect.Left, Y: rect.Top}
	bottomRight := winPoint{X: rect.Right, Y: rect.Bottom}
	syscall.SyscallN(procClientToScreen.Addr(), hwnd, uintptr(unsafe.Pointer(&topLeft)))
	syscall.SyscallN(procClientToScreen.Addr(), hwnd, uintptr(unsafe.Pointer(&bottomRight)))
	return image.Rect(
		int(topLeft.X),
		int(topLeft.Y),
		int(bottomRight.X),
		int(bottomRight.Y),
	)
}

func isWindowVisible(hwnd uintptr) bool {
	ret, _, _ := syscall.SyscallN(procIsWindowVisible.Addr(), hwnd)
	return ret != 0
}

func isWindowMinimized(hwnd uintptr) bool {
	ret, _, _ := syscall.SyscallN(procIsIconic.Addr(), hwnd)
	return ret != 0
}

func processName(pid uint32) string {
	if pid == 0 {
		return ""
	}
	handle, _, _ := syscall.SyscallN(
		procOpenProcess.Addr(),
		uintptr(processQueryLimitedInformation),
		0,
		uintptr(pid),
	)
	if handle == 0 {
		return ""
	}
	defer syscall.SyscallN(procCloseHandle.Addr(), handle)

	buf := make([]uint16, maxProcessPath)
	size := uint32(len(buf))
	ret, _, _ := syscall.SyscallN(
		procQueryFullProcessImageName.Addr(),
		handle,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if ret == 0 || size == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:size]))
}
