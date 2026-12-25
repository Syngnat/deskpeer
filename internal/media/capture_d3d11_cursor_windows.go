//go:build windows

package media

import (
	"fmt"
	"log"
	"math"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	d3d11CapBindConstantBuffer uint32  = 0x4
	d3d11CapSRVDimensionTex2D  uint32  = 4
	d3d11CapTopologyTriStrip   uintptr = 5

	d3d11CapCursorHLSL = `
cbuffer CursorCB : register(b0) {
    float4 uvRect;
};
Texture2D<float4> cursorTex : register(t0);
SamplerState cursorSamp : register(s0);
struct VSOut {
    float4 pos : SV_Position;
    float2 uv  : TEXCOORD0;
};
VSOut cursor_vs(uint vid : SV_VertexID) {
    VSOut o;
    float px = ((vid & 1u) != 0u) ? 1.0f : -1.0f;
    float py = ((vid & 2u) != 0u) ? -1.0f : 1.0f;
    float ux = ((vid & 1u) != 0u) ? uvRect.z : uvRect.x;
    float uy = ((vid & 2u) != 0u) ? uvRect.w : uvRect.y;
    o.pos = float4(px, py, 0.0f, 1.0f);
    o.uv  = float2(ux, uy);
    return o;
}
float4 cursor_ps(VSOut i) : SV_Target {
    return cursorTex.Sample(cursorSamp, i.uv);
}
`
)

var (
	modCapD3DCompiler  = windows.NewLazySystemDLL("d3dcompiler_47.dll")
	procCapD3DCompile  = modCapD3DCompiler.NewProc("D3DCompile")
	capCursorShaderMu  sync.Once
	capCursorVSBytes   []byte
	capCursorPSBytes   []byte
	capCursorShaderErr error
)

type d3d11CapBox struct {
	Left, Top, Front, Right, Bottom, Back uint32
}

type d3d11CapBufferDesc struct {
	ByteWidth           uint32
	Usage               uint32
	BindFlags           uint32
	CPUAccessFlags      uint32
	MiscFlags           uint32
	StructureByteStride uint32
}

type d3d11CapSRVDescTex2D struct {
	Format          uint32
	ViewDimension   uint32
	MostDetailedMip uint32
	MipLevels       uint32
	_               [2]uint32
}

type d3d11CapRTBlendDesc struct {
	BlendEnable           int32
	SrcBlend              uint32
	DestBlend             uint32
	BlendOp               uint32
	SrcBlendAlpha         uint32
	DestBlendAlpha        uint32
	BlendOpAlpha          uint32
	RenderTargetWriteMask uint8
	_                     [3]byte
}

type d3d11CapBlendDesc struct {
	AlphaToCoverageEnable  int32
	IndependentBlendEnable int32
	RenderTarget           [8]d3d11CapRTBlendDesc
}

type d3d11CapRasterizerDesc struct {
	FillMode              uint32
	CullMode              uint32
	FrontCounterClockwise int32
	DepthBias             int32
	DepthBiasClamp        float32
	SlopeScaledDepthBias  float32
	DepthClipEnable       int32
	ScissorEnable         int32
	MultisampleEnable     int32
	AntialiasedLineEnable int32
}

type d3d11CapSamplerDesc struct {
	Filter         uint32
	AddressU       uint32
	AddressV       uint32
	AddressW       uint32
	MipLODBias     float32
	MaxAnisotropy  uint32
	ComparisonFunc uint32
	BorderColor    [4]float32
	MinLOD         float32
	MaxLOD         float32
}

type d3d11CapViewport struct {
	TopLeftX float32
	TopLeftY float32
	Width    float32
	Height   float32
	MinDepth float32
	MaxDepth float32
}

type d3d11CursorCompositor struct {
	initAttempted bool
	failed        bool

	vs      *comObject
	ps      *comObject
	cbuf    *comObject
	sampler *comObject
	rast    *comObject
	blend   *comObject

	bgraRTV      *comObject
	bgraRTVTex   *comObject
	cursorSRV    *comObject
	cursorSRVTex *comObject

	patchTex *comObject
	patchW   uint32
	patchH   uint32

	cpuStagingTex *comObject
	cpuStagingW   uint32
	cpuStagingH   uint32
	savedPatch    []byte
	blendedPatch  []byte
	loggedFail    bool
}

