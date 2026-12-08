//go:build linux || darwin

package bridge

import (
	"errors"
	"os"
	"syscall"
)

func agyProbeLock(f *os.File) (bool, func(), error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return true, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	return false, func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }, nil
}
