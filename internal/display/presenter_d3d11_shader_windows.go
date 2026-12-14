//go:build windows

package display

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
	d3d11BindConstantBuffer uint32 = 0x4

	dxgiFormatR8G8UNorm uint32 = 49
	dxgiFormatR8UNorm   uint32 = 61

	d3d11SRVDimensionTex2D uint32 = 4
	d3d11TopologyTriStrip         = 5
)

var (
	modD3DCompiler  = windows.NewLazySystemDLL("d3dcompiler_47.dll")
	procD3DCompile  = modD3DCompiler.NewProc("D3DCompile")
	d3dShaderBCOnce sync.Once
	d3dShaderBC     struct {
		vs     []byte
		psBGRA []byte
		psNV12 []byte
		err    error
	}
)

type d3d11BufferDesc struct {
	ByteWidth           uint32
	Usage               uint32
	BindFlags           uint32
	CPUAccessFlags      uint32
	MiscFlags           uint32
	StructureByteStride uint32
}

type d3d11SRVDescTex2D struct {
	Format          uint32
	ViewDimension   uint32
	MostDetailedMip uint32
	MipLevels       uint32
	_               [2]uint32 // pad to full D3D11_SHADER_RESOURCE_VIEW_DESC union size (24 bytes)
}

type d3d11RTBlendDesc struct {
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

type d3d11BlendDesc struct {
	AlphaToCoverageEnable  int32
	IndependentBlendEnable int32
	RenderTarget           [8]d3d11RTBlendDesc
}

type d3d11RasterizerDesc struct {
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

type d3d11SamplerDesc struct {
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

type d3d11Viewport struct {
	TopLeftX float32
	TopLeftY float32
	Width    float32
	Height   float32
	MinDepth float32
	MaxDepth float32
}

type d3d11ShaderPipeline struct {
	initAttempted bool
	failed        bool

	vs      *comObject
	psBGRA  *comObject
	psNV12  *comObject
	cbuf    *comObject
	sampler *comObject
	rast    *comObject
	blend   *comObject

	// Cached GPU-only SHADER_RESOURCE copy texture + SRVs used when the source
	// MF D3D11VA texture lacks D3D11_BIND_SHADER_RESOURCE (zero CPU readback).
	copyTex  *comObject
	copyFmt  uint32
	copyW    uint32
	copyH    uint32
	copySRV0 *comObject
	copySRV1 *comObject
}

func d3dPtrToUnsafe(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func compileDeskPeerHLSL(entry, target string) ([]byte, error) {
	if err := procD3DCompile.Find(); err != nil {
		return nil, fmt.Errorf("d3dcompiler_47.dll unavailable: %w", err)
	}
	src := []byte(deskpeerD3D11HLSLSource)
	srcName, _ := syscall.BytePtrFromString("deskpeer_presenter.hlsl")
	entryPtr, _ := syscall.BytePtrFromString(entry)
	targetPtr, _ := syscall.BytePtrFromString(target)
	const optimizeLevel3 = uintptr(1 << 15)
	var codeBlob, errBlob *comObject
	hr, _, _ := procD3DCompile.Call(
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
				msg = string(unsafe.Slice((*byte)(d3dPtrToUnsafe(ptr)), sz))
			}
		}
		comRelease(codeBlob)
		return nil, fmt.Errorf("D3DCompile(%s/%s) failed: %s", entry, target, msg)
	}
	defer comRelease(codeBlob)
	// ID3DBlob::GetBufferPointer is slot 3; GetBufferSize is slot 4.
	ptr, _, _ := syscall.SyscallN(codeBlob.vtbl[3], uintptr(unsafe.Pointer(codeBlob)))
	sz, _, _ := syscall.SyscallN(codeBlob.vtbl[4], uintptr(unsafe.Pointer(codeBlob)))
	if ptr == 0 || sz == 0 {
		return nil, fmt.Errorf("D3DCompile(%s/%s) returned empty bytecode", entry, target)
	}
	return append([]byte(nil), unsafe.Slice((*byte)(d3dPtrToUnsafe(ptr)), sz)...), nil
}

func loadDeskPeerShaderBytecode() ([]byte, []byte, []byte, error) {
	d3dShaderBCOnce.Do(func() {
		var err error
		if d3dShaderBC.vs, err = compileDeskPeerHLSL("deskpeer_vs", "vs_4_0"); err != nil {
			d3dShaderBC.err = err
			return
		}
		if d3dShaderBC.psBGRA, err = compileDeskPeerHLSL("deskpeer_ps_bgra", "ps_4_0"); err != nil {
			d3dShaderBC.err = err
			return
		}
		if d3dShaderBC.psNV12, err = compileDeskPeerHLSL("deskpeer_ps_nv12", "ps_4_0"); err != nil {
			d3dShaderBC.err = err
			return
		}
	})
	return d3dShaderBC.vs, d3dShaderBC.psBGRA, d3dShaderBC.psNV12, d3dShaderBC.err
}

func (sp *d3d11ShaderPipeline) releaseCopyResources() {
	comRelease(sp.copySRV1)
	sp.copySRV1 = nil
	comRelease(sp.copySRV0)
	sp.copySRV0 = nil
	comRelease(sp.copyTex)
	sp.copyTex = nil
	sp.copyFmt = 0
	sp.copyW = 0
	sp.copyH = 0
}

func (sp *d3d11ShaderPipeline) release() {
	sp.releaseCopyResources()
	comRelease(sp.blend)
	sp.blend = nil
	comRelease(sp.rast)
	sp.rast = nil
	comRelease(sp.sampler)
	sp.sampler = nil
	comRelease(sp.cbuf)
	sp.cbuf = nil
	comRelease(sp.psNV12)
	sp.psNV12 = nil
	comRelease(sp.psBGRA)
	sp.psBGRA = nil
	comRelease(sp.vs)
	sp.vs = nil
	sp.initAttempted = false
	sp.failed = false
}

func (sp *d3d11ShaderPipeline) ensure(device *comObject) error {
	if sp.failed {
		return fmt.Errorf("d3d11 3D shader pipeline unavailable")
	}
	if sp.vs != nil && sp.psBGRA != nil && sp.psNV12 != nil && sp.cbuf != nil && sp.sampler != nil && sp.rast != nil && sp.blend != nil {
		return nil
	}
	if sp.initAttempted {
		sp.failed = true
		return fmt.Errorf("d3d11 3D shader pipeline unavailable")
	}
	sp.initAttempted = true
	if device == nil || device.vtbl == nil {
		sp.failed = true
		return ErrPresenterNotInitialized
	}
	vsBC, psBGRABC, psNV12BC, err := loadDeskPeerShaderBytecode()
	if err != nil {
		sp.failed = true
		log.Printf("windowsPresenter: D3D11 3D shader compilation failed (falling back to VideoProcessorBlt): %v", err)
		return err
	}

	fail := func(step string, hr uintptr) error {
		sp.release()
		sp.initAttempted = true
		sp.failed = true
		err := fmt.Errorf("%s failed: 0x%08x", step, uint32(hr))
		log.Printf("windowsPresenter: D3D11 3D shader init %v (falling back to VideoProcessorBlt)", err)
		return err
	}

	// ID3D11Device::CreateVertexShader is slot 12.
	hr, _, _ := syscall.SyscallN(device.vtbl[12], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&vsBC[0])), uintptr(len(vsBC)), 0, uintptr(unsafe.Pointer(&sp.vs)))
	if !hresultOK(hr) || sp.vs == nil {
		return fail("CreateVertexShader", hr)
	}
	// ID3D11Device::CreatePixelShader is slot 15.
	hr, _, _ = syscall.SyscallN(device.vtbl[15], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&psBGRABC[0])), uintptr(len(psBGRABC)), 0, uintptr(unsafe.Pointer(&sp.psBGRA)))
	if !hresultOK(hr) || sp.psBGRA == nil {
		return fail("CreatePixelShader(bgra)", hr)
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[15], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&psNV12BC[0])), uintptr(len(psNV12BC)), 0, uintptr(unsafe.Pointer(&sp.psNV12)))
	if !hresultOK(hr) || sp.psNV12 == nil {
		return fail("CreatePixelShader(nv12)", hr)
	}

	// ID3D11Device::CreateBuffer is slot 3.
	cbDesc := d3d11BufferDesc{
		ByteWidth: uint32(unsafe.Sizeof(d3d11ShaderUniforms{})),
		Usage:     d3d11UsageDefault,
		BindFlags: d3d11BindConstantBuffer,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[3], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&cbDesc)), 0, uintptr(unsafe.Pointer(&sp.cbuf)))
	if !hresultOK(hr) || sp.cbuf == nil {
		return fail("CreateBuffer(cbuf)", hr)
	}

	// ID3D11Device::CreateSamplerState is slot 23.
	sampDesc := d3d11SamplerDesc{
		Filter:         0x15, // D3D11_FILTER_MIN_MAG_MIP_LINEAR
		AddressU:       3,    // D3D11_TEXTURE_ADDRESS_CLAMP
		AddressV:       3,
		AddressW:       3,
		MaxAnisotropy:  1,
		ComparisonFunc: 1, // D3D11_COMPARISON_NEVER
		MaxLOD:         math.MaxFloat32,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[23], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&sampDesc)), uintptr(unsafe.Pointer(&sp.sampler)))
	if !hresultOK(hr) || sp.sampler == nil {
		return fail("CreateSamplerState", hr)
	}

	// ID3D11Device::CreateRasterizerState is slot 22.
	rastDesc := d3d11RasterizerDesc{
		FillMode:        3, // D3D11_FILL_SOLID
		CullMode:        1, // D3D11_CULL_NONE
		DepthClipEnable: 1,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[22], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&rastDesc)), uintptr(unsafe.Pointer(&sp.rast)))
	if !hresultOK(hr) || sp.rast == nil {
		return fail("CreateRasterizerState", hr)
	}

	// ID3D11Device::CreateBlendState is slot 20.
	// Populate D3D11_DEFAULT blend enum values (ONE / ZERO / ADD) even with
	// BlendEnable=0 so strict D3D11 validation / Wine / DXVK never reject 0.
	var blendDesc d3d11BlendDesc
	blendDesc.RenderTarget[0] = d3d11RTBlendDesc{
		SrcBlend:              2, // D3D11_BLEND_ONE
		DestBlend:             1, // D3D11_BLEND_ZERO
		BlendOp:               1, // D3D11_BLEND_OP_ADD
		SrcBlendAlpha:         2, // D3D11_BLEND_ONE
		DestBlendAlpha:        1, // D3D11_BLEND_ZERO
		BlendOpAlpha:          1, // D3D11_BLEND_OP_ADD
		RenderTargetWriteMask: 0x0f,
	}
	hr, _, _ = syscall.SyscallN(device.vtbl[20], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&blendDesc)), uintptr(unsafe.Pointer(&sp.blend)))
	if !hresultOK(hr) || sp.blend == nil {
		return fail("CreateBlendState", hr)
	}
	return nil
}

