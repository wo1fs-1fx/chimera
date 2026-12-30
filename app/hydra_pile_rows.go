package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The rows of a CSV as a pile's things (hydra_pile_lists.go), in a file or pasted into the message. Where each stands on a line
// of its own there's nothing to do. But mails and reviews are saved with their line breaks, a program's export begins with a
// title and an empty line, and one with a single column has no commas at all: read line by line, ten reviews were eleven things,
// the second of them the end of one and the beginning of the next (Dec 29 2026). So such rows are written as a table first
// (longCells), which has every one of them on a line.

// rowMarks are what may part a row's cells.
var rowMarks = []byte{';', '\t', ','}

// rowsOfCSV is a text's rows with what parts their cells: the mark by which nearly all have as many, two at least. 0 for a text
// with a single column.
func rowsOfCSV(text string) (rows [][]string, mark byte) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	read := func(mark byte) (rows [][]string) {
		for i := 0; ; i++ {
			var row []string
			for {
				f, end := fieldAt(text[i:], mark)
				row = append(row, strings.TrimSpace(f))
				if i += end; i >= len(text) || text[i] != mark || mark == 0 {
					break
				}
				i++
			}
			if rows = append(rows, row); i >= len(text) {
				return rows
			}
		}
	}
	best := 0.0
	for _, m := range rowMarks {
		if !strings.Contains(text, string(m)) {
			continue
		}
		all := read(m)
		if w, share := rowWidth(all); w > 1 && share > best+0.01 && share >= 0.7 {
			rows, mark, best = all, m, share
		}
	}
	if mark == 0 {
		rows = read(0)
	}
	return rows, mark
}

// rowWidth is how many cells most of the rows have, and what share of them does. Empty lines don't count.
func rowWidth(rows [][]string) (int, float64) {
	often, n := map[int]int{}, 0
	for _, r := range rows {
		if filled(r) > 0 {
			often[len(r)]++
			n++
		}
	}
	w := 0
	for k, times := range often {
		if times > often[w] || times == often[w] && k > w {
			w = k
		}
	}
	return w, float64(often[w]) / float64(max(n, 1))
}

func filled(row []string) (n int) {
	for _, c := range row {
		if c != "" {
			n++
		}
	}
	return n
}

// columnWords are what columns are called.
var columnWords = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(`id nr no num number key code sku ref reference isbn ean uuid name names first last surname title subject topic message text body content mail email e-mail from to sender
		address street city town place region state country zip postcode date day time year month created updated price cost amount total sum qty quantity count stock size weight color colour category
		kind type group status state priority comment comments review reviews feedback note notes remark question questions answer answers description summary product products item items article customer
		customers client user order orders ticket phone company firm website url link value tag tags stars rating score language author artist song album film movie book room floor department role job
		vorname nachname titel betreff thema nachricht inhalt absender adresse anschrift straße ort stadt land plz datum tag uhrzeit jahr monat preis kosten betrag summe menge anzahl größe gewicht farbe
		kategorie art gruppe stand kommentar bewertung rezension bemerkung notiz frage fragen antwort beschreibung zusammenfassung produkt artikel ware kunde kundin kunden bestellung auftrag telefon firma
		wert sterne sprache autor nummer kundennummer kundennr bestellnummer artikelnummer rechnungsnummer
		nom prénom titre sujet texte adresse ville pays prix quantité couleur catégorie commentaire avis réponse produit client commande téléphone société langue auteur
		nombre apellido título asunto mensaje texto dirección ciudad país fecha precio cantidad categoría comentario reseña pregunta respuesta producto cliente pedido teléfono empresa idioma autor`) {
		out[w] = true
	}
	return out
}()

// namesColumns is whether a row says what the columns of the others are: each cell is a word or a few without a number or a mark
// of a sentence. By its words alone it's one when the first and more than half of them are what columns are called: "David Reed,
// Customer Support" is a colleague.
func namesColumns(row []string) (may, byWords bool) {
	known, first := 0, false
	for i, c := range row {
		if strings.ContainsAny(c, "0123456789!?\n") || len(strings.Fields(c)) > 4 || utf8.RuneCountInString(c) > 40 {
			return false, false
		}
		words := strings.FieldsFunc(strings.ToLower(c), func(r rune) bool { return !unicode.IsLetter(r) && r != '-' && r != '#' })
		is := c == "#" || slices.ContainsFunc(words, func(w string) bool { return columnWords[w] })
		if is {
			known++
		}
		first = first || is && known == 1 && filled(row[:i]) == 0
	}
	n := filled(row)
	return n > 0, first && 2*known > n
}

