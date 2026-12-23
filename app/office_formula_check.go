package main

// A formula as a file holds it. Excel asks to repair a file with one formula it can't read in it, a bracket left open
// or an argument too few, so each is read here first by Excel's own rules, and one that can't be is left as the
// words it is, with why. Formulas that would reach out of the file, to the web or to another program, are left as
// words too.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// functionTakes is how many arguments Excel's everyday functions take, at least and at most (-1: any number).
var functionTakes = func() map[string][2]int {
	out := map[string][2]int{}
	for spec, names := range map[string]string{
		"0-0":  "PI RAND NOW TODAY NA TRUE FALSE",
		"0-1":  "ROW COLUMN SHEET SHEETS",
		"1-1":  "NOT ABS INT SQRT EXP LN LOG10 SIGN EVEN ODD FACT SIN COS TAN ASIN ACOS ATAN RADIANS DEGREES COUNTBLANK ROWS COLUMNS TRANSPOSE LEN UPPER LOWER PROPER TRIM CLEAN VALUE CHAR CODE T N DATEVALUE TIMEVALUE YEAR MONTH DAY HOUR MINUTE SECOND ISOWEEKNUM ISBLANK ISERROR ISERR ISNA ISNUMBER ISTEXT ISNONTEXT ISEVEN ISODD ISLOGICAL ISREF ISFORMULA TYPE ERROR.TYPE FORMULATEXT UNICHAR UNICODE",
		"1-2":  "LOG TRUNC LEFT RIGHT DOLLAR WEEKDAY WEEKNUM IRR INDIRECT HYPERLINK CELL ROMAN",
		"1-3":  "FIXED CEILING.MATH FLOOR.MATH UNIQUE NUMBERVALUE",
		"1-4":  "SORT SEQUENCE TREND LINEST GROWTH",
		"1-5":  "RANDARRAY",
		"1--1": "SUM AVERAGE MIN MAX COUNT COUNTA PRODUCT MEDIAN STDEV STDEV.S STDEV.P STDEVP VAR VAR.S VAR.P VARP MODE MODE.SNGL GCD LCM AND OR XOR CONCATENATE CONCAT AVERAGEA MAXA MINA SUMSQ GEOMEAN HARMEAN SUMPRODUCT AVEDEV DEVSQ",
		"2-2":  "ROUND ROUNDUP ROUNDDOWN MOD POWER CEILING FLOOR MROUND RANDBETWEEN QUOTIENT ATAN2 COMBIN PERMUT IFERROR IFNA COUNTIF REPT TEXT EXACT EDATE EOMONTH DAYS LARGE SMALL PERCENTILE PERCENTILE.INC PERCENTILE.EXC QUARTILE QUARTILE.INC QUARTILE.EXC CORREL SLOPE INTERCEPT RSQ COVAR EFFECT NOMINAL FREQUENCY MMULT",
		"2-3":  "IF SUMIF AVERAGEIF LOOKUP MATCH FIND SEARCH NETWORKDAYS WORKDAY YEARFRAC DAYS360 RANK RANK.EQ RANK.AVG PERCENTRANK FILTER XIRR",
		"2-4":  "INDEX XMATCH TAKE DROP",
		"2-5":  "ADDRESS",
		"2-6":  "TEXTSPLIT TEXTBEFORE TEXTAFTER",
		"2--1": "IFS CHOOSE COUNTIFS SUBTOTAL NPV SORTBY",
		"3-3":  "MID DATE TIME DATEDIF FORECAST FORECAST.LINEAR XNPV SLN NORM.INV",
		"3-4":  "VLOOKUP HLOOKUP SUBSTITUTE",
		"3-5":  "OFFSET PMT FV PV NPER",
		"3-6":  "XLOOKUP RATE",
		"3--1": "SWITCH SUMIFS AVERAGEIFS MAXIFS MINIFS TEXTJOIN AGGREGATE LET",
		"4-4":  "REPLACE SYD NORM.DIST",
		"4-5":  "DB DDB",
		"4-6":  "IPMT PPMT",
		"6-6":  "CUMIPMT CUMPRINC",
	} {
		var a, b int
		fmt.Sscanf(spec, "%d-%d", &a, &b)
		for _, n := range strings.Fields(names) {
			out[n] = [2]int{a, b}
		}
	}
	return out
}()

