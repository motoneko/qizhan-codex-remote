//go:build !linux && !darwin && !windows

package bridge

import (
	"errors"
	"os"
)

func agyProbeLock(f *os.File) (bool, func(), error) {
	return false, nil, errors.New("native agy presence is unsupported on this platform")
}
