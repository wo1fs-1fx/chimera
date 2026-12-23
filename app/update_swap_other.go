//go:build !darwin

package main

import "errors"

// exchangeFiles is for a Mac's app, which is a folder: elsewhere Chimera is one file.
func exchangeFiles(a, b string) error { return errors.New("not on this system") }
