//go:build !darwin && !windows && !linux

package main

func markFromWeb(full, link string) error { return nil }
