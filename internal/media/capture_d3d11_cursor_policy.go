package media

// d3d11CursorUVUniforms holds the 16-byte HLSL constant-buffer payload
// mapping [0..1]x[0..1] cursor quad coordinates to the clipped cursor sub-rect.
type d3d11CursorUVUniforms struct {
	U0 float32
	V0 float32
	U1 float32
	V1 float32
}

// computeD3D11CursorQuadUV converts clipped texel bounds [srcL..srcR, srcT..srcB]
// within a cursorW x cursorH cursor texture into normalized UV coordinates.
func computeD3D11CursorQuadUV(srcL, srcT, srcR, srcB int32, cursorW, cursorH int) (d3d11CursorUVUniforms, bool) {
	if cursorW <= 0 || cursorH <= 0 || srcR <= srcL || srcB <= srcT {
		return d3d11CursorUVUniforms{}, false
	}
	if srcL < 0 || srcT < 0 || int(srcR) > cursorW || int(srcB) > cursorH {
		return d3d11CursorUVUniforms{}, false
	}
	invW := 1.0 / float32(cursorW)
	invH := 1.0 / float32(cursorH)
	return d3d11CursorUVUniforms{
		U0: float32(srcL) * invW,
		V0: float32(srcT) * invH,
		U1: float32(srcR) * invW,
		V1: float32(srcB) * invH,
	}, true
}

// blendStraightAlphaCursorPatchBGRA is the pure-Go reference model for
// D3D11CaptureStream's straight-alpha BGRA cursor compositor
// (SrcBlend=SRC_ALPHA, DestBlend=INV_SRC_ALPHA, SrcBlendAlpha=ONE,
// DestBlendAlpha=INV_SRC_ALPHA). Transparent (0,0,0,0) cursor pixels leave the
// underlying desktop BGRA pixels untouched instead of overwriting them with
// opaque black (0,0,0).
func blendStraightAlphaCursorPatchBGRA(
	dstBGRA []byte,
	dstStride, dstW, dstH int,
	cursorBGRA []byte,
	cursorW, cursorH, px, py int,
) bool {
	if dstW <= 0 || dstH <= 0 || dstStride < dstW*4 || len(dstBGRA) < (dstH-1)*dstStride+dstW*4 {
		return false
	}
	if cursorW <= 0 || cursorH <= 0 || len(cursorBGRA) < cursorW*cursorH*4 {
		return false
	}
	sl, st, sr, sb, dl, dt, dr, db, ok := clipD3D11CursorRects(
		px, py, cursorW, cursorH, dstW, dstH, dstW, dstH, false,
	)
	if !ok {
		return false
	}
	w := int(dr - dl)
	h := int(db - dt)
	if w <= 0 || h <= 0 || int(sr-sl) != w || int(sb-st) != h {
		return false
	}
	for row := 0; row < h; row++ {
		sy := int(st) + row
		dy := int(dt) + row
		for col := 0; col < w; col++ {
			sx := int(sl) + col
			dx := int(dl) + col
			sOff := (sy*cursorW + sx) * 4
			dOff := dy*dstStride + dx*4
			a := uint32(cursorBGRA[sOff+3])
			if a == 0 {
				continue
			}
			if a == 255 {
				dstBGRA[dOff+0] = cursorBGRA[sOff+0]
				dstBGRA[dOff+1] = cursorBGRA[sOff+1]
				dstBGRA[dOff+2] = cursorBGRA[sOff+2]
				dstBGRA[dOff+3] = 255
				continue
			}
			inv := 255 - a
			dstBGRA[dOff+0] = byte((uint32(cursorBGRA[sOff+0])*a + uint32(dstBGRA[dOff+0])*inv + 127) / 255)
			dstBGRA[dOff+1] = byte((uint32(cursorBGRA[sOff+1])*a + uint32(dstBGRA[dOff+1])*inv + 127) / 255)
			dstBGRA[dOff+2] = byte((uint32(cursorBGRA[sOff+2])*a + uint32(dstBGRA[dOff+2])*inv + 127) / 255)
			outA := uint32(255)
			if curA := uint32(dstBGRA[dOff+3]); curA < 255 {
				outA = min(255, a+(curA*inv+127)/255)
			}
			dstBGRA[dOff+3] = byte(outA)
		}
	}
	return true
}
