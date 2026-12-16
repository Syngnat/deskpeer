package agentapp

import (
	"runtime"
	"sync"
)

func runParallelScaledRows(dstW, dstH int, alignEven bool, fn func(startY, endY int)) {
	workers := 1
	pixels := dstW * dstH
	if pixels >= 1280*720 && dstH >= 16 {
		workers = 4
		if pixels >= 1920*1080 {
			if procs := runtime.GOMAXPROCS(0); procs > workers {
				workers = min(procs, 8)
			}
		}
	}
	if workers == 1 {
		fn(0, dstH)
		return
	}
	var rowsPerWorker int
	if alignEven {
		rowsPerWorker = (dstH/workers + 1) &^ 1
		if rowsPerWorker < 2 {
			rowsPerWorker = 2
		}
	} else {
		rowsPerWorker = (dstH + workers - 1) / workers
	}
	var wg sync.WaitGroup
	for y0 := 0; y0 < dstH; y0 += rowsPerWorker {
		y1 := min(y0+rowsPerWorker, dstH)
		wg.Add(1)
		go func(startY, endY int) {
			defer wg.Done()
			fn(startY, endY)
		}(y0, y1)
	}
	wg.Wait()
}

func bgraToNV12Scaled(src []byte, srcW, srcH int, dst []byte, dstW, dstH int) {
	if dstW <= 0 || dstH <= 0 || srcW <= 0 || srcH <= 0 {
		return
	}
	if srcW == dstW && srcH == dstH && (dstW&1) == 0 && (dstH&1) == 0 {
		runParallelScaledRows(dstW, dstH, true, func(startY, endY int) {
			bgraToNV12ExactRows(src, dst, dstW, dstH, startY, endY)
		})
		return
	}
	runParallelScaledRows(dstW, dstH, true, func(startY, endY int) {
		bgraToNV12ScaledRows(src, srcW, srcH, dst, dstW, dstH, startY, endY)
	})
}

func bgraToNV12ExactRows(src, dst []byte, w, h, startY, endY int) {
	stride := w * 4
	ySize := w * h
	if len(src) < stride*h || len(dst) < ySize+w*(h/2) {
		return
	}
	yPlane := dst[:ySize]
	uvPlane := dst[ySize:]
	for y := startY; y < endY; y += 2 {
		s0 := src[y*stride : (y+1)*stride]
		s1 := src[(y+1)*stride : (y+2)*stride]
		y0 := yPlane[y*w : (y+1)*w]
		y1 := yPlane[(y+1)*w : (y+2)*w]
		uv := uvPlane[(y>>1)*w : ((y>>1)+1)*w]
		for x := 0; x < w; x += 2 {
			sx := x << 2
			_ = s0[sx+6]
			_ = s1[sx+6]
			_ = y0[x+1]
			_ = y1[x+1]
			_ = uv[x+1]

			b0 := int(s0[sx])
			g0 := int(s0[sx+1])
			r0 := int(s0[sx+2])
			y0[x] = byte(((47*r0 + 157*g0 + 16*b0 + 128) >> 8) + 16)
			uv[x] = byte(((-26*r0 - 86*g0 + 112*b0 + 128) >> 8) + 128)
			uv[x+1] = byte(((112*r0 - 102*g0 - 10*b0 + 128) >> 8) + 128)

			b1 := int(s0[sx+4])
			g1 := int(s0[sx+5])
			r1 := int(s0[sx+6])
			y0[x+1] = byte(((47*r1 + 157*g1 + 16*b1 + 128) >> 8) + 16)

			b2 := int(s1[sx])
			g2 := int(s1[sx+1])
			r2 := int(s1[sx+2])
			y1[x] = byte(((47*r2 + 157*g2 + 16*b2 + 128) >> 8) + 16)

			b3 := int(s1[sx+4])
			g3 := int(s1[sx+5])
			r3 := int(s1[sx+6])
			y1[x+1] = byte(((47*r3 + 157*g3 + 16*b3 + 128) >> 8) + 16)
		}
	}
}

