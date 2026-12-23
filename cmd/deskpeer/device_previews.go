package main

import (
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"syngnat.top/deskpeer/internal/client"
)

const (
	devicePreviewInterval = 10 * time.Second
	// The Workbench hero preview pane renders up to ~780x520 pt (~1560x1040
	// physical px on 2x Retina displays). Keep previews at 1600x1000 so text
	// stays crisp on HiDPI panels (L-029 / L-200); memory is reclaimed when
	// hiding the main window to the tray instead of blurring previews.
	devicePreviewMaxWidth  = 1600
	devicePreviewMaxHeight = 1000
	// Only remove unreferenced disk previews older than 24h after loading a
	// non-empty account device list so temporary/guest previews are never
	// deleted prematurely.
	staleDevicePreviewMinAge = 24 * time.Hour
)

type devicePreviewState struct {
	Bitmap     *ui.Bitmap
	CapturedAt time.Time
}

func (a *app) preloadDevicePreviews(email string, devices []client.Device) {
	email = strings.TrimSpace(email)
	if email == "" || len(devices) == 0 {
		return
	}
	list := append([]client.Device(nil), devices...)
	go func() {
		pruneStaleDevicePreviews(email, list, time.Now())
		loaded := make(map[string]devicePreviewState)
		for _, device := range list {
			if preview, ok := loadDevicePreview(email, device.ID); ok {
				loaded[device.ID] = preview
			}
		}
		if len(loaded) == 0 {
			return
		}
		a.update(func() {
			if a.mainWinHidden.Load() || !strings.EqualFold(strings.TrimSpace(a.user.Email), email) {
				return
			}
			if a.devicePreviews == nil {
				a.devicePreviews = make(map[string]devicePreviewState)
			}
			for deviceID, preview := range loaded {
				current, ok := a.devicePreviews[deviceID]
				if !ok || preview.CapturedAt.After(current.CapturedAt) {
					a.devicePreviews[deviceID] = preview
				}
			}
		})
	}()
}

func (a *app) devicePreview(deviceID string) (devicePreviewState, bool) {
	if a.devicePreviews == nil {
		return devicePreviewState{}, false
	}
	preview, ok := a.devicePreviews[deviceID]
	if !ok || preview.Bitmap == nil {
		return devicePreviewState{}, false
	}
	return preview, true
}

func (a *app) storeDevicePreview(email, deviceID string, src image.Image) {
	if src == nil {
		return
	}
	thumbnail := scaleDevicePreview(src)
	bitmap := ui.NewBitmap(thumbnail)
	now := time.Now()
	email = strings.TrimSpace(email)
	if email != "" {
		if path, err := devicePreviewPath(email, deviceID); err == nil {
			_ = writeDevicePreview(path, thumbnail)
		}
	}
	a.update(func() {
		if a.mainWinHidden.Load() {
			return
		}
		if email != "" && !strings.EqualFold(strings.TrimSpace(a.user.Email), email) {
			return
		}
		if a.devicePreviews == nil {
			a.devicePreviews = make(map[string]devicePreviewState)
		}
		a.devicePreviews[deviceID] = devicePreviewState{Bitmap: bitmap, CapturedAt: now}
	})
}

func loadDevicePreview(email, deviceID string) (devicePreviewState, bool) {
	path, err := devicePreviewPath(email, deviceID)
	if err != nil {
		return devicePreviewState{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return devicePreviewState{}, false
	}
	bitmap, err := ui.DecodeBitmapScaled(data, devicePreviewMaxWidth)
	if err != nil {
		return devicePreviewState{}, false
	}
	info, err := os.Stat(path)
	if err != nil {
		return devicePreviewState{}, false
	}
	return devicePreviewState{Bitmap: bitmap, CapturedAt: info.ModTime()}, true
}

func devicePreviewDir(email string) (string, error) {
	root := strings.TrimSpace(os.Getenv("DESKPEER_PREVIEW_DIR"))
	if root == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(dir, "DeskPeer", "previews")
	}
	accountHash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return filepath.Join(root, hex.EncodeToString(accountHash[:8])), nil
}

