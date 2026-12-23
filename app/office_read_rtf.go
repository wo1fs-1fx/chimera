package main

// RTF files' words. RTF is text full of commands: what's shown stands between them, in groups, some of which (its
// fonts, its colours, its pictures) say nothing. A letter past plain ones comes as a byte in an older encoding or
// as its number in Unicode, with a stand-in after it for programs that don't know Unicode.

import (
	"context"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"
)

// The older encodings a text may be in, from 0x80 on: Central European, Cyrillic, a Mac's, and DOS's, which old
// zips write their names in.
var (
	oldCP1250 = []rune("€\ufffd‚\ufffd„…†‡\ufffd‰Š‹ŚŤŽŹ\ufffd‘’“”•–—\ufffd™š›śťžź\u00a0ˇ˘Ł¤Ą¦§¨©Ş«¬\u00ad®Ż°±˛ł´µ¶·¸ąş»Ľ˝ľżŔÁÂĂÄĹĆÇČÉĘËĚÍÎĎĐŃŇÓÔŐÖ×ŘŮÚŰÜÝŢßŕáâăäĺćçčéęëěíîďđńňóôőö÷řůúűüýţ˙")
	oldCP1251 = []rune("ЂЃ‚ѓ„…†‡€‰Љ‹ЊЌЋЏђ‘’“”•–—\ufffd™љ›њќћџ\u00a0ЎўЈ¤Ґ¦§Ё©Є«¬\u00ad®Ї°±Ііґµ¶·ё№є»јЅѕїАБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯабвгдежзийклмнопрстуфхцчшщъыьэюя")
	oldMac    = []rune("ÄÅÇÉÑÖÜáàâäãåçéèêëíìîïñóòôöõúùûü†°¢£§•¶ß®©™´¨≠ÆØ∞±≤≥¥µ∂∑∏π∫ªºΩæø¿¡¬√ƒ≈∆«»…\u00a0ÀÃÕŒœ–—“”‘’÷◊ÿŸ⁄€‹›ﬁﬂ‡·‚„‰ÂÊÁËÈÍÎÏÌÓÔ\uf8ffÒÚÛÙıˆ˜¯˘˙˚¸˝˛ˇ")
	oldDOS    = []rune("ÇüéâäàåçêëèïîìÄÅÉæÆôöòûùÿÖÜ¢£¥₧ƒáíóúñÑªº¿⌐¬½¼¡«»░▒▓│┤╡╢╖╕╣║╗╝╜╛┐└┴┬├─┼╞╟╚╔╩╦╠═╬╧╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀αßΓπΣσµτΦΘΩδ∞φε∩≡±≥≤⌠⌡÷≈°∙·√ⁿ²■\u00a0")
)

// oldRune is a byte in one of those encodings, by its number.
func oldRune(b byte, page int) rune {
	if b < 0x80 {
		return rune(b)
	}
	switch page {
	case 1250:
		return oldCP1250[b-0x80]
	case 1251:
		return oldCP1251[b-0x80]
	case 10000:
		return oldMac[b-0x80]
	case 437, 850:
		return oldDOS[b-0x80]
	}
	return latinRune(b)
}

// rtfSilent are groups whose text isn't the document's words.
var rtfSilent = map[string]bool{"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true, "pict": true, "object": true, "header": true, "footer": true,
	"headerl": true, "headerr": true, "headerf": true, "footerl": true, "footerr": true, "footerf": true, "fldinst": true, "listtable": true, "themedata": true,
	"listoverridetable": true, "rsidtbl": true, "generator": true, "xmlnstbl": true, "latentstyles": true, "datastore": true, "filetbl": true, "revtbl": true}

// rtfGroup is what holds inside a pair of braces.
type rtfGroup struct {
	silent bool
	page   int
	skip   int // stand-ins after a letter given by its number
}

