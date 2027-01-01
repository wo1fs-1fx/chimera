package main

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Places in a table from the web (hydra_table.go): a latitude and a longitude, as pages write them. "8.31° S" is -8.31 and "6° 06' 7.20" S" is
// -6.102. Without that an island of Indonesia lay north of the equator (Jan 1 2027). The things of a page with a map have their places from
// Wikipedia by program (placesOf in hydra_facts_out.go), and from their own row where that has none (onMap).

// tableDegree is an angle as some words have it, below 0 for south and west.
type tableDegree struct {
	n       float64
	axis    byte // 'N' for a latitude, 'E' for a longitude, 0 where nothing says
	signed  bool // it's said on which side it is: by a letter, a word or a minus
	unsure  bool // an O is the east in German and the west in French
	at, end int
}

const degreeSides = `north|south|east|west|nord|s[üu]d|ost|est|ouest|norte|sur|este|oeste|sul|leste|ovest|noord|zuid|oost|(?:n[öo]rd|s[üu]d|[öo]st|west)lich\pL*|(?:noorder|zuider)breedte|(?:ooster|wester)lengte|[NZ]B|[OW]L|[NSEWO]`

var (
	// degreeRe is a figure, with what may stand around it: its side before it or behind it, and the signs for degrees, minutes and seconds.
	degreeRe = withGaps(`(?i)(?:(?:^|[^\pL\d])(` + degreeSides + `)~?)?([-−–]?\d{1,3}(?:[.,]\d+)?)(~?(?:°|º|˚|degrees?|deg|grad|degr[ée]s?|grados?|gradi|graus?|graden)(?:~?(\d{1,2}(?:[.,]\d+)?)~?['’′])?(?:~?(\d{1,2}(?:[.,]\d+)?)~?(?:["”″]|''|’’|′′))?)?` +
		`(?:~?(?:(?:de~)?(?:latitud(?:e|ine)?|longitud(?:e|ine)?)~)?(` + degreeSides + `)(?:[^\pL]|$))?`)
	// latitudeRe and longitudeRe are what a column of each is called, coordinatesRe one of both.
	latitudeRe    = regexp.MustCompile(`(?i)(?:^|\PL)(?:lat|latitud(?:e|ine)?|breite(?:ngrad)?|breedtegraad)(?:\PL|$)`)
	longitudeRe   = regexp.MustCompile(`(?i)(?:^|\PL)(?:lon|long|lng|longitud(?:e|ine)?|länge(?:ngrad)?|lengtegraad)(?:\PL|$)`)
	coordinatesRe = regexp.MustCompile(`(?i)(?:^|\PL)(?:co-?ordinates?|gps|koordinaten?|coordonnées?|coordenadas?|coordinate|coördinaten|lat\pL*\W+(?:and |und |et |y |e |en )?lon\pL*)(?:\PL|$)`)
	shortAxisRe   = regexp.MustCompile(`(?i)(?:^|\PL)(?:lat|lon|long|lng|breite|länge)(?:\PL|$)`) // as often how wide or how long something is, or a footballer's long passes
	sphereRe      = regexp.MustCompile(`(?i)latitud|longitud|co-?ordinat|breitengrad|längengrad|breedtegraad|lengtegraad`)
	degreesRe     = regexp.MustCompile(`(?i)°|º|(?:^|\PL)(?:deg(?:rees?)?|grad|degr[ée]s?|grados?|gradi|graus?|graden)(?:\PL|$)`)
	twoPlainRe    = withGaps(`^\W*?([-−–]?\d{1,2}[.,]\d+)°?(?:~?[,;/]~?|~)([-−–]?\d{1,3}[.,]\d+)°?\W*$`) // "-6.101, 105.423"
	plainDegreeRe = regexp.MustCompile(`[-−–]?\d{1,3},\d+|[-−–]?\d+(?:\.\d+)?`)
	almanacRe     = withGaps(`(?:^|[^\d.,])(\d{1,3})~(?:(\d{2})~)?$`) // the degrees before the minutes of "33 27 S"
	headSideRe    = withGaps(`[(\[]~?(?:°|deg\.?)?~?([NSEW])~?[)\]]`) // "Latitude (°S)"
)