func devicePreviewFileName(deviceID string) string {
	deviceHash := sha256.Sum256([]byte(strings.TrimSpace(deviceID)))
	return hex.EncodeToString(deviceHash[:16]) + ".jpg"
}

func devicePreviewPath(email, deviceID string) (string, error) {
	dir, err := devicePreviewDir(email)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, devicePreviewFileName(deviceID)), nil
}

// pruneStaleDevicePreviews removes aged preview JPEGs for devices that are no
// longer in the account's loaded device list. It is a no-op if email or devices
// is empty, and preserves files newer than staleDevicePreviewMinAge.
func pruneStaleDevicePreviews(email string, devices []client.Device, now time.Time) int {
	email = strings.TrimSpace(email)
	if email == "" || len(devices) == 0 {
		return 0
	}
	dir, err := devicePreviewDir(email)
	if err != nil {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	keep := make(map[string]struct{}, len(devices))
	for _, device := range devices {
		if id := strings.TrimSpace(device.ID); id != "" {
			keep[devicePreviewFileName(id)] = struct{}{}
		}
	}
	if len(keep) == 0 {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".jpg") || strings.HasPrefix(name, ".") {
			continue
		}
		if _, ok := keep[name]; ok {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) < staleDevicePreviewMinAge {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err == nil {
			removed++
		}
	}
	return removed
}

func writeDevicePreview(path string, src image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".preview-*.jpg")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if err := jpeg.Encode(tmp, src, &jpeg.Options{Quality: 90}); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err == nil {
		return nil
	}
	_ = os.Remove(path)
	return os.Rename(tmpPath, path)
}

func scaleDevicePreview(src image.Image) image.Image {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return src
	}
	scale := min(
		float64(devicePreviewMaxWidth)/float64(width),
		float64(devicePreviewMaxHeight)/float64(height),
		1,
	)
	if scale >= 1 {
		return src
	}
	dstWidth := max(1, int(float64(width)*scale))
	dstHeight := max(1, int(float64(height)*scale))
	dst := image.NewRGBA(image.Rect(0, 0, dstWidth, dstHeight))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, xdraw.Over, nil)
	return dst
}

func (cs *controllerSession) reservePreviewCapture() bool {
	cs.previewMu.Lock()
	defer cs.previewMu.Unlock()
	now := time.Now()
	if !cs.lastPreviewAt.IsZero() && now.Sub(cs.lastPreviewAt) < devicePreviewInterval {
		return false
	}
	cs.lastPreviewAt = now
	return true
}