func capPtrToUnsafe(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func compileCapCursorHLSL(entry, target string) ([]byte, error) {
	if err := procCapD3DCompile.Find(); err != nil {
		return nil, fmt.Errorf("d3dcompiler_47.dll unavailable: %w", err)
	}
	src := []byte(d3d11CapCursorHLSL)
	srcName, _ := syscall.BytePtrFromString("deskpeer_cursor.hlsl")
	entryPtr, _ := syscall.BytePtrFromString(entry)
	targetPtr, _ := syscall.BytePtrFromString(target)
	const optimizeLevel3 = uintptr(1 << 15)
	var codeBlob, errBlob *comObject
	hr, _, _ := procCapD3DCompile.Call(
		uintptr(unsafe.Pointer(&src[0])),
		uintptr(len(src)),
		uintptr(unsafe.Pointer(srcName)),
		0, 0,
		uintptr(unsafe.Pointer(entryPtr)),
		uintptr(unsafe.Pointer(targetPtr)),
		optimizeLevel3,
		0,
		uintptr(unsafe.Pointer(&codeBlob)),
		uintptr(unsafe.Pointer(&errBlob)),
	)
	if errBlob != nil {
		defer comRelease(errBlob)
	}
	if !hresultOK(hr) || codeBlob == nil {
		msg := fmt.Sprintf("hr=0x%08x", uint32(hr))
		if errBlob != nil && errBlob.vtbl != nil {
			ptr, _, _ := syscall.SyscallN(errBlob.vtbl[3], uintptr(unsafe.Pointer(errBlob)))
			sz, _, _ := syscall.SyscallN(errBlob.vtbl[4], uintptr(unsafe.Pointer(errBlob)))
			if ptr != 0 && sz > 0 && sz < 8192 {
				msg = string(unsafe.Slice((*byte)(capPtrToUnsafe(ptr)), sz))
			}
		}
		comRelease(codeBlob)
		return nil, fmt.Errorf("D3DCompile(%s/%s) failed: %s", entry, target, msg)
	}
	defer comRelease(codeBlob)
	ptr, _, _ := syscall.SyscallN(codeBlob.vtbl[3], uintptr(unsafe.Pointer(codeBlob)))
	sz, _, _ := syscall.SyscallN(codeBlob.vtbl[4], uintptr(unsafe.Pointer(codeBlob)))
	if ptr == 0 || sz == 0 {
		return nil, fmt.Errorf("D3DCompile(%s/%s) returned empty bytecode", entry, target)
	}
	return append([]byte(nil), unsafe.Slice((*byte)(capPtrToUnsafe(ptr)), sz)...), nil
}

func loadCapCursorShaderBytecode() ([]byte, []byte, error) {
	capCursorShaderMu.Do(func() {
		capCursorVSBytes, capCursorShaderErr = compileCapCursorHLSL("cursor_vs", "vs_4_0")
		if capCursorShaderErr != nil {
			return
		}
		capCursorPSBytes, capCursorShaderErr = compileCapCursorHLSL("cursor_ps", "ps_4_0")
	})
	return capCursorVSBytes, capCursorPSBytes, capCursorShaderErr
}

func (cc *d3d11CursorCompositor) invalidateCursorSRV() {
	comRelease(cc.cursorSRV)
	cc.cursorSRV = nil
	cc.cursorSRVTex = nil
}

func (cc *d3d11CursorCompositor) release() {
	cc.invalidateCursorSRV()
	comRelease(cc.bgraRTV)
	cc.bgraRTV = nil
	cc.bgraRTVTex = nil
	comRelease(cc.cpuStagingTex)
	cc.cpuStagingTex = nil
	cc.cpuStagingW, cc.cpuStagingH = 0, 0
	cc.savedPatch = nil
	cc.blendedPatch = nil
	comRelease(cc.patchTex)
	cc.patchTex = nil
	cc.patchW, cc.patchH = 0, 0
	comRelease(cc.blend)
	cc.blend = nil
	comRelease(cc.rast)
	cc.rast = nil
	comRelease(cc.sampler)
	cc.sampler = nil
	comRelease(cc.cbuf)
	cc.cbuf = nil
	comRelease(cc.ps)
	cc.ps = nil
	comRelease(cc.vs)
	cc.vs = nil
	cc.initAttempted = false
	cc.failed = false
	cc.loggedFail = false
}

func (cc *d3d11CursorCompositor) logFailureOnce(step string, detail any) {
	if cc.loggedFail {
		return
	}
	cc.loggedFail = true
	log.Printf("deskpeer: D3D11 3D cursor compositor %s failed (%v); falling back to CPU staging-patch blend", step, detail)
}

func (cc *d3d11CursorCompositor) ensurePipeline(device *comObject) bool {
	if cc.failed {
		return false
	}
	if cc.vs != nil && cc.ps != nil && cc.cbuf != nil && cc.sampler != nil && cc.rast != nil && cc.blend != nil {
		return true
	}
	if cc.initAttempted || device == nil || device.vtbl == nil {
		cc.failed = true
		return false
	}
	cc.initAttempted = true
	vsBC, psBC, err := loadCapCursorShaderBytecode()
	if err != nil {
		cc.logFailureOnce("shader compile", err)
		cc.failed = true
		return false
	}
	fail := func(step string, hr uintptr) bool {
		cc.logFailureOnce(step, fmt.Sprintf("0x%08x", uint32(hr)))
		logged := cc.loggedFail
		cc.release()
		cc.initAttempted = true
		cc.failed = true
		cc.loggedFail = logged
		return false
	}

	// ID3D11Device::CreateVertexShader (12) & CreatePixelShader (15).
	hr, _, _ := syscall.SyscallN(device.vtbl[12], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&vsBC[0])), uintptr(len(vsBC)), 0, uintptr(unsafe.Pointer(&cc.vs)))
	if !hresultOK(hr) || cc.vs == nil {
		return fail("CreateVertexShader", hr)
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[15], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&psBC[0])), uintptr(len(psBC)), 0, uintptr(unsafe.Pointer(&cc.ps)))
	if !hresultOK(hr) || cc.ps == nil {
		return fail("CreatePixelShader", hr)
	}

	// ID3D11Device::CreateBuffer (3) for 16-byte UV constant buffer.
	cbDesc := d3d11CapBufferDesc{
		ByteWidth: uint32(unsafe.Sizeof(d3d11CursorUVUniforms{})),
		Usage:     d3d11UsageDefault,
		BindFlags: d3d11CapBindConstantBuffer,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[3], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&cbDesc)), 0, uintptr(unsafe.Pointer(&cc.cbuf)))
	if !hresultOK(hr) || cc.cbuf == nil {
		return fail("CreateBuffer", hr)
	}

	// ID3D11Device::CreateSamplerState (23): point-clamp for crisp 1:1 cursor texels.
	sampDesc := d3d11CapSamplerDesc{
		Filter:         0, // D3D11_FILTER_MIN_MAG_MIP_POINT
		AddressU:       3, // D3D11_TEXTURE_ADDRESS_CLAMP
		AddressV:       3,
		AddressW:       3,
		MaxAnisotropy:  1,
		ComparisonFunc: 1, // D3D11_COMPARISON_NEVER
		MaxLOD:         math.MaxFloat32,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[23], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&sampDesc)), uintptr(unsafe.Pointer(&cc.sampler)))
	if !hresultOK(hr) || cc.sampler == nil {
		return fail("CreateSamplerState", hr)
	}

	// ID3D11Device::CreateRasterizerState (22).
	rastDesc := d3d11CapRasterizerDesc{
		FillMode:        3, // D3D11_FILL_SOLID
		CullMode:        1, // D3D11_CULL_NONE
		DepthClipEnable: 1,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[22], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&rastDesc)), uintptr(unsafe.Pointer(&cc.rast)))
	if !hresultOK(hr) || cc.rast == nil {
		return fail("CreateRasterizerState", hr)
	}

	// ID3D11Device::CreateBlendState (20): straight-alpha SRC_ALPHA / INV_SRC_ALPHA.
	var blendDesc d3d11CapBlendDesc
	blendDesc.RenderTarget[0] = d3d11CapRTBlendDesc{
		BlendEnable:           1,
		SrcBlend:              5, // D3D11_BLEND_SRC_ALPHA
		DestBlend:             6, // D3D11_BLEND_INV_SRC_ALPHA
		BlendOp:               1, // D3D11_BLEND_OP_ADD
		SrcBlendAlpha:         2, // D3D11_BLEND_ONE
		DestBlendAlpha:        6, // D3D11_BLEND_INV_SRC_ALPHA
		BlendOpAlpha:          1, // D3D11_BLEND_OP_ADD
		RenderTargetWriteMask: 0x0f,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[20], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&blendDesc)), uintptr(unsafe.Pointer(&cc.blend)))
	if !hresultOK(hr) || cc.blend == nil {
		return fail("CreateBlendState", hr)
	}
	return true
}

