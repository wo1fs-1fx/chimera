package main

// What isn't written on the line, and signs that aren't letters: raised digits, equations, the boxes and arrows of
// fonts like Wingdings. Taken as plain letters 10⁶ would say 106, and ½ would say 12.

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	raisedLetters = strings.NewReplacer("0", "⁰", "1", "¹", "2", "²", "3", "³", "4", "⁴", "5", "⁵", "6", "⁶", "7", "⁷", "8", "⁸", "9", "⁹",
		"+", "⁺", "-", "⁻", "−", "⁻", "–", "⁻", "=", "⁼", "(", "⁽", ")", "⁾", "n", "ⁿ", "i", "ⁱ")
	raisedNumRe = regexp.MustCompile(`^[-+−–]?\d+(?:[.,/]\d+)+$`)
)

// raised is words that stand above the line. Digits have letters of their own for that, and another number gets a ^.
// Whatever else is raised, as in 1st, reads right as it is.
func raised(s string) string {
	t := strings.TrimSpace(s)
	switch {
	case t == "":
	case strings.Trim(t, "0123456789+-−–=()ni") == "" && (len(t) == 1 || strings.Trim(t, "ni") != ""):
		return raisedLetters.Replace(s)
	case raisedNumRe.MatchString(t):
		if strings.Contains(t, "/") {
			t = "(" + t + ")"
		}
		return "^" + t
	}
	return s
}

// shifted is words that stand above the line (up over 0), below it (under 0) or on it, as they're written on one. was:
// where the words before them stood, which end in the letter last.
func shifted(s string, up, was int, last byte) string {
	switch {
	case up > 0:
		return raised(s)
	case up < 0 && was >= 0 && s != "" && s[0] >= '0' && s[0] <= '9' && last >= '0' && last <= '9':
		return "_" + s // 1010 to the base of 2 isn't 10102
	}
	return s
}

// vertAligns is where words stand, as Word and Excel say it.
var vertAligns = map[string]int{"superscript": 1, "subscript": -1}

// lastByte is what some words end in, 0 for none.
func lastByte[T string | []byte](s T) byte {
	if len(s) == 0 {
		return 0
	}
	return s[len(s)-1]
}

// symbolLetters are the signs of the font Symbol, from the space on, and from 0xA0 on.
var symbolLetters = [2][]rune{
	[]rune(" !∀#∃%&∋()∗+,−./0123456789:;<=>?≅ΑΒΧΔΕΦΓΗΙϑΚΛΜΝΟΠΘΡΣΤΥςΩΞΨΖ[∴]⊥_‾αβχδεφγηιϕκλμνοπθρστυϖωξψζ{|}∼"),
	[]rune("€ϒ′≤⁄∞ƒ♣♦♥♠↔←↑→↓°±″≥×∝∂•÷≠≡≈…⏐⎯↵ℵℑℜ℘⊗⊕∅∩∪⊃⊇⊄⊂⊆∈∉∠∇®©™∏√⋅¬∧∨⇔⇐⇑⇒⇓◊〈®©™∑"),
}

// symbolOf is a sign that's given by its font and its number there, "" for one that isn't known here.
func symbolOf(font, number string) string {
	n, err := strconv.ParseUint(number, 16, 32)
	if err != nil {
		return ""
	}
	own := n
	if n >= 0xF000 && n < 0xF100 {
		n -= 0xF000
	}
	switch font = strings.ToLower(strings.TrimSpace(font)); font {
	case "wingdings":
		return map[uint64]string{0xFE: "☑", 0xFD: "☒", 0x78: "☒", 0xA8: "☐", 0x6F: "☐", 0x70: "☐", 0x71: "☐", 0x72: "☐", 0xFC: "✓", 0xFB: "✗", 0xE0: "→", 0xDF: "←", 0xE1: "↑", 0xE2: "↓", 0xE8: "→",
			0x6C: "●", 0x6E: "■", 0xA7: "▪", 0x4A: "☺", 0x4C: "☹"}[n]
	case "wingdings 2":
		return map[uint64]string{0x52: "☑", 0x51: "☒", 0x53: "☒", 0x54: "☒", 0xA3: "☐", 0x50: "✓", 0x4F: "✗"}[n]
	case "symbol":
		if n >= 0x20 && int(n-0x20) < len(symbolLetters[0]) {
			return string(symbolLetters[0][n-0x20])
		} else if n >= 0xA0 && int(n-0xA0) < len(symbolLetters[1]) {
			return string(symbolLetters[1][n-0xA0])
		}
		return ""
	}
	if r := rune(own); own <= unicode.MaxRune && unicode.IsPrint(r) && !unicode.Is(unicode.Co, r) && utf8.ValidRune(r) { // a font like any other
		return string(r)
	}
	return ""
}