func cloneYUVImage(src *ui.YUVImage) *ui.YUVImage {
	if src == nil || src.Width <= 0 || src.Height <= 0 {
		return nil
	}
	sw, sh := src.Width, src.Height
	chromaW, chromaH := (sw+1)/2, (sh+1)/2
	if src.Strides[0] < sw || len(src.Planes[0]) < src.Strides[0]*(sh-1)+sw {
		return nil
	}
	ySize := sw * sh
	cSize := chromaW * chromaH
	var buf []byte
	var planes [3][]byte
	var strides [3]int

	switch src.Format {
	case ui.NV12:
		uvStride := 2 * chromaW
		if src.Strides[1] < uvStride || len(src.Planes[1]) < src.Strides[1]*(chromaH-1)+uvStride {
			return nil
		}
		buf = make([]byte, ySize+2*cSize)
		uvDst := buf[ySize:]
		for y := 0; y < chromaH; y++ {
			copy(uvDst[y*uvStride:y*uvStride+uvStride], src.Planes[1][y*src.Strides[1]:y*src.Strides[1]+uvStride])
		}
		planes = [3][]byte{buf[:ySize], uvDst, nil}
		strides = [3]int{sw, uvStride, 0}
	case ui.I420:
		if src.Strides[1] < chromaW || len(src.Planes[1]) < src.Strides[1]*(chromaH-1)+chromaW ||
			src.Strides[2] < chromaW || len(src.Planes[2]) < src.Strides[2]*(chromaH-1)+chromaW {
			return nil
		}
		buf = make([]byte, ySize+2*cSize)
		uDst := buf[ySize : ySize+cSize]
		vDst := buf[ySize+cSize:]
		for y := 0; y < chromaH; y++ {
			copy(uDst[y*chromaW:y*chromaW+chromaW], src.Planes[1][y*src.Strides[1]:y*src.Strides[1]+chromaW])
			copy(vDst[y*chromaW:y*chromaW+chromaW], src.Planes[2][y*src.Strides[2]:y*src.Strides[2]+chromaW])
		}
		planes = [3][]byte{buf[:ySize], uDst, vDst}
		strides = [3]int{sw, chromaW, chromaW}
	default:
		return nil
	}

	yDst := buf[:ySize]
	for y := 0; y < sh; y++ {
		copy(yDst[y*sw:y*sw+sw], src.Planes[0][y*src.Strides[0]:y*src.Strides[0]+sw])
	}
	return &ui.YUVImage{
		Format:    src.Format,
		Width:     sw,
		Height:    sh,
		Planes:    planes,
		Strides:   strides,
		Matrix:    src.Matrix,
		FullRange: src.FullRange,
	}
}

func cloneRGBAPreview(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if src.Stride == dst.Stride && bounds.Min == (image.Point{}) && len(src.Pix) >= len(dst.Pix) {
		copy(dst.Pix, src.Pix[:len(dst.Pix)])
		return dst
	}
	for y := 0; y < h; y++ {
		srcOff := src.PixOffset(bounds.Min.X, bounds.Min.Y+y)
		copy(dst.Pix[y*dst.Stride:(y+1)*dst.Stride], src.Pix[srcOff:srcOff+dst.Stride])
	}
	return dst
}

// captureOwnedFramePreview transfers ownership of a previously-presented frame
// buffer (no longer read by MyGo) to a background preview thumbnail worker with
// zero synchronous full-frame copy on videoDisplayLoop or the UI main thread.
// When it returns true, the background worker recycles frame back to videoFree;
// when it returns false, the caller remains responsible for recycling frame.
func (cs *controllerSession) captureOwnedFramePreview(frame *decodedVideoFrame) bool {
	if cs == nil || cs.app == nil || frame == nil || (frame.image == nil && (frame.rgba == nil || len(frame.rgba.Pix) == 0)) {
		return false
	}
	if !cs.reservePreviewCapture() {
		return false
	}
	if !cs.previewBusy.CompareAndSwap(false, true) {
		return false
	}
	owner, deviceID := cs.previewOwner, cs.targetID
	go func() {
		defer cs.previewBusy.Store(false)
		defer cs.recycleVideoBuffer(frame)
		if frame.rgba != nil {
			thumb := scaleDevicePreview(frame.rgba)
			// When <= devicePreviewMaxWidth x devicePreviewMaxHeight,
			// scaleDevicePreview returns frame.rgba verbatim and ui.NewBitmap
			// aliases RGBA.Pix without copying. Detach into an independent
			// RGBA buffer here in the background worker before defer recycles
			// frame.buffer back into cs.videoFree.
			if thumb == frame.rgba {
				thumb = cloneRGBAPreview(frame.rgba)
			}
			if thumb == nil {
				return
			}
			cs.app.storeDevicePreview(owner, deviceID, thumb)
			return
		}
		img := yuvImageToThumbnail(frame.image, devicePreviewMaxWidth, devicePreviewMaxHeight)
		if img == nil {
			return
		}
		cs.app.storeDevicePreview(owner, deviceID, img)
	}()
	return true
}

