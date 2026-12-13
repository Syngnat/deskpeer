package session

import (
	"encoding/binary"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

// Clipboard and other bulk payloads must never travel as one DataChannel
// message: SCTP's receive window is shared by every stream of the association,
// so a single message larger than the window wedges Input/Control forever
// while RTP video keeps flowing (L-131). Frames are therefore chunked well
// below any sane window.
const (
	// ChunkedKindFlag marks a frame as one chunk of a larger payload.
	ChunkedKindFlag byte = 0x80
	// MaxChunkPayload is the largest payload carried by one DataChannel message.
	MaxChunkPayload = 48 << 10
	// chunkHeaderSize is kind(1) + msgID(8) + total(4) + index(4) + len(4).
	chunkHeaderSize = 21
	// ChunkMessageTTL drops incomplete reassemblies so a lost chunk cannot pin
	// memory forever.
	ChunkMessageTTL = 15 * time.Second
	// MaxBufferedForChunkedSend is the per-channel buffered amount above which
	// the sender waits for the peer to drain before writing more chunks.
	MaxBufferedForChunkedSend = 2 << 20
)

var (
	ErrChunkedFrameInvalid = errors.New("chunked frame is invalid")
	ErrChunkedPayloadLarge = errors.New("chunked payload exceeds the maximum size")
	nextChunkMsgID         atomic.Uint64
)

// EncodeChunkedFrames splits payload into frames of at most MaxChunkPayload.
// Each frame is [ChunkedKindFlag|kind][msgID][total][index][len][chunk].
func EncodeChunkedFrames(kind byte, payload []byte) [][]byte {
	if len(payload) <= MaxChunkPayload {
		return [][]byte{EncodeFrame(kind, payload)}
	}
	total := (len(payload) + MaxChunkPayload - 1) / MaxChunkPayload
	msgID := nextChunkMsgID.Add(1)
	frames := make([][]byte, 0, total)
	for index := 0; index < total; index++ {
		start := index * MaxChunkPayload
		end := min(start+MaxChunkPayload, len(payload))
		chunk := payload[start:end]
		frame := make([]byte, chunkHeaderSize+len(chunk))
		frame[0] = ChunkedKindFlag | kind
		binary.BigEndian.PutUint64(frame[1:9], msgID)
		binary.BigEndian.PutUint32(frame[9:13], uint32(total))
		binary.BigEndian.PutUint32(frame[13:17], uint32(index))
		binary.BigEndian.PutUint32(frame[17:21], uint32(len(chunk)))
		copy(frame[chunkHeaderSize:], chunk)
		frames = append(frames, frame)
	}
	return frames
}

// DecodeChunkHeader parses a chunked frame. ok is false for legacy single
// frames (the caller should use DecodeFrame).
func DecodeChunkHeader(frame []byte) (kind byte, msgID uint64, total, index uint32, chunk []byte, ok bool, err error) {
	if len(frame) == 0 || frame[0]&ChunkedKindFlag == 0 {
		return 0, 0, 0, 0, nil, false, nil
	}
	if len(frame) < chunkHeaderSize {
		return 0, 0, 0, 0, nil, true, ErrChunkedFrameInvalid
	}
	kind = frame[0] &^ ChunkedKindFlag
	msgID = binary.BigEndian.Uint64(frame[1:9])
	total = binary.BigEndian.Uint32(frame[9:13])
	index = binary.BigEndian.Uint32(frame[13:17])
	length := binary.BigEndian.Uint32(frame[17:21])
	if total == 0 || index >= total || int(length) != len(frame)-chunkHeaderSize {
		return 0, 0, 0, 0, nil, true, ErrChunkedFrameInvalid
	}
	return kind, msgID, total, index, frame[chunkHeaderSize:], true, nil
}

// SendBoundedFrame sends a payload over a DataChannel, chunking bulk data so
// no single message can exceed the peer's SCTP receive window, and waiting
// (bounded) while the channel's buffer drains.
func SendBoundedFrame(dc *webrtc.DataChannel, kind byte, payload []byte) error {
	if dc == nil {
		return errors.New("data channel is not ready")
	}
	frames := EncodeChunkedFrames(kind, payload)
	deadline := time.Now().Add(5 * time.Second)
	for _, frame := range frames {
		if dc.ReadyState() != webrtc.DataChannelStateOpen {
			return errors.New("data channel is closed")
		}
		for dc.BufferedAmount() > MaxBufferedForChunkedSend {
			if dc.ReadyState() != webrtc.DataChannelStateOpen {
				return errors.New("data channel is closed")
			}
			if time.Now().After(deadline) {
				return errors.New("data channel backpressure timeout")
			}
			time.Sleep(2 * time.Millisecond)
		}
		if err := dc.Send(frame); err != nil {
			return err
		}
	}
	return nil
}

type chunkAssembly struct {
	kind     byte
	total    uint32
	received uint32
	buf      []byte
	at       time.Time
}

// ChunkAssembler reassembles chunked frames. It also passes legacy single
// frames through unchanged so both wire formats coexist.
type ChunkAssembler struct {
	mu      sync.Mutex
	now     func() time.Time
	active  map[uint64]*chunkAssembly
	maxSize int
}

func (a *ChunkAssembler) nowFn() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// Add consumes one frame. done=false means the message is still incomplete (or
// the frame was an invalid chunk and must be dropped).
func (a *ChunkAssembler) Add(frame []byte, maxSize int) (kind byte, payload []byte, done bool) {
	chunkKind, msgID, total, index, chunk, chunked, err := DecodeChunkHeader(frame)
	if !chunked {
		rawKind, rawPayload, decodeErr := DecodeFrame(frame)
		if decodeErr != nil {
			return 0, nil, false
		}
		if maxSize > 0 && len(rawPayload) > maxSize {
			return 0, nil, false
		}
		return rawKind, rawPayload, true
	}
	if err != nil {
		return 0, nil, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		a.active = make(map[uint64]*chunkAssembly)
	}
	now := a.nowFn()
	for id, msg := range a.active {
		if now.Sub(msg.at) >= ChunkMessageTTL {
			delete(a.active, id)
		}
	}
	if total == 1 {
		if maxSize > 0 && len(chunk) > maxSize {
			return 0, nil, false
		}
		return chunkKind, chunk, true
	}
	msg := a.active[msgID]
	if msg == nil {
		if index != 0 {
			return 0, nil, false
		}
		msg = &chunkAssembly{kind: chunkKind, total: total, at: now}
		a.active[msgID] = msg
	}
	if msg.kind != chunkKind || msg.total != total || index != msg.received {
		delete(a.active, msgID)
		return 0, nil, false
	}
	if maxSize > 0 && len(msg.buf)+len(chunk) > maxSize {
		delete(a.active, msgID)
		return 0, nil, false
	}
	msg.buf = append(msg.buf, chunk...)
	msg.received++
	msg.at = now
	if msg.received < msg.total {
		return 0, nil, false
	}
	delete(a.active, msgID)
	return msg.kind, msg.buf, true
}