func (cc *d3d11CursorCompositor) ensureViewsAndPatch(device, bgraTex, cursorTex *comObject, needW, needH uint32) bool {
	if cc.bgraRTV == nil || cc.bgraRTVTex != bgraTex {
		comRelease(cc.bgraRTV)
		cc.bgraRTV = nil
		cc.bgraRTVTex = nil
		// ID3D11Device::CreateRenderTargetView is slot 9.
		hr, _, _ := syscall.SyscallN(device.vtbl[9], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(bgraTex)), 0, uintptr(unsafe.Pointer(&cc.bgraRTV)))
		if !hresultOK(hr) || cc.bgraRTV == nil {
			return false
		}
		cc.bgraRTVTex = bgraTex
	}
	if cc.cursorSRV == nil || cc.cursorSRVTex != cursorTex {
		cc.invalidateCursorSRV()
		srvDesc := d3d11CapSRVDescTex2D{
			Format:        dxgiFormatBGRA8UNorm,
			ViewDimension: d3d11CapSRVDimensionTex2D,
			MipLevels:     1,
		}
		// ID3D11Device::CreateShaderResourceView is slot 7.
		hr, _, _ := syscall.SyscallN(device.vtbl[7], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(cursorTex)), uintptr(unsafe.Pointer(&srvDesc)), uintptr(unsafe.Pointer(&cc.cursorSRV)))
		if !hresultOK(hr) || cc.cursorSRV == nil {
			return false
		}
		cc.cursorSRVTex = cursorTex
	}
	if cc.patchTex == nil || cc.patchW < needW || cc.patchH < needH {
		comRelease(cc.patchTex)
		cc.patchTex = nil
		pw := max(uint32(64), max(cc.patchW, needW))
		ph := max(uint32(64), max(cc.patchH, needH))
		desc := d3d11Texture2DDesc{
			Width:      pw,
			Height:     ph,
			MipLevels:  1,
			ArraySize:  1,
			Format:     dxgiFormatBGRA8UNorm,
			SampleDesc: dxgiSampleDesc{Count: 1},
			Usage:      d3d11UsageDefault,
			BindFlags:  d3d11BindShaderRes,
		}
		tex, err := createD3D11Texture2D(device, &desc)
		if err != nil || tex == nil {
			cc.patchW, cc.patchH = 0, 0
			return false
		}
		cc.patchTex = tex
		cc.patchW, cc.patchH = pw, ph
	}
	return true
}

