//go:build windows

package dxgicap

import (
	"context"
	"fmt"
	"image"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

func init() {
	registerBackend(nativeDriver{})
}

type nativeDriver struct{}

func (nativeDriver) name() Backend {
	return BackendNative
}

func (nativeDriver) available() bool {
	return procCreateDXGIFactory1.Find() == nil && procD3D11CreateDevice.Find() == nil
}

func (nativeDriver) displays(ctx context.Context) ([]Display, error) {
	var displays []Display
	err := enumNativeDisplays(ctx, func(info nativeDisplayInfo) (bool, error) {
		displays = append(displays, info.display)
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return displays, nil
}

func (nativeDriver) open(ctx context.Context, target captureTarget, opts Options) (captureSession, error) {
	var selected *nativeDisplayInfo
	err := enumNativeDisplays(ctx, func(info nativeDisplayInfo) (bool, error) {
		if targetMatchesDisplay(target, info.display) {
			copy := info
			selected = &copy
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if selected == nil {
		return nil, ErrDisplayNotFound
	}

	session, err := openNativeSession(*selected, target, opts)
	if err != nil {
		return nil, err
	}
	return session, nil
}

type nativeDisplayInfo struct {
	display      Display
	adapterIndex uint32
	outputIndex  uint32
}

func enumNativeDisplays(ctx context.Context, visit func(nativeDisplayInfo) (stop bool, err error)) error {
	factory, err := createDXGIFactory1()
	if err != nil {
		return err
	}
	defer releaseCOM(unsafe.Pointer(factory))

	for adapterIndex := uint32(0); ; adapterIndex++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		var adapter *idxgiAdapter1
		hr, _, _ := syscall.SyscallN(
			factory.lpVtbl.EnumAdapters1,
			uintptr(unsafe.Pointer(factory)),
			uintptr(adapterIndex),
			uintptr(unsafe.Pointer(&adapter)),
		)
		if uint32(hr) == dxgiErrorNotFound {
			break
		}
		if failed(hr) {
			return hresultError(hr)
		}

		stop, err := enumNativeAdapterOutputs(ctx, adapter, adapterIndex, visit)
		releaseCOM(unsafe.Pointer(adapter))
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}

	return nil
}

func enumNativeAdapterOutputs(ctx context.Context, adapter *idxgiAdapter1, adapterIndex uint32, visit func(nativeDisplayInfo) (bool, error)) (bool, error) {
	var adapterDesc dxgiAdapterDesc1
	hr, _, _ := syscall.SyscallN(
		adapter.lpVtbl.GetDesc1,
		uintptr(unsafe.Pointer(adapter)),
		uintptr(unsafe.Pointer(&adapterDesc)),
	)
	if failed(hr) {
		return false, hresultError(hr)
	}

	adapterName := syscall.UTF16ToString(adapterDesc.Description[:])
	adapterLUID := adapterDesc.AdapterLuid.uint64()

	for outputIndex := uint32(0); ; outputIndex++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}

		var output *idxgiOutput
		hr, _, _ := syscall.SyscallN(
			adapter.lpVtbl.EnumOutputs,
			uintptr(unsafe.Pointer(adapter)),
			uintptr(outputIndex),
			uintptr(unsafe.Pointer(&output)),
		)
		if uint32(hr) == dxgiErrorNotFound {
			break
		}
		if failed(hr) {
			return false, hresultError(hr)
		}

		display, err := displayFromOutput(adapterName, adapterLUID, int(outputIndex), output)
		releaseCOM(unsafe.Pointer(output))
		if err != nil {
			return false, err
		}

		stop, err := visit(nativeDisplayInfo{
			display:      display,
			adapterIndex: adapterIndex,
			outputIndex:  outputIndex,
		})
		if stop || err != nil {
			return stop, err
		}
	}

	return false, nil
}

func displayFromOutput(adapterName string, adapterLUID uint64, outputIndex int, output *idxgiOutput) (Display, error) {
	var desc dxgiOutputDesc
	hr, _, _ := syscall.SyscallN(
		output.lpVtbl.GetDesc,
		uintptr(unsafe.Pointer(output)),
		uintptr(unsafe.Pointer(&desc)),
	)
	if failed(hr) {
		return Display{}, hresultError(hr)
	}

	bounds := image.Rect(
		int(desc.DesktopCoordinates.Left),
		int(desc.DesktopCoordinates.Top),
		int(desc.DesktopCoordinates.Right),
		int(desc.DesktopCoordinates.Bottom),
	)
	name := syscall.UTF16ToString(desc.DeviceName[:])

	return Display{
		ID:          DisplayID(fmt.Sprintf("%016x:%d", adapterLUID, outputIndex)),
		Name:        name,
		AdapterName: adapterName,
		AdapterLUID: adapterLUID,
		OutputIndex: outputIndex,
		Bounds:      bounds,
		Rotation:    Rotation(desc.Rotation),
		Primary:     bounds.Min.X <= 0 && bounds.Max.X > 0 && bounds.Min.Y <= 0 && bounds.Max.Y > 0,
	}, nil
}

func targetMatchesDisplay(target captureTarget, display Display) bool {
	if target.primary {
		return display.Primary
	}
	return target.displayID != "" && display.ID == target.displayID
}

func openNativeSession(info nativeDisplayInfo, target captureTarget, opts Options) (*nativeSession, error) {
	factory, err := createDXGIFactory1()
	if err != nil {
		return nil, err
	}
	defer releaseCOM(unsafe.Pointer(factory))

	var adapter *idxgiAdapter1
	hr, _, _ := syscall.SyscallN(
		factory.lpVtbl.EnumAdapters1,
		uintptr(unsafe.Pointer(factory)),
		uintptr(info.adapterIndex),
		uintptr(unsafe.Pointer(&adapter)),
	)
	if failed(hr) {
		return nil, normalizeHRESULT(hr)
	}
	defer releaseCOM(unsafe.Pointer(adapter))

	var output *idxgiOutput
	hr, _, _ = syscall.SyscallN(
		adapter.lpVtbl.EnumOutputs,
		uintptr(unsafe.Pointer(adapter)),
		uintptr(info.outputIndex),
		uintptr(unsafe.Pointer(&output)),
	)
	if failed(hr) {
		return nil, normalizeHRESULT(hr)
	}
	defer releaseCOM(unsafe.Pointer(output))

	var output1Ptr unsafe.Pointer
	hr = queryInterface(unsafe.Pointer(output), &iidIDXGIOutput1, &output1Ptr)
	if failed(hr) {
		return nil, normalizeHRESULT(hr)
	}
	output1 := (*idxgiOutput1)(output1Ptr)
	defer releaseCOM(unsafe.Pointer(output1))

	device, context, err := createD3D11Device(adapter)
	if err != nil {
		return nil, err
	}
	session := &nativeSession{
		displayValue: info.display,
		opts:         opts,
		device:       device,
		context:      context,
	}

	var duplication *idxgiOutputDuplication
	hr, _, _ = syscall.SyscallN(
		output1.lpVtbl.DuplicateOutput,
		uintptr(unsafe.Pointer(output1)),
		uintptr(unsafe.Pointer(device)),
		uintptr(unsafe.Pointer(&duplication)),
	)
	if failed(hr) {
		session.close()
		return nil, normalizeHRESULT(hr)
	}
	session.duplication = duplication

	displaySize := image.Rect(0, 0, info.display.Bounds.Dx(), info.display.Bounds.Dy())
	region, err := normalizeRegion(target.region, displaySize)
	if err != nil {
		session.close()
		return nil, err
	}
	session.region = region

	return session, nil
}

type nativeSession struct {
	mu           sync.Mutex
	displayValue Display
	opts         Options
	device       *id3d11Device
	context      *id3d11DeviceContext
	duplication  *idxgiOutputDuplication
	staging      *id3d11Texture2D
	stagingDesc  d3d11Texture2DDesc
	region       image.Rectangle
	closed       bool
}

func (s *nativeSession) display() Display {
	return s.displayValue
}

func (s *nativeSession) acquire(ctx context.Context) (*Frame, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, ErrClosed
	}

	timeout, err := acquireTimeout(ctx, s.opts.Timeout)
	if err != nil {
		return nil, err
	}

	var info dxgiOutduplFrameInfo
	var resource *idxgiResource
	hr, _, _ := syscall.SyscallN(
		s.duplication.lpVtbl.AcquireNextFrame,
		uintptr(unsafe.Pointer(s.duplication)),
		uintptr(timeout),
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&resource)),
	)
	if failed(hr) {
		return nil, normalizeHRESULT(hr)
	}
	if info.LastPresentTime == 0 {
		if resource != nil {
			releaseCOM(unsafe.Pointer(resource))
		}
		syscall.SyscallN(
			s.duplication.lpVtbl.ReleaseFrame,
			uintptr(unsafe.Pointer(s.duplication)),
		)
		return nil, ErrTimeout
	}
	defer syscall.SyscallN(
		s.duplication.lpVtbl.ReleaseFrame,
		uintptr(unsafe.Pointer(s.duplication)),
	)
	if resource == nil {
		return nil, fmt.Errorf("%w: DXGI returned nil frame resource", ErrUnsupported)
	}
	defer releaseCOM(unsafe.Pointer(resource))

	dirtyRects, moveRects, err := s.readFrameMetadata(info)
	if err != nil {
		return nil, err
	}

	var texturePtr unsafe.Pointer
	hr = queryInterface(unsafe.Pointer(resource), &iidID3D11Texture2D, &texturePtr)
	if failed(hr) {
		return nil, normalizeHRESULT(hr)
	}
	texture := (*id3d11Texture2D)(texturePtr)
	defer releaseCOM(unsafe.Pointer(texture))

	var desc d3d11Texture2DDesc
	syscall.SyscallN(
		texture.lpVtbl.GetDesc,
		uintptr(unsafe.Pointer(texture)),
		uintptr(unsafe.Pointer(&desc)),
	)
	if desc.Format != dxgiFormatB8G8R8A8UNorm {
		return nil, fmt.Errorf("%w: DXGI format %d", ErrUnsupported, desc.Format)
	}

	if err := s.ensureStagingTexture(desc); err != nil {
		return nil, err
	}

	syscall.SyscallN(
		s.context.lpVtbl.CopyResource,
		uintptr(unsafe.Pointer(s.context)),
		uintptr(unsafe.Pointer(s.staging)),
		uintptr(unsafe.Pointer(texture)),
	)

	var mapped d3d11MappedSubresource
	hr, _, _ = syscall.SyscallN(
		s.context.lpVtbl.Map,
		uintptr(unsafe.Pointer(s.context)),
		uintptr(unsafe.Pointer(s.staging)),
		0,
		uintptr(d3d11MapRead),
		0,
		uintptr(unsafe.Pointer(&mapped)),
	)
	if failed(hr) {
		return nil, normalizeHRESULT(hr)
	}
	defer syscall.SyscallN(
		s.context.lpVtbl.Unmap,
		uintptr(unsafe.Pointer(s.context)),
		uintptr(unsafe.Pointer(s.staging)),
		0,
	)

	frame, err := copyMappedFrame(mapped, s.region, info, s.opts.Cursor)
	if err != nil {
		return nil, err
	}
	frame.DirtyRects = dirtyRects
	frame.MoveRects = moveRects
	return frame, nil
}