// rowsHead says how many of some rows are a title above the others, and whether the next one names the columns. One of several
// columns does when only it has no numbers in it, and a title has an empty line or the columns' names below it. What's neither
// for sure is a thing: whoever is asked about the list sees it first, and can say that it's none.
func rowsHead(rows [][]string) (titles int, head bool) {
	w, _ := rowWidth(rows)
	apart := 0 // the rows above an empty line
	for titles < len(rows) && titles < 5 && (filled(rows[titles]) == 0 || w > 1 && filled(rows[titles]) == 1 && len(rows)-titles > 2) {
		if titles++; filled(rows[titles-1]) == 0 {
			apart = titles
		}
	}
	names := func(k int) bool {
		_, by := namesColumns(rows[k])
		return by && filled(rows[k]) >= min(w, 2)
	}
	like, digits, n := 0, 0, 0
	for k := titles + 1; k < len(rows); k++ {
		if filled(rows[k]) == 0 {
			continue
		}
		if n++; names(k) && !slices.Equal(rows[k], rows[titles]) { // the same once more is an export put together of two
			like++
		}
		if strings.ContainsAny(strings.Join(rows[k], ""), "0123456789") {
			digits++
		}
	}
	if titles >= len(rows) || n == 0 {
		return 0, false
	}
	if may, _ := namesColumns(rows[titles]); like == 0 && names(titles) || may && w > 1 && filled(rows[titles]) == len(rows[titles]) && 2*digits >= n {
		return titles, true
	}
	for k := titles + 1; k < min(titles+4, len(rows)) && 4*like < n && !names(titles); k++ { // "Reviews, Dec 2026" above "id,text"
		if names(k) {
			return k, true
		}
	}
	return apart, false
}

// addsUpRe is what the last row of a table begins with when it adds up the others.
var addsUpRe = regexp.MustCompile(`(?i)^[^\p{L}]*(?:(?:sub)?totals?|sums?|summe|gesamt(?:summe|betrag|preis)?|zwischensumme|insgesamt|somme|totale|suma)[^\p{L}]*$`)

// addsUp is whether a row is the sum of those above it, and none of them.
func addsUp(row []string) bool {
	at := slices.IndexFunc(row, func(c string) bool { return c != "" })
	return at >= 0 && len(row) > 1 && addsUpRe.MatchString(row[at])
}

// onlyThings leaves out the rows that are none of the things, wherever they stand: one that adds up others, and one with a single cell
// that's in bold, or without a number where all others begin with one, like "Germany" above its customers, "Monday" above the hours or
// "As of Dec 29" below the sum. They stay in the request. A row with only a name may be somebody without a phone.
func onlyThings(items []textItem, cells [][]string) ([]textItem, [][]string) {
	w, _ := rowWidth(cells)
	single := func(row []string) string {
		if w < 2 || filled(row) != 1 {
			return ""
		}
		return row[slices.IndexFunc(row, func(c string) bool { return c != "" })]
	}
	var rest [][]string
	for _, row := range cells {
		if single(row) == "" && !addsUp(row) {
			rest = append(rest, row)
		}
	}
	most := 3*len(rest) >= 2*len(cells)
	numbered, whole, digits := idColumn(nil, rest) == 0, true, true
	for _, row := range rest {
		_, is := ownInt(ownID(row[0]))
		whole, digits = whole && is, digits && strings.ContainsAny(row[0], "0123456789")
	}
	var kept [][]string
	out := items[:0:0]
	for k, row := range cells {
		one := single(row)
		first, _ := utf8.DecodeRuneInString(one)
		_, is := ownInt(ownID(one))
		head := most && one != "" && !unicode.IsLower(first) && endsLike(one) != '.' && // else a text goes on there
			(strings.HasPrefix(one, "**") && strings.HasSuffix(one, "**") || numbered && (ownID(one) == "" || whole && !is) || digits && !strings.ContainsAny(one, "0123456789"))
		if len(rest) > 0 && (head || addsUp(row)) {
			continue
		}
		items[k].N = len(out) + 1
		out, kept = append(out, items[k]), append(kept, row)
	}
	return out, kept
}

