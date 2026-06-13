//go:build windows && cgo && dxgicap_cgo

package dxgicap

/*
#cgo windows LDFLAGS: -ldxgi -ld3d11
#define COBJMACROS
#include <windows.h>
#include <dxgi1_2.h>
#include <d3d11.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

static const GUID DXGICAP_IID_IDXGIFactory1 = {0x770aae78, 0xf26f, 0x4dba, {0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}};
static const GUID DXGICAP_IID_IDXGIOutput1 = {0x00cddea8, 0x939b, 0x4b83, {0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}};
static const GUID DXGICAP_IID_ID3D11Texture2D = {0x6f15aaf2, 0xd208, 0x4e89, {0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}};

typedef struct dxgicap_cgo_display {
	uint64_t adapter_luid;
	uint32_t output_index;
	WCHAR name[32];
	WCHAR adapter_name[128];
	LONG left;
	LONG top;
	LONG right;
	LONG bottom;
	UINT rotation;
	int primary;
} dxgicap_cgo_display;

typedef struct dxgicap_cgo_session {
	ID3D11Device *device;
	ID3D11DeviceContext *context;
	IDXGIOutputDuplication *duplication;
	ID3D11Texture2D *staging;
	D3D11_TEXTURE2D_DESC staging_desc;
	int has_staging_desc;
	RECT region;
} dxgicap_cgo_session;

typedef struct dxgicap_cgo_frame {
	uint8_t *pixels;
	uint32_t width;
	uint32_t height;
	uint32_t stride;
	LONG src_left;
	LONG src_top;
	LONG src_right;
	LONG src_bottom;
	int pointer_visible;
	LONG pointer_x;
	LONG pointer_y;
	struct dxgicap_cgo_rect *dirty_rects;
	uint32_t dirty_count;
	struct dxgicap_cgo_move_rect *move_rects;
	uint32_t move_count;
} dxgicap_cgo_frame;

typedef struct dxgicap_cgo_rect {
	LONG left;
	LONG top;
	LONG right;
	LONG bottom;
} dxgicap_cgo_rect;

typedef struct dxgicap_cgo_move_rect {
	LONG source_x;
	LONG source_y;
	LONG dest_left;
	LONG dest_top;
	LONG dest_right;
	LONG dest_bottom;
} dxgicap_cgo_move_rect;

static uint64_t dxgicap_luid_to_u64(LUID luid) {
	return ((uint64_t)(uint32_t)luid.HighPart << 32) | (uint64_t)luid.LowPart;
}

static int dxgicap_same_staging_desc(const D3D11_TEXTURE2D_DESC *a, const D3D11_TEXTURE2D_DESC *b) {
	return a->Width == b->Width &&
		a->Height == b->Height &&
		a->MipLevels == b->MipLevels &&
		a->ArraySize == b->ArraySize &&
		a->Format == b->Format &&
		a->SampleDesc.Count == b->SampleDesc.Count &&
		a->SampleDesc.Quality == b->SampleDesc.Quality &&
		a->Usage == b->Usage &&
		a->BindFlags == b->BindFlags &&
		a->CPUAccessFlags == b->CPUAccessFlags &&
		a->MiscFlags == b->MiscFlags;
}

static HRESULT dxgicap_append_display(dxgicap_cgo_display **items, int *count, int *capacity, const dxgicap_cgo_display *display) {
	if (*count == *capacity) {
		int next_capacity = *capacity == 0 ? 4 : *capacity * 2;
		dxgicap_cgo_display *next = (dxgicap_cgo_display*)realloc(*items, sizeof(dxgicap_cgo_display) * next_capacity);
		if (!next) {
			return E_OUTOFMEMORY;
		}
		*items = next;
		*capacity = next_capacity;
	}
	(*items)[*count] = *display;
	*count += 1;
	return S_OK;
}

static HRESULT dxgicap_cgo_enum_displays(dxgicap_cgo_display **items, int *count) {
	IDXGIFactory1 *factory = NULL;
	HRESULT hr = CreateDXGIFactory1(&DXGICAP_IID_IDXGIFactory1, (void**)&factory);
	if (FAILED(hr)) {
		return hr;
	}

	dxgicap_cgo_display *result = NULL;
	int result_count = 0;
	int capacity = 0;

	for (UINT adapter_index = 0;; adapter_index++) {
		IDXGIAdapter1 *adapter = NULL;
		hr = IDXGIFactory1_EnumAdapters1(factory, adapter_index, &adapter);
		if (hr == DXGI_ERROR_NOT_FOUND) {
			hr = S_OK;
			break;
		}
		if (FAILED(hr)) {
			break;
		}

		DXGI_ADAPTER_DESC1 adapter_desc;
		hr = IDXGIAdapter1_GetDesc1(adapter, &adapter_desc);
		if (FAILED(hr)) {
			IDXGIAdapter1_Release(adapter);
			break;
		}

		for (UINT output_index = 0;; output_index++) {
			IDXGIOutput *output = NULL;
			hr = IDXGIAdapter1_EnumOutputs(adapter, output_index, &output);
			if (hr == DXGI_ERROR_NOT_FOUND) {
				hr = S_OK;
				break;
			}
			if (FAILED(hr)) {
				break;
			}

			DXGI_OUTPUT_DESC output_desc;
			hr = IDXGIOutput_GetDesc(output, &output_desc);
			IDXGIOutput_Release(output);
			if (FAILED(hr)) {
				break;
			}

			dxgicap_cgo_display display;
			memset(&display, 0, sizeof(display));
			display.adapter_luid = dxgicap_luid_to_u64(adapter_desc.AdapterLuid);
			display.output_index = output_index;
			memcpy(display.name, output_desc.DeviceName, sizeof(display.name));
			memcpy(display.adapter_name, adapter_desc.Description, sizeof(display.adapter_name));
			display.left = output_desc.DesktopCoordinates.left;
			display.top = output_desc.DesktopCoordinates.top;
			display.right = output_desc.DesktopCoordinates.right;
			display.bottom = output_desc.DesktopCoordinates.bottom;
			display.rotation = output_desc.Rotation;
			display.primary = display.left <= 0 && display.right > 0 && display.top <= 0 && display.bottom > 0;

			hr = dxgicap_append_display(&result, &result_count, &capacity, &display);
			if (FAILED(hr)) {
				break;
			}
		}

		IDXGIAdapter1_Release(adapter);
		if (FAILED(hr)) {
			break;
		}
	}

	IDXGIFactory1_Release(factory);
	if (FAILED(hr)) {
		free(result);
		return hr;
	}

	*items = result;
	*count = result_count;
	return S_OK;
}

static HRESULT dxgicap_cgo_open(uint64_t adapter_luid, uint32_t output_index, RECT region, dxgicap_cgo_session **out) {
	*out = NULL;

	IDXGIFactory1 *factory = NULL;
	HRESULT hr = CreateDXGIFactory1(&DXGICAP_IID_IDXGIFactory1, (void**)&factory);
	if (FAILED(hr)) {
		return hr;
	}

	IDXGIAdapter1 *matched_adapter = NULL;
	for (UINT adapter_index = 0;; adapter_index++) {
		IDXGIAdapter1 *adapter = NULL;
		hr = IDXGIFactory1_EnumAdapters1(factory, adapter_index, &adapter);
		if (hr == DXGI_ERROR_NOT_FOUND) {
			hr = DXGI_ERROR_NOT_FOUND;
			break;
		}
		if (FAILED(hr)) {
			break;
		}

		DXGI_ADAPTER_DESC1 desc;
		hr = IDXGIAdapter1_GetDesc1(adapter, &desc);
		if (FAILED(hr)) {
			IDXGIAdapter1_Release(adapter);
			break;
		}

		if (dxgicap_luid_to_u64(desc.AdapterLuid) == adapter_luid) {
			matched_adapter = adapter;
			hr = S_OK;
			break;
		}

		IDXGIAdapter1_Release(adapter);
	}
	IDXGIFactory1_Release(factory);
	if (FAILED(hr)) {
		return hr;
	}

	IDXGIOutput *output = NULL;
	hr = IDXGIAdapter1_EnumOutputs(matched_adapter, output_index, &output);
	if (FAILED(hr)) {
		IDXGIAdapter1_Release(matched_adapter);
		return hr;
	}

	IDXGIOutput1 *output1 = NULL;
	hr = IDXGIOutput_QueryInterface(output, &DXGICAP_IID_IDXGIOutput1, (void**)&output1);
	IDXGIOutput_Release(output);
	if (FAILED(hr)) {
		IDXGIAdapter1_Release(matched_adapter);
		return hr;
	}

	static const D3D_FEATURE_LEVEL levels[] = {
		D3D_FEATURE_LEVEL_11_0,
		D3D_FEATURE_LEVEL_10_1,
		D3D_FEATURE_LEVEL_10_0,
	};
	D3D_FEATURE_LEVEL level;
	ID3D11Device *device = NULL;
	ID3D11DeviceContext *context = NULL;
	hr = D3D11CreateDevice(
		(IDXGIAdapter*)matched_adapter,
		D3D_DRIVER_TYPE_UNKNOWN,
		NULL,
		D3D11_CREATE_DEVICE_BGRA_SUPPORT,
		levels,
		sizeof(levels) / sizeof(levels[0]),
		D3D11_SDK_VERSION,
		&device,
		&level,
		&context);
	IDXGIAdapter1_Release(matched_adapter);
	if (FAILED(hr)) {
		IDXGIOutput1_Release(output1);
		return hr;
	}

	IDXGIOutputDuplication *duplication = NULL;
	hr = IDXGIOutput1_DuplicateOutput(output1, (IUnknown*)device, &duplication);
	IDXGIOutput1_Release(output1);
	if (FAILED(hr)) {
		ID3D11DeviceContext_Release(context);
		ID3D11Device_Release(device);
		return hr;
	}

	dxgicap_cgo_session *session = (dxgicap_cgo_session*)calloc(1, sizeof(dxgicap_cgo_session));
	if (!session) {
		IDXGIOutputDuplication_Release(duplication);
		ID3D11DeviceContext_Release(context);
		ID3D11Device_Release(device);
		return E_OUTOFMEMORY;
	}
	session->device = device;
	session->context = context;
	session->duplication = duplication;
	session->region = region;

	*out = session;
	return S_OK;
}

static HRESULT dxgicap_cgo_ensure_staging(dxgicap_cgo_session *session, const D3D11_TEXTURE2D_DESC *src_desc) {
	D3D11_TEXTURE2D_DESC desc = *src_desc;
	desc.MipLevels = 1;
	desc.ArraySize = 1;
	desc.SampleDesc.Count = 1;
	desc.SampleDesc.Quality = 0;
	desc.Usage = D3D11_USAGE_STAGING;
	desc.BindFlags = 0;
	desc.CPUAccessFlags = D3D11_CPU_ACCESS_READ;
	desc.MiscFlags = 0;

	if (session->staging && session->has_staging_desc && dxgicap_same_staging_desc(&session->staging_desc, &desc)) {
		return S_OK;
	}
	if (session->staging) {
		ID3D11Texture2D_Release(session->staging);
		session->staging = NULL;
	}

	ID3D11Texture2D *staging = NULL;
	HRESULT hr = ID3D11Device_CreateTexture2D(session->device, &desc, NULL, &staging);
	if (FAILED(hr)) {
		return hr;
	}
	session->staging = staging;
	session->staging_desc = desc;
	session->has_staging_desc = 1;
	return S_OK;
}

static void dxgicap_cgo_free_frame(dxgicap_cgo_frame *frame) {
	if (!frame) {
		return;
	}
	free(frame->pixels);
	free(frame->dirty_rects);
	free(frame->move_rects);
	memset(frame, 0, sizeof(*frame));
}

static HRESULT dxgicap_cgo_read_metadata(dxgicap_cgo_session *session, const DXGI_OUTDUPL_FRAME_INFO *info, dxgicap_cgo_frame *out) {
	if (info->TotalMetadataBufferSize == 0) {
		return S_OK;
	}

	UINT total = info->TotalMetadataBufferSize;
	UINT move_capacity = total / sizeof(DXGI_OUTDUPL_MOVE_RECT);
	UINT move_buffer_bytes = move_capacity * sizeof(DXGI_OUTDUPL_MOVE_RECT);
	DXGI_OUTDUPL_MOVE_RECT *moves = NULL;
	if (move_capacity > 0) {
		moves = (DXGI_OUTDUPL_MOVE_RECT*)malloc(sizeof(DXGI_OUTDUPL_MOVE_RECT) * move_capacity);
		if (!moves) {
			return E_OUTOFMEMORY;
		}
	}

	UINT move_bytes = 0;
	HRESULT hr = S_OK;
	if (move_buffer_bytes > 0) {
		hr = IDXGIOutputDuplication_GetFrameMoveRects(session->duplication, move_buffer_bytes, moves, &move_bytes);
		if (FAILED(hr)) {
			free(moves);
			return hr;
		}
	}
	if (move_bytes > total) {
		free(moves);
		return DXGI_ERROR_UNSUPPORTED;
	}

	UINT move_count = move_bytes / sizeof(DXGI_OUTDUPL_MOVE_RECT);
	if (move_count > 0) {
		out->move_rects = (dxgicap_cgo_move_rect*)malloc(sizeof(dxgicap_cgo_move_rect) * move_count);
		if (!out->move_rects) {
			free(moves);
			return E_OUTOFMEMORY;
		}
		out->move_count = move_count;
		for (UINT i = 0; i < move_count; i++) {
			out->move_rects[i].source_x = moves[i].SourcePoint.x;
			out->move_rects[i].source_y = moves[i].SourcePoint.y;
			out->move_rects[i].dest_left = moves[i].DestinationRect.left;
			out->move_rects[i].dest_top = moves[i].DestinationRect.top;
			out->move_rects[i].dest_right = moves[i].DestinationRect.right;
			out->move_rects[i].dest_bottom = moves[i].DestinationRect.bottom;
		}
	}
	free(moves);

	UINT dirty_available = total - move_bytes;
	UINT dirty_capacity = dirty_available / sizeof(RECT);
	UINT dirty_buffer_bytes = dirty_capacity * sizeof(RECT);
	RECT *dirty = NULL;
	if (dirty_capacity > 0) {
		dirty = (RECT*)malloc(sizeof(RECT) * dirty_capacity);
		if (!dirty) {
			return E_OUTOFMEMORY;
		}
	}

	UINT dirty_bytes = 0;
	if (dirty_buffer_bytes > 0) {
		hr = IDXGIOutputDuplication_GetFrameDirtyRects(session->duplication, dirty_buffer_bytes, dirty, &dirty_bytes);
		if (FAILED(hr)) {
			free(dirty);
			return hr;
		}
	}
	if (dirty_bytes > dirty_buffer_bytes) {
		free(dirty);
		return DXGI_ERROR_UNSUPPORTED;
	}

	UINT dirty_count = dirty_bytes / sizeof(RECT);
	if (dirty_count > 0) {
		out->dirty_rects = (dxgicap_cgo_rect*)malloc(sizeof(dxgicap_cgo_rect) * dirty_count);
		if (!out->dirty_rects) {
			free(dirty);
			return E_OUTOFMEMORY;
		}
		out->dirty_count = dirty_count;
		for (UINT i = 0; i < dirty_count; i++) {
			out->dirty_rects[i].left = dirty[i].left;
			out->dirty_rects[i].top = dirty[i].top;
			out->dirty_rects[i].right = dirty[i].right;
			out->dirty_rects[i].bottom = dirty[i].bottom;
		}
	}
	free(dirty);

	return S_OK;
}

static HRESULT dxgicap_cgo_acquire(dxgicap_cgo_session *session, UINT timeout_ms, dxgicap_cgo_frame *out) {
	memset(out, 0, sizeof(*out));

	DXGI_OUTDUPL_FRAME_INFO info;
	IDXGIResource *resource = NULL;
	HRESULT hr = IDXGIOutputDuplication_AcquireNextFrame(session->duplication, timeout_ms, &info, &resource);
	if (FAILED(hr)) {
		return hr;
	}
	if (info.LastPresentTime.QuadPart == 0) {
		if (resource) {
			IDXGIResource_Release(resource);
		}
		IDXGIOutputDuplication_ReleaseFrame(session->duplication);
		return DXGI_ERROR_WAIT_TIMEOUT;
	}

	ID3D11Texture2D *texture = NULL;
	hr = IDXGIResource_QueryInterface(resource, &DXGICAP_IID_ID3D11Texture2D, (void**)&texture);
	IDXGIResource_Release(resource);
	if (FAILED(hr)) {
		IDXGIOutputDuplication_ReleaseFrame(session->duplication);
		return hr;
	}

	D3D11_TEXTURE2D_DESC desc;
	ID3D11Texture2D_GetDesc(texture, &desc);
	if (desc.Format != DXGI_FORMAT_B8G8R8A8_UNORM) {
		ID3D11Texture2D_Release(texture);
		IDXGIOutputDuplication_ReleaseFrame(session->duplication);
		return DXGI_ERROR_UNSUPPORTED;
	}

	hr = dxgicap_cgo_ensure_staging(session, &desc);
	if (FAILED(hr)) {
		ID3D11Texture2D_Release(texture);
		IDXGIOutputDuplication_ReleaseFrame(session->duplication);
		return hr;
	}

	ID3D11DeviceContext_CopyResource(session->context, (ID3D11Resource*)session->staging, (ID3D11Resource*)texture);
	ID3D11Texture2D_Release(texture);

	D3D11_MAPPED_SUBRESOURCE mapped;
	hr = ID3D11DeviceContext_Map(session->context, (ID3D11Resource*)session->staging, 0, D3D11_MAP_READ, 0, &mapped);
	if (FAILED(hr)) {
		IDXGIOutputDuplication_ReleaseFrame(session->duplication);
		return hr;
	}

	LONG width = session->region.right - session->region.left;
	LONG height = session->region.bottom - session->region.top;
	UINT stride = (UINT)width * 4;
	size_t total = (size_t)stride * (size_t)height;
	uint8_t *pixels = (uint8_t*)malloc(total);
	if (!pixels) {
		ID3D11DeviceContext_Unmap(session->context, (ID3D11Resource*)session->staging, 0);
		IDXGIOutputDuplication_ReleaseFrame(session->duplication);
		return E_OUTOFMEMORY;
	}

	for (LONG y = 0; y < height; y++) {
		uint8_t *src = ((uint8_t*)mapped.pData) + ((session->region.top + y) * mapped.RowPitch) + (session->region.left * 4);
		uint8_t *dst = pixels + ((size_t)y * stride);
		memcpy(dst, src, stride);
	}

	hr = dxgicap_cgo_read_metadata(session, &info, out);
	if (FAILED(hr)) {
		free(pixels);
		dxgicap_cgo_free_frame(out);
		ID3D11DeviceContext_Unmap(session->context, (ID3D11Resource*)session->staging, 0);
		IDXGIOutputDuplication_ReleaseFrame(session->duplication);
		return hr;
	}

	ID3D11DeviceContext_Unmap(session->context, (ID3D11Resource*)session->staging, 0);
	IDXGIOutputDuplication_ReleaseFrame(session->duplication);

	out->pixels = pixels;
	out->width = (uint32_t)width;
	out->height = (uint32_t)height;
	out->stride = stride;
	out->src_left = session->region.left;
	out->src_top = session->region.top;
	out->src_right = session->region.right;
	out->src_bottom = session->region.bottom;
	out->pointer_visible = info.PointerPosition.Visible;
	out->pointer_x = info.PointerPosition.Position.x;
	out->pointer_y = info.PointerPosition.Position.y;
	return S_OK;
}

static void dxgicap_cgo_close(dxgicap_cgo_session *session) {
	if (!session) {
		return;
	}
	if (session->staging) {
		ID3D11Texture2D_Release(session->staging);
	}
	if (session->duplication) {
		IDXGIOutputDuplication_Release(session->duplication);
	}
	if (session->context) {
		ID3D11DeviceContext_Release(session->context);
	}
	if (session->device) {
		ID3D11Device_Release(session->device);
	}
	free(session);
}

static void dxgicap_cgo_free(void *ptr) {
	free(ptr);
}
*/
import "C"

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
	registerBackend(cgoDriver{})
}

