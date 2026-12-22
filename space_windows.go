package main

import (
	"crypto/rand"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func availableBytes(path string) (int64, error) {
	// GetDiskFreeSpaceEx expects a directory, including a trailing slash for UNC shares.
	dir := filepath.Dir(path)
	if dir[len(dir)-1] != '\\' {
		dir += `\`
	}
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &available, nil, nil); err != nil {
		return 0, err
	}
	return int64(min(available, math.MaxInt64)), nil
}

// Windows normally prevents unlinking an open ZIP. Let the OS remove the
// file when its last handle closes, including when the server exits.
func createArchiveTemp(prefix string) (*os.File, error) {
	path := filepath.Join(os.TempDir(), prefix+rand.Text()+".zip")
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(ptr, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE,
		0, nil, windows.CREATE_NEW, windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err != nil {
		return nil, &os.PathError{Op: "CreateFile", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