// degreesIn is every angle in some words. Only one with a sign for degrees or a side counts: 8.31 alone may be anything.
func degreesIn(s string) (all []tableDegree) {
	for from := 0; from < len(s); {
		m := degreeRe.FindStringSubmatchIndex(s[from:])
		if m == nil {
			break
		}
		of := func(k int) string {
			if m[2*k] < 0 {
				return ""
			}
			return s[from+m[2*k] : from+m[2*k+1]]
		}
		side := func(s string) string { // one letter for it is a capital: 12 s are seconds
			if len(s) == 1 && s == strings.ToLower(s) {
				return ""
			}
			return s
		}
		at, before, behind := from+m[4], side(of(1)), side(of(6))
		if before != "" && of(3) == "" && !strings.ContainsAny(of(2), ".,") { // the E 8 is a road, and S8.31 is a place
			before = ""
		}
		end := from + m[1]
		if m[12] >= 0 && (before != "" || behind == "") { // what stands behind it may be the next one's: "S 8.31° E 121.35°"
			end = from + m[12]
		}
		partOf := at > 0 && (figureDigit(s[at-1]) || at > 1 && (s[at-1] == '.' || s[at-1] == ',') && figureDigit(s[at-2]))
		if (of(3) != "" || before+behind != "") && !partOf {
			d := tableDegree{n: angle(of(2)) + angle(of(4))/60 + angle(of(5))/3600, at: at, end: end}
			if b := almanacRe.FindStringSubmatchIndex(s[:at]); b != nil && of(3) == "" && len(of(2)) == 2 && len(behind) == 1 {
				if d.n, d.at = d.n/60, b[2]; b[4] >= 0 {
					d.n = (angle(s[b[4]:b[5]]) + d.n) / 60
				}
				d.n += angle(s[b[2]:b[3]])
			}
			back := false
			d.axis, back, d.unsure = degreeSide(firstOf(before, behind))
			back = back || strings.ContainsAny(of(2), "-−–") // "-6° 06' S" is below 0 once
			if d.signed = d.axis != 0 || back; back {
				d.n = -d.n
			}
			if math.Abs(d.n) <= 360 && !(d.axis == 'N' && math.Abs(d.n) > 90) { // other planets count up to 360 to one side
				all = append(all, d)
			}
		}
		from = max(end, from+m[5])
	}
	return all
}

// plainDegrees is every figure in some words that may be an angle though nothing says so: "-6.101 , 105.423" under a heading of coordinates. They all have
// their decimals, so 10.595 is no ten thousand.
func plainDegrees(s string) (all []tableDegree) {
	for _, m := range plainDegreeRe.FindAllStringIndex(s, -1) {
		d := tableDegree{n: angle(s[m[0]:m[1]]), at: m[0], end: m[1]}
		if before, _ := utf8.DecodeLastRuneInString(s[:m[0]]); strings.ContainsAny(s[m[0]:m[1]], "-−–") && !unicode.IsDigit(before) && !unicode.IsLetter(before) {
			d.n, d.signed = -d.n, true
		}
		all = append(all, d)
	}
	return all
}

// angle is the figure of one, without its sign, whatever mark stands before its decimals.
func angle(s string) float64 {
	x, _ := strconv.ParseFloat(strings.ReplaceAll(strings.TrimLeft(s, "-−–"), ",", "."), 64)
	return x
}

// degreeSide is what a letter or a word for a side says: which angle that is, and whether it's below 0.
func degreeSide(s string) (axis byte, back, unsure bool) {
	begins := func(with ...string) bool {
		for _, w := range with {
			if strings.HasPrefix(s, w) {
				return true
			}
		}
		return false
	}
	switch s = strings.ToLower(s); {
	case s == "":
		return 0, false, false
	case s == "o":
		return 'E', false, true
	case begins("n"):
		return 'N', false, false
	case begins("e", "ost", "öst", "leste", "oost", "ol"):
		return 'E', false, false
	case begins("s", "zuid", "zb"):
		return 'N', true, false
	}
	return 'E', true, false // west, ouest, oeste, ovest
}

