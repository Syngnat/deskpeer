package main

import (
	"math"
	"os"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"syngnat.top/deskpeer/internal/capture"
)

// sharpVideoShaderSource implements a single-pass 16-tap Bicubic Catmull-Rom
// resampler with anti-ringing Contrast-Adaptive Sharpening (CAS) in MyGo Kage.
//
// Why image0At instead of image0Sample:
// In MyGo v0.10, image0Sample expands to 4 texel fetches in software IR, so
// direct image0At on the 4x4 Catmull-Rom stencil uses 16 fetches total while
// exposing the exact center 2x2 neighborhood in registers for free anti-ringing
// envelope clamping and high-frequency detail restoration.
const sharpVideoShaderSource = `package main

var Sharpen float

func catmullWeights(t float) vec4 {
	t2 := t * t
	t3 := t2 * t
	return vec4(
		-0.5*t+t2-0.5*t3,
		1.0-2.5*t2+1.5*t3,
		0.5*t+2.0*t2-1.5*t3,
		-0.5*t2+0.5*t3,
	)
}

func sampleClamped(p vec2, hi vec2) vec3 {
	return image0At(clamp(p, vec2(0.0, 0.0), hi)).rgb
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := image0Size()
	rsize := rectSize()
	if size.x <= 0.0 || size.y <= 0.0 || rsize.x <= 0.0 || rsize.y <= 0.0 {
		return vec4(0.0, 0.0, 0.0, 1.0)
	}
	hi := size - vec2(1.0, 1.0)
	uv := pos / rsize
	src := uv*size - vec2(0.5, 0.5)
	p0 := floor(src)
	f := src - p0

	wx := catmullWeights(f.x)
	wy := catmullWeights(f.y)

	r0 := sampleClamped(p0+vec2(-1.0, -1.0), hi)*wx.x +
		sampleClamped(p0+vec2(0.0, -1.0), hi)*wx.y +
		sampleClamped(p0+vec2(1.0, -1.0), hi)*wx.z +
		sampleClamped(p0+vec2(2.0, -1.0), hi)*wx.w

	t11 := sampleClamped(p0+vec2(0.0, 0.0), hi)
	t21 := sampleClamped(p0+vec2(1.0, 0.0), hi)
	r1 := sampleClamped(p0+vec2(-1.0, 0.0), hi)*wx.x +
		t11*wx.y +
		t21*wx.z +
		sampleClamped(p0+vec2(2.0, 0.0), hi)*wx.w

	t12 := sampleClamped(p0+vec2(0.0, 1.0), hi)
	t22 := sampleClamped(p0+vec2(1.0, 1.0), hi)
	r2 := sampleClamped(p0+vec2(-1.0, 1.0), hi)*wx.x +
		t12*wx.y +
		t22*wx.z +
		sampleClamped(p0+vec2(2.0, 1.0), hi)*wx.w

	r3 := sampleClamped(p0+vec2(-1.0, 2.0), hi)*wx.x +
		sampleClamped(p0+vec2(0.0, 2.0), hi)*wx.y +
		sampleClamped(p0+vec2(1.0, 2.0), hi)*wx.z +
		sampleClamped(p0+vec2(2.0, 2.0), hi)*wx.w

	cr := r0*wy.x + r1*wy.y + r2*wy.z + r3*wy.w

	// Anti-ringing envelope + mild detail boost (CAS-like unsharp using the
	// difference between cubic and bilinear interpolation of the same 2x2 cell).
	mn := min(min(t11, t21), min(t12, t22))
	mx := max(max(t11, t21), max(t12, t22))
	bil := mix(mix(t11, t21, f.x), mix(t12, t22, f.x), f.y)

	sharp := clamp(Sharpen, 0.0, 0.5)
	out := cr + sharp*(cr-bil)

	// Allow controlled micro-contrast overshoot scaled by local contrast span
	// so thin 1px text recovers crisp edges without halo artifacts on flat areas.
	span := mx - mn
	margin := span * (0.08 + 0.18*sharp)
	loBound := max(vec3(0.0, 0.0, 0.0), mn-margin)
	hiBound := min(vec3(1.0, 1.0, 1.0), mx+margin)
	out = clamp(out, loBound, hiBound)

	return vec4(out, 1.0)
}
`

var (
	sharpVideoShaderOnce        sync.Once
	sharpVideoShaderPrewarmOnce sync.Once
	sharpVideoShaderProg        *shader.Shader
	sharpVideoShaderErr         error
	sharpVideoSharpenHandle     shader.Uniform
)

func getSharpVideoShader() (*shader.Shader, shader.Uniform, error) {
	sharpVideoShaderOnce.Do(func() {
		sharpVideoShaderProg, sharpVideoShaderErr = shader.Compile(sharpVideoShaderSource)
		if sharpVideoShaderErr == nil && sharpVideoShaderProg != nil {
			sharpVideoSharpenHandle = sharpVideoShaderProg.Uniform("Sharpen")
		}
	})
	return sharpVideoShaderProg, sharpVideoSharpenHandle, sharpVideoShaderErr
}

// prewarmSharpVideoShaderAsync compiles sharpVideoShaderSource (and triggers
// Windows d3d11.PrecompileEffect) on a background goroutine once per process
// when a live GPU desktop session opens, preventing a 100ms-1s D3DCompile stall
// on the very first top-bar click that falls back from Direct Display to MyGo.
func prewarmSharpVideoShaderAsync() {
	sharpVideoShaderPrewarmOnce.Do(func() {
		go func() {
			_, _, _ = getSharpVideoShader()
		}()
	})
}