// newer are functions Excel got after 2007, which a file has to name with a mark before them.
var newer = func() map[string]string {
	out := map[string]string{"SORT": "_xlfn._xlws.", "FILTER": "_xlfn._xlws."}
	for _, n := range strings.Fields("CONCAT TEXTJOIN IFS SWITCH MAXIFS MINIFS XLOOKUP XMATCH IFNA DAYS NUMBERVALUE STDEV.S STDEV.P VAR.S VAR.P RANK.EQ RANK.AVG MODE.SNGL PERCENTILE.INC PERCENTILE.EXC QUARTILE.INC QUARTILE.EXC FORECAST.LINEAR UNIQUE SEQUENCE SORTBY RANDARRAY LET TAKE DROP TEXTSPLIT TEXTBEFORE TEXTAFTER ISOWEEKNUM XOR SHEET SHEETS ISFORMULA FORMULATEXT CEILING.MATH FLOOR.MATH UNICHAR UNICODE NORM.INV NORM.DIST VSTACK HSTACK TOCOL TOROW") {
		out[n] = "_xlfn."
	}
	return out
}()

// reachesOut are functions that ask the web or another program for something as the file is opened.
var reachesOut = map[string]bool{"WEBSERVICE": true, "IMAGE": true, "RTD": true, "CALL": true, "REGISTER": true, "REGISTER.ID": true, "EXEC": true, "FILTERXML": true, "SQL.REQUEST": true, "DDE": true}

// spills are functions that give a list, of which a file made here shows the first.
var spills = map[string]bool{"SORT": true, "SORTBY": true, "FILTER": true, "UNIQUE": true, "SEQUENCE": true, "RANDARRAY": true, "TRANSPOSE": true, "TEXTSPLIT": true, "VSTACK": true, "HSTACK": true, "TAKE": true, "DROP": true, "TOCOL": true, "TOROW": true}

// pointing are functions that may give cells rather than what's in them.
var pointing = map[string]bool{"INDEX": true, "OFFSET": true, "INDIRECT": true, "CHOOSE": true, "IF": true, "IFS": true, "SWITCH": true, "XLOOKUP": true, "LET": true, "TAKE": true, "DROP": true}

var (
	formulaErrRe = regexp.MustCompile(`^#(?:N/A|DIV/0!|REF!|NAME\?|VALUE!|NUM!|NULL!)`)
	openRangeRe  = regexp.MustCompile(`^:\$?[A-Za-z]{1,3}\b`)
	listWordsRe  = regexp.MustCompile(`"(?:[^"]|"")*"`)
	listRe       = regexp.MustCompile(`(?i)^\{` + listItem + `(?:[,;]` + listItem + `)*\}`)
)

const listItem = `\s*(?:[-+]?(?:\d+\.?\d*|\.\d+)(?:E[-+]?\d+)?|TRUE|FALSE|#(?:N/A|DIV/0!|REF!|NAME\?|VALUE!|NUM!|NULL!)|"(?:[^"]|"")*")\s*`

// onlyCells says whether a function's n-th argument, from 1, has to be cells: Excel asks to repair a file where it's
// something worked out of them.
func onlyCells(name string, n int) bool {
	switch name {
	case "COUNTIF", "COUNTBLANK":
		return n == 1
	case "SUMIF", "AVERAGEIF":
		return n != 2
	case "COUNTIFS":
		return n%2 == 1
	case "SUMIFS", "AVERAGEIFS", "MAXIFS", "MINIFS":
		return n == 1 || n%2 == 0
	case "RANK", "RANK.EQ", "RANK.AVG":
		return n == 2
	case "SUBTOTAL":
		return n > 1
	}
	return false
}

