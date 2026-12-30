package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Figures in the words of a page, and what they're measured in (hydra_table_cells.go). A table's column has one unit, its
// pages have any: a weight in grams on one, in pounds and ounces on the next. A model that works that out makes mistakes
// nobody sees, so it only says where the figure stands, and the program puts it into the column's unit. One kind of money
// is never made into another.

type tableUnit struct {
	of          string  // what it measures: "a length", "a weight"; for money which one it is; "" for none that's known
	times, plus float64 // how many of the plainest one it is
}

func (u tableUnit) known() bool { return u.of != "" }

// Signs go by their capitals: 5 mW aren't 5 MW. Words don't.
var tableSigns, tableUnitWords = func() (signs, words map[string]tableUnit) {
	signs, words = map[string]tableUnit{}, map[string]tableUnit{}
	add := func(of string, times float64, short, long string) {
		for _, s := range strings.Fields(short) {
			signs[s] = tableUnit{of: of, times: times}
		}
		for _, s := range strings.Split(long, ",") {
			if s = strings.TrimSpace(s); s != "" {
				words[s] = tableUnit{of: of, times: times}
			}
		}
	}
	add("a length", 1e-9, "nm", "nanometer, nanometers, nanometre, nanometres")
	add("a length", 1e-6, "µm μm um", "micron, microns, micrometer, micrometers")
	add("a length", .001, "mm", "millimeter, millimeters, millimetre, millimetres")
	add("a length", .01, "cm", "centimeter, centimeters, centimetre, centimetres")
	add("a length", 1, "m", "meter, meters, metre, metres")
	add("a length", 1000, "km", "kilometer, kilometers, kilometre, kilometres")
	add("a length", .0254, "in ″", "inch, inches")
	add("a length", .3048, "ft ′", "foot, feet")
	add("a length", .9144, "yd", "yard, yards")
	add("a length", 1609.344, "mi", "mile, miles")
	add("a length", 1852, "nmi", "nautical mile, nautical miles")
	add("an area", 1e-6, "mm2", "square millimeters, square millimetres")
	add("an area", 1e-4, "cm2", "square centimeters, square centimetres")
	add("an area", 1, "m2 sqm", "square meter, square meters, square metre, square metres, sq m")
	add("an area", 1e4, "ha", "hectare, hectares")
	add("an area", 1e6, "km2", "square kilometer, square kilometers, square kilometre, square kilometres, sq km")
	add("an area", 4046.8564224, "ac", "acre, acres")
	add("an area", .09290304, "ft2 sqft", "square foot, square feet, sq ft")
	add("an area", 2589988.110336, "mi2", "square mile, square miles, sq mi, sq mile, sq miles")
	add("a weight", 1e-6, "mg", "milligram, milligrams")
	add("a weight", .001, "g", "gram, grams, gramme, grammes")
	add("a weight", 1, "kg", "kilogram, kilograms, kilo, kilos, kilogramme, kilogrammes")
	add("a weight", 1000, "t", "tonne, tonnes, metric ton, metric tons")
	add("a weight", 907.18474, "", "short ton, short tons, ton, tons")
	add("a weight", .45359237, "lb lbs", "pound, pounds")
	add("a weight", .028349523125, "oz", "ounce, ounces")
	add("a volume", .001, "ml mL", "milliliter, milliliters, millilitre, millilitres")
	add("a volume", .01, "cl cL", "centiliter, centiliters, centilitre, centilitres")
	add("a volume", 1, "l L", "liter, liters, litre, litres")
	add("a volume", 1000, "m3", "cubic meter, cubic meters, cubic metre, cubic metres")
	add("a volume", 3.785411784, "gal", "gallon, gallons, us gallons")
	add("a volume", 28.316846592, "ft3", "cubic foot, cubic feet, cu ft")
	add("a volume", .0295735295625, "", "fl oz, fluid ounce, fluid ounces")
	add("a volume", 1e12, "km3", "cubic kilometer, cubic kilometers")
	add("a speed", 1/3.6, "km/h kph kmh", "kilometers per hour, kilometres per hour, kilometers an hour")
	add("a speed", .44704, "mph", "miles per hour, miles an hour")
	add("a speed", 1, "m/s", "meters per second, metres per second")
	add("a speed", .514444, "kn kt", "knot, knots")
	add("a power", 1e-3, "mW", "milliwatts")
	add("a power", 1, "W", "watt, watts")
	add("a power", 1e3, "kW", "kilowatt, kilowatts")
	add("a power", 1e6, "MW", "megawatt, megawatts")
	add("a power", 1e9, "GW", "gigawatt, gigawatts")
	add("a power", 745.699872, "hp bhp", "horsepower")
	add("a power", 735.49875, "PS", "metric horsepower")
	add("an energy", 1, "Wh", "watt hours, watt-hours")
	add("an energy", 1e3, "kWh", "kilowatt hours, kilowatt-hours")
	add("an energy", 1e6, "MWh", "megawatt hours, megawatt-hours")
	add("an energy", 1e9, "GWh", "gigawatt hours, gigawatt-hours")
	add("a charge", 1, "mAh", "milliampere hours, milliamp hours")
	add("a charge", 1000, "Ah", "ampere hours, amp hours")
	add("a tension", 1, "V", "volt, volts")
	add("a frequency", 1, "Hz", "hertz")
	add("a frequency", 1e3, "kHz", "kilohertz")
	add("a frequency", 1e6, "MHz", "megahertz")
	add("a frequency", 1e9, "GHz", "gigahertz")
	add("a time", .001, "ms", "millisecond, milliseconds")
	add("a time", 1, "s sec secs", "second, seconds")
	add("a time", 60, "min mins", "minute, minutes")
	add("a time", 3600, "h hr hrs", "hour, hours")
	add("a time", 86400, "d", "day, days")
	add("a time", 604800, "", "week, weeks")
	add("a time", 2629800, "", "month, months")
	add("a time", 31557600, "yr yrs", "year, years")
	add("a size in bytes", 1, "", "byte, bytes")
	add("a size in bytes", 1e3, "KB kB", "kilobyte, kilobytes")
	add("a size in bytes", 1e6, "MB", "megabyte, megabytes")
	add("a size in bytes", 1e9, "GB", "gigabyte, gigabytes")
	add("a size in bytes", 1e12, "TB", "terabyte, terabytes")
	add("a size in bytes", 1<<10, "KiB", "kibibytes")
	add("a size in bytes", 1<<20, "MiB", "mebibytes")
	add("a size in bytes", 1<<30, "GiB", "gibibytes")
	add("a size in bytes", 1<<40, "TiB", "tebibytes")
	add("a share", 1, "%", "percent, per cent")
	add("a number of pixels", 1, "MP Mpx Mpix", "megapixel, megapixels, million pixels, mega pixels")
	signs["°C"], words["degrees celsius"], words["celsius"] = tableUnit{"a temperature", 1, 0}, tableUnit{"a temperature", 1, 0}, tableUnit{"a temperature", 1, 0}
	f := tableUnit{"a temperature", 5. / 9, -160. / 9}
	signs["°F"], words["degrees fahrenheit"], words["fahrenheit"] = f, f, f
	for _, m := range [][3]string{{"US dollars", "$ USD US$ U.S.$", "us dollar, us dollars, dollar, dollars, u.s. dollars"}, {"euros", "€ EUR", "euro, euros"}, {"British pounds", "£ GBP UK£", "pounds sterling, british pounds"},
		{"yen", "¥ JPY JP¥", "yen, japanese yen"}, {"Swiss francs", "CHF", "swiss francs"}, {"Canadian dollars", "CAD C$ CA$", "canadian dollars"}, {"Australian dollars", "AUD A$ AU$", "australian dollars"},
		{"yuan", "CNY RMB CN¥", "yuan, renminbi"}, {"rupees", "INR ₹ Rs", "rupee, rupees"}, {"won", "KRW ₩", "won"}, {"Swedish kronor", "SEK", "swedish kronor"}, {"Norwegian kroner", "NOK", "norwegian kroner"}, {"Danish kroner", "DKK", "danish kroner"}} {
		add(m[0], 1, m[1], m[2])
	}
	return signs, words
}()

