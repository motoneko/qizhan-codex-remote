//go:build windows

package bridge

import (
	"os"
	"syscall"
	"unsafe"
)

var agyLockFile = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
var agyUnlockFile = syscall.NewLazyDLL("kernel32.dll").NewProc("UnlockFileEx")

func agyTryPresenceLock(f *os.File, exclusive bool) (bool, func(), error) {
	overlapped := &syscall.Overlapped{}
	flags := uintptr(1) // LOCKFILE_FAIL_IMMEDIATELY, shared probe
	if exclusive {
		flags |= 2
	}
	ok, _, err := agyLockFile.Call(f.Fd(), flags, 0, 1, 0, uintptr(unsafe.Pointer(overlapped)))
	if ok == 0 {
		if err == syscall.Errno(33) {
			return true, nil, nil
		} // ERROR_LOCK_VIOLATION
		return false, nil, err
	}
	return false, func() { agyUnlockFile.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(overlapped))) }, nil
}
