//go:build windows

package clipboard

import (
	"encoding/binary"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/lxn/win"
)

const (
	cfDIB         = 8
	cfUnicodeText = 13
	cfHDrop       = 15
	cfDIBV5       = 17
	dropFilesSize = 20
)

var (
	user32                         = syscall.NewLazyDLL("user32.dll")
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	shell32                        = syscall.NewLazyDLL("shell32.dll")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	procRegisterFormat             = user32.NewProc("RegisterClipboardFormatW")
	procDragQueryFile              = shell32.NewProc("DragQueryFileW")
	procGlobalSize                 = kernel32.NewProc("GlobalSize")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")
	clipboardMu                    sync.Mutex
	sharedClipboardBackend         = windowsBackend{}
)

type windowsBackend struct{}

func newPlatformBackend() Backend { return sharedClipboardBackend }

func (windowsBackend) ChangeCount() (uint64, bool) {
	r1, _, _ := procGetClipboardSequenceNumber.Call()
	if r1 == 0 {
		return 0, false
	}
	return uint64(r1), true
}

type win32ClipboardReader struct {
	pngFormat uint32
}

func (r win32ClipboardReader) HasPNG() bool {
	return r.pngFormat != 0 && win.IsClipboardFormatAvailable(r.pngFormat)
}

func (r win32ClipboardReader) ReadPNG() ([]byte, error) {
	return readClipboardBytesWithLimit(r.pngFormat, MaxBytes)
}

func (win32ClipboardReader) HasDIBV5() bool {
	return win.IsClipboardFormatAvailable(cfDIBV5)
}

func (win32ClipboardReader) ReadDIBV5() ([]byte, error) {
	return readClipboardBytesWithLimit(cfDIBV5, maxDIBRawBytes)
}

func (win32ClipboardReader) HasDIB() bool {
	return win.IsClipboardFormatAvailable(cfDIB)
}

func (win32ClipboardReader) ReadDIB() ([]byte, error) {
	return readClipboardBytesWithLimit(cfDIB, maxDIBRawBytes)
}

func (win32ClipboardReader) HasHDrop() bool {
	return win.IsClipboardFormatAvailable(cfHDrop)
}

func (win32ClipboardReader) ReadHDrop() ([]string, error) {
	handle := win.GetClipboardData(cfHDrop)
	if handle == 0 {
		return nil, errors.New("clipboard file list is unavailable")
	}
	return readClipboardFileList(win.HANDLE(handle))
}

func (win32ClipboardReader) HasUnicodeText() bool {
	return win.IsClipboardFormatAvailable(cfUnicodeText)
}

func (win32ClipboardReader) ReadUnicodeText() ([]byte, error) {
	handle := win.GetClipboardData(cfUnicodeText)
	if handle == 0 {
		return nil, errors.New("clipboard text is unavailable")
	}
	global := win.HGLOBAL(handle)
	ptr := win.GlobalLock(global)
	if ptr == nil {
		return nil, errors.New("clipboard text cannot be locked")
	}
	defer win.GlobalUnlock(global)
	size := globalSize(global)
	if size == 0 || size > MaxBytes*2 {
		return nil, errors.New("clipboard text has invalid size")
	}
	units := unsafe.Slice((*uint16)(ptr), size/2)
	text := syscall.UTF16ToString(units)
	if len(text) > MaxBytes {
		return nil, errors.New("clipboard text exceeds 8 MiB")
	}
	return []byte(text), nil
}

func (windowsBackend) Read() (Kind, []byte, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	if err := openClipboard(); err != nil {
		return 0, nil, err
	}
	defer win.CloseClipboard()

	return readWindowsClipboard(win32ClipboardReader{
		pngFormat: registerFormat("PNG"),
	})
}