type cgoDriver struct{}

func (cgoDriver) name() Backend {
	return BackendCGO
}

func (cgoDriver) available() bool {
	return true
}

func (cgoDriver) displays(ctx context.Context) ([]Display, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	var items *C.dxgicap_cgo_display
	var count C.int
	hr := C.dxgicap_cgo_enum_displays(&items, &count)
	if cgoFailed(hr) {
		return nil, normalizeHRESULT(cgoHRESULT(hr))
	}
	defer C.dxgicap_cgo_free(unsafe.Pointer(items))

	displays := make([]Display, 0, int(count))
	for _, item := range unsafe.Slice(items, int(count)) {
		bounds := image.Rect(int(item.left), int(item.top), int(item.right), int(item.bottom))
		displays = append(displays, Display{
			ID:          DisplayID(fmt.Sprintf("%016x:%d", uint64(item.adapter_luid), uint32(item.output_index))),
			Name:        utf16FromCWCHAR32(item.name),
			AdapterName: utf16FromCWCHAR128(item.adapter_name),
			AdapterLUID: uint64(item.adapter_luid),
			OutputIndex: int(item.output_index),
			Bounds:      bounds,
			Rotation:    Rotation(item.rotation),
			Primary:     item.primary != 0,
		})
	}
	return displays, nil
}

