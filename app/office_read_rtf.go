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

// The older encodings a text may be in, from 0x80 on, by their numbers: Windows' own for each part of the world, a
// Mac's, and DOS's, which old zips write their names in.
var oldLetters = map[int][]rune{
	1250:  []rune("€\ufffd‚\ufffd„…†‡\ufffd‰Š‹ŚŤŽŹ\ufffd‘’“”•–—\ufffd™š›śťžź\u00a0ˇ˘Ł¤Ą¦§¨©Ş«¬\u00ad®Ż°±˛ł´µ¶·¸ąş»Ľ˝ľżŔÁÂĂÄĹĆÇČÉĘËĚÍÎĎĐŃŇÓÔŐÖ×ŘŮÚŰÜÝŢßŕáâăäĺćçčéęëěíîďđńňóôőö÷řůúűüýţ˙"),
	1251:  []rune("ЂЃ‚ѓ„…†‡€‰Љ‹ЊЌЋЏђ‘’“”•–—\ufffd™љ›њќћџ\u00a0ЎўЈ¤Ґ¦§Ё©Є«¬\u00ad®Ї°±Ііґµ¶·ё№є»јЅѕїАБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯабвгдежзийклмнопрстуфхцчшщъыьэюя"),
	1253:  []rune("€\ufffd‚ƒ„…†‡\ufffd‰\ufffd‹\ufffd\ufffd\ufffd\ufffd\ufffd‘’“”•–—\ufffd™\ufffd›\ufffd\ufffd\ufffd\ufffd\u00a0΅Ά£¤¥¦§¨©\ufffd«¬\u00ad®―°±²³΄µ¶·ΈΉΊ»Ό½ΎΏΐΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡ\ufffdΣΤΥΦΧΨΩΪΫάέήίΰαβγδεζηθικλμνξοπρςστυφχψωϊϋόύώ\ufffd"),
	1254:  []rune("€\ufffd‚ƒ„…†‡ˆ‰Š‹Œ\ufffd\ufffd\ufffd\ufffd‘’“”•–—˜™š›œ\ufffd\ufffdŸ\u00a0¡¢£¤¥¦§¨©ª«¬\u00ad®¯°±²³´µ¶·¸¹º»¼½¾¿ÀÁÂÃÄÅÆÇÈÉÊËÌÍÎÏĞÑÒÓÔÕÖ×ØÙÚÛÜİŞßàáâãäåæçèéêëìíîïğñòóôõö÷øùúûüışÿ"),
	1255:  []rune("€\ufffd‚ƒ„…†‡ˆ‰\ufffd‹\ufffd\ufffd\ufffd\ufffd\ufffd‘’“”•–—˜™\ufffd›\ufffd\ufffd\ufffd\ufffd\u00a0¡¢£₪¥¦§¨©×«¬\u00ad®¯°±²³´µ¶·¸¹÷»¼½¾¿\u05b0\u05b1\u05b2\u05b3\u05b4\u05b5\u05b6\u05b7\u05b8\u05b9\ufffd\u05bb\u05bc\u05bd\u05be\u05bf\u05c0\u05c1\u05c2\u05c3\u05f0\u05f1\u05f2\u05f3\u05f4\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\u05d0\u05d1\u05d2\u05d3\u05d4\u05d5\u05d6\u05d7\u05d8\u05d9\u05da\u05db\u05dc\u05dd\u05de\u05df\u05e0\u05e1\u05e2\u05e3\u05e4\u05e5\u05e6\u05e7\u05e8\u05e9\u05ea\ufffd\ufffd\u200e\u200f\ufffd"),
	1256:  []rune("€\u067e‚ƒ„…†‡ˆ‰\u0679‹Œ\u0686\u0698\u0688\u06af‘’“”•–—\u06a9™\u0691›œ\u200c\u200d\u06ba\u00a0\u060c¢£¤¥¦§¨©\u06be«¬\u00ad®¯°±²³´µ¶·¸¹\u061b»¼½¾\u061f\u06c1\u0621\u0622\u0623\u0624\u0625\u0626\u0627\u0628\u0629\u062a\u062b\u062c\u062d\u062e\u062f\u0630\u0631\u0632\u0633\u0634\u0635\u0636×\u0637\u0638\u0639\u063a\u0640\u0641\u0642\u0643à\u0644â\u0645\u0646\u0647\u0648çèéêë\u0649\u064aîï\u064b\u064c\u064d\u064eô\u064f\u0650÷\u0651ù\u0652ûü\u200e\u200f\u06d2"),
	1257:  []rune("€\ufffd‚\ufffd„…†‡\ufffd‰\ufffd‹\ufffd¨ˇ¸\ufffd‘’“”•–—\ufffd™\ufffd›\ufffd¯˛\ufffd\u00a0\ufffd¢£¤\ufffd¦§Ø©Ŗ«¬\u00ad®Æ°±²³´µ¶·ø¹ŗ»¼½¾æĄĮĀĆÄÅĘĒČÉŹĖĢĶĪĻŠŃŅÓŌÕÖ×ŲŁŚŪÜŻŽßąįāćäåęēčéźėģķīļšńņóōõö÷ųłśūüżž˙"),
	1258:  []rune("€\ufffd‚ƒ„…†‡ˆ‰\ufffd‹Œ\ufffd\ufffd\ufffd\ufffd‘’“”•–—˜™\ufffd›œ\ufffd\ufffdŸ\u00a0¡¢£¤¥¦§¨©ª«¬\u00ad®¯°±²³´µ¶·¸¹º»¼½¾¿ÀÁÂĂÄÅÆÇÈÉÊË\u0300ÍÎÏĐÑ\u0309ÓÔƠÖ×ØÙÚÛÜƯ\u0303ßàáâăäåæçèéêë\u0301íîïđñ\u0323óôơö÷øùúûüư₫ÿ"),
	874:   []rune("€\ufffd\ufffd\ufffd\ufffd…\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd‘’“”•–—\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\ufffd\u00a0\u0e01\u0e02\u0e03\u0e04\u0e05\u0e06\u0e07\u0e08\u0e09\u0e0a\u0e0b\u0e0c\u0e0d\u0e0e\u0e0f\u0e10\u0e11\u0e12\u0e13\u0e14\u0e15\u0e16\u0e17\u0e18\u0e19\u0e1a\u0e1b\u0e1c\u0e1d\u0e1e\u0e1f\u0e20\u0e21\u0e22\u0e23\u0e24\u0e25\u0e26\u0e27\u0e28\u0e29\u0e2a\u0e2b\u0e2c\u0e2d\u0e2e\u0e2f\u0e30\u0e31\u0e32\u0e33\u0e34\u0e35\u0e36\u0e37\u0e38\u0e39\u0e3a\ufffd\ufffd\ufffd\ufffd\u0e3f\u0e40\u0e41\u0e42\u0e43\u0e44\u0e45\u0e46\u0e47\u0e48\u0e49\u0e4a\u0e4b\u0e4c\u0e4d\u0e4e\u0e4f\u0e50\u0e51\u0e52\u0e53\u0e54\u0e55\u0e56\u0e57\u0e58\u0e59\u0e5a\u0e5b\ufffd\ufffd\ufffd\ufffd"),
	10000: []rune("ÄÅÇÉÑÖÜáàâäãåçéèêëíìîïñóòôöõúùûü†°¢£§•¶ß®©™´¨≠ÆØ∞±≤≥¥µ∂∑∏π∫ªºΩæø¿¡¬√ƒ≈∆«»…\u00a0ÀÃÕŒœ–—“”‘’÷◊ÿŸ⁄€‹›ﬁﬂ‡·‚„‰ÂÊÁËÈÍÎÏÌÓÔ\uf8ffÒÚÛÙıˆ˜¯˘˙˚¸˝˛ˇ"),
	437:   []rune("ÇüéâäàåçêëèïîìÄÅÉæÆôöòûùÿÖÜ¢£¥₧ƒáíóúñÑªº¿⌐¬½¼¡«»░▒▓│┤╡╢╖╕╣║╗╝╜╛┐└┴┬├─┼╞╟╚╔╩╦╠═╬╧╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀αßΓπΣσµτΦΘΩδ∞φε∩≡±≥≤⌠⌡÷≈°∙·√ⁿ²■\u00a0"),
	850:   []rune("ÇüéâäàåçêëèïîìÄÅÉæÆôöòûùÿÖÜø£Ø×ƒáíóúñÑªº¿®¬½¼¡«»░▒▓│┤ÁÂÀ©╣║╗╝¢¥┐└┴┬├─┼ãÃ╚╔╩╦╠═╬¤ðÐÊËÈıÍÎÏ┘┌█▄¦Ì▀ÓßÔÒõÕµþÞÚÛÙýÝ¯´\u00ad±‗¾¶§÷¸°¨·¹³²■\u00a0"),
}

