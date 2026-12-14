package display

import "math"

// childSwapChainPolicy describes the DXGI Flip-Discard configuration for a
// DWM-composed WS_CHILD presenter HWND. Child HWNDs cannot enter independent
// flip / tearing mode, so DXGI_SWAP_CHAIN_FLAG_ALLOW_TEARING and
// DXGI_PRESENT_ALLOW_TEARING must remain disabled; BufferCount=3 without an
// unwaited FRAME_LATENCY_WAITABLE_OBJECT avoids DWM Present stalls.
type childSwapChainPolicy struct {
	BufferCount  uint32
	Flags        uint32
	AllowTearing bool
}

func d3d11ChildSwapChainPolicy() childSwapChainPolicy {
	return childSwapChainPolicy{
		BufferCount:  3,
		Flags:        0,
		AllowTearing: false,
	}
}

// d3d11ShaderUniforms matches cbuffer DeskPeerUniforms (64 bytes, 4x16-byte
// aligned registers) in the Windows D3D11 Catmull-Rom + CAS HLSL shaders.
type d3d11ShaderUniforms struct {
	NDCRect     [4]float32 // left, bottom, right, top in NDC [-1, 1]
	UVRect      [4]float32 // u0, v0, u1, v1 normalized to backing texture dimensions
	TexSize     [2]float32 // backing texture dimensions (texW, texH)
	VisMaxTexel [2]float32 // visible aperture clamp (visW-1, visH-1)
	Sharpen     float32
	IsFullRange int32
	IsBT601     int32
	Pad0        int32
}

// d3d11ShaderSharpenStrength matches the macOS Metal presenter and MyGo sharp
// video shader: 0 on 1:1 native pixel presentation, 0.28 when upscaling (e.g.
// 105% Windows display scale), and 0.15 when downscaling.
func d3d11ShaderSharpenStrength(srcW, srcH, dstW, dstH int) float32 {
	if srcW <= 1 || srcH <= 1 || dstW <= 1 || dstH <= 1 {
		return 0
	}
	if math.Abs(float64(dstW-srcW)) <= 1.5 && math.Abs(float64(dstH-srcH)) <= 1.5 {
		return 0
	}
	if dstW > srcW+1 || dstH > srcH+1 {
		return 0.28
	}
	return 0.15
}

// computeD3D11ShaderUniforms builds the NDC quad, texture-normalized UV crop
// rectangle, and visible texel clamp so a macroblock-aligned backing texture
// (e.g. 1920x1088 NV12) renders strictly its visible aperture (1920x1080) with
// zero vertical squash and zero Catmull-Rom / chroma bleed from padded rows.
func computeD3D11ShaderUniforms(
	vpW, vpH int,
	texW, texH int,
	visW, visH int,
	srcRect, dstRect rectI,
	sharpen float32,
	fullRange, bt601 bool,
) d3d11ShaderUniforms {
	if vpW <= 0 {
		vpW = 1
	}
	if vpH <= 0 {
		vpH = 1
	}
	if visW <= 0 {
		visW = max(texW, 1)
	}
	if visH <= 0 {
		visH = max(texH, 1)
	}
	if texW < visW {
		texW = visW
	}
	if texH < visH {
		texH = visH
	}
	vw := float32(vpW)
	vh := float32(vpH)
	tw := float32(texW)
	th := float32(texH)

	var u d3d11ShaderUniforms
	u.NDCRect[0] = -1.0 + 2.0*(float32(dstRect.X)/vw)
	u.NDCRect[1] = 1.0 - 2.0*(float32(dstRect.Y+dstRect.H)/vh)
	u.NDCRect[2] = -1.0 + 2.0*(float32(dstRect.X+dstRect.W)/vw)
	u.NDCRect[3] = 1.0 - 2.0*(float32(dstRect.Y)/vh)

	u.UVRect[0] = float32(srcRect.X) / tw
	u.UVRect[1] = float32(srcRect.Y) / th
	u.UVRect[2] = float32(srcRect.X+srcRect.W) / tw
	u.UVRect[3] = float32(srcRect.Y+srcRect.H) / th

	u.TexSize[0] = tw
	u.TexSize[1] = th
	u.VisMaxTexel[0] = float32(max(visW-1, 0))
	u.VisMaxTexel[1] = float32(max(visH-1, 0))
	u.Sharpen = sharpen
	if fullRange {
		u.IsFullRange = 1
	}
	if bt601 {
		u.IsBT601 = 1
	}
	return u
}