func bgraToNV12ScaledRows(src []byte, srcW, srcH int, dst []byte, dstW, dstH, startY, endY int) {
	srcStride := srcW * 4
	ySize := dstW * dstH
	yPlane := dst[:ySize]
	uvPlane := dst[ySize:]
	for y := startY; y < endY; y++ {
		sy := y * srcH / dstH
		sRow := sy * srcStride
		dRow := y * dstW
		for x := 0; x < dstW; x++ {
			sx := x * srcW / dstW
			off := sRow + sx*4
			b := int(src[off])
			g := int(src[off+1])
			r := int(src[off+2])
			yVal := ((47*r + 157*g + 16*b + 128) >> 8) + 16
			if yVal < 16 {
				yVal = 16
			} else if yVal > 235 {
				yVal = 235
			}
			yPlane[dRow+x] = byte(yVal)
			if (y&1) == 0 && (x&1) == 0 {
				uVal := ((-26*r - 86*g + 112*b + 128) >> 8) + 128
				vVal := ((112*r - 102*g - 10*b + 128) >> 8) + 128
				if uVal < 16 {
					uVal = 16
				} else if uVal > 240 {
					uVal = 240
				}
				if vVal < 16 {
					vVal = 16
				} else if vVal > 240 {
					vVal = 240
				}
				uvOff := (y>>1)*dstW + x
				uvPlane[uvOff] = byte(uVal)
				uvPlane[uvOff+1] = byte(vVal)
			}
		}
	}
}

func bgraToYUV420PScaled(src []byte, srcW, srcH int, dst []byte, dstW, dstH int) {
	if dstW <= 0 || dstH <= 0 || srcW <= 0 || srcH <= 0 || (dstW&1) != 0 || (dstH&1) != 0 {
		return
	}
	if srcW == dstW && srcH == dstH {
		runParallelScaledRows(dstW, dstH, true, func(startY, endY int) {
			bgraToYUV420PExactRows(src, dst, dstW, dstH, startY, endY)
		})
		return
	}
	runParallelScaledRows(dstW, dstH, true, func(startY, endY int) {
		bgraToYUV420PScaledRows(src, srcW, srcH, dst, dstW, dstH, startY, endY)
	})
}

func bgraToYUV420PExactRows(src, dst []byte, w, h, startY, endY int) {
	stride := w * 4
	ySize := w * h
	halfW := w >> 1
	uvPlaneSize := halfW * (h >> 1)
	if len(src) < stride*h || len(dst) < ySize+2*uvPlaneSize {
		return
	}
	yPlane := dst[:ySize]
	uPlane := dst[ySize : ySize+uvPlaneSize]
	vPlane := dst[ySize+uvPlaneSize : ySize+2*uvPlaneSize]
	for y := startY; y < endY; y += 2 {
		s0 := src[y*stride : (y+1)*stride]
		s1 := src[(y+1)*stride : (y+2)*stride]
		y0 := yPlane[y*w : (y+1)*w]
		y1 := yPlane[(y+1)*w : (y+2)*w]
		uRow := uPlane[(y>>1)*halfW : ((y>>1)+1)*halfW]
		vRow := vPlane[(y>>1)*halfW : ((y>>1)+1)*halfW]
		_ = uRow[halfW-1]
		_ = vRow[halfW-1]
		for x := 0; x < w; x += 2 {
			sx := x << 2
			cx := x >> 1
			_ = s0[sx+6]
			_ = s1[sx+6]
			_ = y0[x+1]
			_ = y1[x+1]

			b0 := int(s0[sx])
			g0 := int(s0[sx+1])
			r0 := int(s0[sx+2])
			y0[x] = byte(((47*r0 + 157*g0 + 16*b0 + 128) >> 8) + 16)
			uRow[cx] = byte(((-26*r0 - 86*g0 + 112*b0 + 128) >> 8) + 128)
			vRow[cx] = byte(((112*r0 - 102*g0 - 10*b0 + 128) >> 8) + 128)

			b1 := int(s0[sx+4])
			g1 := int(s0[sx+5])
			r1 := int(s0[sx+6])
			y0[x+1] = byte(((47*r1 + 157*g1 + 16*b1 + 128) >> 8) + 16)

			b2 := int(s1[sx])
			g2 := int(s1[sx+1])
			r2 := int(s1[sx+2])
			y1[x] = byte(((47*r2 + 157*g2 + 16*b2 + 128) >> 8) + 16)

			b3 := int(s1[sx+4])
			g3 := int(s1[sx+5])
			r3 := int(s1[sx+6])
			y1[x+1] = byte(((47*r3 + 157*g3 + 16*b3 + 128) >> 8) + 16)
		}
	}
}

