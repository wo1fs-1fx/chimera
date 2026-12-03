//go:build windows

package main

import "context"

// On Windows the installs put models in a folder of each tool's own (asset_tools_win.go), never
// in the Hugging Face cache another program shares, so nothing locks a blob.
func lockTry(path string) (unlock func(), ok bool) { return func() {}, true }

func lockWait(ctx context.Context, path string) (func(), error) { return func() {}, ctx.Err() }
