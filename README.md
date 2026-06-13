# go-dxgi-capture

Windows DXGI desktop capture library for Go.

The public API is backend-neutral. The default backend is pure Go and does not require cgo. A cgo backend is available behind a build tag for projects that prefer a C/D3D11 implementation boundary.

## Install

```powershell
go get github.com/xiaowumin-mark/go-dxgi-capture
```

## Usage

```go
package main

import (
	"context"
	"image/png"
	"os"

	dxgicap "github.com/xiaowumin-mark/go-dxgi-capture"
)

func main() {
	ctx := context.Background()

	cap, err := dxgicap.OpenPrimary(ctx,
		dxgicap.WithBackend(dxgicap.BackendAuto),
	)
	if err != nil {
		panic(err)
	}
	defer cap.Close()

	img, err := cap.Snapshot(ctx)
	if err != nil {
		panic(err)
	}

	file, err := os.Create("screenshot.png")
	if err != nil {
		panic(err)
	}
	defer file.Close()

	if err := png.Encode(file, img); err != nil {
		panic(err)
	}
}
```

Run the bundled screenshot example:

```powershell
go run ./examples/screenshot -out screenshot.png
go run -tags dxgicap_cgo ./examples/screenshot -backend cgo -out screenshot.png
```

Run the live Ebiten preview example:

```powershell
go run ./examples/preview
go run -tags dxgicap_cgo ./examples/preview -backend cgo
```

The cgo preview command must include `-tags dxgicap_cgo`; otherwise the cgo backend is not compiled into the example.

Preview controls:

- `Tab`: switch between primary display and window preview
- `Left` / `Right`: select another window
- `M`: toggle cursor marker
- `R`: refresh the window list
- `Esc`: exit

Window preview currently uses DXGI visible-area cropping. It is useful for live preview and API development, but it does not capture occluded or minimized window content. A Windows Graphics Capture backend is the intended next step for true per-window capture.

## Window Capture

Enumerate windows and open a visible-window preview:

```go
windows, err := dxgicap.Windows(ctx)
if err != nil {
	return err
}

cap, err := dxgicap.OpenWindow(ctx, windows[0].ID,
	dxgicap.WithEngine(dxgicap.EngineAuto),
	dxgicap.WithCursor(dxgicap.CursorMetadata),
)
if err != nil {
	return err
}
defer cap.Close()
```

`EngineAuto` currently uses the DXGI visible-area crop path for windows. `EngineWGC` is reserved for the Windows Graphics Capture backend and currently returns `ErrUnsupported`.

## Continuous Frames

Use `FrameReader` when feeding a preview or video encoder:

```go
reader := cap.NewReader(
	dxgicap.WithMaxFPS(60),
	dxgicap.WithFramePolicy(dxgicap.FrameConstantRate),
)
defer reader.Close()

for {
	frame, err := reader.Next(ctx)
	if err != nil {
		return err
	}
	// frame.Pix is BGRA. frame.Repeated marks a duplicated frame.
	frame.Close()
}
```

## Backends

Default pure Go backend:

```powershell
go test ./...
go build ./...
```

cgo backend:

```powershell
go test -tags dxgicap_cgo ./...
go build -tags dxgicap_cgo ./...
```

Select explicitly:

```go
dxgicap.WithBackend(dxgicap.BackendNative)
dxgicap.WithBackend(dxgicap.BackendCGO)
```

`BackendAuto` currently prefers `BackendNative`, then `BackendCGO`.

## Frame Format

DXGI desktop duplication returns BGRA pixels. `Frame.Pix` and `Frame.BGRA()` expose that raw format directly. Desktop pixels are normalized to opaque alpha because the duplication surface's alpha channel is not useful as screenshot transparency. Use `Frame.ToRGBA(nil)` or `Capturer.Snapshot` when standard Go `*image.RGBA` output is more convenient.

Call `Frame.Close()` when using `Acquire`. The current implementation copies pixels into Go-owned memory, but the close contract is part of the API so future zero-copy backends can be added safely.

`Acquire` is the low-level frame-stream API and returns `ErrTimeout` when DXGI does not produce a frame within `WithTimeout`. `Snapshot` is the one-shot convenience API and retries `ErrTimeout` until `WithSnapshotTimeout` elapses. Set `WithSnapshotTimeout(0)` to disable that retry behavior.

`OpenRegion` and `WithRegion` use display-local coordinates. For example, a 100x100 capture at the top-left of the selected display uses `image.Rect(0, 0, 100, 100)`, even when that display has a non-zero virtual desktop origin.

`Frame.DirtyRects`, `Frame.MoveRects`, and `Frame.Pointer` are reported in the returned frame's local coordinate space. When capturing a region, metadata outside that region is clipped or omitted.
