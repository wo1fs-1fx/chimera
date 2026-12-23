package main

// Finding a file by a name that looks the same but isn't written the same (tool set 13, Dec 22 2026). macOS puts
// a narrow no-break space in a screenshot's name ("... at 10.11.12\u202fAM.png"), curls the quotes in French ones
// and keeps an accent apart from its letter; a model types a plain space, a straight quote and one letter, and was
// told there's no such file, with the same name to the eye beside it. So names are compared folded: every space,
// quote and dash of a kind alike, accents apart from their letters, capitals as small letters, and what doesn't
// show left out.

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// accents are letters with a mark, by the mark: each pair a letter and the same letter with it (Unicode's
// canonical decompositions of Latin, Greek, Cyrillic and Japanese letters, which Go's own library doesn't have).
var accents = map[rune]string{
	0x0300: "AÀEÈIÌOÒUÙaàeèiìoòuùÜǛüǜNǸnǹЕЀИЍеѐиѝĒḔēḕŌṐōṑWẀwẁÂẦâầĂẰăằÊỀêềÔỒôồƠỜơờƯỪưừYỲyỳἀἂἁἃἈἊἉἋἐἒἑἓἘἚἙἛἠἢἡἣἨἪἩἫἰἲἱἳἸἺἹἻὀὂὁὃὈὊὉὋὐὒὑὓὙὛὠὢὡὣὨὪὩὫαὰεὲηὴιὶοὸυὺωὼΑᾺΕῈΗῊ᾿῍ϊῒΙῚ῾῝ϋῢΥῪ¨῭ΟῸΩῺ",
	0x0301: "AÁEÉIÍOÓUÚYÝaáeéiíoóuúyýCĆcćLĹlĺNŃnńRŔrŕSŚsśZŹzźÜǗüǘGǴgǵÅǺåǻÆǼæǽØǾøǿ¨΅ΑΆΕΈΗΉΙΊΟΌΥΎΩΏϊΐαάεέηήιίϋΰοόυύωώϒϓГЃКЌгѓкќÇḈçḉĒḖēḗÏḮïḯKḰkḱMḾmḿÕṌõṍŌṒōṓPṔpṕŨṸũṹWẂwẃÂẤâấĂẮăắÊẾêếÔỐôốƠỚơớƯỨưứἀἄἁἅἈἌἉἍἐἔἑἕἘἜἙἝἠἤἡἥἨἬἩἭἰἴἱἵἸἼἹἽὀὄὁὅὈὌὉὍὐὔὑὕὙὝὠὤὡὥὨὬὩὭ᾿῎῾῞",
	0x0302: "AÂEÊIÎOÔUÛaâeêiîoôuûCĈcĉGĜgĝHĤhĥJĴjĵSŜsŝWŴwŵYŶyŷZẐzẑẠẬạậẸỆẹệỌỘọộ",
	0x0303: "AÃNÑOÕaãnñoõIĨiĩUŨuũVṼvṽÂẪâẫĂẴăẵEẼeẽÊỄêễÔỖôỗƠỠơỡƯỮưữYỸyỹ",
	0x0304: "AĀaāEĒeēIĪiīOŌoōUŪuūÜǕüǖÄǞäǟȦǠȧǡÆǢæǣǪǬǫǭÖȪöȫÕȬõȭȮȰȯȱYȲyȳИӢиӣУӮуӯGḠgḡḶḸḷḹṚṜṛṝαᾱΑᾹιῑΙῙυῡΥῩ",
	0x0306: "AĂaăEĔeĕGĞgğIĬiĭOŎoŏUŬuŭУЎИЙийуўЖӁжӂАӐаӑЕӖеӗȨḜȩḝẠẶạặαᾰΑᾸιῐΙῘυῠΥῨ",
	0x0307: "CĊcċEĖeėGĠgġIİZŻzżAȦaȧOȮoȯBḂbḃDḊdḋFḞfḟHḢhḣMṀmṁNṄnṅPṖpṗRṘrṙSṠsṡŚṤśṥŠṦšṧṢṨṣṩTṪtṫWẆwẇXẊxẋYẎyẏſẛ",
	0x0308: "AÄEËIÏOÖUÜaäeëiïoöuüyÿYŸΙΪΥΫιϊυϋϒϔЕЁІЇеёіїАӒаӓӘӚәӛЖӜжӝЗӞзӟИӤиӥОӦоӧӨӪөӫЭӬэӭУӰуӱЧӴчӵЫӸыӹHḦhḧÕṎõṏŪṺūṻWẄwẅXẌxẍtẗ",
	0x0309: "AẢaảÂẨâẩĂẲăẳEẺeẻÊỂêểIỈiỉOỎoỏÔỔôổƠỞơởUỦuủƯỬưửYỶyỷ",
	0x030a: "AÅaåUŮuůwẘyẙ",
	0x030b: "OŐoőUŰuűУӲуӳ",
	0x030c: "CČcčDĎdďEĚeěLĽlľNŇnňRŘrřSŠsšTŤtťZŽzžAǍaǎIǏiǐOǑoǒUǓuǔÜǙüǚGǦgǧKǨkǩƷǮʒǯjǰHȞhȟ",
	0x030f: "AȀaȁEȄeȅIȈiȉOȌoȍRȐrȑUȔuȕѴѶѵѷ",
	0x0311: "AȂaȃEȆeȇIȊiȋOȎoȏRȒrȓUȖuȗ",
	0x0313: "αἀΑἈεἐΕἘηἠΗἨιἰΙἸοὀΟὈυὐωὠΩὨρῤ",
	0x0314: "αἁΑἉεἑΕἙηἡΗἩιἱΙἹοὁΟὉυὑΥὙωὡΩὩρῥΡῬ",
	0x031b: "OƠoơUƯuư",
	0x0323: "BḄbḅDḌdḍHḤhḥKḲkḳLḶlḷMṂmṃNṆnṇRṚrṛSṢsṣTṬtṭVṾvṿWẈwẉZẒzẓAẠaạEẸeẹIỊiịOỌoọƠỢơợUỤuụƯỰưựYỴyỵ",
	0x0324: "UṲuṳ",
	0x0325: "AḀaḁ",
	0x0326: "SȘsșTȚtț",
	0x0327: "CÇcçGĢgģKĶkķLĻlļNŅnņRŖrŗSŞsşTŢtţEȨeȩDḐdḑHḨhḩ",
	0x0328: "AĄaąEĘeęIĮiįUŲuųOǪoǫ",
	0x032d: "DḒdḓEḘeḙLḼlḽNṊnṋTṰtṱUṶuṷ",
	0x032e: "HḪhḫ",
	0x0330: "EḚeḛIḬiḭUṴuṵ",
	0x0331: "BḆbḇDḎdḏKḴkḵLḺlḻNṈnṉRṞrṟTṮtṯZẔzẕhẖ",
	0x0342: "ἀἆἁἇἈἎἉἏἠἦἡἧἨἮἩἯἰἶἱἷἸἾἹἿὐὖὑὗὙὟὠὦὡὧὨὮὩὯαᾶ¨῁ηῆ᾿῏ιῖϊῗ῾῟υῦϋῧωῶ",
	0x0345: "ἀᾀἁᾁἂᾂἃᾃἄᾄἅᾅἆᾆἇᾇἈᾈἉᾉἊᾊἋᾋἌᾌἍᾍἎᾎἏᾏἠᾐἡᾑἢᾒἣᾓἤᾔἥᾕἦᾖἧᾗἨᾘἩᾙἪᾚἫᾛἬᾜἭᾝἮᾞἯᾟὠᾠὡᾡὢᾢὣᾣὤᾤὥᾥὦᾦὧᾧὨᾨὩᾩὪᾪὫᾫὬᾬὭᾭὮᾮὯᾯὰᾲαᾳάᾴᾶᾷΑᾼὴῂηῃήῄῆῇΗῌὼῲωῳώῴῶῷΩῼ",
	0x3099: "かがきぎくぐけげこごさざしじすずせぜそぞただちぢつづてでとどはばひびふぶへべほぼうゔゝゞカガキギクグケゲコゴサザシジスズセゼソゾタダチヂツヅテデトドハバヒビフブヘベホボウヴワヷヰヸヱヹヲヺヽヾ",
	0x309a: "はぱひぴふぷへぺほぽハパヒピフプヘペホポ",
}