var tableMoney = map[string]bool{"US dollars": true, "euros": true, "British pounds": true, "yen": true, "Swiss francs": true, "Canadian dollars": true, "Australian dollars": true, "yuan": true, "rupees": true, "won": true, "Swedish kronor": true, "Norwegian kroner": true, "Danish kroner": true}

// tableTimes are the words and signs that make a figure bigger.
var tableTimes = map[string]float64{"hundred": 100, "hundreds": 100, "thousand": 1e3, "thousands": 1e3, "k": 1e3, "million": 1e6, "millions": 1e6, "mio": 1e6, "mn": 1e6, "m": 1e6, "billion": 1e9, "billions": 1e9, "bn": 1e9, "b": 1e9, "trillion": 1e12, "trillions": 1e12, "tn": 1e12, "lakh": 1e5, "crore": 1e7}

// unsureSigns mean something else as often: "in 2025", "4.2m visitors".
var unsureSigns = map[string]bool{"in": true, "m": true, "s": true, "h": true, "t": true, "l": true, "d": true, "ac": true, "A": true, "V": true, "min": true, "kt": true, "Rs": true, "won": true, "mi": true}

var plainSigns = strings.NewReplacer("²", "2", "³", "3", "^2", "2", "^3", "3", "sq.", "sq", "mi.", "mi", "ft.", "ft", "lbs.", "lbs", "lb.", "lb", "oz.", "oz", "in.", "in", "cu.", "cu")

