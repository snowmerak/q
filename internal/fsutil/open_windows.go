//go:build windows

package fsutil

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

const maximumOpenRetries = 3

// Open opens path for reading while allowing an atomic writer to replace the
// directory entry. os.Open omits FILE_SHARE_DELETE on Windows, so merely
// reading a configuration file can otherwise make replacement fail.
func Open(path string) (*os.File, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	var file *os.File
	err = retryOpen(func() error {
		handle, openErr := windows.CreateFile(
			pathPointer,
			windows.GENERIC_READ,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_ATTRIBUTE_NORMAL,
			0,
		)
		if openErr != nil {
			return &os.PathError{Op: "open", Path: path, Err: openErr}
		}
		file = os.NewFile(uintptr(handle), path)
		if file == nil {
			_ = windows.CloseHandle(handle)
			return &os.PathError{Op: "open", Path: path, Err: errors.New("invalid Windows handle")}
		}
		return nil
	})
	return file, err
}

func retryOpen(operation func() error) error {
	err := operation()
	for attempt := 0; attempt < maximumOpenRetries && retryableOpenErr(err); attempt++ {
		time.Sleep(10 * time.Millisecond * time.Duration(1<<attempt))
		err = operation()
	}
	return err
}

func retryableOpenErr(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
