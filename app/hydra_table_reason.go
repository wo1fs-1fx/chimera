package main

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A reason for turning a thing away from a table (hydra_table_rows.go) that is none, as far as a program can tell. On Dec 30 2026 a reader took
// a day in the middle of what was asked for to be past its end, stood by it when it was asked again, and the row was gone. And most of the
// others that evening said no more than that no page sets the thing beside another. Whoever gives such a reason is told so and asked once more,
// and where nothing else comes the row stays. A reason with anything else in it stands.

const tableRowNoReason = `You turned it away: "%s". That's no reason here: %s.%s
Is there another reason, one that breaks a condition? Then write only one line: "BELONGS: no, " and that one. If there's none, it belongs: then answer in the form now, beginning with "BELONGS: yes", with each column. Where no line says it, write NOT THERE.`

var (
	// breaksRe is a part of a reason that only says that a condition is broken.
	breaksRe = regexp.MustCompile(`(?i)^\W*(?:(?:(?:this|it|that|which|so|and) )*(?:breaks?|fails?|violates|misses) (?:the |that |a |this )?(?:\S+ ){0,3}(?:conditions?|requirements?|rules?)|(?:in|on) (?:these|the|its|any)(?: provided| given)? (?:lines?|pages?))?\W*$`)
	// boundDateRe is a day that a reason only holds the thing's own against: "after June 30, 2026", "not in 1931 or 1932".
	boundDateRe = regexp.MustCompile(`(?i)\b(?:before|after|until|since|beyond|outside(?: of)?|earlier than|later than|prior to|older than|newer than|not(?: released)?(?: in| within| from)?|breaks|fails|violates|misses|vor(?: dem)?|nach(?: dem)?|nicht(?: in| im)?|avant(?: le)?|après(?: le)?|pas en|antes del?|después del?|prima del?|dopo(?: il)?)\s+(?:the\s+)?` + aDayWords + `(?:\s*(?:,|or|and|to|bis|oder|und|ou|et|o|y|e|-|–|—)\s*` + aDayWords + `)*`)
	ownDayRe    = regexp.MustCompile(`(?i)` + aDayWords)
	// aboutDaysRe is all else that a reason may say which speaks of nothing but the day.
	aboutDaysRe = regexp.MustCompile(`(?i)\b(?:released?|releases|launch(?:ed)?|published|announced|came|comes|out|put|online|updated|dated?|dates|opened|founded|built|made|issued|introduced|established|day|year|month|first|only|is|was|were|it|its|the|a|an|on|in|at|of|to|and|or|but|from|by|so|too|new|newer|old|older|late|later|early|earlier|recent|future|not|no|within|between|outside|beyond|before|after|window|range|period|timeframe|time|frame|span|cut-?off|limits?|deadline|today|now|this|that|which|breaks?|fails?|condition|message|asked|for|wanted|line|lines|erschienen|veröffentlicht|kam|heraus|ist|am|im|der|die|das|dem|den|zu|spät|früh|nach|vor|nicht|sorti|sortie|paru|publié|le|la|en|du|trop|tard|tôt|après|avant|lanzado|publicado|el|del|demasiado|tarde|uscito|pubblicato|il|nel|troppo|tardi)\b`)
)