// apart is each letter with a mark taken apart: the letter, then the mark.
var apart = sync.OnceValue(func() map[rune][2]rune {
	out := make(map[rune][2]rune, 900)
	for mark, pairs := range accents {
		rs := []rune(pairs)
		for i := 0; i+1 < len(rs); i += 2 {
			out[rs[i+1]] = [2]rune{rs[i], mark}
		}
	}
	return out
})

// foldName is a name as names are compared.
func foldName(s string) string {
	marks := apart()
	var b strings.Builder
	var put func(r rune)
	put = func(r rune) {
		if r >= 0xAC00 && r <= 0xD7A3 { // a Korean syllable, as its letters
			i := r - 0xAC00
			b.WriteRune(0x1100 + i/588)
			b.WriteRune(0x1161 + i%588/28)
			if t := i % 28; t > 0 {
				b.WriteRune(0x11A7 + t)
			}
			return
		}
		if d, ok := marks[r]; ok {
			put(d[0])
			b.WriteRune(d[1])
			return
		}
		switch {
		case unicode.IsSpace(r) || unicode.Is(unicode.Zs, r):
			b.WriteByte(' ')
		case strings.ContainsRune("\u2018\u2019\u201a\u201b\u2032\u02bc\u02b9`\u00b4", r):
			b.WriteByte('\'')
		case strings.ContainsRune("\u201c\u201d\u201e\u201f\u2033\u00ab\u00bb", r):
			b.WriteByte('"')
		case unicode.Is(unicode.Pd, r) || r == 0x2212:
			b.WriteByte('-')
		case unicode.Is(unicode.Cf, r) || unicode.IsControl(r) || unicode.Is(unicode.Variation_Selector, r):
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	for _, r := range s {
		put(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// sameName finds the one name in a folder that's want but for how it's written ("" when there's none, or more
// than one).
func sameName(dir, want string) string {
	entries, err := readDir(dir)
	if err != nil {
		return ""
	}
	fold, got := foldName(want), ""
	if fold == "" {
		return ""
	}
	for _, e := range entries {
		if foldName(e.Name()) != fold {
			continue
		}
		if got != "" {
			return ""
		}
		got = e.Name()
	}
	return got
}

// asMacWrites are a name's most likely other spellings, which can be tried without looking at a folder's names: macOS
// has a narrow space before a screenshot's AM or PM, and a keyboard curls an apostrophe.
func asMacWrites(name string) []string {
	time, curl := strings.NewReplacer(" AM", "\u202fAM", " PM", "\u202fPM"), strings.NewReplacer("'", "\u2019")
	return []string{time.Replace(name), curl.Replace(name), curl.Replace(time.Replace(name))}
}

// sameBelow finds parts, one in the other, below a folder that's there, each by its name or by one that's the
// same but for how it's written. false: one of them isn't there. look: the names in the folders may be looked at.
func sameBelow(dir string, parts []string, look bool) (string, bool) {
	there := func(p string) bool { _, err := os.Lstat(filepath.Join(dir, p)); return err == nil }
	for _, p := range parts {
		if !there(p) {
			names := asMacWrites(p)
			if i := slices.IndexFunc(names, there); i >= 0 {
				p = names[i]
			} else if !look {
				return "", false
			} else if p = sameName(dir, p); p == "" {
				return "", false
			}
		}
		dir = filepath.Join(dir, p)
	}
	return dir, true
}

// likeName says whether a name looks like the one asked for: part of it, or a letter or two off.
func likeName(name, want string) bool {
	n, w := foldName(name), foldName(want)
	ns, ws := strings.TrimSuffix(n, path.Ext(n)), strings.TrimSuffix(w, path.Ext(w))
	if ns == "" || ws == "" {
		return false
	}
	return len(ws) > 1 && strings.Contains(n, ws) || len(ns) > 2 && strings.Contains(ws, ns) || len(ws) >= 4 && editDistance(ws, ns) <= 2
}
