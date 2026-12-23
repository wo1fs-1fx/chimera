package main

// Numbers in a sheet that aren't written the English way, and those that aren't numbers at all. Half the world
// writes 1.200,50: read as words, a column of them came to 0. And a cell like "12 kg" is words to every sheet
// program, so a sum passes over it without a sound: the model that wrote it is told.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	commaStyleRe = regexp.MustCompile(`^[-+−]?\s*[$€£¥₹]?\s*(?:\d{1,3}(?:\.\d{3})+,\d+|\d+,\d{1,2})\s*(?:[€%]|kr|zł)?$`)
	pointStyleRe = regexp.MustCompile(`\d,\d{3}|\d\.\d{1,2}(?:\D|$)`)
	nearNumberRe = regexp.MustCompile(`^(?:(?:USD|EUR|GBP|CHF|CAD|AUD|US|C|A|R|Rs\.?|kr\.?) ?)?[^\pL\d]{0,3}\d[^\n]{0,30}$`)
	sumOverRe    = regexp.MustCompile(`(?i)\b(?:SUM|AVERAGE|MIN|MAX|MEDIAN|PRODUCT)\(\s*\$?([A-Z]{1,3})\$?(\d{1,7})\s*:\s*\$?([A-Z]{1,3})\$?(\d{1,7})`)
)

// commaNumbers reads numbers with a decimal comma as the numbers they are, when some of a file's are written so and
// none with a point.
func commaNumbers(sheets []madeSheet) {
	var found, whole []*madeCell
	for _, s := range sheets {
		points := map[int]bool{} // the columns where points stand between thousands: 302.749 under 1.084.831
		for _, r := range s.rows {
			for i := range r {
				points[i] = points[i] || saysPoints(&r[i])
			}
		}
		for _, r := range s.rows {
			for i := range r {
				switch x := &r[i]; {
				case points[i] && pointedRe.MatchString(x.text):
					whole = append(whole, x)
				case x.kind == 't' && commaStyleRe.MatchString(x.text):
					found = append(found, x)
				case x.kind == 'n' && !strings.HasPrefix(x.format, "date") && x.format != "time" && pointStyleRe.MatchString(x.text):
					return
				}
			}
		}
	}
	read := func(x *madeCell, s string) {
		if n := cellOf(s, true); n.kind == 'n' {
			n.bold, n.text = x.bold, x.text
			*x = n
		}
	}
	for _, x := range found {
		read(x, x.text)
	}
	for _, x := range whole {
		read(x, strings.ReplaceAll(x.text, ".", ""))
	}
}

// wordsSummed is what a model hears of cells that look like numbers and are words, where a formula goes over them.
func (b *formulaBook) wordsSummed() string {
	var names []string
	first, left := "", 2_000_000 // cells looked at
	for s := range b.sheets {
		rows := b.sheets[s].rows
		for _, row := range rows {
			for _, x := range row {
				if x.kind != 'f' {
					continue
				}
				for _, m := range sumOverRe.FindAllStringSubmatch(x.text, 20) {
					from, _ := strconv.Atoi(m[2])
					to, _ := strconv.Atoi(m[4])
					for r := max(min(from, to)-1, 0); r < min(max(from, to), len(rows)) && left > 0; r++ {
						left--
						for c := columnOf(m[1]); c <= min(columnOf(m[3]), len(rows[r])-1); c++ {
							if left--; rows[r][c].kind != 't' {
								continue
							}
							if y := rows[r][c]; nearNumberRe.MatchString(y.text) {
								if n := b.name(s, r, c); !slices.Contains(names, n) && len(names) < 500 {
									if names = append(names, n); first == "" {
										first = y.text
									}
								}
							}
						}
					}
				}
			}
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("%s holds words, “%s”, which formulas pass over: write only the number there, and its unit in the column's name", names[0], shortLine(first, 40))
	}
	return fmt.Sprintf("%s hold words, like “%s”, which formulas pass over: write only the numbers there, and the unit in the column's name", listOf(names, 5), shortLine(first, 40))
}

// columnOf is a column's place by its letters: 0 for A.
func columnOf(letters string) int {
	n := 0
	for _, c := range strings.ToUpper(letters) {
		n = n*26 + int(c-'A') + 1
	}
	return n - 1
}

// listOf is some names in a sentence, the first so many of them.
func listOf(names []string, most int) string {
	if len(names) > most {
		return strings.Join(names[:most], ", ") + fmt.Sprintf(" and %d more", len(names)-most)
	}
	return andList(names)
}