func (d cgoDriver) open(ctx context.Context, target captureTarget, opts Options) (captureSession, error) {
	displays, err := d.displays(ctx)
	if err != nil {
		return nil, err
	}

	var display Display
	found := false
	for _, candidate := range displays {
		if targetMatchesDisplay(target, candidate) {
			display = candidate
			found = true
			break
		}
	}
	if !found {
		return nil, ErrDisplayNotFound
	}

	displaySize := image.Rect(0, 0, display.Bounds.Dx(), display.Bounds.Dy())
	region, err := normalizeRegion(target.region, displaySize)
	if err != nil {
		return nil, err
	}

	cregion := C.RECT{
		left:   C.LONG(region.Min.X),
		top:    C.LONG(region.Min.Y),
		right:  C.LONG(region.Max.X),
		bottom: C.LONG(region.Max.Y),
	}

	var session *C.dxgicap_cgo_session
	hr := C.dxgicap_cgo_open(C.uint64_t(display.AdapterLUID), C.uint32_t(display.OutputIndex), cregion, &session)
	if cgoFailed(hr) {
		return nil, normalizeHRESULT(cgoHRESULT(hr))
	}

	return &cgoSession{
		displayValue: display,
		opts:         opts,
		session:      session,
	}, nil
}

type cgoSession struct {
	mu           sync.Mutex
	displayValue Display
	opts         Options
	session      *C.dxgicap_cgo_session
	closed       bool
}