func rtfWords(ctx context.Context, full string) (*docText, error) {
	st, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if st.Size() > docPartMax {
		return nil, errDocBig
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	var (
		out     = &docLines{}
		text    strings.Builder
		g       = rtfGroup{page: 1252, skip: 1}
		stack   []rtfGroup
		pass    int  // stand-ins still to pass over
		half    rune // the first half of a letter that takes two
		cells   []string
		inTable bool
		head    int
		level   int // how deep in a list
	)
	put := func(r rune) {
		if pass > 0 {
			pass--
			return
		}
		if !g.silent {
			text.WriteRune(r)
		}
	}
	line := func() {
		s := strings.TrimSpace(docWord(text.String()))
		text.Reset()
		if s == "" {
			return
		}
		s = listed(s, level)
		if head > 0 {
			s = strings.Repeat("#", min(head, 6)) + " " + s
		}
		for _, l := range strings.Split(s, "\n") {
			if l = strings.TrimRight(l, " \t"); l != "" {
				out.add(l)
			}
		}
	}
	first := false // right after an opening brace
	for i := 0; i < len(b) && !out.full; i++ {
		if i%(1<<18) == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c := b[i]
		was := first
		first = false
		switch c {
		case '{':
			if len(stack) > 10_000 {
				return nil, errDocBroken
			}
			stack, first = append(stack, g), true
			pass = 0
		case '}':
			if len(stack) == 0 {
				i = len(b)
				break
			}
			g, stack = stack[len(stack)-1], stack[:len(stack)-1]
			pass = 0
		case '\r', '\n':
		case '\\':
			if i++; i >= len(b) {
				break
			}
			switch c := b[i]; {
			case c == '\'': // a byte, in hex
				if i+2 < len(b) {
					if n, err := strconv.ParseUint(string(b[i+1:i+3]), 16, 8); err == nil {
						put(oldRune(byte(n), g.page))
					}
				}
				i += 2
			case c == '*': // a group a program that doesn't know it passes over
				if was {
					g.silent = true
				}
			case c == '~':
				put(' ')
			case c == '_':
				put('-')
			case c == '\n' || c == '\r': // a paragraph's end, as a Mac writes it
				if inTable {
					put(' ')
				} else if !g.silent {
					line()
				}
			case c|0x20 >= 'a' && c|0x20 <= 'z':
				j := i
				for j < len(b) && b[j]|0x20 >= 'a' && b[j]|0x20 <= 'z' && j-i < 40 {
					j++
				}
				word := string(b[i:j])
				k := j
				if k < len(b) && b[k] == '-' {
					k++
				}
				for k < len(b) && b[k] >= '0' && b[k] <= '9' && k-j < 12 {
					k++
				}
				n, err := strconv.Atoi(string(b[j:k]))
				given := err == nil
				if !given {
					k = j
				}
				if i = k - 1; k < len(b) && b[k] == ' ' {
					i = k
				}
				if pass > 0 && word != "u" && word != "bin" && word != "uc" {
					pass--
					continue
				}
				switch word {
				case "ansicpg":
					g.page = n
				case "mac":
					g.page = 10000
				case "uc":
					g.skip = min(max(n, 0), 16)
				case "u":
					r := rune(uint16(int16(n)))
					pass = 0
					switch {
					case utf16.IsSurrogate(r) && half == 0:
						half = r
					case half != 0:
						put(utf16.DecodeRune(half, r))
						half = 0
					default:
						put(r)
					}
					pass = g.skip
				case "bin": // that many bytes of a picture
					i += min(max(n, 0), len(b))
				case "par", "sect", "page":
					if inTable {
						put(' ')
						continue
					}
					if !g.silent {
						line()
					}
				case "line", "lbr":
					put('\n')
				case "tab":
					put('\t')
				case "emdash":
					put('\u2014')
				case "endash":
					put('\u2013')
				case "bullet":
					put('\u2022')
				case "lquote":
					put('\u2018')
				case "rquote":
					put('\u2019')
				case "ldblquote":
					put('\u201c')
				case "rdblquote":
					put('\u201d')
				case "emspace", "enspace":
					put(' ')
				case "pard":
					head, level, inTable = 0, 0, false
				case "ilvl":
					level = min(max(n, 0), 8)
				case "intbl":
					inTable = !g.silent
				case "outlinelevel":
					if !g.silent && n >= 0 && n < 9 {
						head = n + 1
					}
				case "cell":
					if !g.silent {
						cells = append(cells, strings.TrimSpace(docWord(text.String())))
						text.Reset()
					}
				case "row":
					if len(cells) > 0 {
						if l := tableRow(cells); strings.Trim(l, "| ") != "" {
							out.add(l)
						}
					}
					cells, inTable = nil, false
				default:
					if was && rtfSilent[word] {
						g.silent = true
					}
				}
			default: // \{ \} \\
				put(rune(c))
			}
		default:
			put(oldRune(c, g.page))
		}
	}
	line()
	return out.text("an RTF file's words"), nil
}