// equation is a formula on one line, as it would be typed: 1/2, 10⁶, √(x+1). It reads all that's in the element just
// begun.
func equation(d *docXML, name string, deep int) (string, error) {
	var (
		b    strings.Builder
		part = map[string]string{}
		was  string // what was written last
	)
	for {
		t, err := d.RawToken()
		if err != nil {
			return b.String(), err
		}
		switch e := t.(type) {
		case xml.CharData:
			if name == "t" {
				b.Write(e)
			}
		case xml.EndElement:
			return equationOf(name, b.String(), part), nil
		case xml.StartElement:
			n := e.Name.Local
			switch {
			case n == "rPr", n == "ctrlPr", n == "del", deep > 40:
				if err := skipElement(d); err != nil {
					return b.String(), err
				}
				continue
			case strings.HasSuffix(n, "Pr"): // its brackets, its sign
				if err := equationLook(d, part); err != nil {
					return b.String(), err
				}
				continue
			}
			s, err := equation(d, n, deep+1)
			switch n {
			case "num", "den", "e", "sup", "sub", "deg", "lim", "fName":
				part[n] = s
			}
			switch {
			case b.Len() == 0 || s == "":
			case n == "e" && (name == "d" || name == "mr"):
				b.WriteString(", ")
			case n == "e" && name == "eqArr", n == "mr":
				b.WriteString("; ")
			case n == "f" || was == "f": // 5 1/2, and 1/2 x
				last, _ := utf8.DecodeLastRuneInString(b.String())
				first, _ := utf8.DecodeRuneInString(s)
				if equationWord(last) && equationWord(first) {
					b.WriteByte(' ')
				}
			}
			if s != "" {
				b.WriteString(s)
				was = n
			}
			if err != nil {
				return b.String(), err
			}
		}
	}
}

func equationWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '(' || r == ')' || r == '√'
}

// equationLook reads how a part of a formula looks into part: its brackets, its sign.
func equationLook(d *docXML, part map[string]string) error {
	for deep := 1; deep > 0; {
		t, err := d.RawToken()
		if err != nil {
			return err
		}
		switch e := t.(type) {
		case xml.StartElement:
			deep++
			for _, a := range e.Attr {
				if a.Name.Local == "val" {
					part["."+e.Name.Local] = a.Value
				}
			}
		case xml.EndElement:
			deep--
		}
	}
	return nil
}

// equationOf puts a formula's parts on a line.
func equationOf(name, all string, part map[string]string) string {
	or := func(key, other string) string {
		if s, ok := part[key]; ok {
			return s
		}
		return other
	}
	power := func(s string) string {
		if s == "" {
			return ""
		}
		if up := raised(s); up != s {
			return up
		}
		return "^" + oneTerm(s)
	}
	base := func(s string) string {
		if s == "" {
			return ""
		}
		return "_" + oneTerm(s)
	}
	switch name {
	case "f":
		if part[".type"] == "noBar" {
			return "(" + part["num"] + " over " + part["den"] + ")"
		}
		den := oneTerm(part["den"])
		if n := strings.IndexFunc(den, unicode.IsLetter); n >= 0 && den[0] != '(' && utf8.RuneCountInString(den) > 1 && (n > 0 || strings.IndexFunc(den[1:], unicode.IsLetter) >= 0) {
			den = "(" + den + ")" // 1/(2a) isn't half of a
		}
		return oneTerm(part["num"]) + "/" + den
	case "sSup", "sSub", "sSubSup":
		return oneTerm(part["e"]) + base(part["sub"]) + power(part["sup"])
	case "sPre":
		return power(part["sup"]) + base(part["sub"]) + " " + part["e"]
	case "limLow", "limUpp":
		return part["e"] + "_" + oneTerm(part["lim"])
	case "rad":
		return power(part["deg"]) + "√" + oneTerm(part["e"])
	case "nary":
		return or(".chr", "∫") + base(part["sub"]) + power(part["sup"]) + " " + part["e"]
	case "func":
		return part["fName"] + " " + part["e"]
	case "d":
		return or(".begChr", "(") + all + or(".endChr", ")")
	case "m":
		return "[" + all + "]"
	}
	return all
}

// oneTerm is part of a formula that stays together beside what's next to it: in brackets when it's more than one.
func oneTerm(s string) string {
	s = strings.TrimSpace(s)
	if strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !strings.ContainsRune(".,∞%°′", r)
	}) && !(strings.HasPrefix(s, "(") && strings.IndexByte(s, ')') == len(s)-1) {
		return "(" + s + ")"
	}
	return s
}