var unitRe = regexp.MustCompile(`^[\s-]{0,2}(°?[\p{L}%€£¥$″′µμ₹₩][\p{L}$]*[23²³]?(?:/[\p{L}]+)?)(?:[\s-]([\p{L}]+[23²³]?))?(?:\s([\p{L}]+[23²³]?))?`)

// unitAhead is the unit words begin with, and how many bytes it takes: the longest that's known. want is the one that's
// looked for: a sign that may mean something else counts only as that.
func unitAhead(s string, want tableUnit) (u tableUnit, n int) {
	s = s[:min(len(s), 48)]
	m := unitRe.FindStringSubmatchIndex(s)
	if m == nil {
		return u, 0
	}
	for k := 3; k >= 1; k-- {
		if m[2*k] < 0 {
			continue
		}
		words := strings.ReplaceAll(plainSigns.Replace(s[m[2]:m[2*k+1]]), "-", " ")
		got, ok := tableSigns[words]
		if !ok {
			got, ok = tableUnitWords[strings.ToLower(words)]
		} else if unsureSigns[words] && got.of != want.of {
			ok = false
		}
		if ok && got.of == want.of || ok && !u.known() {
			if u, n = got, m[2*k+1]; got.of == want.of {
				break
			}
		}
	}
	return u, n
}

// columnUnit reads what a column is measured in: "km²", "US dollars", "million visitors a year".
func columnUnit(s string) (u tableUnit, scale float64) {
	scale = 1
	s = strings.TrimSpace(plainSigns.Replace(s))
	if got, ok := tableSigns[s]; ok {
		return got, 1
	}
	f := strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("(),;", r) })
	if len(f) > 0 && f[0] != "in" {
		u = tableSigns[f[0]] // "m above the sea"
	}
	for i := range f {
		w := strings.ToLower(f[i])
		if t := tableTimes[w]; t > 1 && len(w) > 2 {
			scale = t
			continue
		}
		if u.known() {
			continue
		}
		if got, n := unitAhead(strings.Join(f[i:], " "), tableUnit{}); n > 0 && !(i > 0 && got.of == "a time") { // "visitors a year" is no time
			u = got
		}
	}
	return u, scale
}

// tableAmount is a figure as it stands in some words.
type tableAmount struct {
	at, end int
	n       float64
	digits  int     // behind the point
	times   float64 // million
	unit    tableUnit
	text    string // with its unit
}

func (a tableAmount) full() float64 { return a.n * a.times }
func (a tableAmount) base() float64 { return a.full()*max(a.unit.times, 0) + a.unit.plus }

// off is how far a figure may be from what it was rounded from, in full.
func (a tableAmount) off() float64 { return .505 * math.Pow(10, float64(-a.digits)) * a.times }

var (
	figureRe     = regexp.MustCompile(`\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?`)
	moneyFirstRe = regexp.MustCompile(`(US\$|U\.S\.\$|CA?\$|AU?\$|HK\$|JP¥|CN¥|[$€£¥₹₩]|\b(?:USD|EUR|GBP|JPY|CHF|CAD|AUD|CNY|RMB|INR|KRW|SEK|NOK|DKK|Rs))\s?$`)
	timesRe      = regexp.MustCompile(`^(\s?)([A-Za-z]+)`)
)

