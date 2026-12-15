package media

import (
	"context"
	"errors"
	"time"
)

// Codec identifies a video codec handled by native or fallback media pipelines.
type Codec string

const (
	CodecH264 Codec = "h264"
	CodecHEVC Codec = "hevc"
	CodecAV1  Codec = "av1"
	CodecVP9  Codec = "vp9"
	CodecVP8  Codec = "vp8"
)

// PixelFormat identifies the pixel layout of a captured or decoded frame surface.
type PixelFormat uint8

const (
	PixelFormatUnknown PixelFormat = iota
	PixelFormatBGRA
	PixelFormatNV12
	PixelFormatAYUV
	PixelFormatY444
	PixelFormatRGBA
)

func (f PixelFormat) String() string {
	switch f {
	case PixelFormatBGRA:
		return "bgra"
	case PixelFormatNV12:
		return "nv12"
	case PixelFormatAYUV:
		return "ayuv"
	case PixelFormatY444:
		return "y444"
	case PixelFormatRGBA:
		return "rgba"
	default:
		return "unknown"
	}
}

// DirtyRect describes a changed screen region in pixel coordinates.
type DirtyRect struct {
	X, Y, Width, Height int32
}

// FrameSurface represents a captured or decoded video frame backed by either a
// native GPU/OS handle or CPU memory planes.
type FrameSurface interface {
	Size() (width, height int)
	Format() PixelFormat
	Timestamp() time.Duration
	DirtyRects() []DirtyRect
	NativeHandle() uintptr // ID3D11Texture2D* (Win), CVPixelBufferRef (macOS), DMA-BUF fd (Linux), 0 if CPU
	CPUPlanes() (planes [][]byte, strides []int, ok bool)
	Release()
}

// ContentIdentitySurface is optionally implemented by FrameSurface wrappers
// that tag each newly captured source frame with a unique monotonic token
// preserved across unchanged keepalive repeats. CPU-to-GPU upload bridges use
// this token to reuse the already-uploaded GPU texture on repeat frames rather
// than re-copying multi-megabyte frames over PCIe 60 times per second.
type ContentIdentitySurface interface {
	ContentID() uint64
}

// EncodedPacket holds one encoded Annex-B or OBU access unit produced by a VideoEncoder.
type EncodedPacket struct {
	Data           []byte
	PTS            time.Duration
	IsKeyframe     bool
	EncodeDuration time.Duration
	Release        func()
}

// EncoderConfig configures a native VideoEncoder instance.
type EncoderConfig struct {
	Codec              Codec
	Width, Height      int
	FPS                int
	BitrateBps         int64
	MaxBitrateBps      int64
	Chroma444          bool
	LowLatency         bool
	IntraRefreshFrames int
	PreferBackend      string  // "", "auto", "ffmpeg-fallback", "nvenc-d3d11", "mft-d3d11", "videotoolbox", "vaapi"
	DeviceHandle       uintptr // Optional native GPU device handle (e.g. *ID3D11Device) for zero-copy capture sharing
}

// VideoEncoder encodes captured FrameSurfaces into compressed packets with
// zero-restart dynamic bitrate, IDR, and intra-refresh control.
type VideoEncoder interface {
	Backend() string
	Encode(ctx context.Context, frame FrameSurface) (EncodedPacket, error)
	SetBitrate(bps int64) error             // zero process restart
	ForceIDR() error                        // zero process restart
	SetIntraRefresh(periodFrames int) error // zero process restart
	Close() error
}

// DecodedSurface represents a decoded frame suitable for zero-copy GPU
// presentation via TextureHandle() or CPU fallback via CPUPlanes().
type DecodedSurface interface {
	FrameSurface
	TextureHandle() uintptr // GPU texture handle for Direct-to-Display; 0 => CPU fallback
}

// ColorMetadataSurface is implemented by decoded surfaces that can report the
// YCbCr range and matrix of their native pixel buffer (for example the
// VideoToolbox CVPixelBuffer attachments). The UI fallback must use the same
// range/matrix as the native presenter or toggling a popover changes brightness.
type ColorMetadataSurface interface {
	ColorMetadata() (fullRange, bt601 bool)
}

// DXGIDeviceLocker is implemented by GPU surfaces backed by a shared Media
// Foundation IMFDXGIDeviceManager device. Zero-copy presenters that execute
// D3D11 immediate-context operations on the decoder's shared device acquire
// this lock so MF D3D11VA decode and presentation never contend concurrently.
type DXGIDeviceLocker interface {
	LockDXGIDevice() (unlock func(), ok bool)
}

// DXGIDeviceLockerRetainer allows a zero-copy presenter that adopts a surface's
// shared D3D11 device to retain a lightweight ref-counted handle to the
// underlying IMFDXGIDeviceManager lock (for SetViewport/ResizeBuffers/CPU
// fallback uploads) without keeping the frame texture alive.
type DXGIDeviceLockerRetainer interface {
	DXGIDeviceLocker
	RetainDXGIDeviceLocker() (locker DXGIDeviceLocker, release func())
}

// DecoderConfig configures a native VideoDecoder instance.
type DecoderConfig struct {
	Codec         Codec
	Width, Height int
	Chroma444     bool
	LowLatency    bool
	PreferBackend string
}

// VideoDecoder decodes compressed access units into DecodedSurfaces.
type VideoDecoder interface {
	Backend() string
	Decode(ctx context.Context, accessUnit []byte, pts time.Duration, isKeyframe bool) ([]DecodedSurface, error)
	Reset() error
	Close() error
}

var (
	// ErrNativeUnavailable indicates no native hardware/OS media backend can
	// satisfy the request and callers must fall back to the FFmpeg pipeline.
	ErrNativeUnavailable = errors.New("native media backend unavailable")

	// ErrScreenLocked indicates the OS display session is currently locked or
	// switched to a secure desktop and cannot yield normal frames.
	ErrScreenLocked = errors.New("display session is locked")
)
