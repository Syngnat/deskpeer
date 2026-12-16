//go:build windows

package winlock

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const processCommandLineInformation = 60

// QueryProcessCommandLine reads the command line of a process opened with
// PROCESS_QUERY_LIMITED_INFORMATION via NtQueryInformationProcess.
func QueryProcessCommandLine(handle windows.Handle) (string, error) {
	if handle == 0 {
		return "", errors.New("invalid process handle")
	}
	var retLen uint32
	buf := make([]byte, 1024)
	for attempt := 0; attempt < 3; attempt++ {
		err := windows.NtQueryInformationProcess(
			handle,
			processCommandLineInformation,
			unsafe.Pointer(&buf[0]),
			uint32(len(buf)),
			&retLen,
		)
		if err == nil {
			if len(buf) < int(unsafe.Sizeof(windows.NTUnicodeString{})) {
				return "", errors.New("short command line buffer")
			}
			us := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
			return us.String(), nil
		}
		if retLen > uint32(len(buf)) && retLen <= 65536 {
			buf = make([]byte, retLen+64)
			continue
		}
		return "", err
	}
	return "", errors.New("command line query exceeded buffer retries")
}