// formulaCheck reads a formula by Excel's rules, and writes it as a file has it.
type formulaCheck struct {
	src    string
	i      int
	deep   int
	out    strings.Builder
	sheets *sheetNames
	comma  byte // what parts its arguments: a comma, or a semicolon as some countries write them
	cells  bool // what was read last is cells, not something worked out of them
	odd    []string
	list   bool // it gives a list
}

// checkFormula gives a formula as a file holds it. why: it can't be in one ("" when it can).
func checkFormula(f string, sheets *sheetNames) (file string, c *formulaCheck, why string) {
	if utf8.RuneCountInString(f) > 8000 {
		return "", nil, "it's too long for a formula"
	}
	for _, comma := range []byte{',', ';'} {
		c = &formulaCheck{src: f, sheets: sheets, comma: comma}
		w := c.expr()
		c.space()
		if w == "" && c.i < len(c.src) {
			w = fmt.Sprintf("Excel can't read it from `%s` on", shortLine(c.src[c.i:], 20))
		}
		if w == "" {
			return c.out.String(), c, ""
		}
		if why == "" {
			why = w
		}
		if !strings.Contains(f, ";") {
			break
		}
	}
	return "", nil, why
}

func (c *formulaCheck) space() {
	for c.i < len(c.src) && strings.IndexByte(" \t\n", c.src[c.i]) >= 0 {
		c.i++
	}
}

func (c *formulaCheck) take(s string) bool {
	c.space()
	if strings.HasPrefix(c.src[c.i:], s) {
		c.i += len(s)
		return true
	}
	return false
}

func (c *formulaCheck) expr() string {
	if c.deep++; c.deep > 60 {
		return "it goes too deep"
	}
	defer func() { c.deep-- }()
	cells := true
	for {
		for c.take("-") || c.take("+") {
			c.out.WriteByte(c.src[c.i-1])
			cells = false
		}
		c.cells = false
		if why := c.value(); why != "" {
			return why
		}
		cells = cells && c.cells
		for c.take("%") {
			c.out.WriteByte('%')
			cells = false
		}
		op := ""
		for _, o := range []string{"<>", "<=", ">=", "=", "<", ">", "+", "-", "*", "/", "^", "&", ":"} {
			if c.take(o) {
				op = o
				break
			}
		}
		if op == "" {
			c.cells = cells
			return ""
		}
		cells = cells && op == ":"
		c.out.WriteString(op)
	}
}

