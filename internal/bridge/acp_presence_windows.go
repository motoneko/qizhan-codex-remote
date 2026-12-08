//go:build windows

package bridge

import (
	"os"
	"syscall"
	"unsafe"
)

var agyLockFile = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
var agyUnlockFile = syscall.NewLazyDLL("kernel32.dll").NewProc("UnlockFileEx")

func agyProbeLock(f *os.File) (bool, func(), error) {
	overlapped := &syscall.Overlapped{}
	ok, _, err := agyLockFile.Call(f.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(overlapped)))
	if ok == 0 {
		if err == syscall.Errno(33) {
			return true, nil, nil
		} // ERROR_LOCK_VIOLATION
		return false, nil, err
	}
	return false, func() { agyUnlockFile.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(overlapped))) }, nil
}
