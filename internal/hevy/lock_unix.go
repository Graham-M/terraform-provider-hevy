//go:build !windows

package hevy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

const isWindows = false

// lockFile takes an exclusive flock on path (created 0600) and returns the
// unlock function. It polls so that ctx can cancel the wait.
func lockFile(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("hevy: open token lock file: %w", err)
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("hevy: lock token file: %w", err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("hevy: waiting for the token file lock: %w", ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
}

func checkTokenPerms(path string, info os.FileInfo) error {
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("hevy: token file %s has mode %04o: it holds secrets, so run chmod 600 on it", path, info.Mode().Perm())
	}
	return nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