func (cs *controllerSession) captureYUVPreview(src *ui.YUVImage) {
	if src == nil || !cs.reservePreviewCapture() {
		return
	}
	if !cs.previewBusy.CompareAndSwap(false, true) {
		return
	}
	cloned := cloneYUVImage(src)
	if cloned == nil {
		cs.previewBusy.Store(false)
		return
	}
	owner, deviceID := cs.previewOwner, cs.targetID
	go func() {
		defer cs.previewBusy.Store(false)
		img := yuvImageToThumbnail(cloned, devicePreviewMaxWidth, devicePreviewMaxHeight)
		if img == nil {
			return
		}
		cs.app.storeDevicePreview(owner, deviceID, img)
	}()
}

func (cs *controllerSession) captureRGBAPreview(src *image.RGBA) {
	if src == nil || len(src.Pix) == 0 || !cs.reservePreviewCapture() {
		return
	}
	if !cs.previewBusy.CompareAndSwap(false, true) {
		return
	}
	clone := image.NewRGBA(src.Bounds())
	copy(clone.Pix, src.Pix)
	owner, deviceID := cs.previewOwner, cs.targetID
	go func() {
		defer cs.previewBusy.Store(false)
		cs.app.storeDevicePreview(owner, deviceID, clone)
	}()
}

func (cs *controllerSession) captureImagePreview(src image.Image) {
	if src == nil || !cs.reservePreviewCapture() {
		return
	}
	owner, deviceID := cs.previewOwner, cs.targetID
	go cs.app.storeDevicePreview(owner, deviceID, src)
}

func yuvImageToImage(src *ui.YUVImage) image.Image {
	if src == nil || src.Width <= 0 || src.Height <= 0 {
		return nil
	}
	width, height := src.Width, src.Height
	chromaWidth, chromaHeight := (width+1)/2, (height+1)/2
	if len(src.Planes[0]) < src.Strides[0]*(height-1)+width {
		return nil
	}
	dst := image.NewYCbCr(image.Rect(0, 0, width, height), image.YCbCrSubsampleRatio420)
	for y := 0; y < height; y++ {
		srcRow := src.Planes[0][y*src.Strides[0] : y*src.Strides[0]+width]
		copy(dst.Y[y*dst.YStride:y*dst.YStride+width], srcRow)
	}
	switch src.Format {
	case ui.I420:
		if len(src.Planes[1]) < src.Strides[1]*(chromaHeight-1)+chromaWidth ||
			len(src.Planes[2]) < src.Strides[2]*(chromaHeight-1)+chromaWidth {
			return nil
		}
		for y := 0; y < chromaHeight; y++ {
			copy(dst.Cb[y*dst.CStride:y*dst.CStride+chromaWidth], src.Planes[1][y*src.Strides[1]:y*src.Strides[1]+chromaWidth])
			copy(dst.Cr[y*dst.CStride:y*dst.CStride+chromaWidth], src.Planes[2][y*src.Strides[2]:y*src.Strides[2]+chromaWidth])
		}
	case ui.NV12:
		if len(src.Planes[1]) < src.Strides[1]*(chromaHeight-1)+2*chromaWidth {
			return nil
		}
		for y := 0; y < chromaHeight; y++ {
			row := src.Planes[1][y*src.Strides[1] : y*src.Strides[1]+2*chromaWidth]
			for x := 0; x < chromaWidth; x++ {
				dst.Cb[y*dst.CStride+x] = row[2*x]
				dst.Cr[y*dst.CStride+x] = row[2*x+1]
			}
		}
	default:
		return nil
	}
	return dst
}

