//go:build windows

package main

import "context"

// The installs that download models are Mac only for now (asset_tools.go), so on
// Windows nothing locks a blob.
func lockTry(path string) (unlock func(), ok bool) { return func() {}, true }

func lockWait(ctx context.Context, path string) (func(), error) { return func() {}, ctx.Err() }