// axisOf is which of the two a column holds: 'N' for the latitude, 'E' for the longitude, 0 for neither.
func (c *tableColumn) axisOf() byte {
	lat, lon := latitudeRe.MatchString(c.Name), longitudeRe.MatchString(c.Name)
	switch {
	case lat == lon || c.unit.known() || shortAxisRe.MatchString(c.Name) && !degreesRe.MatchString(c.Unit+" "+c.Counts) && !sphereRe.MatchString(c.Unit+" "+c.Counts):
		return 0
	case lat:
		return 'N'
	}
	return 'E'
}

// axis is that for a column of figures.
func (c *tableColumn) axis() byte {
	if c.Kind != tableNumber {
		return 0
	}
	return c.axisOf()
}

// checkDegree holds a latitude or a longitude against the words it's said to stand in, and gives it with the side that these say. ok is false
// where they have none like it.
func (c *tableColumn) checkDegree(value, words string) (h tableHeld, ok bool) {
	h.at = -1
	axis, most := c.axis(), map[byte]float64{'N': 90, 'E': 360}
	of := func(s string) (all []tableDegree) { // those that say that they're one, then plain figures
		measured, angles := figuresOf(s, c.unit, pointForm), degreesIn(s)
		plain := slices.DeleteFunc(plainDegrees(s), func(d tableDegree) bool { // the 33 of 33° 27′ S is no 33 by itself
			return slices.ContainsFunc(angles, func(a tableDegree) bool { return d.at >= a.at && d.at < a.end })
		})
		for _, d := range append(angles, plain...) {
			if (d.axis == axis || d.axis == 0) && math.Abs(d.n) <= most[axis] && (d.axis != 0 || !slices.ContainsFunc(measured, func(a tableAmount) bool { return a.at >= d.at && a.at < d.end && (a.unit.known() || a.times > 1) })) { // 10 km is how deep it was
				all = append(all, d)
			}
		}
		return all
	}
	said := of(value)
	if len(said) == 0 {
		return h, false
	}
	v, near := said[0], .006
	if m := degreeRe.FindStringSubmatch(value[v.at:]); m != nil && m[4] == "" { // without minutes it may be rounded
		_, decimals, _ := strings.Cut(strings.ReplaceAll(m[2], ",", "."), ".")
		near = max(near, .51*math.Pow(10, -float64(len(decimals))))
	}
	var w *tableDegree
	off := 0.
	sure := func(d *tableDegree) int { // of two that are alike the one with a side counts, and before it the one with the answer's: "from 10° N to 10° S"
		return map[bool]int{true: 1}[d.signed] + map[bool]int{true: 1}[d.signed && v.signed && math.Signbit(d.n) == math.Signbit(v.n)]
	}
	for _, d := range of(words) {
		if x := math.Abs(math.Abs(d.n) - math.Abs(v.n)); x <= near && (w == nil || x < off || x == off && sure(&d) > sure(w)) {
			w, off = &d, x
		}
	}
	if w == nil {
		return h, false
	}
	n := w.n
	if !w.signed {
		if m := headSideRe.FindStringSubmatch(labelOf(words, w.at)); m != nil {
			if of, back, _ := degreeSide(m[1]); of == axis {
				w.signed = true
				if back {
					n = -n
				}
			}
		}
	}
	if w.unsure || !w.signed && v.n < 0 {
		n = math.Copysign(n, v.n)
		h.doubt = "its words don't say on which side it is"
	}
	h.cell.Num = math.Round(n*1e6) / 1e6
	h.cell.Value, h.at = plainFigure(h.cell.Num), w.at
	if s := strings.TrimRight(strings.TrimSpace(words[w.at:w.end]), " ,;|("); degreesRe.MatchString(s) || n < 0 {
		h.cell.Was = s
	}
	return h, true
}