func (s *nativeSession) readFrameMetadata(info dxgiOutduplFrameInfo) ([]image.Rectangle, []MoveRect, error) {
	if info.TotalMetadataBufferSize == 0 {
		return nil, nil, nil
	}

	total := info.TotalMetadataBufferSize
	moveSize := uint32(unsafe.Sizeof(dxgiOutduplMoveRect{}))
	moveCapacity := int(total / moveSize)
	moveBufferBytes := uint32(moveCapacity) * moveSize
	var moveBuffer []dxgiOutduplMoveRect
	var movePointer uintptr
	if moveCapacity > 0 {
		moveBuffer = make([]dxgiOutduplMoveRect, moveCapacity)
		movePointer = uintptr(unsafe.Pointer(&moveBuffer[0]))
	}

	var moveBytes uint32
	var hr uintptr
	if moveBufferBytes > 0 {
		hr, _, _ = syscall.SyscallN(
			s.duplication.lpVtbl.GetFrameMoveRects,
			uintptr(unsafe.Pointer(s.duplication)),
			uintptr(moveBufferBytes),
			movePointer,
			uintptr(unsafe.Pointer(&moveBytes)),
		)
		if failed(hr) {
			return nil, nil, normalizeHRESULT(hr)
		}
	}
	if moveBytes > total {
		return nil, nil, fmt.Errorf("%w: DXGI move metadata exceeds total metadata", ErrUnsupported)
	}

	moveCount := int(moveBytes / moveSize)
	moveRects := make([]MoveRect, 0, moveCount)
	for i := 0; i < moveCount; i++ {
		rect := moveBuffer[i]
		moveRects = append(moveRects, MoveRect{
			Source:      imagePointFromWinPoint(rect.SourcePoint),
			Destination: imageRectFromWinRect(rect.DestinationRect),
		})
	}

	dirtyBytesAvailable := total - moveBytes
	dirtySize := uint32(unsafe.Sizeof(winRect{}))
	dirtyCapacity := int(dirtyBytesAvailable / dirtySize)
	dirtyBufferBytes := uint32(dirtyCapacity) * dirtySize
	var dirtyBuffer []winRect
	var dirtyPointer uintptr
	if dirtyCapacity > 0 {
		dirtyBuffer = make([]winRect, dirtyCapacity)
		dirtyPointer = uintptr(unsafe.Pointer(&dirtyBuffer[0]))
	}

	var dirtyBytes uint32
	if dirtyBufferBytes > 0 {
		hr, _, _ = syscall.SyscallN(
			s.duplication.lpVtbl.GetFrameDirtyRects,
			uintptr(unsafe.Pointer(s.duplication)),
			uintptr(dirtyBufferBytes),
			dirtyPointer,
			uintptr(unsafe.Pointer(&dirtyBytes)),
		)
		if failed(hr) {
			return nil, nil, normalizeHRESULT(hr)
		}
	}
	if dirtyBytes > dirtyBufferBytes {
		return nil, nil, fmt.Errorf("%w: DXGI dirty metadata exceeds total metadata", ErrUnsupported)
	}

	dirtyCount := int(dirtyBytes / dirtySize)
	dirtyRects := make([]image.Rectangle, 0, dirtyCount)
	for i := 0; i < dirtyCount; i++ {
		dirtyRects = append(dirtyRects, imageRectFromWinRect(dirtyBuffer[i]))
	}

	return localizeDirtyRects(dirtyRects, s.region), localizeMoveRects(moveRects, s.region), nil
}