func createD3D11SRV2D(device *comObject, resPtr uintptr, format uint32) (*comObject, error) {
	desc := d3d11SRVDescTex2D{
		Format:          format,
		ViewDimension:   d3d11SRVDimensionTex2D,
		MostDetailedMip: 0,
		MipLevels:       1,
	}
	var srv *comObject
	// ID3D11Device::CreateShaderResourceView is slot 7.
	hr, _, _ := syscall.SyscallN(device.vtbl[7], uintptr(unsafe.Pointer(device)), resPtr, uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&srv)))
	if !hresultOK(hr) || srv == nil {
		return nil, fmt.Errorf("CreateShaderResourceView(fmt=%d) failed: 0x%08x", format, uint32(hr))
	}
	return srv, nil
}

func (sp *d3d11ShaderPipeline) ensureCopyTexture(device *comObject, fmtCode, w, h uint32) error {
	if sp.copyTex != nil && sp.copyFmt == fmtCode && sp.copyW == w && sp.copyH == h && sp.copySRV0 != nil {
		if fmtCode != dxgiFormatNV12 || sp.copySRV1 != nil {
			return nil
		}
	}
	sp.releaseCopyResources()
	desc := d3d11Texture2DDesc{
		Width:      w,
		Height:     h,
		MipLevels:  1,
		ArraySize:  1,
		Format:     fmtCode,
		SampleDesc: dxgiSampleDesc{Count: 1},
		Usage:      d3d11UsageDefault,
		BindFlags:  d3d11BindShaderRes,
	}
	var tex *comObject
	// ID3D11Device::CreateTexture2D is slot 5.
	hr, _, _ := syscall.SyscallN(device.vtbl[5], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&tex)))
	if !hresultOK(hr) || tex == nil {
		return fmt.Errorf("CreateTexture2D(shaderCopy fmt=%d) failed: 0x%08x", fmtCode, uint32(hr))
	}
	texPtr := uintptr(unsafe.Pointer(tex))
	if fmtCode == dxgiFormatNV12 {
		ySRV, err := createD3D11SRV2D(device, texPtr, dxgiFormatR8UNorm)
		if err != nil {
			comRelease(tex)
			return err
		}
		uvSRV, err := createD3D11SRV2D(device, texPtr, dxgiFormatR8G8UNorm)
		if err != nil {
			comRelease(ySRV)
			comRelease(tex)
			return err
		}
		sp.copySRV0 = ySRV
		sp.copySRV1 = uvSRV
	} else {
		srv, err := createD3D11SRV2D(device, texPtr, fmtCode)
		if err != nil {
			comRelease(tex)
			return err
		}
		sp.copySRV0 = srv
	}
	sp.copyTex = tex
	sp.copyFmt = fmtCode
	sp.copyW = w
	sp.copyH = h
	return nil
}

