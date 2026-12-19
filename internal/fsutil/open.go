package fsutil

import "io"

// ReadFile reads path using Open so concurrent atomic replacements on Windows
// do not hit sharing violations.
func ReadFile(path string) ([]byte, error) {
	file, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(file)
}
