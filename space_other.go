//go:build !linux && !darwin && !freebsd && !windows

package main

import "errors"

func availableBytes(string) (int64, error) {
	return 0, errors.New("free space check unsupported on this platform")
}
