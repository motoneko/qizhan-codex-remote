//go:build !linux && !darwin && !windows

package bridge

import (
	"errors"
	"os"
)

func agyTryPresenceLock(f *os.File, exclusive bool) (bool, func(), error) {
	return false, nil, errors.New("native agy presence is unsupported on this platform")
}
