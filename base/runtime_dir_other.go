//go:build !linux

package base

import (
	"os"
	"path/filepath"
)

func runtimeStateDir() (string, error) {
	return filepath.Join(os.TempDir(), "ortg-runtime"), nil
}