// placeOf is where a row's own columns say that it is, nil when they don't: a latitude and a longitude, or both in the words of one of them.
func (p *tablePlan) placeOf(t *tableThing) *factPlace {
	var lat, lon *float64
	for k, c := range p.Columns[:min(len(p.Columns), len(t.cells))] {
		x := t.cells[k]
		axis := c.axisOf()
		if x.empty() || axis == 0 || c.Kind != tableNumber && c.Kind != tableWords {
			continue
		}
		n := x.Num
		if c.Kind == tableWords {
			d := degreesIn(x.Value)
			if len(d) != 1 || d[0].unsure || d[0].axis != 0 && d[0].axis != axis {
				continue
			}
			n = d[0].n
		}
		if axis == 'N' {
			lat = &n
		} else {
			lon = &n
		}
	}
	if lat != nil && lon != nil {
		return placeAt(*lat, *lon)
	}
	for k, c := range p.Columns[:min(len(p.Columns), len(t.cells))] {
		if c.Kind == tableWords && !t.cells[k].empty() {
			if at := twoDegrees(t.cells[k].Value, coordinatesRe.MatchString(c.Name+" | "+c.Asked)); at != nil {
				return at
			}
		}
	}
	return nil
}

// placeAt is a place by its two angles, the second from -180 to 180: 312.05° to the east is 47.95° to the west.
func placeAt(lat, lon float64) *factPlace {
	if math.Abs(lon) > 180 {
		lon = math.Remainder(lon, 360)
	}
	return &factPlace{Lat: math.Round(lat*1e6) / 1e6, Lon: math.Round(lon*1e6) / 1e6}
}

// twoDegrees is the one place that some words give, nil for none or several. named: they stand in a column for that, and then the latitude comes first
// where nothing else says which is which. In any other column a sign for degrees has to be there: "55 S 100 E" is an address in Utah.
func twoDegrees(s string, named bool) *factPlace {
	d := degreesIn(s)
	if !named && !degreesRe.MatchString(s) {
		return nil
	}
	if len(d) == 0 && named {
		if m := twoPlainRe.FindStringSubmatch(s); m != nil {
			for _, x := range m[1:] {
				n := angle(x)
				if strings.ContainsAny(x, "-−–") {
					n = -n
				}
				d = append(d, tableDegree{n: n})
			}
		}
	}
	if len(d) != 2 || d[0].unsure || d[1].unsure {
		return nil
	}
	a, b := d[0], d[1]
	switch {
	case a.axis == 'N' && b.axis == 'E', named && a.axis == 0 && b.axis == 0, named && a.axis == 'N' && b.axis == 0, named && a.axis == 0 && b.axis == 'E':
	case a.axis == 'E' && b.axis == 'N':
		a, b = b, a
	default:
		return nil
	}
	if math.Abs(a.n) > 90 {
		return nil
	}
	return placeAt(a.n, b.n)
}

// kmTo is how far it is from one place to another.
func (a *factPlace) kmTo(b *factPlace) float64 {
	const rad, earth = math.Pi / 180, 6371.
	x, y := math.Sin((b.Lat-a.Lat)*rad/2), math.Sin((b.Lon-a.Lon)*rad/2)
	return 2 * earth * math.Asin(min(1, math.Sqrt(x*x+math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*y*y)))
}

const placesApart = 200 // km: two such places are different ones

// onMap is where a row of a list for a page goes on a map: where Wikipedia has its article (wiki), else where its own columns have it. An event whose
// article is about the whole region has the region's middle there, so its own place goes first where the two are far apart. there is what Wikipedia
// has, whatever globe it's on: a landing site on the Moon isn't put on this one.
func (r *tableRun) onMap(t *tableThing, wiki, there *factPlace) *factPlace {
	if wiki == nil && there != nil {
		return nil
	}
	own := r.p.placeOf(t)
	if own == nil || wiki != nil && !(r.p.events && !r.p.tellsOfOne(t) && own.kmTo(wiki) > placesApart) {
		return wiki
	}
	return own
}

// tellsOfOne is whether a row's article is about the event itself, by its title or Wikipedia's few words on it.
func (p *tablePlan) tellsOfOne(t *tableThing) bool {
	title, _ := url.PathUnescape(t.article[strings.LastIndexByte(t.article, '/')+1:])
	for _, w := range nameTokens(strings.ReplaceAll(title, "_", " ") + " " + t.what) {
		if p.kind[w] || anEvent(w, eventWords) {
			return true
		}
	}
	return false
}
