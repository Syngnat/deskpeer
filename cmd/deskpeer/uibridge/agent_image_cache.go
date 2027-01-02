package uibridge

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"sync"

	"github.com/egoist/mygo/ui"
)

// MaxAgentImageBitmapCacheEntries bounds the decoded image bitmap cache so long
// Agent sessions with many screenshots never grow memory without bound.
const MaxAgentImageBitmapCacheEntries = 32

var (
	agentImageBitmapMu    sync.Mutex
	agentImageBitmapOrder []string
	agentImageBitmapMap   = make(map[string]*ui.Bitmap, MaxAgentImageBitmapCacheEntries)
)

// DecodeCachedImageBitmap decodes PNG/JPEG/GIF attachment or artifact bytes into
// a bounded LRU cached MyGo bitmap so UI frames never re-decode image payloads.
func DecodeCachedImageBitmap(cacheKey string, data []byte) *ui.Bitmap {
	if len(data) == 0 {
		return nil
	}
	key := fmt.Sprintf("%s:%d", cacheKey, len(data))
	agentImageBitmapMu.Lock()
	if bmp, ok := agentImageBitmapMap[key]; ok {
		touchBitmapKeyLocked(key)
		agentImageBitmapMu.Unlock()
		return bmp
	}
	agentImageBitmapMu.Unlock()

	img, _, err := image.Decode(bytes.NewReader(data))
	var bmp *ui.Bitmap
	if err == nil {
		bmp = ui.NewBitmap(img)
	}

	agentImageBitmapMu.Lock()
	if existing, ok := agentImageBitmapMap[key]; ok {
		touchBitmapKeyLocked(key)
		agentImageBitmapMu.Unlock()
		return existing
	}
	if len(agentImageBitmapOrder) >= MaxAgentImageBitmapCacheEntries {
		evict := agentImageBitmapOrder[0]
		agentImageBitmapOrder = agentImageBitmapOrder[1:]
		delete(agentImageBitmapMap, evict)
	}
	agentImageBitmapOrder = append(agentImageBitmapOrder, key)
	agentImageBitmapMap[key] = bmp
	agentImageBitmapMu.Unlock()
	return bmp
}

func touchBitmapKeyLocked(key string) {
	n := len(agentImageBitmapOrder)
	if n <= 1 || agentImageBitmapOrder[n-1] == key {
		return
	}
	for i := 0; i < n; i++ {
		if agentImageBitmapOrder[i] == key {
			copy(agentImageBitmapOrder[i:], agentImageBitmapOrder[i+1:])
			agentImageBitmapOrder[n-1] = key
			return
		}
	}
}

// AgentImageBitmapCacheLen reports the current entry count in the bitmap cache.
func AgentImageBitmapCacheLen() int {
	agentImageBitmapMu.Lock()
	defer agentImageBitmapMu.Unlock()
	return len(agentImageBitmapMap)
}

// ClearAgentImageBitmapCache clears all cached decoded bitmaps.
func ClearAgentImageBitmapCache() {
	agentImageBitmapMu.Lock()
	agentImageBitmapOrder = nil
	agentImageBitmapMap = make(map[string]*ui.Bitmap, MaxAgentImageBitmapCacheEntries)
	agentImageBitmapMu.Unlock()
}
