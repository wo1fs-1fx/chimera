package main

import (
	"fmt"
	"time"
)

// markFromWeb marks a file as from the internet, as a browser does: macOS checks a program with that mark, and asks,
// before it ever runs.
func markFromWeb(full, link string) error {
	f, err := openReal(full)
	if err != nil {
		return err
	}
	defer f.Close()
	return setFileAttr(f, quarantineMark, fmt.Appendf(nil, "0081;%08x;Chimera;", time.Now().Unix()))
}