func (s *cgoSession) display() Display {
	return s.displayValue
}

func (s *cgoSession) acquire(ctx context.Context) (*Frame, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed || s.session == nil {
		return nil, ErrClosed
	}

	timeout, err := acquireTimeout(ctx, s.opts.Timeout)
	if err != nil {
		return nil, err
	}

	var cframe C.dxgicap_cgo_frame
	hr := C.dxgicap_cgo_acquire(s.session, C.UINT(timeout), &cframe)
	if cgoFailed(hr) {
		return nil, normalizeHRESULT(cgoHRESULT(hr))
	}
	defer C.dxgicap_cgo_free_frame(&cframe)

	size := int(cframe.stride) * int(cframe.height)
	pix := C.GoBytes(unsafe.Pointer(cframe.pixels), C.int(size))
	makeBGRAOpaque(pix, int(cframe.stride), int(cframe.width), int(cframe.height))
	region := image.Rect(
		int(cframe.src_left),
		int(cframe.src_top),
		int(cframe.src_right),
		int(cframe.src_bottom),
	)

	frame := &Frame{
		Bounds:     image.Rect(0, 0, int(cframe.width), int(cframe.height)),
		SourceRect: region,
		Format:     PixelFormatBGRA8,
		Stride:     int(cframe.stride),
		Pix:        pix,
		AcquiredAt: time.Now(),
		DirtyRects: localizeDirtyRects(cgoDirtyRects(cframe), region),
		MoveRects:  localizeMoveRects(cgoMoveRects(cframe), region),
	}
	if s.opts.Cursor == CursorMetadata {
		frame.Pointer = localizePointer(
			cframe.pointer_visible != 0,
			image.Point{X: int(cframe.pointer_x), Y: int(cframe.pointer_y)},
			region,
		)
	}
	return frame, nil
}