// aDayWords is a day, a month or a year as people write it: "May 2026", "30. Juni 2026", "1931-1932".
var aDayWords = func() string {
	months := slices.Clone(tableMonths)
	for _, m := range tableMonths {
		months = append(months, m[:3])
	}
	months = append(months, "sept")
	for m := range monthWords {
		months = append(months, m)
	}
	slices.SortFunc(months, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	const year = `(?:19|20)\d\d`
	return `(?:` + year + `[-/.]\d{1,2}(?:[-/.]\d{1,2})?\b|(?:\b\d{1,2}(?:st|nd|rd|th|\.)?\s+(?:de\s+|of\s+)?)?\b(?:` + strings.Join(slices.Compact(months), "|") + `)\b\.?(?:\s+\d{1,2}(?:st|nd|rd|th)?\b)?(?:,?\s+(?:de\s+|del\s+)?` + year + `\b)?|\b` + year + `\b(?:\s*[-–—/]\s*(?:19|20)?\d\d\b)?)(?:\s+(?:window|range|period|cutoff|cut-off))?`
}()

// noReason says why a reason for turning a thing away is none, "" for one that may be: the day it names lies within what was asked for, or all
// it says is that no page sets the thing beside another. "Out since May 2026, after June 30, 2026" is an example.
func (p *tablePlan) noReason(why string) string {
	why = withoutCopied(citedRe.ReplaceAllString(why, " "))
	if s := p.withinLimits(why); s != "" || !p.compares() || p.onlyThose() {
		return s
	}
	said := ""
	for _, part := range reasonPartsRe.Split(why, -1) {
		if breaksRe.MatchString(part) {
			continue
		}
		if s := p.withinLimits(part); s != "" {
			said = s
			continue
		}
		if !p.onlyCompares(part) || boundDateRe.MatchString(part) || !missesRe.MatchString(part) && p.withoutWish(part) != "" {
			return ""
		}
		said = firstOf(said, "that nobody compares it, or that a figure isn't there, only leaves cells empty")
	}
	return said
}

// missesRe is a part of a reason that misses something: "no open model compared on any test".
var missesRe = regexp.MustCompile(`(?i)^\W*(?:there(?:['’]s| is| are) )?(?:no|none|keine?|aucune?|ningún|ninguna|nessun[ao]?) `)

var reasonPartsRe = regexp.MustCompile(`(?i)\s*[;,—]\s*(?:(?:and|or|but|und|oder|aber|et|ou|mais)\s+)?|\s+(?:and|but|und|aber|et|mais|y|pero|e|ma)\s+|\s+[-–]\s+|\.\s+`)

// withoutCopied is a reason without the conditions it copies: those say what's asked for, and not how it is. At its ends a mark may be gone:
// `Built in 1950 or later" — it is of 1932`.
func withoutCopied(s string) string {
	out, open := "", -1
	from := 0
	for i, r := range s {
		if !strings.ContainsRune(`"“”„`, r) {
			continue
		}
		next, size := utf8.DecodeRuneInString(s[i+utf8.RuneLen(r):])
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		opens := r != '”' && size > 0 && !unicode.IsSpace(next) && !unicode.IsPunct(next) && (i == 0 || unicode.IsSpace(before) || before == '(')
		switch {
		case open < 0 && opens:
			out, open = out+s[from:i]+" ", i
		case open < 0: // it began before the reason does
			out = ""
		default:
			open = -1
		}
		from = i + utf8.RuneLen(r)
	}
	if open < 0 {
		out += s[from:]
	}
	return strings.TrimSpace(out)
}

// withinLimits is that for a reason that speaks of nothing but a day.
func (p *tablePlan) withinLimits(why string) string {
	own := boundDateRe.ReplaceAllString(why, " ") // what's left has the thing's own day
	days := datesIn(own)
	if len(days) == 0 {
		return ""
	}
	rest := aboutDaysRe.ReplaceAllString(ownDayRe.ReplaceAllString(own, " "), " ")
	if slices.ContainsFunc(nameTokens(rest), func(w string) bool { return !p.kind[w] && strings.IndexFunc(w, unicode.IsLetter) >= 0 }) { // it says something else as well
		return ""
	}
	said, today := "", time.Now().Format("2006-01-02")
	for _, x := range p.Limits {
		if k := p.Columns[x.col].Kind; k != tableDate && k != tableYear {
			continue
		}
		for _, d := range days {
			against := func(limit string) int { // as much as both of them say of the day
				n := min(len(d), len(limit))
				return strings.Compare(d[:n], limit[:n])
			}
			for _, limit := range []struct {
				says string
				past int
			}{{x.least, -1}, {x.most, 1}} {
				if l := datesIn(limit.says); len(l) > 0 && against(l[0]) == limit.past {
					return ""
				}
			}
			if against(today) > 0 { // it isn't out yet
				return ""
			}
		}
		said = strings.TrimSpace(ownDayRe.FindString(own)) + " lies within what was asked for (" + limitWords(x) + ")"
	}
	return said
}
