package main

import (
	"os"
	"strings"
)

// markFromWeb marks a file as from the internet, as a browser does: Windows warns before such a program runs.
func markFromWeb(full, link string) error {
	link = strings.Map(func(r rune) rune {
		if r < ' ' {
			return -1
		}
		return r
	}, link)
	return os.WriteFile(full+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\nHostUrl="+link+"\r\n"), 0o644)
}