func (s *nativeSession) ensureStagingTexture(src d3d11Texture2DDesc) error {
	desc := src
	desc.MipLevels = 1
	desc.ArraySize = 1
	desc.SampleDesc.Count = 1
	desc.SampleDesc.Quality = 0
	desc.Usage = d3d11UsageStaging
	desc.BindFlags = 0
	desc.CPUAccessFlags = d3d11CPUAccessRead
	desc.MiscFlags = 0

	if s.staging != nil && sameStagingDesc(s.stagingDesc, desc) {
		return nil
	}
	if s.staging != nil {
		releaseCOM(unsafe.Pointer(s.staging))
		s.staging = nil
	}

	var staging *id3d11Texture2D
	hr, _, _ := syscall.SyscallN(
		s.device.lpVtbl.CreateTexture2D,
		uintptr(unsafe.Pointer(s.device)),
		uintptr(unsafe.Pointer(&desc)),
		0,
		uintptr(unsafe.Pointer(&staging)),
	)
	if failed(hr) {
		return normalizeHRESULT(hr)
	}
	s.staging = staging
	s.stagingDesc = desc
	return nil
}

func (s *nativeSession) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	if s.staging != nil {
		releaseCOM(unsafe.Pointer(s.staging))
		s.staging = nil
	}
	if s.duplication != nil {
		releaseCOM(unsafe.Pointer(s.duplication))
		s.duplication = nil
	}
	if s.context != nil {
		releaseCOM(unsafe.Pointer(s.context))
		s.context = nil
	}
	if s.device != nil {
		releaseCOM(unsafe.Pointer(s.device))
		s.device = nil
	}
	return nil
}