// blendCursorOntoDesktopOnWorker saves the desktop patch underneath the cursor,
// hardware-alpha-blends the straight-alpha BGRA cursor onto s.bgraTex, unbinds
// SRV/RTV before VideoProcessorBlt runs, and returns a restore closure that
// copies the saved desktop patch back so pointer-only frames leave zero trail.
func (s *D3D11CaptureStream) blendCursorOntoDesktopOnWorker(px, py, cw, ch int) (restore func(), ok bool) {
	if s.device == nil || s.devCtx == nil || s.bgraTex == nil || s.cursorTex == nil {
		return nil, false
	}
	sl, st, sr, sb, dl, dt, dr, db, vis := clipD3D11CursorRects(
		px, py, cw, ch, s.srcWidth, s.srcHeight, s.srcWidth, s.srcHeight, false,
	)
	if !vis {
		return func() {}, true
	}
	uv, uvOK := computeD3D11CursorQuadUV(sl, st, sr, sb, cw, ch)
	if !uvOK {
		return nil, false
	}
	w := uint32(dr - dl)
	h := uint32(db - dt)
	if !s.cursorComp.ensurePipeline(s.device) || !s.cursorComp.ensureViewsAndPatch(s.device, s.bgraTex, s.cursorTex, w, h) {
		return nil, false
	}

	// 1. Save pristine desktop BGRA patch [dl..dr, dt..db] into patchTex(0,0).
	saveBox := d3d11CapBox{
		Left: uint32(dl), Top: uint32(dt), Front: 0,
		Right: uint32(dr), Bottom: uint32(db), Back: 1,
	}
	_, _, _ = syscall.SyscallN(
		s.devCtx.vtbl[46],
		uintptr(unsafe.Pointer(s.devCtx)),
		uintptr(unsafe.Pointer(s.cursorComp.patchTex)), 0, 0, 0, 0,
		uintptr(unsafe.Pointer(s.bgraTex)), 0,
		uintptr(unsafe.Pointer(&saveBox)),
	)

	// 2. Upload clipped UV bounds and alpha-blend cursor quad onto bgraRTV.
	_, _, _ = syscall.SyscallN(
		s.devCtx.vtbl[48],
		uintptr(unsafe.Pointer(s.devCtx)),
		uintptr(unsafe.Pointer(s.cursorComp.cbuf)), 0, 0,
		uintptr(unsafe.Pointer(&uv)), 0, 0,
	)
	vp := d3d11CapViewport{
		TopLeftX: float32(dl),
		TopLeftY: float32(dt),
		Width:    float32(w),
		Height:   float32(h),
		MinDepth: 0,
		MaxDepth: 1,
	}
	rtvPtr := uintptr(unsafe.Pointer(s.cursorComp.bgraRTV))
	cbPtr := uintptr(unsafe.Pointer(s.cursorComp.cbuf))
	sampPtr := uintptr(unsafe.Pointer(s.cursorComp.sampler))
	srvPtr := uintptr(unsafe.Pointer(s.cursorComp.cursorSRV))

	// Clear optional 3D stages that shared NVENC/driver work may have touched.
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[23], uintptr(unsafe.Pointer(s.devCtx)), 0, 0, 0) // GSSetShader(nil)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[60], uintptr(unsafe.Pointer(s.devCtx)), 0, 0, 0) // HSSetShader(nil)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[64], uintptr(unsafe.Pointer(s.devCtx)), 0, 0, 0) // DSSetShader(nil)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[36], uintptr(unsafe.Pointer(s.devCtx)), 0, 0)    // OMSetDepthStencilState(nil, 0)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[45], uintptr(unsafe.Pointer(s.devCtx)), 0, 0)    // RSSetScissorRects(0, nil)

	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[33], uintptr(unsafe.Pointer(s.devCtx)), 1, uintptr(unsafe.Pointer(&rtvPtr)), 0)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[35], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.cursorComp.blend)), 0, 0xffffffff)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[43], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.cursorComp.rast)))
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[44], uintptr(unsafe.Pointer(s.devCtx)), 1, uintptr(unsafe.Pointer(&vp)))
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[17], uintptr(unsafe.Pointer(s.devCtx)), 0)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[24], uintptr(unsafe.Pointer(s.devCtx)), d3d11CapTopologyTriStrip)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[11], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.cursorComp.vs)), 0, 0)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[7], uintptr(unsafe.Pointer(s.devCtx)), 0, 1, uintptr(unsafe.Pointer(&cbPtr)))
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[9], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.cursorComp.ps)), 0, 0)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[10], uintptr(unsafe.Pointer(s.devCtx)), 0, 1, uintptr(unsafe.Pointer(&sampPtr)))
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[8], uintptr(unsafe.Pointer(s.devCtx)), 0, 1, uintptr(unsafe.Pointer(&srvPtr)))
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[13], uintptr(unsafe.Pointer(s.devCtx)), 4, 0)

	// 3. Unbind SRV/RTV/shaders immediately so VideoProcessorBlt can read
	// s.bgraInView without D3D11 render-target / input-view resource hazard.
	var nullPtr uintptr
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[8], uintptr(unsafe.Pointer(s.devCtx)), 0, 1, uintptr(unsafe.Pointer(&nullPtr)))
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[33], uintptr(unsafe.Pointer(s.devCtx)), 1, uintptr(unsafe.Pointer(&nullPtr)), 0)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[11], uintptr(unsafe.Pointer(s.devCtx)), 0, 0, 0)
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[9], uintptr(unsafe.Pointer(s.devCtx)), 0, 0, 0)

	restored := false
	dstX, dstY := uintptr(uint32(dl)), uintptr(uint32(dt))
	restoreBox := d3d11CapBox{Left: 0, Top: 0, Front: 0, Right: w, Bottom: h, Back: 1}
	return func() {
		if restored || s.devCtx == nil || s.bgraTex == nil || s.cursorComp.patchTex == nil {
			return
		}
		restored = true
		_, _, _ = syscall.SyscallN(
			s.devCtx.vtbl[46],
			uintptr(unsafe.Pointer(s.devCtx)),
			uintptr(unsafe.Pointer(s.bgraTex)), 0, dstX, dstY, 0,
			uintptr(unsafe.Pointer(s.cursorComp.patchTex)), 0,
			uintptr(unsafe.Pointer(&restoreBox)),
		)
	}, true
}

