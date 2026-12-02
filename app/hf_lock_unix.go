//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockTry takes the lock huggingface_hub takes while it writes a blob (an flock on
// .locks/<repo>/<etag>.lock in the cache), if no one holds it. A lock file that can't
// be made counts as taken by no one.
func lockTry(path string) (unlock func(), ok bool) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return func() {}, true
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return func() {}, true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, false
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, true
}

// lockWait takes that lock, waiting while another download holds it.
func lockWait(ctx context.Context, path string) (func(), error) {
	for {
		if unlock, ok := lockTry(path); ok {
			return unlock, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