func acquireTimeout(ctx context.Context, configured time.Duration) (uint32, error) {
	timeout := configured
	if timeout <= 0 {
		timeout = 100 * time.Millisecond
	}
	if deadline, ok := ctx.Deadline(); ok {
		until := time.Until(deadline)
		if until <= 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			return 0, ErrTimeout
		}
		if until < timeout {
			timeout = until
		}
	}

	ms := timeout.Milliseconds()
	if ms <= 0 {
		ms = 1
	}
	const maxUint32 = int64(^uint32(0))
	if ms > maxUint32 {
		ms = maxUint32
	}
	return uint32(ms), nil
}

func normalizeRegion(region *image.Rectangle, display image.Rectangle) (image.Rectangle, error) {
	if region == nil {
		return display, nil
	}
	r := region.Intersect(display)
	if r.Empty() || r != *region {
		return image.Rectangle{}, fmt.Errorf("%w: %v outside %v", ErrInvalidRegion, *region, display)
	}
	return r, nil
}

func imageRectFromWinRect(rect winRect) image.Rectangle {
	return image.Rect(
		int(rect.Left),
		int(rect.Top),
		int(rect.Right),
		int(rect.Bottom),
	)
}

func imagePointFromWinPoint(point winPoint) image.Point {
	return image.Point{
		X: int(point.X),
		Y: int(point.Y),
	}
}