// shouldUseSharpVideoShader reports whether the video frame should be rendered
// through the GPU Catmull-Rom + CAS shader instead of MyGo's default bilinear
// sampler. True 1:1 presentation on a native physical panel bypasses the shader
// completely for bit-exact zero-overhead blitting.
func shouldUseSharpVideoShader(srcW, srcH int, drawPhysW, drawPhysH float64, panel capture.DisplayPanelInfo) bool {
	if srcW <= 1 || srcH <= 1 || drawPhysW <= 1 || drawPhysH <= 1 {
		return false
	}
	if panel.IsVirtuallyDownscaled() {
		return true
	}
	return math.Abs(drawPhysW-float64(srcW)) > 1.5 || math.Abs(drawPhysH-float64(srcH)) > 1.5
}

// videoShaderSharpenStrength selects a calibrated anti-ringing sharpening gain
// based on whether the display pipeline upscales, downscales, or goes through
// macOS non-native HiDPI virtual downscaling.
func videoShaderSharpenStrength(srcW, srcH int, drawPhysW, drawPhysH float64, panel capture.DisplayPanelInfo) float32 {
	if !shouldUseSharpVideoShader(srcW, srcH, drawPhysW, drawPhysH, panel) {
		return 0
	}
	if panel.IsVirtuallyDownscaled() {
		return 0.38
	}
	if drawPhysW > float64(srcW)+1.5 || drawPhysH > float64(srcH)+1.5 {
		return 0.28
	}
	return 0.15
}

// computeVideoStageDrawRect returns the destination DIP rect for the video frame
// inside stage rect r, matching ui.Contain / ui.FillBox / sessionFitActual.
func computeVideoStageDrawRect(r ui.Rect, srcW, srcH, fitMode int, actualDipW, actualDipH, panX, panY float32, dpr float64) (dst ui.Rect, clip bool) {
	if r.W <= 0 || r.H <= 0 || srcW <= 0 || srcH <= 0 {
		return r, false
	}
	switch fitMode {
	case sessionFitActual:
		if actualDipW > 0 && actualDipH > 0 {
			offX, offY := computeActualPixelPlacementSnapped(r.W, r.H, actualDipW, actualDipH, panX, panY, dpr)
			return ui.Rect{X: r.X + offX, Y: r.Y + offY, W: actualDipW, H: actualDipH}, true
		}
		return r, false
	case sessionFitFill:
		return r, false
	default:
		scale := math.Min(float64(r.W)/float64(srcW), float64(r.H)/float64(srcH))
		drawW := float32(float64(srcW) * scale)
		drawH := float32(float64(srcH) * scale)
		offX := (r.W - drawW) / 2
		offY := (r.H - drawH) / 2
		if dpr > 0 {
			offX = float32(math.Round(float64(offX)*dpr) / dpr)
			offY = float32(math.Round(float64(offY)*dpr) / dpr)
		}
		return ui.Rect{X: r.X + offX, Y: r.Y + offY, W: drawW, H: drawH}, false
	}
}

func (cs *controllerSession) sharpVideoShaderAllowed() bool {
	if cs == nil {
		return false
	}
	if cs.forceSharpShader {
		return true
	}
	if os.Getenv("MYGO_GPU") == "0" || os.Getenv("DESKPEER_SHARP_SHADER") == "0" {
		return false
	}
	if cs.app == nil {
		return false
	}
	win := cs.app.sessionWin.Load()
	return win != nil && !win.IsDestroyed()
}

func (cs *controllerSession) drawVideoBitmapSharp(p *ui.Painter, stageRect, dstRect ui.Rect, clip bool, srcW, srcH int, sharpen float32) bool {
	prog, sharpenUniform, err := getSharpVideoShader()
	if err != nil || prog == nil || cs.bitmap == nil {
		return false
	}

	srcBitmap := cs.bitmap
	if cs.bitmapIsYUV.Load() {
		// MyGo v0.10 ui/shader binds only texture slot 5 (RGBA / luma plane)
		// and does not bind NV12 chroma slot 10, so blit NV12 1:1 into a
		// GPU-resident BGRA canvas once per decoded video frame before sampling.
		gen := cs.bitmapFrameGen.Load()
		if cs.shaderYUVCanvas == nil {
			cs.shaderYUVCanvas = ui.NewCanvas(srcW, srcH)
			cs.shaderYUVCanvasGen = 0
		} else if cw, ch := cs.shaderYUVCanvas.Size(); cw != srcW || ch != srcH {
			cs.shaderYUVCanvas = ui.NewCanvas(srcW, srcH)
			cs.shaderYUVCanvasGen = 0
		}
		if cs.shaderYUVCanvasGen != gen || gen == 0 {
			cs.shaderYUVCanvas.Draw(p, func(cp *ui.Painter) {
				cp.Image(cs.bitmap, ui.Rect{W: float32(srcW), H: float32(srcH)}, ui.FillBox)
			})
			cs.shaderYUVCanvasGen = gen
		}
		srcBitmap = cs.shaderYUVCanvas.Bitmap()
	}

	if cs.shaderValues == nil {
		cs.shaderValues = prog.NewValues()
	}
	cs.shaderValues.Float(sharpenUniform, sharpen)
	opts := shader.Options{
		Images: [4]*ui.Bitmap{srcBitmap},
		Values: cs.shaderValues,
	}
	if clip {
		p.Clip(stageRect, 0, func() {
			prog.Draw(p, dstRect, opts)
		})
		return true
	}
	prog.Draw(p, dstRect, opts)
	return true
}
