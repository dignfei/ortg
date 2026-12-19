package base

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

func runtimeStateDir() (string, error) {
	const tmpfsMagic = 0x01021994
	parent := "/dev/shm"
	var fs syscall.Statfs_t
	if err := syscall.Statfs(parent, &fs); err != nil || fs.Type != tmpfsMagic {
		parent = os.TempDir()
	}
	uid := os.Geteuid()
	dir := filepath.Join(parent, "ortg-runtime-"+strconv.Itoa(uid))
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return "", err
	}
	// These parent directories can be shared with other users.
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 || info.Sys().(*syscall.Stat_t).Uid != uint32(uid) {
		return "", fmt.Errorf("ORTG runtime directory must be owned by the current user with mode 0700: %s", dir)
	}
	return dir, nil
}