func sameStagingDesc(a, b d3d11Texture2DDesc) bool {
	return a.Width == b.Width &&
		a.Height == b.Height &&
		a.MipLevels == b.MipLevels &&
		a.ArraySize == b.ArraySize &&
		a.Format == b.Format &&
		a.SampleDesc == b.SampleDesc &&
		a.Usage == b.Usage &&
		a.BindFlags == b.BindFlags &&
		a.CPUAccessFlags == b.CPUAccessFlags &&
		a.MiscFlags == b.MiscFlags
}

func copyMappedFrame(mapped d3d11MappedSubresource, region image.Rectangle, info dxgiOutduplFrameInfo, cursor CursorMode) (*Frame, error) {
	if mapped.PData == nil {
		return nil, fmt.Errorf("%w: mapped frame has nil data", ErrUnsupported)
	}
	width := region.Dx()
	height := region.Dy()
	stride := width * 4
	pix := make([]byte, stride*height)

	srcPitch := int(mapped.RowPitch)
	for y := 0; y < height; y++ {
		srcOffset := (region.Min.Y+y)*srcPitch + region.Min.X*4
		src := unsafe.Slice((*byte)(unsafe.Add(mapped.PData, srcOffset)), stride)
		copy(pix[y*stride:(y+1)*stride], src)
	}
	makeBGRAOpaque(pix, stride, width, height)

	frame := &Frame{
		Bounds:     image.Rect(0, 0, width, height),
		SourceRect: region,
		Format:     PixelFormatBGRA8,
		Stride:     stride,
		Pix:        pix,
		AcquiredAt: time.Now(),
	}
	if cursor == CursorMetadata {
		frame.Pointer = localizePointer(
			info.PointerPosition.Visible != 0,
			imagePointFromWinPoint(info.PointerPosition.Position),
			region,
		)
	}
	return frame, nil
}
