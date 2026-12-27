//go:build windows

package display

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func writeNativeWord(addr, val uintptr) {
	ptr := *(**uintptr)(unsafe.Pointer(&addr))
	*ptr = val
}

func TestReadCOMSlotSafelyRejectsInvalidAndFreedMemory(t *testing.T) {
	// Null, low unmapped, and out-of-range slots must return (0, false) cleanly.
	for _, tc := range []struct {
		ptr  uintptr
		slot int
	}{
		{0, 0},
		{0x1000, 0},
		{0xFFFF, 3},
		{0x10000, -1},
		{0x10000, 128},
	} {
		if fn, ok := readCOMSlot(tc.ptr, tc.slot); ok || fn != 0 {
			t.Fatalf("readCOMSlot(%#x, %d) = (%#x, %v), want (0, false)", tc.ptr, tc.slot, fn, ok)
		}
	}

	// Allocate two separate native pages (object + vtable) so we can safely test
	// alignment, corrupt/freed vtable, PAGE_NOACCESS, PAGE_GUARD, and freed object.
	const pageSize = 4096
	objPage, err := windows.VirtualAlloc(0, pageSize, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if err != nil {
		t.Fatalf("VirtualAlloc objPage: %v", err)
	}
	objFreed := false
	defer func() {
		if !objFreed {
			_ = windows.VirtualFree(objPage, 0, windows.MEM_RELEASE)
		}
	}()

	vtblPage, err := windows.VirtualAlloc(0, pageSize, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if err != nil {
		t.Fatalf("VirtualAlloc vtblPage: %v", err)
	}
	vtblFreed := false
	defer func() {
		if !vtblFreed {
			_ = windows.VirtualFree(vtblPage, 0, windows.MEM_RELEASE)
		}
	}()

	// Populate obj -> vtbl and vtbl[3] = 0x12345678.
	wordSize := unsafe.Sizeof(uintptr(0))
	writeNativeWord(objPage, vtblPage)
	writeNativeWord(vtblPage, 0)
	writeNativeWord(vtblPage+3*wordSize, 0x12345678)

	if fn, ok := readCOMSlot(objPage, 3); !ok || fn != 0x12345678 {
		t.Fatalf("readCOMSlot(valid, 3) = (%#x, %v), want (0x12345678, true)", fn, ok)
	}
	// Slot 0 is 0 -> must return (0, false).
	if fn, ok := readCOMSlot(objPage, 0); ok || fn != 0 {
		t.Fatalf("readCOMSlot(zero slot, 0) = (%#x, %v), want (0, false)", fn, ok)
	}
	// Unaligned object pointer must be rejected without dereference.
	if fn, ok := readCOMSlot(objPage+1, 3); ok || fn != 0 {
		t.Fatalf("readCOMSlot(unaligned, 3) = (%#x, %v), want (0, false)", fn, ok)
	}

	// PAGE_NOACCESS and PAGE_GUARD on vtable page must return (0, false) without AV.
	var oldProt uint32
	if err := windows.VirtualProtect(vtblPage, pageSize, windows.PAGE_NOACCESS, &oldProt); err != nil {
		t.Fatalf("VirtualProtect PAGE_NOACCESS: %v", err)
	}
	if fn, ok := readCOMSlot(objPage, 3); ok || fn != 0 {
		t.Fatalf("readCOMSlot(PAGE_NOACCESS vtbl, 3) = (%#x, %v), want (0, false)", fn, ok)
	}
	if err := windows.VirtualProtect(vtblPage, pageSize, windows.PAGE_READWRITE|windows.PAGE_GUARD, &oldProt); err != nil {
		t.Fatalf("VirtualProtect PAGE_GUARD: %v", err)
	}
	if fn, ok := readCOMSlot(objPage, 3); ok || fn != 0 {
		t.Fatalf("readCOMSlot(PAGE_GUARD vtbl, 3) = (%#x, %v), want (0, false)", fn, ok)
	}

	// Freed vtable page (dangling COM vtable) must return (0, false) without AV.
	if err := windows.VirtualFree(vtblPage, 0, windows.MEM_RELEASE); err != nil {
		t.Fatalf("VirtualFree vtblPage: %v", err)
	}
	vtblFreed = true
	if fn, ok := readCOMSlot(objPage, 3); ok || fn != 0 {
		t.Fatalf("readCOMSlot(freed vtbl, 3) = (%#x, %v), want (0, false)", fn, ok)
	}

	// Corrupt low vtable pointer (< 0x10000) must return (0, false).
	writeNativeWord(objPage, 0x2000)
	if fn, ok := readCOMSlot(objPage, 3); ok || fn != 0 {
		t.Fatalf("readCOMSlot(low vtbl, 3) = (%#x, %v), want (0, false)", fn, ok)
	}

	// Freed object page (dangling srcTexPtr) must return (0, false) without AV.
	if err := windows.VirtualFree(objPage, 0, windows.MEM_RELEASE); err != nil {
		t.Fatalf("VirtualFree objPage: %v", err)
	}
	objFreed = true
	if fn, ok := readCOMSlot(objPage, 3); ok || fn != 0 {
		t.Fatalf("readCOMSlot(freed obj, 3) = (%#x, %v), want (0, false)", fn, ok)
	}
}
