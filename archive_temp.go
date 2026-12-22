//go:build !windows

package main

import "os"

func createArchiveTemp(prefix string) (*os.File, error) {
	return os.CreateTemp("", prefix+"*.zip")
}