// longCells is a CSV as a table in Markdown where a line of it isn't a row: cells have line breaks, a title stands above the
// columns' names or an empty line between two rows, or it's a single column in quotes. Also when a row is longer than a line can
// be. "" for one that can be read line by line.
func longCells(text string) string {
	rows, mark := rowsOfCSV(text)
	titles, head := rowsHead(rows)
	odd := titles > 0 || slices.ContainsFunc(strings.Split(text, "\n"), func(l string) bool { return len(l) > pileLineIs })
	w, _ := rowWidth(rows)
	var out [][]string
	for _, r := range rows[titles:] {
		if filled(r) == 0 {
			odd = true
			continue
		}
		row := slices.Clone(r)
		if len(row) > w && w > 0 { // a comma that nobody has put in quotes
			row[w-1] = strings.Join(row[w-1:], string(mark)+" ")
			row = row[:w]
		}
		for i, c := range row {
			odd = odd || strings.Contains(c, "\n")
			row[i] = strings.ReplaceAll(strings.ReplaceAll(c, "|", `\|`), "\n", "<br>")
		}
		for len(row) < w {
			row = append(row, "")
		}
		out = append(out, row)
	}
	if odd = odd || mark == 0 && strings.Contains(text, `"`); !odd || len(out) < 2 {
		return ""
	}
	if !head {
		names := make([]string, w)
		for i := range names {
			names[i] = fmt.Sprintf("Column %d", i+1)
		}
		out = slices.Insert(out, 0, names)
	}
	var b strings.Builder
	for _, r := range rows[:titles] {
		if filled(r) > 0 {
			b.WriteString(strings.TrimSpace(strings.Join(r, " ")) + "\n\n")
		}
	}
	for i, r := range out {
		if b.WriteString("| " + strings.Join(r, " | ") + " |\n"); i == 0 {
			b.WriteString(strings.Repeat("|---", w) + "|\n")
		}
	}
	return b.String()
}

// ---------- rows in a message ----------

// torn is whether things of a list end within a cell that's still open, so that each is the end of one text and the beginning of
// the next. A quote counts where a cell begins, and not the inch of a 24" screen.
func (l textList) torn(s string) bool {
	if l.Kind == "rows" || l.Kind == "objects" {
		return false
	}
	in, torn, k := false, 0, 0
	for i := l.Items[0].From; k < len(l.Items); i++ {
		if i == l.Items[k].To {
			if k++; in {
				torn++
			}
		}
		if i < len(s) && s[i] == '"' && (in || i == 0 || strings.IndexByte("\n,;\t", s[i-1]) >= 0) {
			in = !in
		}
	}
	return torn > 1
}

// openCellRe is a line whose last cell begins with a quote that isn't closed on it.
var openCellRe = regexp.MustCompile(`(?:^|[,;\t])[ ]*"(?:[^"]|"")*$`)

// opensCell is whether a line of rows ends within a cell: 7,"Hello,
func opensCell(line string) bool {
	return strings.Count(line, `"`)%2 == 1 && openCellRe.MatchString(line)
}

// rowsOnLines is a request in which rows of several lines, pasted from a CSV, stand in a table, so that each is one thing.
// Everything else in it stays as it is.
func rowsOnLines(goal string) string {
	lines := linesOfText(goal)
	first := slices.IndexFunc(lines, func(l textLine) bool { return l.fence >= 0 && opensCell(l.s) })
	if first < 0 {
		return goal
	}
	from := first
	for from > 0 && !lines[from-1].blank() && lines[from-1].fence == lines[first].fence && !strings.HasSuffix(strings.TrimSpace(lines[from-1].s), ":") {
		from--
	}
	to, open := first, false
	for i := from; i < len(lines) && (lines[i].fence == lines[first].fence); i++ {
		if lines[i].blank() && !open { // an empty line between two cells is the end of them, one within a cell isn't
			break
		}
		if strings.Count(lines[i].s, `"`)%2 == 1 {
			open = !open
		}
		if !lines[i].blank() {
			to = i
		}
	}
	block, begins := goal[lines[from].from:lines[to].to], 0
	for _, l := range lines[from : to+1] {
		if strings.HasPrefix(l.s, `"`) {
			begins++
		}
	}
	rows, mark := rowsOfCSV(block)
	if open || len(rows) < pileLeast || mark == 0 && 2*begins < len(rows) { // of a single column nearly each is in quotes; else it's a text in which somebody speaks
		return goal
	}
	table := longCells(block)
	if table == "" {
		return goal
	}
	return goal[:lines[from].from] + strings.TrimRight(table, "\n") + goal[lines[to].to:]
}