// oldRune is a byte in one of those encodings, by its number.
func oldRune(b byte, page int) rune {
	if t := oldLetters[page]; b >= 0x80 && t != nil {
		return t[b-0x80]
	}
	return latinRune(b)
}

// rtfLetters is which encoding a font's letters are in, by the number RTF has for its part of the world.
var rtfLetters = map[int]int{0: 1252, 2: rtfSigns, 77: 10000, 128: 932, 129: 949, 130: 1361, 134: 936, 136: 950, 161: 1253, 162: 1254, 163: 1258, 177: 1255, 178: 1256, 186: 1257, 204: 1251, 222: 874, 238: 1250, 254: 437, 255: 850}

const rtfSigns = 1 // the number for fonts of signs, which is no encoding's

// twoByteLetters are the encodings with thousands of letters, two bytes each. Their tables aren't here.
var twoByteLetters = map[int]string{932: "Japanese", 936: "Chinese", 949: "Korean", 950: "Chinese", 1361: "Korean"}

// rtfSilent are groups whose text isn't the document's words.
var rtfSilent = map[string]bool{"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true, "pict": true, "object": true, "header": true, "footer": true,
	"headerl": true, "headerr": true, "headerf": true, "footerl": true, "footerr": true, "footerf": true, "fldinst": true, "listtable": true, "themedata": true,
	"listoverridetable": true, "rsidtbl": true, "generator": true, "xmlnstbl": true, "latentstyles": true, "datastore": true, "filetbl": true, "revtbl": true}

