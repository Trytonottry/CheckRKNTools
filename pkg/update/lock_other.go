//go:build !linux

package update

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func acquireLock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, errors.New("another CheckRKNTools update appears to be running")
		}
		return nil, fmt.Errorf("create update lock: %w", err)
	}
	return file, nil
}