// deskpeerD3D11HLSLSource provides 16-tap Bicubic Catmull-Rom + anti-ringing
// CAS sharpening for BGRA and biplanar NV12 (R8_UNORM + R8G8_UNORM) surfaces,
// matching internal/display/presenter_darwin_shader.h and
// cmd/deskpeer/session_video_shader.go while avoiding ID3D11VideoContext
// contention with Media Foundation's D3D11VA hardware decoder.
const deskpeerD3D11HLSLSource = `
cbuffer DeskPeerUniforms : register(b0) {
    float4 ndcRect;
    float4 uvRect;
    float2 texSize;
    float2 visMaxTexel;
    float  sharpen;
    int    isFullRange;
    int    isBT601;
    int    pad0;
};

struct VSOut {
    float4 pos : SV_Position;
    float2 uv  : TEXCOORD0;
};

VSOut deskpeer_vs(uint vid : SV_VertexID) {
    VSOut o;
    float px = ((vid & 1u) != 0u) ? ndcRect.z : ndcRect.x;
    float py = ((vid & 2u) != 0u) ? ndcRect.y : ndcRect.w;
    float ux = ((vid & 1u) != 0u) ? uvRect.z : uvRect.x;
    float uy = ((vid & 2u) != 0u) ? uvRect.w : uvRect.y;
    o.pos = float4(px, py, 0.0f, 1.0f);
    o.uv = float2(ux, uy);
    return o;
}

float4 catmullWeights(float t) {
    float t2 = t * t;
    float t3 = t2 * t;
    return float4(
        -0.5f * t + t2 - 0.5f * t3,
        1.0f - 2.5f * t2 + 1.5f * t3,
        0.5f * t + 2.0f * t2 - 1.5f * t3,
        -0.5f * t2 + 0.5f * t3
    );
}

float3 ycbcrToRGB(float yIn, float2 uvIn) {
    float y = yIn;
    float cb = uvIn.x - (128.0f / 255.0f);
    float cr = uvIn.y - (128.0f / 255.0f);
    if (isFullRange == 0) {
        y = (yIn - (16.0f / 255.0f)) * (255.0f / 219.0f);
        cb = cb * (255.0f / 224.0f);
        cr = cr * (255.0f / 224.0f);
    }
    y = max(y, 0.0f);
    float3 rgb;
    if (isBT601 != 0) {
        rgb.r = y + 1.402f * cr;
        rgb.g = y - 0.344136f * cb - 0.714136f * cr;
        rgb.b = y + 1.772f * cb;
    } else {
        rgb.r = y + 1.5748f * cr;
        rgb.g = y - 0.187324f * cb - 0.468124f * cr;
        rgb.b = y + 1.8556f * cb;
    }
    return saturate(rgb);
}

Texture2D tex0 : register(t0);
Texture2D tex1 : register(t1);
SamplerState samp0 : register(s0);

float3 loadRGBClamped(float2 p) {
    int2 c = int2(clamp(p, float2(0.0f, 0.0f), visMaxTexel));
    return tex0.Load(int3(c, 0)).rgb;
}

float loadLumaClamped(float2 p) {
    int2 c = int2(clamp(p, float2(0.0f, 0.0f), visMaxTexel));
    return tex0.Load(int3(c, 0)).r;
}

float4 deskpeer_ps_bgra(VSOut inp) : SV_Target {
    float2 safeMinUV = float2(0.5f, 0.5f) / texSize;
    float2 safeMaxUV = (visMaxTexel + float2(0.5f, 0.5f)) / texSize;
    float2 clampedUV = clamp(inp.uv, safeMinUV, safeMaxUV);
    if (sharpen <= 0.001f || visMaxTexel.x < 1.0f || visMaxTexel.y < 1.0f) {
        return float4(tex0.SampleLevel(samp0, clampedUV, 0.0f).rgb, 1.0f);
    }
    float2 src = inp.uv * texSize - float2(0.5f, 0.5f);
    float2 p0 = floor(src);
    float2 f = src - p0;
    float4 wx = catmullWeights(f.x);
    float4 wy = catmullWeights(f.y);
    float3 r0 = loadRGBClamped(p0 + float2(-1, -1)) * wx.x +
                loadRGBClamped(p0 + float2( 0, -1)) * wx.y +
                loadRGBClamped(p0 + float2( 1, -1)) * wx.z +
                loadRGBClamped(p0 + float2( 2, -1)) * wx.w;
    float3 t11 = loadRGBClamped(p0 + float2(0, 0));
    float3 t21 = loadRGBClamped(p0 + float2(1, 0));
    float3 r1 = loadRGBClamped(p0 + float2(-1, 0)) * wx.x +
                t11 * wx.y + t21 * wx.z +
                loadRGBClamped(p0 + float2( 2, 0)) * wx.w;
    float3 t12 = loadRGBClamped(p0 + float2(0, 1));
    float3 t22 = loadRGBClamped(p0 + float2(1, 1));
    float3 r2 = loadRGBClamped(p0 + float2(-1, 1)) * wx.x +
                t12 * wx.y + t22 * wx.z +
                loadRGBClamped(p0 + float2( 2, 1)) * wx.w;
    float3 r3 = loadRGBClamped(p0 + float2(-1, 2)) * wx.x +
                loadRGBClamped(p0 + float2( 0, 2)) * wx.y +
                loadRGBClamped(p0 + float2( 1, 2)) * wx.z +
                loadRGBClamped(p0 + float2( 2, 2)) * wx.w;
    float3 cr = r0 * wy.x + r1 * wy.y + r2 * wy.z + r3 * wy.w;
    float3 mn = min(min(t11, t21), min(t12, t22));
    float3 mx = max(max(t11, t21), max(t12, t22));
    float3 bil = lerp(lerp(t11, t21, f.x), lerp(t12, t22, f.x), f.y);
    float sharp = clamp(sharpen, 0.0f, 0.5f);
    float3 outRGB = cr + sharp * (cr - bil);
    float3 margin = (mx - mn) * (0.08f + 0.18f * sharp);
    outRGB = clamp(outRGB, max(float3(0.0f, 0.0f, 0.0f), mn - margin), min(float3(1.0f, 1.0f, 1.0f), mx + margin));
    return float4(outRGB, 1.0f);
}

float4 deskpeer_ps_nv12(VSOut inp) : SV_Target {
    // NV12 chroma plane is half-resolution (texSize/2), so half a chroma texel
    // is 1.0/texSize; clamping chromaUV to [1/texSize, visMaxTexel/texSize] lands
    // on the exact center of the last visible chroma texel (e.g. 539.5/544 for
    // 1080 inside 1088) so 4:2:0 bilinear filtering never bleeds padded rows.
    float2 safeLumaMinUV = float2(0.5f, 0.5f) / texSize;
    float2 safeLumaMaxUV = (visMaxTexel + float2(0.5f, 0.5f)) / texSize;
    float2 safeChromaMinUV = float2(1.0f, 1.0f) / texSize;
    float2 safeChromaMaxUV = max(safeChromaMinUV, visMaxTexel / texSize);
    float2 chromaUV = clamp(inp.uv, safeChromaMinUV, safeChromaMaxUV);
    float2 chroma = tex1.SampleLevel(samp0, chromaUV, 0.0f).rg;
    if (sharpen <= 0.001f || visMaxTexel.x < 1.0f || visMaxTexel.y < 1.0f) {
        float2 lumaUV = clamp(inp.uv, safeLumaMinUV, safeLumaMaxUV);
        float y = tex0.SampleLevel(samp0, lumaUV, 0.0f).r;
        return float4(ycbcrToRGB(y, chroma), 1.0f);
    }
    float2 src = inp.uv * texSize - float2(0.5f, 0.5f);
    float2 p0 = floor(src);
    float2 f = src - p0;
    float4 wx = catmullWeights(f.x);
    float4 wy = catmullWeights(f.y);
    float r0 = loadLumaClamped(p0 + float2(-1, -1)) * wx.x +
               loadLumaClamped(p0 + float2( 0, -1)) * wx.y +
               loadLumaClamped(p0 + float2( 1, -1)) * wx.z +
               loadLumaClamped(p0 + float2( 2, -1)) * wx.w;
    float t11 = loadLumaClamped(p0 + float2(0, 0));
    float t21 = loadLumaClamped(p0 + float2(1, 0));
    float r1 = loadLumaClamped(p0 + float2(-1, 0)) * wx.x +
               t11 * wx.y + t21 * wx.z +
               loadLumaClamped(p0 + float2( 2, 0)) * wx.w;
    float t12 = loadLumaClamped(p0 + float2(0, 1));
    float t22 = loadLumaClamped(p0 + float2(1, 1));
    float r2 = loadLumaClamped(p0 + float2(-1, 1)) * wx.x +
               t12 * wx.y + t22 * wx.z +
               loadLumaClamped(p0 + float2( 2, 1)) * wx.w;
    float r3 = loadLumaClamped(p0 + float2(-1, 2)) * wx.x +
               loadLumaClamped(p0 + float2( 0, 2)) * wx.y +
               loadLumaClamped(p0 + float2( 1, 2)) * wx.z +
               loadLumaClamped(p0 + float2( 2, 2)) * wx.w;
    float cr = r0 * wy.x + r1 * wy.y + r2 * wy.z + r3 * wy.w;
    float mn = min(min(t11, t21), min(t12, t22));
    float mx = max(max(t11, t21), max(t12, t22));
    float bil = lerp(lerp(t11, t21, f.x), lerp(t12, t22, f.x), f.y);
    float sharp = clamp(sharpen, 0.0f, 0.5f);
    float yOut = cr + sharp * (cr - bil);
    float margin = (mx - mn) * (0.08f + 0.18f * sharp);
    yOut = clamp(yOut, max(0.0f, mn - margin), min(1.0f, mx + margin));
    return float4(ycbcrToRGB(yOut, chroma), 1.0f);
}
`