// rtfGroup is what holds inside a pair of braces.
type rtfGroup struct {
	silent bool
	fonts  bool // the list of the document's fonts
	font   int  // -1 for the document's own
	skip   int  // stand-ins after a letter given by its number
	up     int  // whether its words stand above the line (1) or below it (-1)
	gone   bool // words taken out while changes were tracked
}

// rtfFont is one of the document's: which encoding its letters are in, 0 for the document's own. signs: the name of
// one that has signs instead, as Wingdings has.
type rtfFont struct {
	page  int
	signs string
}

func rtfWords(ctx context.Context, full string) (*docText, error) {
	st, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if st.Size() > docPartMax {
		return nil, errDocBig
	}
	b, err := readFile(full)
	if err != nil {
		return nil, err
	}
	var (
		out     = &docLines{}
		text    strings.Builder
		g       = rtfGroup{font: -1, skip: 1}
		own     = 1252 // the encoding the document says it's in
		fonts   = map[int]rtfFont{}
		naming  int             // the one its list is at
		name    string          // and its name so far
		usual   = -1            // the one words are in that name none
		at      = -2            // the one the last letter was in
		font    rtfFont         // which is this
		second  bool            // the next byte is the second half of a letter's two
		unread  string          // whose letters aren't read here
		up      int             // where the words being read stand
		off     strings.Builder // and they, while that isn't on the line: the nd of 2nd is raised as a whole
		look    int             // when to see next whether it's been stopped
		stack   []rtfGroup
		pass    int  // stand-ins still to pass over
		half    rune // the first half of a letter that takes two
		cells   [][]byte
		inTable bool
		head    int
		level   int // how deep in a list
	)
	stand := func(next int) { // where the next words do
		text.WriteString(shifted(off.String(), up, 0, lastByte(text.String())))
		off.Reset()
		up = next
	}
	put := func(r rune) {
		if pass > 0 {
			pass--
			return
		}
		if g.silent || g.gone {
			return
		}
		if text.Len()+off.Len() > docWordsMax {
			out.full = true
			return
		}
		if g.up != up {
			stand(g.up)
		}
		if up == 0 {
			text.WriteRune(r)
		} else {
			off.WriteRune(r)
		}
	}
	letter := func(b byte) { // one written as a byte: which it is goes by its font
		switch {
		case pass > 0:
			pass--
			return
		case g.fonts && b == ';':
			f := fonts[naming]
			f.signs = ""
			if name = strings.ToLower(strings.TrimSpace(name)); f.page == rtfSigns && (name == "symbol" || strings.HasPrefix(name, "wingdings")) {
				f.signs = name
			}
			fonts[naming], name = f, ""
			return
		case g.fonts && len(name) < 40:
			name += string(rune(b))
			return
		case g.silent:
			return
		}
		k := g.font
		if k < 0 {
			k = usual
		}
		if k != at {
			at, font = k, fonts[k]
		}
		page := font.page
		if page <= rtfSigns {
			page = own
		}
		switch whose := twoByteLetters[page]; {
		case second:
			second = false
		case font.signs != "" && b > ' ':
			for _, r := range firstNonEmpty(symbolOf(font.signs, strconv.FormatUint(uint64(b), 16)), string(latinRune(b))) {
				put(r)
			}
		case b < 0x80:
			put(rune(b))
		case page == 932 && b > 0xA0 && b < 0xE0: // the narrow ones have a byte
			put(rune(b) - 0xA1 + '｡')
		case whose != "":
			second, unread = true, whose
			put('?')
		default:
			put(oldRune(b, page))
		}
	}
	line := func() {
		stand(0)
		s := strings.TrimSpace(docWord(text.String()))
		text.Reset()
		if s == "" {
			return
		}
		s = listed(s, level)
		if head > 0 {
			s = strings.Repeat("#", min(head, 6)) + " " + s
		}
		for l := range strings.SplitSeq(s, "\n") {
			if l = strings.TrimRight(l, " \t"); l != "" {
				out.add(l)
			}
		}
	}
	first := false // right after an opening brace
	for i := 0; i < len(b) && !out.full; i++ {
		if i >= look {
			if look = i + 1<<18; ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		c := b[i]
		opened := first
		first = false
		switch c {
		case '{':
			if len(stack) > 10_000 {
				return nil, errDocBroken
			}
			stack, first = append(stack, g), true
			pass, second = 0, false
		case '}':
			if len(stack) == 0 {
				i = len(b)
				break
			}
			g, stack = stack[len(stack)-1], stack[:len(stack)-1]
			pass, second = 0, false
		case '\r', '\n':
		case '\\':
			if i++; i >= len(b) {
				break
			}
			switch c := b[i]; {
			case c == '\'': // a byte, in hex
				if i+2 < len(b) {
					if n, err := strconv.ParseUint(string(b[i+1:i+3]), 16, 8); err == nil {
						letter(byte(n))
					}
				}
				i += 2
			case c == '*': // a group a program that doesn't know it passes over
				if opened {
					g.silent, g.fonts = true, false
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
				second = false
				if pass > 0 && word != "u" && word != "bin" && word != "uc" {
					pass--
					continue
				}
				switch word {
				case "ansicpg":
					own = n
				case "mac":
					own = 10000
				case "pc":
					own = 437
				case "pca":
					own = 850
				case "deff":
					usual = n
				case "f":
					if g.fonts {
						naming, name = n, ""
					} else {
						g.font = n
					}
				case "fcharset":
					if g.fonts && len(fonts) < 10_000 {
						fonts[naming] = rtfFont{page: rtfLetters[n]}
					}
				case "cpg":
					if g.fonts && len(fonts) < 10_000 {
						fonts[naming] = rtfFont{page: n}
					}
				case "plain":
					g.font, g.up, g.gone = -1, 0, false
				case "deleted":
					g.gone = !given || n != 0
				case "super", "sub":
					g.up = map[string]int{"super": 1, "sub": -1}[word]
				case "nosupersub":
					g.up = 0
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
					if g.silent {
						continue
					}
					stand(0)
					if s := strings.TrimSpace(docWord(text.String())); len(cells) < rowCellsMax {
						cells = append(cells, []byte(s))
					} else {
						cells[len(cells)-1] = moreWords(cells[len(cells)-1], s)
					}
					text.Reset()
				case "nestcell", "nestrow": // of a table in a cell
					put(' ')
				case "row":
					if len(cells) > 0 {
						if l := tableRow(rowWords(cells)); strings.Trim(l, "| ") != "" {
							out.add(l)
						}
					}
					cells, inTable = nil, false
				default:
					if opened && rtfSilent[word] {
						g.silent, g.fonts = true, word == "fonttbl"
					}
				}
			default: // \{ \} \\
				put(rune(c))
			}
		default:
			letter(c)
		}
	}
	line()
	if unread != "" {
		s := "its " + unread + " letters are written in an old way that isn't read here: a ? stands for each"
		if as := readAsFrom(ctx); as != nil {
			as.unread = upperFirst(s)
		} else {
			out.add("[" + s + "]")
		}
	}
	return out.text("an RTF file's words"), nil
}