func yuvImageToThumbnail(src *ui.YUVImage, maxWidth, maxHeight int) *image.RGBA {
	if src == nil || src.Width <= 0 || src.Height <= 0 || maxWidth <= 0 || maxHeight <= 0 {
		return nil
	}
	sw, sh := src.Width, src.Height
	chromaW, chromaH := (sw+1)/2, (sh+1)/2
	if len(src.Planes[0]) < src.Strides[0]*(sh-1)+sw {
		return nil
	}
	switch src.Format {
	case ui.I420:
		if len(src.Planes[1]) < src.Strides[1]*(chromaH-1)+chromaW ||
			len(src.Planes[2]) < src.Strides[2]*(chromaH-1)+chromaW {
			return nil
		}
	case ui.NV12:
		if len(src.Planes[1]) < src.Strides[1]*(chromaH-1)+2*chromaW {
			return nil
		}
	default:
		return nil
	}

	scale := min(float64(maxWidth)/float64(sw), float64(maxHeight)/float64(sh), 1)
	dw := max(2, int(float64(sw)*scale))
	dh := max(2, int(float64(sh)*scale))
	if dw > 2 {
		dw &^= 1
	}
	if dh > 2 {
		dh &^= 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	isBT601 := src.Matrix == ui.BT601
	fullRange := src.FullRange
	for dy := 0; dy < dh; dy++ {
		sy0 := dy * sh / dh
		sy1 := (dy + 1) * sh / dh
		if sy1 <= sy0 {
			sy1 = min(sh, sy0+1)
		}
		dstRow := dst.Pix[dy*dst.Stride:]
		for dx := 0; dx < dw; dx++ {
			sx0 := dx * sw / dw
			sx1 := (dx + 1) * sw / dw
			if sx1 <= sx0 {
				sx1 = min(sw, sx0+1)
			}
			var sumY, sumCb, sumCr, count int32
			for sy := sy0; sy < sy1; sy++ {
				cy := min(chromaH-1, sy/2)
				srcYRow := src.Planes[0][sy*src.Strides[0]:]
				if src.Format == ui.I420 {
					uRow := src.Planes[1][cy*src.Strides[1]:]
					vRow := src.Planes[2][cy*src.Strides[2]:]
					for sx := sx0; sx < sx1; sx++ {
						cx := min(chromaW-1, sx/2)
						sumY += int32(srcYRow[sx])
						sumCb += int32(uRow[cx])
						sumCr += int32(vRow[cx])
						count++
					}
				} else {
					uvRow := src.Planes[1][cy*src.Strides[1]:]
					for sx := sx0; sx < sx1; sx++ {
						cx := min(chromaW-1, sx/2)
						sumY += int32(srcYRow[sx])
						sumCb += int32(uvRow[2*cx])
						sumCr += int32(uvRow[2*cx+1])
						count++
					}
				}
			}
			half := count / 2
			yv := (sumY + half) / count
			cbv := (sumCb + half) / count
			crv := (sumCr + half) / count
			r, g, b := yuvSampleToRGB(yv, cbv, crv, isBT601, fullRange)
			off := dx * 4
			dstRow[off] = r
			dstRow[off+1] = g
			dstRow[off+2] = b
			dstRow[off+3] = 255
		}
	}
	return dst
}

func yuvSampleToRGB(y, cb, cr int32, bt601, fullRange bool) (uint8, uint8, uint8) {
	u := cb - 128
	v := cr - 128
	var yy, r, g, b int32
	if fullRange {
		yy = y * 256
		if bt601 {
			r = (yy + 359*v + 128) >> 8
			g = (yy - 88*u - 183*v + 128) >> 8
			b = (yy + 454*u + 128) >> 8
		} else {
			r = (yy + 403*v + 128) >> 8
			g = (yy - 48*u - 120*v + 128) >> 8
			b = (yy + 475*u + 128) >> 8
		}
	} else {
		yy = max(int32(0), y-16) * 298
		if bt601 {
			r = (yy + 409*v + 128) >> 8
			g = (yy - 100*u - 208*v + 128) >> 8
			b = (yy + 516*u + 128) >> 8
		} else {
			// Limited-range BT.709 (default FFmpeg screen capture output).
			r = (yy + 459*v + 128) >> 8
			g = (yy - 55*u - 136*v + 128) >> 8
			b = (yy + 541*u + 128) >> 8
		}
	}
	return clampByte(r), clampByte(g), clampByte(b)
}

func clampByte(v int32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
