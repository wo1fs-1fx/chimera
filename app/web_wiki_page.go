package main

import (
	"regexp"
	"strings"
)

// An article of Wikipedia, or of another site that runs on MediaWiki, as its text alone. Around it stand menus, buttons
// and its names in up to three hundred languages, in it the marks of its footnotes, after it its sources and boxes of
// links. A model that reads twenty articles for what it writes has better use for that room (Dec 24 2026).

var (
	wikiBodyRe   = regexp.MustCompile(`(?i)<div\b[^>]*\bid="mw-content-text"[^>]*>`)
	wikiDataRe   = regexp.MustCompile(`(?i)\sdata-(?:mw|parsoid)[\w-]*=(?:"[^"]*"|'[^']*')`) // what its editor needs, tags in it and all
	wikiEndRe    = regexp.MustCompile(`(?i)<div\b[^>]*\bclass="(?:printfooter|navbox)\b|<div\b[^>]*\bid="catlinks"`)
	wikiHeadRe   = regexp.MustCompile(`(?i)<h2\b[^>]*\bid="|<h2\b[^>]*>\s*<span\b[^>]*\bclass="mw-headline"`) // a heading of the article itself, not of a box or a menu
	wikiTitleRe  = regexp.MustCompile(`(?is)<h1\b[^>]*\bid="firstHeading"[^>]*>.*?</h1\s*>`)
	wikiMarksRe  = regexp.MustCompile(`(?is)<sup\b[^>]*\bclass="[^"]*\b(?:reference|Inline-Template)\b[^"]*"[^>]*>.*?</sup\s*>`)
	wikiEditRe   = regexp.MustCompile(`^\[ ?edit(?: ?\| ?edit source)? ?\]$`)
	wikiBehindRe = regexp.MustCompile(`(?i)^## (?:references|notes|footnotes|citations|sources|external links|further reading|notes and references|references and notes|explanatory notes)$`)
)

// wikiBody is the article of a MediaWiki page: its title and what's under it, up to the boxes at its end, without the
// marks of its footnotes. ok says whether the page is one.
func wikiBody(page string) (body string, ok bool) {
	if !wikiBodyRe.MatchString(page) {
		return page, false
	}
	page = wikiDataRe.ReplaceAllString(page, "")
	at := wikiBodyRe.FindStringIndex(page)
	body = page[at[1]:]
	from := 0 // behind its last heading: an article about a battle has such a box of links at its top as well
	if all := wikiHeadRe.FindAllStringIndex(body, -1); len(all) > 0 {
		from = all[len(all)-1][0]
	}
	if end := wikiEndRe.FindStringIndex(body[from:]); end != nil {
		body = body[:from+end[0]]
	}
	return wikiTitleRe.FindString(page[:at[0]]) + "\n" + wikiMarksRe.ReplaceAllString(body, ""), true
}

// wikiWords is such an article's text (webText) without its lists of sources and the buttons beside its headings.
func wikiWords(text string) string {
	var out []string
	behind := false
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "# ") || strings.HasPrefix(l, "## ") {
			behind = wikiBehindRe.MatchString(strings.TrimSpace(l))
		}
		if !behind && !wikiEditRe.MatchString(l) {
			out = append(out, l)
		}
	}
	return strings.TrimSpace(webBlankRe.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
}