func (c *formulaCheck) value() string {
	c.space()
	if c.i >= len(c.src) {
		return "it ends too early"
	}
	rest := c.src[c.i:]
	switch rest[0] {
	case '(':
		c.i++
		c.out.WriteByte('(')
		if why := c.expr(); why != "" {
			return why
		}
		if !c.take(")") {
			return "a bracket in it isn't closed"
		}
		c.out.WriteByte(')')
		return ""
	case '"':
		for i := 1; i < len(rest); i++ {
			if rest[i] != '"' {
				continue
			}
			if i+1 < len(rest) && rest[i+1] == '"' {
				i++
				continue
			}
			if utf8.RuneCountInString(rest[:i]) > 250 {
				return "words in a formula have 255 letters at most"
			}
			c.out.WriteString(rest[:i+1])
			c.i += i + 1
			return ""
		}
		return "its quotes aren't closed"
	case '{':
		list := listRe.FindString(rest)
		if list == "" {
			return "a list in curly brackets holds only numbers and words in quotes"
		}
		wide := -1
		for _, row := range strings.Split(listWordsRe.ReplaceAllString(list, "0"), ";") {
			n := strings.Count(row, ",")
			if wide >= 0 && n != wide {
				return "the rows of the list in it aren't as long as each other"
			}
			wide = n
		}
		c.out.WriteString(list)
		c.i += len(list)
		return ""
	case '#':
		if m := formulaErrRe.FindString(rest); m != "" {
			c.out.WriteString(m)
			c.i += len(m)
			c.cells = m == "#REF!" // cells that are gone
			return ""
		}
	}
	if m := formulaNameRe.FindString(rest); m != "" && strings.HasPrefix(strings.TrimLeft(rest[len(m):], " "), "(") {
		c.i += len(m)
		c.take("(")
		return c.call(strings.ToUpper(m))
	}
	if m := formulaRefRe.FindStringSubmatch(rest); m != nil {
		after := rest[len(m[0]):]
		if after == "" || !(after[0] == '_' || after[0] == '.' || after[0] == '!' || after[0] == '[' || after[0] == '|' || after[0] >= '0' && after[0] <= '9' || after[0]|0x20 >= 'a' && after[0]|0x20 <= 'z') {
			if e := openRangeRe.FindString(after); e != "" { // B2:B is Google's
				return fmt.Sprintf("Excel can't read `%s` in it: `%s500`, say, or `%s%s` for all of it", m[0]+e, m[0]+e, strings.TrimRight(m[0], "$0123456789"), e)
			}
			ref := m[0]
			if name := strings.ReplaceAll(m[1], "''", "'") + m[2]; name != "" {
				k, ok := c.sheets.find(name)
				if !ok {
					return fmt.Sprintf("the file has no sheet \"%s\"", shortLine(name, 40))
				}
				c.out.WriteString("'" + strings.ReplaceAll(c.sheets.names[k], "'", "''") + "'!")
				ref = ref[strings.LastIndexByte(ref, '!')+1:]
			}
			c.out.WriteString(strings.ToUpper(ref))
			c.i += len(m[0])
			c.cells = true
			return ""
		}
	}
	if m := formulaNumRe.FindString(rest); m != "" {
		after := rest[len(m):]
		if after != "" && (after[0] == '_' || after[0]|0x20 >= 'a' && after[0]|0x20 <= 'z') {
			return fmt.Sprintf("Excel can't read `%s` in it", shortLine(rest, 20))
		}
		c.out.WriteString(m)
		c.i += len(m)
		return ""
	}
	if m := formulaNameRe.FindString(rest); m != "" {
		after := rest[len(m):]
		if after != "" && strings.IndexByte("![|{#@", after[0]) >= 0 {
			return "it reaches out of the file"
		}
		c.out.WriteString(m)
		c.i += len(m)
		c.cells = !strings.EqualFold(m, "TRUE") && !strings.EqualFold(m, "FALSE") // a name of some, perhaps
		return ""
	}
	return fmt.Sprintf("Excel can't read `%s` in it", shortLine(rest, 20))
}

func (c *formulaCheck) call(name string) string {
	if reachesOut[name] {
		return name + " reaches out of the file, and Chimera writes none that do"
	}
	c.list = c.list || spills[name]
	c.out.WriteString(newer[name] + name + "(")
	n := 0
	if !c.take(")") {
		for {
			n++
			c.space()
			if c.i < len(c.src) && c.src[c.i] != c.comma && c.src[c.i] != ')' { // an argument left out is fine
				if why := c.expr(); why != "" {
					return why
				}
				if onlyCells(name, n) && !c.cells {
					return name + " takes only cells there, B2:B9 say, and nothing worked out of them: SUMPRODUCT can do that"
				}
			}
			if c.take(string(c.comma)) {
				c.out.WriteByte(',')
				continue
			}
			if c.take(")") {
				break
			}
			if c.space(); c.i >= len(c.src) {
				return "a bracket in it isn't closed"
			}
			return fmt.Sprintf("Excel can't read it from `%s` on", shortLine(c.src[c.i:], 20))
		}
	}
	c.out.WriteByte(')')
	c.cells = pointing[name]
	takes, ok := functionTakes[name]
	switch {
	case !ok:
		if len(c.odd) < 5 {
			c.odd = append(c.odd, name)
		}
	case n < takes[0]:
		return name + " needs at least " + countOf(takes[0], "argument", "arguments")
	case takes[1] >= 0 && n > takes[1]:
		return name + " takes " + countOf(takes[1], "argument", "arguments") + " at most"
	case n%2 != 0 && (name == "COUNTIFS" || name == "IFS"), n%2 == 0 && slices.Contains([]string{"SUMIFS", "AVERAGEIFS", "MAXIFS", "MINIFS"}, name):
		return name + " takes its tests in pairs, and one of them has no other half"
	}
	return ""
}
