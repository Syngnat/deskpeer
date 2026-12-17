package agentcli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const (
	zstdHeaderCompressedBytes = 4 << 20
	zstdMaxWindowBytes        = 64 << 20
	maxZstdCompressedBytes    = 256 << 20
	maxZstdDecodedBytes       = 512 << 20
)

func isZstdPath(path string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(path)), ".zst")
}

func newZstdReader(r io.Reader) (*zstd.Decoder, error) {
	return zstd.NewReader(
		r,
		zstd.WithDecoderConcurrency(1),
		zstd.WithDecoderMaxMemory(zstdMaxWindowBytes),
		zstd.WithDecoderMaxWindow(zstdMaxWindowBytes),
	)
}

func readBoundedZstdTailWithFlag(path string, maxBytes int64) ([]byte, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	if info.Size() > maxZstdCompressedBytes {
		return nil, false, fmt.Errorf("zstd file exceeds compressed size limit: %d", info.Size())
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	dec, err := newZstdReader(f)
	if err != nil {
		return nil, false, err
	}
	defer dec.Close()

	tail := &boundedTailBuffer{max: int(maxBytes)}
	if maxBytes <= 0 {
		tail.max = 0
	}
	if _, err := io.CopyBuffer(tail, io.LimitReader(dec, maxZstdDecodedBytes+1), make([]byte, 64*1024)); err != nil {
		return nil, false, err
	}
	if tail.total > maxZstdDecodedBytes {
		return nil, false, fmt.Errorf("zstd file exceeds decoded size limit")
	}
	return tail.Bytes(), tail.total > maxBytes, nil
}

type boundedTailBuffer struct {
	max   int
	buf   []byte
	total int64
}

func (b *boundedTailBuffer) Write(p []byte) (int, error) {
	b.total += int64(len(p))
	if b.max <= 0 {
		return len(p), nil
	}
	if len(p) >= b.max {
		b.buf = append(b.buf[:0], p[len(p)-b.max:]...)
		return len(p), nil
	}
	if cap(b.buf) < b.max*2 {
		next := make([]byte, len(b.buf), b.max*2)
		copy(next, b.buf)
		b.buf = next
	}
	b.buf = append(b.buf, p...)
	if len(b.buf) >= b.max*2 {
		copy(b.buf, b.buf[len(b.buf)-b.max:])
		b.buf = b.buf[:b.max]
	}
	return len(p), nil
}

func (b *boundedTailBuffer) Bytes() []byte {
	if b.max <= 0 || len(b.buf) == 0 {
		return nil
	}
	if len(b.buf) > b.max {
		return b.buf[len(b.buf)-b.max:]
	}
	return b.buf
}
