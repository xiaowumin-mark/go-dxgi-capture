//go:build windows

package dxgicap

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	sOK                  uintptr = 0
	eInvalidArg          uint32  = 0x80070057
	dxgiErrorNotFound    uint32  = 0x887A0002
	dxgiErrorUnsupported uint32  = 0x887A0004
	dxgiErrorAccessLost  uint32  = 0x887A0026
	dxgiErrorWaitTimeout uint32  = 0x887A0027

	d3dDriverTypeUnknown    = 0
	d3d11CreateDeviceBGRA   = 0x20
	d3d11SDKVersion         = 7
	d3dFeatureLevel11_0     = 0xb000
	d3dFeatureLevel10_1     = 0xa100
	d3dFeatureLevel10_0     = 0xa000
	d3d11UsageStaging       = 3
	d3d11CPUAccessRead      = 0x20000
	d3d11MapRead            = 1
	dxgiFormatB8G8R8A8UNorm = 87
)

var (
	dxgiDLL  = syscall.NewLazyDLL("dxgi.dll")
	d3d11DLL = syscall.NewLazyDLL("d3d11.dll")

	procCreateDXGIFactory1 = dxgiDLL.NewProc("CreateDXGIFactory1")
	procD3D11CreateDevice  = d3d11DLL.NewProc("D3D11CreateDevice")
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	iidIDXGIFactory1   = guid{0x770aae78, 0xf26f, 0x4dba, [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIOutput1    = guid{0x00cddea8, 0x939b, 0x4b83, [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidIDXGIResource   = guid{0x035f3ab4, 0x482e, 0x4e50, [8]byte{0xb4, 0x1f, 0x8a, 0x7f, 0x8b, 0xd8, 0x96, 0x0b}}
	iidID3D11Texture2D = guid{0x6f15aaf2, 0xd208, 0x4e89, [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

type iUnknownVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
}

type iUnknown struct {
	lpVtbl *iUnknownVtbl
}

func failed(hr uintptr) bool {
	return int32(uint32(hr)) < 0
}

func isHRESULT(err error, code uint32) bool {
	h, ok := err.(HRESULT)
	return ok && uint32(h) == code
}

func releaseCOM(ptr unsafe.Pointer) {
	if ptr == nil {
		return
	}
	obj := (*iUnknown)(ptr)
	syscall.SyscallN(obj.lpVtbl.Release, uintptr(ptr))
}

func queryInterface(ptr unsafe.Pointer, iid *guid, out *unsafe.Pointer) uintptr {
	obj := (*iUnknown)(ptr)
	hr, _, _ := syscall.SyscallN(
		obj.lpVtbl.QueryInterface,
		uintptr(ptr),
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(out)),
	)
	return hr
}

func createDXGIFactory1() (*idxgiFactory1, error) {
	var factory *idxgiFactory1
	hr, _, _ := syscall.SyscallN(
		procCreateDXGIFactory1.Addr(),
		uintptr(unsafe.Pointer(&iidIDXGIFactory1)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if failed(hr) {
		return nil, hresultError(hr)
	}
	return factory, nil
}

func createD3D11Device(adapter *idxgiAdapter1) (*id3d11Device, *id3d11DeviceContext, error) {
	levels := []uint32{
		d3dFeatureLevel11_0,
		d3dFeatureLevel10_1,
		d3dFeatureLevel10_0,
	}

	var device *id3d11Device
	var context *id3d11DeviceContext
	var level uint32

	hr, _, _ := syscall.SyscallN(
		procD3D11CreateDevice.Addr(),
		uintptr(unsafe.Pointer(adapter)),
		uintptr(d3dDriverTypeUnknown),
		0,
		uintptr(d3d11CreateDeviceBGRA),
		uintptr(unsafe.Pointer(&levels[0])),
		uintptr(len(levels)),
		uintptr(d3d11SDKVersion),
		uintptr(unsafe.Pointer(&device)),
		uintptr(unsafe.Pointer(&level)),
		uintptr(unsafe.Pointer(&context)),
	)
	if failed(hr) {
		return nil, nil, hresultError(hr)
	}
	return device, context, nil
}

func normalizeHRESULT(hr uintptr) error {
	switch uint32(hr) {
	case dxgiErrorWaitTimeout:
		return ErrTimeout
	case dxgiErrorAccessLost:
		return ErrAccessLost
	case dxgiErrorNotFound:
		return ErrDisplayNotFound
	case dxgiErrorUnsupported:
		return fmt.Errorf("%w: DXGI unsupported", ErrUnsupported)
	default:
		return hresultError(hr)
	}
}

type luid struct {
	LowPart  uint32
	HighPart int32
}

func (l luid) uint64() uint64 {
	return uint64(l.LowPart) | uint64(uint32(l.HighPart))<<32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type winPoint struct {
	X int32
	Y int32
}

type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorID              uint32
	DeviceID              uint32
	SubSysID              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	AdapterLuid           luid
	Flags                 uint32
}

type dxgiOutputDesc struct {
	DeviceName         [32]uint16
	DesktopCoordinates winRect
	AttachedToDesktop  int32
	Rotation           uint32
	Monitor            uintptr
}

type dxgiSampleDesc struct {
	Count   uint32
	Quality uint32
}

type d3d11Texture2DDesc struct {
	Width          uint32
	Height         uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleDesc     dxgiSampleDesc
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

type d3d11MappedSubresource struct {
	PData      unsafe.Pointer
	RowPitch   uint32
	DepthPitch uint32
}

type dxgiOutduplPointerPosition struct {
	Position winPoint
	Visible  int32
}

type dxgiOutduplFrameInfo struct {
	LastPresentTime           int64
	LastMouseUpdateTime       int64
	AccumulatedFrames         uint32
	RectsCoalesced            int32
	ProtectedContentMaskedOut int32
	PointerPosition           dxgiOutduplPointerPosition
	TotalMetadataBufferSize   uint32
	PointerShapeBufferSize    uint32
}

type dxgiOutduplMoveRect struct {
	SourcePoint     winPoint
	DestinationRect winRect
}

type idxgiFactory1Vtbl struct {
	QueryInterface          uintptr
	AddRef                  uintptr
	Release                 uintptr
	SetPrivateData          uintptr
	SetPrivateDataInterface uintptr
	GetPrivateData          uintptr
	GetParent               uintptr
	EnumAdapters            uintptr
	MakeWindowAssociation   uintptr
	GetWindowAssociation    uintptr
	CreateSwapChain         uintptr
	CreateSoftwareAdapter   uintptr
	EnumAdapters1           uintptr
	IsCurrent               uintptr
}

type idxgiFactory1 struct {
	lpVtbl *idxgiFactory1Vtbl
}

type idxgiAdapter1Vtbl struct {
	QueryInterface          uintptr
	AddRef                  uintptr
	Release                 uintptr
	SetPrivateData          uintptr
	SetPrivateDataInterface uintptr
	GetPrivateData          uintptr
	GetParent               uintptr
	EnumOutputs             uintptr
	GetDesc                 uintptr
	CheckInterfaceSupport   uintptr
	GetDesc1                uintptr
}

type idxgiAdapter1 struct {
	lpVtbl *idxgiAdapter1Vtbl
}

type idxgiOutputVtbl struct {
	QueryInterface              uintptr
	AddRef                      uintptr
	Release                     uintptr
	SetPrivateData              uintptr
	SetPrivateDataInterface     uintptr
	GetPrivateData              uintptr
	GetParent                   uintptr
	GetDesc                     uintptr
	GetDisplayModeList          uintptr
	FindClosestMatchingMode     uintptr
	WaitForVBlank               uintptr
	TakeOwnership               uintptr
	ReleaseOwnership            uintptr
	GetGammaControlCapabilities uintptr
	SetGammaControl             uintptr
	GetGammaControl             uintptr
	SetDisplaySurface           uintptr
	GetDisplaySurfaceData       uintptr
	GetFrameStatistics          uintptr
}

type idxgiOutput struct {
	lpVtbl *idxgiOutputVtbl
}

type idxgiOutput1Vtbl struct {
	QueryInterface              uintptr
	AddRef                      uintptr
	Release                     uintptr
	SetPrivateData              uintptr
	SetPrivateDataInterface     uintptr
	GetPrivateData              uintptr
	GetParent                   uintptr
	GetDesc                     uintptr
	GetDisplayModeList          uintptr
	FindClosestMatchingMode     uintptr
	WaitForVBlank               uintptr
	TakeOwnership               uintptr
	ReleaseOwnership            uintptr
	GetGammaControlCapabilities uintptr
	SetGammaControl             uintptr
	GetGammaControl             uintptr
	SetDisplaySurface           uintptr
	GetDisplaySurfaceData       uintptr
	GetFrameStatistics          uintptr
	GetDisplayModeList1         uintptr
	FindClosestMatchingMode1    uintptr
	GetDisplaySurfaceData1      uintptr
	DuplicateOutput             uintptr
}

type idxgiOutput1 struct {
	lpVtbl *idxgiOutput1Vtbl
}

type idxgiOutputDuplicationVtbl struct {
	QueryInterface          uintptr
	AddRef                  uintptr
	Release                 uintptr
	SetPrivateData          uintptr
	SetPrivateDataInterface uintptr
	GetPrivateData          uintptr
	GetParent               uintptr
	GetDesc                 uintptr
	AcquireNextFrame        uintptr
	GetFrameDirtyRects      uintptr
	GetFrameMoveRects       uintptr
	GetFramePointerShape    uintptr
	MapDesktopSurface       uintptr
	UnMapDesktopSurface     uintptr
	ReleaseFrame            uintptr
}

type idxgiOutputDuplication struct {
	lpVtbl *idxgiOutputDuplicationVtbl
}

type idxgiResourceVtbl struct {
	QueryInterface          uintptr
	AddRef                  uintptr
	Release                 uintptr
	SetPrivateData          uintptr
	SetPrivateDataInterface uintptr
	GetPrivateData          uintptr
	GetParent               uintptr
	GetSharedHandle         uintptr
	GetUsage                uintptr
	SetEvictionPriority     uintptr
	GetEvictionPriority     uintptr
}

type idxgiResource struct {
	lpVtbl *idxgiResourceVtbl
}

type id3d11DeviceVtbl struct {
	QueryInterface  uintptr
	AddRef          uintptr
	Release         uintptr
	CreateBuffer    uintptr
	CreateTexture1D uintptr
	CreateTexture2D uintptr
}

type id3d11Device struct {
	lpVtbl *id3d11DeviceVtbl
}

type id3d11Texture2DVtbl struct {
	QueryInterface          uintptr
	AddRef                  uintptr
	Release                 uintptr
	GetDevice               uintptr
	GetPrivateData          uintptr
	SetPrivateData          uintptr
	SetPrivateDataInterface uintptr
	GetType                 uintptr
	SetEvictionPriority     uintptr
	GetEvictionPriority     uintptr
	GetDesc                 uintptr
}

type id3d11Texture2D struct {
	lpVtbl *id3d11Texture2DVtbl
}

type id3d11DeviceContextVtbl struct {
	QueryInterface                            uintptr
	AddRef                                    uintptr
	Release                                   uintptr
	GetDevice                                 uintptr
	GetPrivateData                            uintptr
	SetPrivateData                            uintptr
	SetPrivateDataInterface                   uintptr
	VSSetConstantBuffers                      uintptr
	PSSetShaderResources                      uintptr
	PSSetShader                               uintptr
	PSSetSamplers                             uintptr
	VSSetShader                               uintptr
	DrawIndexed                               uintptr
	Draw                                      uintptr
	Map                                       uintptr
	Unmap                                     uintptr
	PSSetConstantBuffers                      uintptr
	IASetInputLayout                          uintptr
	IASetVertexBuffers                        uintptr
	IASetIndexBuffer                          uintptr
	DrawIndexedInstanced                      uintptr
	DrawInstanced                             uintptr
	GSSetConstantBuffers                      uintptr
	GSSetShader                               uintptr
	IASetPrimitiveTopology                    uintptr
	VSSetShaderResources                      uintptr
	VSSetSamplers                             uintptr
	Begin                                     uintptr
	End                                       uintptr
	GetData                                   uintptr
	SetPredication                            uintptr
	GSSetShaderResources                      uintptr
	GSSetSamplers                             uintptr
	OMSetRenderTargets                        uintptr
	OMSetRenderTargetsAndUnorderedAccessViews uintptr
	OMSetBlendState                           uintptr
	OMSetDepthStencilState                    uintptr
	SOSetTargets                              uintptr
	DrawAuto                                  uintptr
	DrawIndexedInstancedIndirect              uintptr
	DrawInstancedIndirect                     uintptr
	Dispatch                                  uintptr
	DispatchIndirect                          uintptr
	RSSetState                                uintptr
	RSSetViewports                            uintptr
	RSSetScissorRects                         uintptr
	CopySubresourceRegion                     uintptr
	CopyResource                              uintptr
}

type id3d11DeviceContext struct {
	lpVtbl *id3d11DeviceContextVtbl
}
