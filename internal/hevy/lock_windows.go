//go:build windows

package hevy

import (
	"context"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

const isWindows = true

// lockFile takes an exclusive LockFileEx lock on path and returns the unlock
// function. It polls so that ctx can cancel the wait.
func lockFile(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("hevy: open token lock file: %w", err)
	}
	h := windows.Handle(f.Fd())
	for {
		ol := new(windows.Overlapped)
		err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
		if err == nil {
			return func() {
				_ = windows.UnlockFileEx(h, 0, 1, 0, new(windows.Overlapped))
				_ = f.Close()
			}, nil
		}
		if err != windows.ERROR_LOCK_VIOLATION {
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

// Windows has no POSIX mode bits to check; the file lives under the user's
// profile, which is private by default.
func checkTokenPerms(string, os.FileInfo) error { return nil }

func syncDir(string) {}