// amountsOf is every figure in some words, each with what it's measured in.
func amountsOf(s string, want tableUnit) (all []tableAmount) {
	for _, m := range figureRe.FindAllStringIndex(s, -1) {
		money := moneyFirstRe.FindStringSubmatchIndex(s[:m[0]])
		if r, _ := utf8.DecodeLastRuneInString(s[:m[0]]); unicode.IsLetter(r) && r != 'x' && money == nil {
			continue // the 7 of A7 is a name's
		}
		a := tableAmount{at: m[0], end: m[1], times: 1}
		figure := strings.ReplaceAll(s[m[0]:m[1]], ",", "")
		a.n, _ = strconv.ParseFloat(figure, 64)
		if i := strings.IndexByte(figure, '.'); i >= 0 {
			a.digits = len(figure) - i - 1
		}
		if b := s[:m[0]]; strings.HasSuffix(b, "−") || strings.HasSuffix(b, "-") && (len(b) == 1 || strings.ContainsRune(" (:|/", rune(b[len(b)-2]))) { // 200-300 is a range
			a.n, a.at = -a.n, strings.LastIndexAny(b, "−-")
		}
		if money != nil {
			a.unit, a.at = tableSigns[s[money[2]:money[3]]], money[2]
		}
		if !a.unit.known() {
			if u, n := unitAhead(s[a.end:], want); u.known() && (u.of == want.of || !want.known()) {
				a.unit, a.end = u, a.end+n
			}
		}
		if !a.unit.known() || tableMoney[a.unit.of] {
			if t := timesRe.FindStringSubmatch(s[a.end:]); t != nil {
				by := tableTimes[strings.ToLower(t[2])]
				if t[2] == "T" && t[1] == "" && want.of != "a weight" { // 1.02T parameters
					by = 1e12
				}
				if by > 1 && (len(t[2]) > 2 || t[1] == "" || t[2] != strings.ToLower(t[2])) {
					a.times, a.end = by, a.end+len(t[0])
				}
			}
		}
		if !a.unit.known() {
			if u, n := unitAhead(s[a.end:], want); u.known() {
				a.unit, a.end = u, a.end+n
			}
		}
		a.text = strings.TrimSpace(s[a.at:a.end])
		all = append(all, a)
	}
	return all
}

// labelUnit is the unit in the heading of what a figure stands under: "Area (km2): 593".
func labelUnit(s string, at int, want tableUnit) (u tableUnit) {
	from := strings.LastIndex(s[:at], " | ") + 1
	label := s[from:at]
	i := strings.LastIndexByte(label, ':')
	if i < 0 {
		return u
	}
	for _, in := range inBracketsRe.FindAllStringSubmatch(label[:i], -1) {
		if got, _ := columnUnit(in[1]); got.known() && got.of == want.of {
			return got
		}
	}
	if j := strings.LastIndex(label[:i], " in "); j >= 0 {
		if got, _ := columnUnit(label[j+4 : i]); got.of == want.of {
			return got
		}
	}
	return u
}

var inBracketsRe = regexp.MustCompile(`[(\[]([^()\[\]]{1,24})[)\]]`)

// plainFigure is a number as it's written: 1,366.2.
func plainFigure(x float64) string {
	s := withThousands(strconv.FormatFloat(math.Abs(x), 'f', -1, 64))
	if x < 0 {
		return "-" + s
	}
	return s
}

// rounded is a number to so many figures.
func rounded(x float64, figures int) float64 {
	if x == 0 {
		return 0
	}
	at := figures - 1 - int(math.Floor(math.Log10(math.Abs(x))))
	if at <= 0 {
		return math.Round(x)
	}
	by := math.Pow(10, float64(min(at, 9)))
	return math.Round(x*by) / by
}

// figuresIn is how many figures a number was given with.
func figuresIn(a tableAmount) int {
	s := strings.TrimLeft(strings.Replace(strconv.FormatFloat(math.Abs(a.n), 'f', a.digits, 64), ".", "", 1), "0")
	return clampInt(len(s), 3, 5)
}