func (s *cgoSession) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true
	C.dxgicap_cgo_close(s.session)
	s.session = nil
	return nil
}

func cgoFailed(hr C.HRESULT) bool {
	return int32(hr) < 0
}

func cgoHRESULT(hr C.HRESULT) uintptr {
	return uintptr(uint32(int32(hr)))
}

func utf16FromCWCHAR32(chars [32]C.WCHAR) string {
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&chars[0])), len(chars)))
}

func utf16FromCWCHAR128(chars [128]C.WCHAR) string {
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&chars[0])), len(chars)))
}

func cgoDirtyRects(frame C.dxgicap_cgo_frame) []image.Rectangle {
	if frame.dirty_count == 0 {
		return nil
	}
	rects := make([]image.Rectangle, 0, int(frame.dirty_count))
	for _, rect := range unsafe.Slice(frame.dirty_rects, int(frame.dirty_count)) {
		rects = append(rects, image.Rect(
			int(rect.left),
			int(rect.top),
			int(rect.right),
			int(rect.bottom),
		))
	}
	return rects
}

func cgoMoveRects(frame C.dxgicap_cgo_frame) []MoveRect {
	if frame.move_count == 0 {
		return nil
	}
	rects := make([]MoveRect, 0, int(frame.move_count))
	for _, rect := range unsafe.Slice(frame.move_rects, int(frame.move_count)) {
		rects = append(rects, MoveRect{
			Source: image.Point{
				X: int(rect.source_x),
				Y: int(rect.source_y),
			},
			Destination: image.Rect(
				int(rect.dest_left),
				int(rect.dest_top),
				int(rect.dest_right),
				int(rect.dest_bottom),
			),
		})
	}
	return rects
}