// shaderBlitLocked renders NV12 or BGRA textures via the 3D pixel shader path
// (16-tap Catmull-Rom + CAS + visible aperture crop), completely avoiding
// ID3D11VideoContext::VideoProcessorBlt contention with MF D3D11VA decoding.
func (p *windowsPresenter) shaderBlitLocked(
	srcTexPtr uintptr,
	backBuf *comObject,
	srcDesc d3d11Texture2DDesc,
	visW, visH int,
	srcRect, dstRect rectI,
	fullRange, bt601 bool,
) error {
	if srcDesc.Format != dxgiFormatNV12 && srcDesc.Format != dxgiFormatBGRA8UNorm && srcDesc.Format != dxgiFormatRGBA8UNorm {
		return fmt.Errorf("shader path unsupported format %d", srcDesc.Format)
	}
	if err := p.shader.ensure(p.device); err != nil {
		return err
	}

	var srv0, srv1 *comObject
	var releaseTempSRVs bool
	if (srcDesc.BindFlags & d3d11BindShaderRes) != 0 {
		if srcDesc.Format == dxgiFormatNV12 {
			ySRV, errY := createD3D11SRV2D(p.device, srcTexPtr, dxgiFormatR8UNorm)
			if errY == nil {
				uvSRV, errUV := createD3D11SRV2D(p.device, srcTexPtr, dxgiFormatR8G8UNorm)
				if errUV == nil {
					srv0, srv1 = ySRV, uvSRV
					releaseTempSRVs = true
				} else {
					comRelease(ySRV)
				}
			}
		} else {
			if s, errS := createD3D11SRV2D(p.device, srcTexPtr, srcDesc.Format); errS == nil {
				srv0 = s
				releaseTempSRVs = true
			}
		}
	}
	if srv0 == nil {
		// Source MF decoded texture was created without D3D11_BIND_SHADER_RESOURCE:
		// perform a fast on-GPU VRAM copy into our cached SRV-bindable texture.
		if err := p.shader.ensureCopyTexture(p.device, srcDesc.Format, srcDesc.Width, srcDesc.Height); err != nil {
			return err
		}
		// ID3D11DeviceContext::CopySubresourceRegion is slot 46.
		_, _, _ = syscall.SyscallN(
			p.devCtx.vtbl[46],
			uintptr(unsafe.Pointer(p.devCtx)),
			uintptr(unsafe.Pointer(p.shader.copyTex)), 0, 0, 0, 0,
			srcTexPtr, 0, 0,
		)
		srv0 = p.shader.copySRV0
		srv1 = p.shader.copySRV1
	}
	if releaseTempSRVs {
		defer func() {
			comRelease(srv1)
			comRelease(srv0)
		}()
	}

	var rtv *comObject
	// ID3D11Device::CreateRenderTargetView is slot 9.
	hr, _, _ := syscall.SyscallN(p.device.vtbl[9], uintptr(unsafe.Pointer(p.device)), uintptr(unsafe.Pointer(backBuf)), 0, uintptr(unsafe.Pointer(&rtv)))
	if !hresultOK(hr) || rtv == nil {
		return fmt.Errorf("CreateRenderTargetView(backBuf) failed: 0x%08x", uint32(hr))
	}
	defer comRelease(rtv)

	if dstRect.X > 0 || dstRect.Y > 0 || dstRect.W < p.bufW || dstRect.H < p.bufH {
		black := [4]float32{0, 0, 0, 1}
		// ID3D11DeviceContext::ClearRenderTargetView is slot 50.
		_, _, _ = syscall.SyscallN(p.devCtx.vtbl[50], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(rtv)), uintptr(unsafe.Pointer(&black[0])))
	}

	sharpen := d3d11ShaderSharpenStrength(srcRect.W, srcRect.H, dstRect.W, dstRect.H)
	uniforms := computeD3D11ShaderUniforms(
		p.bufW, p.bufH,
		int(srcDesc.Width), int(srcDesc.Height),
		visW, visH,
		srcRect, dstRect,
		sharpen, fullRange, bt601,
	)
	// ID3D11DeviceContext::UpdateSubresource is slot 48.
	_, _, _ = syscall.SyscallN(
		p.devCtx.vtbl[48],
		uintptr(unsafe.Pointer(p.devCtx)),
		uintptr(unsafe.Pointer(p.shader.cbuf)), 0, 0,
		uintptr(unsafe.Pointer(&uniforms)), 0, 0,
	)

	ps := p.shader.psBGRA
	srvs := [2]uintptr{uintptr(unsafe.Pointer(srv0)), 0}
	srvCount := uintptr(1)
	if srcDesc.Format == dxgiFormatNV12 {
		ps = p.shader.psNV12
		srvs[1] = uintptr(unsafe.Pointer(srv1))
		srvCount = 2
	}

	vp := d3d11Viewport{Width: float32(p.bufW), Height: float32(p.bufH), MaxDepth: 1}
	rtvPtr := uintptr(unsafe.Pointer(rtv))
	cbPtr := uintptr(unsafe.Pointer(p.shader.cbuf))
	sampPtr := uintptr(unsafe.Pointer(p.shader.sampler))

	// Bind 3D pipeline state on immediate context (MyGo-verified D3D11 vtable slots).
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[33], uintptr(unsafe.Pointer(p.devCtx)), 1, uintptr(unsafe.Pointer(&rtvPtr)), 0)                 // OMSetRenderTargets
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[35], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(p.shader.blend)), 0, 0xffffffff) // OMSetBlendState
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[43], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(p.shader.rast)))                 // RSSetState
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[44], uintptr(unsafe.Pointer(p.devCtx)), 1, uintptr(unsafe.Pointer(&vp)))                        // RSSetViewports
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[17], uintptr(unsafe.Pointer(p.devCtx)), 0)                                                      // IASetInputLayout(nil)
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[24], uintptr(unsafe.Pointer(p.devCtx)), d3d11TopologyTriStrip)                                  // IASetPrimitiveTopology
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[11], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(p.shader.vs)), 0, 0)             // VSSetShader
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[7], uintptr(unsafe.Pointer(p.devCtx)), 0, 1, uintptr(unsafe.Pointer(&cbPtr)))                   // VSSetConstantBuffers
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[9], uintptr(unsafe.Pointer(p.devCtx)), uintptr(unsafe.Pointer(ps)), 0, 0)                       // PSSetShader
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[16], uintptr(unsafe.Pointer(p.devCtx)), 0, 1, uintptr(unsafe.Pointer(&cbPtr)))                  // PSSetConstantBuffers
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[10], uintptr(unsafe.Pointer(p.devCtx)), 0, 1, uintptr(unsafe.Pointer(&sampPtr)))                // PSSetSamplers
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[8], uintptr(unsafe.Pointer(p.devCtx)), 0, srvCount, uintptr(unsafe.Pointer(&srvs[0])))          // PSSetShaderResources
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[13], uintptr(unsafe.Pointer(p.devCtx)), 4, 0)                                                   // Draw(4, 0)

	// Unbind SRVs and RTV immediately so ResizeBuffers never hits DXGI_ERROR_INVALID_CALL
	// and MF/decoder textures are never held bound in the context.
	var nullSRVs [2]uintptr
	var nullRTV uintptr
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[8], uintptr(unsafe.Pointer(p.devCtx)), 0, srvCount, uintptr(unsafe.Pointer(&nullSRVs[0])))
	_, _, _ = syscall.SyscallN(p.devCtx.vtbl[33], uintptr(unsafe.Pointer(p.devCtx)), 1, uintptr(unsafe.Pointer(&nullRTV)), 0)
	return nil
}