func (windowsBackend) Write(kind Kind, data []byte) error {
	if err := Validate(kind, data); err != nil {
		return err
	}
	var paths []string
	var preparedImg preparedWindowsClipboardImage
	var err error
	switch kind {
	case KindFiles:
		paths, err = DecodeFiles(data)
		if err != nil {
			return err
		}
		for _, path := range paths {
			if err := validateClipboardFile(path); err != nil {
				return err
			}
		}
	case KindPNG:
		// Decode PNG -> CF_DIBV5 + CF_DIB before acquiring the global Win32
		// clipboard lock so we neither stall other apps nor clear the
		// clipboard if the PNG payload is malformed.
		preparedImg, err = prepareWindowsClipboardImage(data)
		if err != nil {
			return err
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	if err := openClipboard(); err != nil {
		return err
	}
	defer win.CloseClipboard()
	if !win.EmptyClipboard() {
		return errors.New("could not empty clipboard")
	}
	switch kind {
	case KindText:
		return writeClipboardText(data)
	case KindPNG:
		return writeClipboardPNG(preparedImg)
	case KindFiles:
		return writeClipboardFiles(paths)
	default:
		return errors.New("unknown clipboard content kind")
	}
}

func writeClipboardText(data []byte) error {
	buffer := append(utf16.Encode([]rune(string(data))), 0)
	handle := win.GlobalAlloc(win.GMEM_MOVEABLE|win.GMEM_ZEROINIT, uintptr(len(buffer))*2)
	if handle == 0 {
		return errors.New("could not allocate clipboard text")
	}
	ptr := win.GlobalLock(handle)
	if ptr == nil {
		globalFree(handle)
		return errors.New("could not lock clipboard text")
	}
	copy(unsafe.Slice((*uint16)(ptr), len(buffer)), buffer)
	win.GlobalUnlock(handle)
	if win.SetClipboardData(cfUnicodeText, win.HANDLE(handle)) == 0 {
		globalFree(handle)
		return errors.New("could not set clipboard text")
	}
	return nil
}

type win32ClipboardImageSink struct {
	pngFormat uint32
}

func (s win32ClipboardImageSink) WritePNG(data []byte) error {
	if s.pngFormat == 0 {
		return errors.New("could not register PNG clipboard format")
	}
	return writeClipboardBytes(s.pngFormat, data, "clipboard image")
}

func (win32ClipboardImageSink) WriteDIBV5(data []byte) error {
	return writeClipboardBytes(cfDIBV5, data, "clipboard DIBV5 image")
}

func (win32ClipboardImageSink) WriteDIB(data []byte) error {
	return writeClipboardBytes(cfDIB, data, "clipboard DIB image")
}

func writeClipboardBytes(format uint32, data []byte, label string) error {
	if len(data) == 0 {
		return errors.New("empty " + label)
	}
	handle := win.GlobalAlloc(win.GMEM_MOVEABLE|win.GMEM_ZEROINIT, uintptr(len(data)))
	if handle == 0 {
		return errors.New("could not allocate " + label)
	}
	ptr := win.GlobalLock(handle)
	if ptr == nil {
		globalFree(handle)
		return errors.New("could not lock " + label)
	}
	copy(unsafe.Slice((*byte)(ptr), len(data)), data)
	win.GlobalUnlock(handle)
	if win.SetClipboardData(format, win.HANDLE(handle)) == 0 {
		globalFree(handle)
		return errors.New("could not set " + label)
	}
	return nil
}

func writeClipboardPNG(img preparedWindowsClipboardImage) error {
	return writePreparedWindowsClipboardImage(win32ClipboardImageSink{
		pngFormat: registerFormat("PNG"),
	}, img)
}

func writeClipboardFiles(paths []string) error {
	return writeClipboardBytes(cfHDrop, encodeDropFiles(paths), "clipboard files")
}

func validateClipboardFile(path string) error {
	if err := validateClipboardPath(path); err != nil {
		return errors.New("clipboard file must be an existing regular file or directory")
	}
	return nil
}

func encodeDropFiles(paths []string) []byte {
	var units []uint16
	for _, path := range paths {
		units = append(units, utf16.Encode([]rune(filepath.Clean(path)))...)
		units = append(units, 0)
	}
	units = append(units, 0)
	buffer := make([]byte, dropFilesSize+len(units)*2)
	binary.LittleEndian.PutUint32(buffer[0:4], dropFilesSize)
	binary.LittleEndian.PutUint32(buffer[16:20], 1)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(buffer[dropFilesSize+i*2:], unit)
	}
	return buffer
}

func readClipboardFileList(handle win.HANDLE) ([]string, error) {
	count, _, _ := procDragQueryFile.Call(uintptr(handle), 0xFFFFFFFF, 0, 0)
	if count == 0 {
		return nil, errors.New("clipboard file list is empty")
	}
	if count > MaxFiles {
		return nil, errors.New("clipboard has too many files")
	}
	paths := make([]string, 0, int(count))
	for index := uintptr(0); index < count; index++ {
		length, _, _ := procDragQueryFile.Call(uintptr(handle), index, 0, 0)
		if length == 0 || length > MaxPathLength {
			return nil, errors.New("clipboard file path has invalid length")
		}
		buffer := make([]uint16, int(length)+1)
		copied, _, _ := procDragQueryFile.Call(uintptr(handle), index, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
		if copied == 0 {
			return nil, errors.New("could not read clipboard file path")
		}
		paths = append(paths, syscall.UTF16ToString(buffer[:copied]))
	}
	return normalizeFilePaths(paths)
}

func readClipboardBytesWithLimit(format uint32, maxSize uintptr) ([]byte, error) {
	handle := win.GetClipboardData(format)
	if handle == 0 {
		return nil, errors.New("clipboard data is unavailable")
	}
	global := win.HGLOBAL(handle)
	ptr := win.GlobalLock(global)
	if ptr == nil {
		return nil, errors.New("clipboard data cannot be locked")
	}
	defer win.GlobalUnlock(global)
	size := globalSize(global)
	if size == 0 || size > maxSize {
		return nil, errors.New("clipboard data has invalid size")
	}
	return append([]byte(nil), unsafe.Slice((*byte)(ptr), size)...), nil
}

func globalSize(handle win.HGLOBAL) uintptr {
	size, _, _ := procGlobalSize.Call(uintptr(handle))
	return size
}

func globalFree(handle win.HGLOBAL) {
	_, _, _ = procGlobalFree.Call(uintptr(handle))
}

func registerFormat(name string) uint32 {
	ptr, _ := syscall.UTF16PtrFromString(name)
	format, _, _ := procRegisterFormat.Call(uintptr(unsafe.Pointer(ptr)))
	return uint32(format)
}

func openClipboard() error {
	for attempt := 0; attempt < 20; attempt++ {
		if win.OpenClipboard(0) {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return ErrBusy
}