func bgraToYUV420PScaledRows(src []byte, srcW, srcH int, dst []byte, dstW, dstH, startY, endY int) {
	srcStride := srcW * 4
	ySize := dstW * dstH
	halfW := dstW >> 1
	uvPlaneSize := halfW * (dstH >> 1)
	if len(dst) < ySize+2*uvPlaneSize {
		return
	}
	yPlane := dst[:ySize]
	uPlane := dst[ySize : ySize+uvPlaneSize]
	vPlane := dst[ySize+uvPlaneSize : ySize+2*uvPlaneSize]
	for y := startY; y < endY; y++ {
		sy := y * srcH / dstH
		sRow := sy * srcStride
		dRow := y * dstW
		for x := 0; x < dstW; x++ {
			sx := x * srcW / dstW
			off := sRow + sx*4
			b := int(src[off])
			g := int(src[off+1])
			r := int(src[off+2])
			yVal := ((47*r + 157*g + 16*b + 128) >> 8) + 16
			if yVal < 16 {
				yVal = 16
			} else if yVal > 235 {
				yVal = 235
			}
			yPlane[dRow+x] = byte(yVal)
			if (y&1) == 0 && (x&1) == 0 {
				uVal := ((-26*r - 86*g + 112*b + 128) >> 8) + 128
				vVal := ((112*r - 102*g - 10*b + 128) >> 8) + 128
				if uVal < 16 {
					uVal = 16
				} else if uVal > 240 {
					uVal = 240
				}
				if vVal < 16 {
					vVal = 16
				} else if vVal > 240 {
					vVal = 240
				}
				uvOff := (y>>1)*halfW + (x >> 1)
				uPlane[uvOff] = byte(uVal)
				vPlane[uvOff] = byte(vVal)
			}
		}
	}
}

func scaleBGRAScaled(src []byte, srcW, srcH int, dst []byte, dstW, dstH int) {
	if dstW <= 0 || dstH <= 0 || srcW <= 0 || srcH <= 0 {
		return
	}
	if srcW == dstW && srcH == dstH {
		copy(dst, src)
		return
	}
	runParallelScaledRows(dstW, dstH, false, func(startY, endY int) {
		srcStride := srcW * 4
		dstStride := dstW * 4
		for y := startY; y < endY; y++ {
			sy := y * srcH / dstH
			sRow := sy * srcStride
			dRow := y * dstStride
			for x := 0; x < dstW; x++ {
				sx := x * srcW / dstW
				sOff := sRow + sx*4
				dOff := dRow + x*4
				dst[dOff] = src[sOff]
				dst[dOff+1] = src[sOff+1]
				dst[dOff+2] = src[sOff+2]
				dst[dOff+3] = src[sOff+3]
			}
		}
	})
}

func bgraToAYUVScaled(src []byte, srcW, srcH int, dst []byte, dstW, dstH int) {
	if dstW <= 0 || dstH <= 0 || srcW <= 0 || srcH <= 0 {
		return
	}
	if srcW == dstW && srcH == dstH {
		runParallelScaledRows(dstW, dstH, false, func(startY, endY int) {
			bgraToAYUVExactRows(src, dst, dstW, dstH, startY, endY)
		})
		return
	}
	runParallelScaledRows(dstW, dstH, false, func(startY, endY int) {
		bgraToAYUVScaledRows(src, srcW, srcH, dst, dstW, dstH, startY, endY)
	})
}

func bgraToAYUVExactRows(src, dst []byte, w, h, startY, endY int) {
	stride := w * 4
	if len(src) < stride*h || len(dst) < stride*h {
		return
	}
	for y := startY; y < endY; y++ {
		sRow := src[y*stride : (y+1)*stride]
		dRow := dst[y*stride : (y+1)*stride]
		for off := 0; off < stride; off += 4 {
			_ = sRow[off+2]
			_ = dRow[off+3]
			b := int(sRow[off])
			g := int(sRow[off+1])
			r := int(sRow[off+2])
			dRow[off] = byte(((112*r - 102*g - 10*b + 128) >> 8) + 128)
			dRow[off+1] = byte(((-26*r - 86*g + 112*b + 128) >> 8) + 128)
			dRow[off+2] = byte(((47*r + 157*g + 16*b + 128) >> 8) + 16)
			dRow[off+3] = 255
		}
	}
}

func bgraToAYUVScaledRows(src []byte, srcW, srcH int, dst []byte, dstW, dstH, startY, endY int) {
	srcStride := srcW * 4
	dstStride := dstW * 4
	for y := startY; y < endY; y++ {
		sy := y * srcH / dstH
		sRow := sy * srcStride
		dRow := y * dstStride
		for x := 0; x < dstW; x++ {
			sx := x * srcW / dstW
			sOff := sRow + sx*4
			b := int(src[sOff])
			g := int(src[sOff+1])
			r := int(src[sOff+2])
			yVal := ((47*r + 157*g + 16*b + 128) >> 8) + 16
			uVal := ((-26*r - 86*g + 112*b + 128) >> 8) + 128
			vVal := ((112*r - 102*g - 10*b + 128) >> 8) + 128
			dOff := dRow + x*4
			dst[dOff] = byte(vVal)
			dst[dOff+1] = byte(uVal)
			dst[dOff+2] = byte(yVal)
			dst[dOff+3] = 255
		}
	}
}