// blendCursorOntoDesktopCPUStagingOnWorker is a driver-independent straight-alpha
// fallback used if the 3D shader compositor cannot initialize (e.g. missing
// d3dcompiler_47.dll or driver rejecting RTV+VPIV on bgraTex). It copies only
// the clipped cursor patch (~4 KB for 32x32) to a tiny reusable staging texture,
// alpha-blends s.cursorBGRA in Go, uploads the blended patch to s.bgraTex via
// UpdateSubresource, and restores the pristine patch after VideoProcessorBlt.
// Unlike 2-stream VideoProcessorBlt, this works identically on NV12, AYUV 4:4:4,
// amd64, and arm64 with zero black box.
func (s *D3D11CaptureStream) blendCursorOntoDesktopCPUStagingOnWorker(px, py, cw, ch int) (restore func(), ok bool) {
	if s.device == nil || s.devCtx == nil || s.bgraTex == nil || len(s.cursorBGRA) < cw*ch*4 {
		return nil, false
	}
	sl, st, sr, sb, dl, dt, dr, db, vis := clipD3D11CursorRects(
		px, py, cw, ch, s.srcWidth, s.srcHeight, s.srcWidth, s.srcHeight, false,
	)
	if !vis {
		return func() {}, true
	}
	pw := int(dr - dl)
	ph := int(db - dt)
	if pw <= 0 || ph <= 0 || int(sr-sl) != pw || int(sb-st) != ph {
		return nil, false
	}
	needW, needH := uint32(pw), uint32(ph)
	if s.cursorComp.cpuStagingTex == nil || s.cursorComp.cpuStagingW < needW || s.cursorComp.cpuStagingH < needH {
		comRelease(s.cursorComp.cpuStagingTex)
		s.cursorComp.cpuStagingTex = nil
		sw := max(uint32(64), max(s.cursorComp.cpuStagingW, needW))
		sh := max(uint32(64), max(s.cursorComp.cpuStagingH, needH))
		desc := d3d11Texture2DDesc{
			Width:          sw,
			Height:         sh,
			MipLevels:      1,
			ArraySize:      1,
			Format:         dxgiFormatBGRA8UNorm,
			SampleDesc:     dxgiSampleDesc{Count: 1},
			Usage:          d3d11UsageStaging,
			BindFlags:      0,
			CPUAccessFlags: d3d11CPUAccessRead,
		}
		stg, err := createD3D11Texture2D(s.device, &desc)
		if err != nil || stg == nil {
			s.cursorComp.cpuStagingW, s.cursorComp.cpuStagingH = 0, 0
			return nil, false
		}
		s.cursorComp.cpuStagingTex = stg
		s.cursorComp.cpuStagingW, s.cursorComp.cpuStagingH = sw, sh
	}

	patchBox := d3d11CapBox{
		Left: uint32(dl), Top: uint32(dt), Front: 0,
		Right: uint32(dr), Bottom: uint32(db), Back: 1,
	}
	_, _, _ = syscall.SyscallN(
		s.devCtx.vtbl[46],
		uintptr(unsafe.Pointer(s.devCtx)),
		uintptr(unsafe.Pointer(s.cursorComp.cpuStagingTex)), 0, 0, 0, 0,
		uintptr(unsafe.Pointer(s.bgraTex)), 0,
		uintptr(unsafe.Pointer(&patchBox)),
	)
	var mapped d3d11MappedSubresource
	hr, _, _ := syscall.SyscallN(
		s.devCtx.vtbl[14],
		uintptr(unsafe.Pointer(s.devCtx)),
		uintptr(unsafe.Pointer(s.cursorComp.cpuStagingTex)), 0, d3d11MapRead, 0,
		uintptr(unsafe.Pointer(&mapped)),
	)
	if !hresultOK(hr) || mapped.PData == nil {
		return nil, false
	}
	pitch := int(mapped.RowPitch)
	rowBytes := pw * 4
	patchBytes := ph * rowBytes
	if pitch < rowBytes {
		_, _, _ = syscall.SyscallN(s.devCtx.vtbl[15], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.cursorComp.cpuStagingTex)), 0)
		return nil, false
	}
	if len(s.cursorComp.savedPatch) < patchBytes {
		s.cursorComp.savedPatch = make([]byte, patchBytes)
	}
	if len(s.cursorComp.blendedPatch) < patchBytes {
		s.cursorComp.blendedPatch = make([]byte, patchBytes)
	}
	srcSlice := unsafe.Slice((*byte)(mapped.PData), pitch*ph)
	saved := s.cursorComp.savedPatch[:patchBytes]
	for row := 0; row < ph; row++ {
		copy(saved[row*rowBytes:(row+1)*rowBytes], srcSlice[row*pitch:row*pitch+rowBytes])
	}
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[15], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.cursorComp.cpuStagingTex)), 0)

	blended := s.cursorComp.blendedPatch[:patchBytes]
	copy(blended, saved)
	if !blendStraightAlphaCursorSubrectBGRA(blended, pw, ph, s.cursorBGRA[:cw*ch*4], cw, ch, int(sl), int(st)) {
		return nil, false
	}
	_, _, _ = syscall.SyscallN(
		s.devCtx.vtbl[48],
		uintptr(unsafe.Pointer(s.devCtx)),
		uintptr(unsafe.Pointer(s.bgraTex)), 0,
		uintptr(unsafe.Pointer(&patchBox)),
		uintptr(unsafe.Pointer(&blended[0])),
		uintptr(rowBytes), 0,
	)

	restored := false
	return func() {
		if restored || s.devCtx == nil || s.bgraTex == nil {
			return
		}
		restored = true
		_, _, _ = syscall.SyscallN(
			s.devCtx.vtbl[48],
			uintptr(unsafe.Pointer(s.devCtx)),
			uintptr(unsafe.Pointer(s.bgraTex)), 0,
			uintptr(unsafe.Pointer(&patchBox)),
			uintptr(unsafe.Pointer(&saved[0])),
			uintptr(rowBytes), 0,
		)
	}, true
}
