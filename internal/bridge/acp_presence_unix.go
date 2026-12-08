//go:build linux || darwin

package bridge

import (
	"errors"
	"os"
	"syscall"
)

func agyTryPresenceLock(f *os.File, exclusive bool) (bool, func(), error) {
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	err := syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return true, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	return false, func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }, nil
}
