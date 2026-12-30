package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// What figures on a page are measured in (hydra_table_figures.go reads the figures themselves). A table's column has one
// unit, its pages have any: a weight in grams on one, in pounds and ounces on the next. A model that works that out makes
// mistakes nobody sees, so it only says where the figure stands, and the program puts it into the column's unit. One kind of
// money is never made into another, and a unit of which there are several (tons, gallons) never into another one.

type tableUnit struct {
	of          string  // what it measures: "a length", "a length per a time"; for money which one it is; "" for none that's known
	times, plus float64 // how many of the plainest one it is
	vague       bool    // there are several by that name, a tenth or more apart
}

func (u tableUnit) known() bool { return u.of != "" }

const tokensCounted = "a number of tokens" // what models are paid by

// Signs go by their capitals: 5 mW aren't 5 MW. Words don't.
var tableSigns, tableUnitWords = func() (signs, words map[string]tableUnit) {
	signs, words = map[string]tableUnit{}, map[string]tableUnit{}
	vague := false
	add := func(of string, times float64, short, long string) {
		for _, s := range strings.Fields(short) {
			signs[s] = tableUnit{of: of, times: times, vague: vague}
		}
		for _, s := range strings.Split(long, ",") {
			if s = strings.TrimSpace(s); s != "" {
				words[s] = tableUnit{of: of, times: times, vague: vague}
			}
		}
	}
	add("a length", 1e-9, "nm", "nanometer, nanometers, nanometre, nanometres")
	add("a length", 1e-6, "µm μm um", "micron, microns, micrometer, micrometers")
	add("a length", .001, "mm мм", "millimeter, millimeters, millimetre, millimetres, millimètre, millimètres, milímetro, milímetros, millimetro, millimetri")
	add("a length", .01, "cm см", "centimeter, centimeters, centimetre, centimetres, zentimeter, centimètre, centimètres, centímetro, centímetros, centimetro, centimetri")
	add("a length", 1, "m м", "meter, meters, metre, metres, metern, mètre, mètres, metro, metros, metri")
	add("a length", 1000, "km км", "kilometer, kilometers, kilometre, kilometres, kilometern, kilomètre, kilomètres, kilómetro, kilómetros, chilometro, chilometri, quilômetro, quilômetros, quilómetro, quilómetros")
	add("a length", .0254, "in ″", "inch, inches, zoll, pouce, pouces, pulgada, pulgadas, pollice, pollici, polegada, polegadas")
	add("a length", .3048, "ft ′", "foot, feet, fuß, pied, pieds, pies, piedi, pés")
	add("a length", .9144, "yd", "yard, yards")
	add("a length", 1609.344, "mi", "mile, miles, meile, meilen, milla, millas, miglia, milhas")
	add("a length", 1852, "nmi", "nautical mile, nautical miles, seemeile, seemeilen")
	add("a length", 9.4607e15, "ly", "light year, light years, light-year, light-years, lichtjahr, lichtjahre")
	add("a length", 1.495978707e11, "AU", "astronomical unit, astronomical units")
	add("an area", 1e-6, "mm2", "square millimeters, square millimetres")
	add("an area", 1e-4, "cm2", "square centimeters, square centimetres")
	add("an area", 1, "m2 sqm qm м2", "square meter, square meters, square metre, square metres, sq m, quadratmeter, quadratmetern, mètres carrés, mètre carré, metro cuadrado, metros cuadrados, metro quadrato, metri quadrati, metro quadrado, metros quadrados, vierkante meter, kvadratmeter")
	add("an area", 6.4516e-4, "in2", "square inch, square inches, sq in")
	add("an area", 1e4, "ha га", "hectare, hectares, hektar, hectárea, hectáreas, ettaro, ettari")
	add("an area", 1e6, "km2 qkm sqkm км2", "square kilometer, square kilometers, square kilometre, square kilometres, sq km, quadratkilometer, quadratkilometern, kilomètre carré, kilomètres carrés, kilómetro cuadrado, kilómetros cuadrados, chilometro quadrato, chilometri quadrati, quilômetro quadrado, quilômetros quadrados, quilómetro quadrado, quilómetros quadrados, vierkante kilometer, kvadratkilometer")
	add("an area", 4046.8564224, "ac", "acre, acres")
	add("an area", .09290304, "ft2 sqft", "square foot, square feet, sq ft")
	add("an area", 2589988.110336, "mi2 sqmi", "square mile, square miles, sq mi, sq mile, sq miles, quadratmeilen, miles carrés, millas cuadradas")
	add("a weight", 1e-6, "mg мг", "milligram, milligrams, milligramm")
	add("a weight", .001, "g г gr", "gram, grams, gramme, grammes, gramm, gramo, gramos, grammo, grammi, grama, gramas")
	add("a weight", 1, "kg кг", "kilogram, kilograms, kilo, kilos, kilogramme, kilogrammes, kilogramm, kilogramo, kilogramos, chilogrammo, chilogrammi, quilograma, quilogramas")
	add("a weight", 1000, "t т", "tonne, tonnes, metric ton, metric tons, tonnen, tonelada, toneladas, tonnellata, tonnellate")
	add("a weight", 907.18474, "", "short ton, short tons")
	add("a weight", 1016.0469088, "", "long ton, long tons")
	add("a weight", .45359237, "lb lbs", "pound, pounds, pfund, libras, libbre")
	add("a weight", .028349523125, "oz", "ounce, ounces, unzen, onces, onzas, once")
	add("a weight", 6.35029318, "st", "stone")
	add("a volume", 1e-6, "", "cubic millimeters")
	add("a volume", .001, "ml mL cc ccm cm3", "milliliter, milliliters, millilitre, millilitres, cubic centimeters, cubic centimetres")
	add("a volume", .01, "cl cL", "centiliter, centiliters, centilitre, centilitres")
	add("a volume", 1, "l L", "liter, liters, litre, litres, litern, litro, litros, litri")
	add("a volume", 100, "hl hL", "hectoliter, hectoliters, hectolitre, hectolitres, hektoliter")
	add("a volume", 1000, "m3 cbm м3", "cubic meter, cubic meters, cubic metre, cubic metres, kubikmeter, mètre cube, mètres cubes, metro cúbico, metros cúbicos, metro cubo, metri cubi")
	add("a volume", 28.316846592, "ft3", "cubic foot, cubic feet, cu ft")
	add("a volume", .016387064, "in3", "cubic inch, cubic inches, cu in")
	add("a volume", .0295735295625, "", "fl oz, fluid ounce, fluid ounces")
	add("a volume", 1e12, "km3 км3", "cubic kilometer, cubic kilometers, cubic kilometre, cubic kilometres, kubikkilometer, kilomètres cubes, kilómetros cúbicos, chilometri cubi")
	add("a volume", 4.168181825e12, "mi3", "cubic mile, cubic miles, cu mi")
	add("a volume", 1233481.83754752, "", "acre feet, acre foot, acre⋅ft, acre-feet, acre-foot")
	add("a power", 1e-3, "mW", "milliwatts")
	add("a power", 1, "W", "watt, watts")
	add("a power", 1e3, "kW", "kilowatt, kilowatts")
	add("a power", 1e6, "MW", "megawatt, megawatts")
	add("a power", 1e9, "GW", "gigawatt, gigawatts")
	add("a power", 745.699872, "hp bhp HP", "horsepower")
	add("a power", 735.49875, "PS", "metric horsepower")
	add("an energy", 1./3600, "J", "joule, joules")
	add("an energy", 1./3.6, "kJ", "kilojoule, kilojoules")
	add("an energy", 1, "Wh", "watt hours, watt-hours")
	add("an energy", 1e3, "kWh", "kilowatt hours, kilowatt-hours, kilowattstunden")
	add("an energy", 1e6, "MWh", "megawatt hours, megawatt-hours")
	add("an energy", 1e9, "GWh", "gigawatt hours, gigawatt-hours")
	add("an energy", 1e12, "TWh", "terawatt hours, terawatt-hours")
	add("an energy", 1.163, "kcal", "kilocalorie, kilocalories, kilokalorien")
	add("a charge", 1, "mAh", "milliampere hours, milliamp hours")
	add("a charge", 1000, "Ah", "ampere hours, amp hours")
	add("a tension", 1, "V", "volt, volts")
	add("a frequency", 1, "Hz", "hertz")
	add("a frequency", 1e3, "kHz", "kilohertz")
	add("a frequency", 1e6, "MHz", "megahertz")
	add("a frequency", 1e9, "GHz", "gigahertz")
	add("a pressure", 1, "Pa", "pascal, pascals")
	add("a pressure", 100, "hPa mbar", "millibar, millibars, hectopascals")
	add("a pressure", 1e3, "kPa", "kilopascals")
	add("a pressure", 1e6, "MPa", "megapascals")
	add("a pressure", 1e5, "bar", "bars")
	add("a pressure", 6894.757293, "psi", "pounds per square inch")
	add("a torque", 1, "Nm N·m N⋅m", "newton metres, newton meters")
	add("a torque", 1.3558179483, "", "lb⋅ft, lb ft, lb·ft, pound feet, foot pounds")
	add("a loudness", 1, "dB", "decibel, decibels")
	add("a time", .001, "ms", "millisecond, milliseconds")
	add("a time", 1, "s sec secs Sek", "second, seconds, sekunde, sekunden, seconde, secondes, segundo, segundos, secondo, secondi")
	add("a time", 60, "min mins Min", "minute, minutes, minuten, minuto, minutos, minuti, minuter")
	add("a time", 3600, "h hr hrs Std", "hour, hours, stunde, stunden, heure, heures, hora, horas, ora, ore, uur, uren, timmar")
	add("a time", 86400, "d", "day, days, tag, tage, tagen, jour, jours, día, días, dia, dias, giorno, giorni, dag, dagen, dagar")
	add("a time", 604800, "", "week, weeks, woche, wochen, semaine, semaines, semana, semanas, settimana, settimane, weken")
	add("a time", 2629800, "", "month, months, monat, monate, monaten, mois, mes, meses, mese, mesi, maand, maanden")
	add("a time", 31557600, "yr yrs", "year, years, jahr, jahre, jahren, an, ans, année, années, año, años, anno, anni, ano, anos, jaar, år")
	add("a size in bytes", 1, "", "byte, bytes")
	add("a size in bytes", 1e3, "KB kB", "kilobyte, kilobytes")
	add("a size in bytes", 1e6, "MB", "megabyte, megabytes")
	add("a size in bytes", 1e9, "GB Go", "gigabyte, gigabytes")
	add("a size in bytes", 1e12, "TB To", "terabyte, terabytes")
	add("a size in bytes", 1e15, "PB", "petabyte, petabytes")
	add("a size in bytes", 1<<10, "KiB", "kibibytes")
	add("a size in bytes", 1<<20, "MiB", "mebibytes")
	add("a size in bytes", 1<<30, "GiB", "gibibytes")
	add("a size in bytes", 1<<40, "TiB", "tebibytes")
	add("a size in bytes", 125, "kbit Kbit kb Kb", "kilobit, kilobits")
	add("a size in bytes", 125e3, "Mbit Mb", "megabit, megabits")
	add("a size in bytes", 125e6, "Gbit Gb", "gigabit, gigabits")
	add("a size in bytes per a time", 125, "kbps Kbps kbit/s", "")
	add("a size in bytes per a time", 125e3, "Mbps Mbit/s", "")
	add("a size in bytes per a time", 125e6, "Gbps Gbit/s", "")
	add("a share", 1, "%", "percent, per cent, prozent, pour cent, por ciento, per cento, procent, por cento")
	add("a share", .1, "‰", "")
	add("a number of pixels", 1, "MP Mpx Mpix", "megapixel, megapixels, million pixels, mega pixels, mégapixels, megapíxeles")
	add(tokensCounted, 1, "tok", "token, tokens")
	add(tokensCounted, 1e3, "kTok Ktok ktok", "")
	add(tokensCounted, 1e6, "MTok Mtok", "")
	add("an acceleration", 1, "m/s2", "")
	add("an acceleration", .3048, "ft/s2", "")
	add("a length per a time", 1/3.6, "km/h kph kmh", "")
	add("a length per a time", .44704, "mph", "")
	add("a length per a time", .514444, "kn kt", "knot, knots, knoten")
	vague = true
	add("a weight", 907.18474, "", "ton, tons")
	add("a volume", 3.785411784, "gal", "gallon, gallons, us gallons")
	add("a volume", 158.987294928, "bbl", "barrel, barrels")
	add("a length per a volume", 1609.344/3.785411784, "mpg MPG", "")
	vague = false
	signs["°C"], words["degrees celsius"], words["celsius"], words["grad celsius"] = tableUnit{"a temperature", 1, 0, false}, tableUnit{"a temperature", 1, 0, false}, tableUnit{"a temperature", 1, 0, false}, tableUnit{"a temperature", 1, 0, false}
	f, k := tableUnit{"a temperature", 5. / 9, -160. / 9, false}, tableUnit{"a temperature", 1, -273.15, false}
	signs["°F"], words["degrees fahrenheit"], words["fahrenheit"] = f, f, f
	signs["K"], words["kelvin"], words["kelvins"] = k, k, k
	for _, m := range moneys {
		add(m[0], 1, m[1], m[2])
	}
	return signs, words
}()

// moneys is every kind by its name, its signs and codes, and its words. What only stands for one kind in its own country
// (a bare $, kr, Rs) is told by the page's (moneyAt).
var moneys = [][3]string{{"US dollars", "$ USD US$ U.S.$ USD$", "us dollar, us dollars, dollar, dollars, u.s. dollars, u.s. dollar, us-dollar, american dollars, dólares, dollari, dollars américains, dólares estadounidenses, dólares americanos"},
	{"euros", "€ EUR", "euro, euros"}, {"British pounds", "£ GBP UK£ GB£", "pounds sterling, british pounds, sterling"}, {"yen", "¥ JPY JP¥ 円", "yen, japanese yen"},
	{"Swiss francs", "CHF SFr", "swiss francs, swiss franc, schweizer franken, franken, francs suisses"}, {"Canadian dollars", "CAD C$ CA$ CAD$ CDN$", "canadian dollars, canadian dollar"},
	{"Australian dollars", "AUD A$ AU$ AUD$", "australian dollars, australian dollar"}, {"New Zealand dollars", "NZD NZ$", "new zealand dollars"}, {"Singapore dollars", "SGD S$ SG$", "singapore dollars"},
	{"Hong Kong dollars", "HKD HK$", "hong kong dollars"}, {"Taiwan dollars", "TWD NTD NT$", "new taiwan dollars, taiwan dollars"}, {"yuan", "CNY RMB CN¥ RMB¥ 元", "yuan, renminbi"}, {"rupees", "INR ₹", "rupee, rupees, indian rupees"},
	{"Pakistani rupees", "PKR", "pakistani rupees"}, {"Sri Lankan rupees", "LKR", "sri lankan rupees"}, {"Nepalese rupees", "NPR", "nepalese rupees"}, {"taka", "BDT ৳", "taka"},
	{"won", "KRW ₩ 원", "south korean won, korean won, won"}, {"Swedish kronor", "SEK", "swedish kronor, kronor"}, {"Norwegian kroner", "NOK", "norwegian kroner"}, {"Danish kroner", "DKK", "danish kroner"}, {"Icelandic krónur", "ISK", "icelandic krónur"},
	{"reais", "BRL R$", "brazilian reais, reais"}, {"Mexican pesos", "MXN MX$ Mex$", "mexican pesos"}, {"Argentine pesos", "ARS AR$", "argentine pesos"}, {"Chilean pesos", "CLP CL$", "chilean pesos"}, {"Colombian pesos", "COP CO$ COL$", "colombian pesos"}, {"Uruguayan pesos", "UYU", "uruguayan pesos"}, {"Philippine pesos", "PHP ₱", "philippine pesos"},
	{"rand", "ZAR", "south african rand, rand"}, {"rubles", "RUB ₽", "ruble, rubles, rouble, roubles"}, {"hryvnias", "UAH ₴", "hryvnia, hryvnias"}, {"Turkish lira", "TRY ₺", "turkish lira, turkish liras"}, {"złoty", "PLN zł", "zloty, złoty, zlotys"},
	{"Czech koruna", "CZK Kč", "czech koruna, korun"}, {"forints", "HUF Ft", "forint, forints"}, {"lei", "RON", "romanian lei, lei"}, {"baht", "THB ฿", "baht"}, {"rupiah", "IDR Rp", "rupiah"}, {"ringgit", "MYR RM", "ringgit"}, {"dong", "VND ₫", "dong"},
	{"shekels", "ILS NIS ₪", "shekel, shekels, new shekels"}, {"dirhams", "AED Dhs", "uae dirhams, dirhams"}, {"riyals", "SAR SR", "saudi riyals, riyals"}, {"Egyptian pounds", "EGP E£", "egyptian pounds"}, {"naira", "NGN ₦", "naira"}, {"tenge", "KZT ₸", "tenge"}, {"bitcoins", "BTC ₿", "bitcoin, bitcoins"},
	{"German marks", "DM DEM", "deutsche mark, deutsche marks, d-mark"}, {"French francs", "FRF FF", "french francs, francs français"}, {"another kind of money", "", ""}}

var tableMoney = func() map[string]bool {
	all := map[string]bool{}
	for _, m := range moneys {
		all[m[0]] = true
	}
	return all
}()

// Which money a sign means where: by the end of a site's address or the country in its language's tag.
var (
	dollarsOf = map[string]string{"au": "Australian dollars", "ca": "Canadian dollars", "nz": "New Zealand dollars", "sg": "Singapore dollars", "hk": "Hong Kong dollars", "tw": "Taiwan dollars",
		"mx": "Mexican pesos", "ar": "Argentine pesos", "cl": "Chilean pesos", "uy": "Uruguayan pesos", "jm": "another kind of money", "tt": "another kind of money", "bb": "another kind of money", "na": "another kind of money", "fj": "another kind of money"}
	kronerOf = map[string]string{"sv": "Swedish kronor", "se": "Swedish kronor", "da": "Danish kroner", "dk": "Danish kroner", "nb": "Norwegian kroner", "nn": "Norwegian kroner", "no": "Norwegian kroner", "is": "Icelandic krónur", "cs": "Czech koruna", "cz": "Czech koruna"}
	rupeesOf = map[string]string{"pk": "Pakistani rupees", "lk": "Sri Lankan rupees", "np": "Nepalese rupees", "mu": "another kind of money"}
)

// moneySign is which money a sign stands for on a page of that form.
func moneySign(sign string, f tableForm) (u tableUnit, ok bool) {
	kind := func(of string) (tableUnit, bool) {
		return tableUnit{of: firstOf(of, "another kind of money"), times: 1}, true
	}
	switch strings.TrimSuffix(sign, ".") {
	case "$":
		if of := dollarsOf[f.region]; of != "" {
			return kind(of)
		}
	case "¥", "￥":
		if f.lang == "zh" || f.region == "cn" {
			return kind("yuan")
		}
		return kind("yen")
	case "kr", "Kr":
		return kind(firstOf(kronerOf[f.region], kronerOf[f.lang]))
	case "Rs", "Re":
		return kind(firstOf(rupeesOf[f.region], "rupees"))
	case "元", "圓", "圆":
		return kind(firstOf(map[string]string{"tw": "Taiwan dollars", "hk": "Hong Kong dollars"}[f.region], "yuan"))
	case "Fr", "fr":
		if f.region == "ch" || f.region == "li" {
			return kind("Swiss francs")
		}
		return u, false
	}
	u, ok = tableSigns[strings.TrimSuffix(sign, ".")]
	return u, ok && tableMoney[u.of]
}

// unsureSigns mean something else as often: "in 2025", "4.2m visitors". They count only as what's looked for, or alone in
// the brackets of a heading.
var unsureSigns = map[string]bool{"in": true, "m": true, "s": true, "h": true, "t": true, "l": true, "d": true, "ac": true, "A": true, "V": true, "min": true, "Min": true, "kt": true, "Rs": true, "won": true, "mi": true, "K": true, "J": true, "st": true, "an": true, "ore": true, "ora": true, "once": true, "mes": true, "RM": true, "SR": true, "FF": true, "Go": true, "To": true, "kb": true, "Kb": true, "Mb": true, "Gb": true, "gr": true, "bar": true, "francs": true, "lei": true, "rand": true, "dong": true, "ano": true, "dia": true, "ans": true, "tag": true, "tage": true, "metro": true, "AU": true, "Ft": true, "HP": true, "PS": true, "TRY": true, "PHP": true, "COP": true}

var plainSigns = strings.NewReplacer("²", "2", "³", "3", "^2", "2", "^3", "3", "sq.", "sq", "mi.", "mi", "ft.", "ft", "lbs.", "lbs", "lb.", "lb", "oz.", "oz", "fl.", "fl", "in.", "in", "cu.", "cu", "Std.", "Std", "Min.", "Min", "min.", "min", "Sek.", "Sek", "hrs.", "hrs", "hr.", "hr", "\u00a0", " ", "\u202f", " ")

// withGaps is a pattern in which ~ stands for any space, also one that doesn't break.
func withGaps(pattern string) *regexp.Regexp {
	return regexp.MustCompile(strings.ReplaceAll(pattern, "~", `[\s\x{a0}\x{202f}\x{2009}]`))
}

var unitRe = withGaps(`^(?:~|-){0,2}(°?[\p{L}%‰€£¥$″′µμ₹₩₽₺₴₪₫₱฿₦₸₿][\p{L}$€£¥]*[23²³]?(?:/[\p{L}]+[23²³]?)?)(?:(?:\.?(?:~|-)|\.)([\p{L}⋅·]+[23²³]?))?(?:\.?~([\p{L}]+[23²³]?))?`)

// oneUnit is the single unit words begin with, and how many bytes it takes: the longest that's known. want is the one
// that's looked for: a sign that may mean something else counts only as that.
func oneUnit(s string, want tableUnit) (u tableUnit, n int) {
	if len(s) > 60 {
		s = strings.ToValidUTF8(s[:60], "")
	}
	if k := strings.IndexFunc(s, func(r rune) bool { return r >= 0x2e80 }); k > 0 { // "2 kmのところ": no space ends a word there
		s = s[:k]
	}
	m := unitRe.FindStringSubmatchIndex(s)
	if m == nil {
		return u, 0
	}
	if want.of == "a time" && s[m[2]:m[3]] == "m" { // 2h 15m
		return tableUnitWords["minute"], m[3]
	}
	for k := 3; k >= 1; k-- {
		if m[2*k] < 0 {
			continue
		}
		raw, to := s[m[2]:m[2*k+1]], m[2*k+1]
		tries := []string{plainSigns.Replace(raw), strings.ReplaceAll(plainSigns.Replace(raw), "-", " ")}
		slash := strings.IndexByte(raw, '/')
		if k == 1 && slash > 0 { // TB/s is a TB, and what it's for each of
			tries = append(tries, plainSigns.Replace(raw[:slash]))
		}
		for i, words := range tries {
			if i == 2 {
				to = m[2] + slash
			}
			got, ok := tableSigns[words]
			low := strings.ToLower(words)
			if !ok {
				got, ok = tableUnitWords[low]
			}
			if !ok && strings.HasSuffix(low, "ern") { // Kubikmetern
				got, ok = tableUnitWords[low[:len(low)-1]]
			}
			if ok && (unsureSigns[words] || unsureSigns[low]) && got.of != want.of && !(strings.HasPrefix(want.of, got.of+" per ") && (strings.HasPrefix(s[to:], "/") || perWordRe.MatchString(s[to:]))) { // 12 m/s where a speed is looked for
				ok = false
			}
			if ok && got.of == want.of || ok && !u.known() {
				if u, n = got, to; got.of == want.of {
					return u, n
				}
			}
		}
	}
	return u, n
}

// longTimes are those that only say for how long a figure is, and in no measure: tonnes a year are still tonnes.
var longTimes = map[float64]string{86400: "day", 604800: "week", 2629800: "month", 31557600: "year"}

// How "for each" is written, and with what in front of it for each of: "/km2", "/100 km", "per 100,000 people", "per 1M
// tokens", "a year".
var (
	perSlashRe = withGaps(`^~?/~?`)
	perWordRe  = withGaps(`^~?(?:([Pp]er|[Ee]ach|[Ee]very)|pro|par|por|je)~`)
	perOfRe    = withGaps(`^(\d[\d,.]*~?)?(?:(k|K|M|B|thousand|million|billion|mil|mille|Tausend|Million)~)?(?:(?:input|output|cached|prompt|completion)~)?((?:\p{L}+[23²³]?)(?:~(?:\p{L}+[23²³]?)){0,2})`)
	perTimeRe  = withGaps(`(?i)^~?(?:an?|al|im|the)~(\p{L}+)(~\d{4})?`)
	perTimes   = map[string]float64{"k": 1e3, "K": 1e3, "M": 1e6, "B": 1e9, "thousand": 1e3, "million": 1e6, "billion": 1e9, "mil": 1e3, "mille": 1e3, "Tausend": 1e3, "Million": 1e6}
)

// perAhead is what words begin with when they say what a figure is for each of. A long time or a word nobody measures in
// comes as per ("year", "night"), all else as a unit. n is how many bytes that takes. With bare the figure has no unit of its
// own, and then a word nobody knows doesn't count behind a slash: 10.1371/journal.
func perAhead(s string, bare bool) (by tableUnit, per string, n int) {
	how, what, any := 1., "", false
	slash, word := perSlashRe.FindStringIndex(s), perWordRe.FindStringSubmatchIndex(s)
	if slash == nil && word == nil {
		m := perTimeRe.FindStringSubmatch(s)
		if m == nil || m[2] != "" { // "im Jahr 2010" is when
			return by, "", 0
		}
		if by, _ = oneUnit(m[1], tableUnit{of: "a time"}); by.of != "a time" {
			by, any = tableUnit{}, strings.EqualFold(m[1], "night")
		}
		what, n = m[1], len(m[0])
	} else {
		from := 0
		if slash != nil {
			from = slash[1]
		} else {
			from, any = word[1], word[2] >= 0
		}
		m := perOfRe.FindStringSubmatchIndex(s[from:])
		if m == nil {
			return by, "", 0
		}
		if m[2] >= 0 {
			if x, err := strconv.ParseFloat(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(s[from+m[2]:from+m[3]]), ",", ""), "."), 64); err == nil && x > 0 {
				how = x
			}
		}
		if m[4] >= 0 {
			how *= perTimes[s[from+m[4]:from+m[5]]]
		}
		from += m[6]
		words := s[from : from+m[7]-m[6]]
		if what = words; strings.IndexFunc(words, unicode.IsSpace) > 0 {
			what = words[:strings.IndexFunc(words, unicode.IsSpace)]
		}
		n = from + len(what)
		got, k := oneUnit(words, tableUnit{of: "a time"})
		if x := tableSigns[plainSigns.Replace(what)]; x.known() && (!got.known() || slash != nil && k <= len(what)) { // alone behind a slash a sign is what it always is
			got, k = x, len(what)
		}
		if got.known() {
			by, n = got, from+k
		}
		if slash != nil {
			any = !bare && how == 1 && what == strings.ToLower(what) && len(what) > 2
			if what == "a" { // a year, in km³/a
				by = tableUnitWords["year"]
			}
		}
	}
	what = strings.ToLower(what)
	switch {
	case by.of == "a time" && longTimes[by.times] != "" && how == 1:
		return tableUnit{}, longTimes[by.times], n
	case by.known():
		by.times *= how
		return by, "", n
	case perPerson[what] != "" && how == 1:
		return tableUnit{}, perPerson[what], n
	case perPerson[what] != "": // per 100,000 people
		return tableUnit{of: "a number of people", times: how}, "", n
	case any && how == 1:
		return tableUnit{}, what, n
	}
	return tableUnit{}, "", 0
}

var perPerson = map[string]string{"capita": "person", "head": "person", "kopf": "person", "inhabitant": "person", "habitant": "person", "habitante": "person", "abitante": "person", "einwohner": "person", "people": "person", "persona": "person", "personne": "person",
	"inhabitants": "person", "population": "person", "residents": "person", "persons": "person", "habitants": "person", "habitantes": "person", "abitanti": "person", "einwohnern": "person"}

// inProportion puts a unit and what it's for each of together: km and h, or people and km2.
func inProportion(u, by tableUnit) (tableUnit, string) {
	switch {
	case !by.known():
		return u, ""
	case by.of == "a time" && (!u.known() || tableMoney[u.of]): // 25 dollars an hour, 60 frames per second
		return u, map[bool]string{true: "hour", false: "shorter time"}[by.times == 3600]
	case !u.known():
		return tableUnit{of: "per " + by.of, times: 1 / by.times, vague: by.vague}, ""
	}
	return tableUnit{of: u.of + " per " + by.of, times: u.times / by.times, vague: u.vague || by.vague}, ""
}

// countedBeforeRe is a word or two of what's counted, before what it's for each of: "232 people per km2", "4.880 inw./km2".
var countedBeforeRe = withGaps(`^~?\p{L}+\.?(?:~\p{L}+\.?)?`)

// unitAhead is what words behind a figure begin with: a unit, one in proportion to another, and what it's for each of where
// that's no unit. n is how many bytes that takes.
func unitAhead(s string, want tableUnit) (u tableUnit, per string, n int) {
	u, n = oneUnit(s, want)
	if u.known() && strings.Contains(u.of, " per ") || u.of == "an acceleration" {
		return u, "", n
	}
	at := n
	if n == 0 {
		if at = len(countedBeforeRe.FindString(s)); at > 0 {
			if by, _, k := perAhead(s[at:], true); k > 0 && by.known() && by.of != "a time" {
				u, _ = inProportion(u, by)
				return u, "", at + k
			}
			if at = strings.LastIndexFunc(s[:at], unicode.IsSpace); at > 0 { // one word may be enough: "people per km2"
				if by, _, k := perAhead(s[at:], true); k > 0 && by.known() && by.of != "a time" {
					u, _ = inProportion(u, by)
					return u, "", at + k
				}
			}
			at = 0
		}
	}
	by, per, k := perAhead(s[at:], !u.known())
	if k == 0 || u.known() && by.of == u.of { // "15 W/12 W" is two of them
		return u, "", n
	}
	if per == "" {
		u, per = inProportion(u, by)
	}
	return u, per, at + k
}

// columnUnit reads what a column is measured in: "km²", "US dollars", "million visitors a year", "people per km²".
func columnUnit(s string) (u tableUnit, scale float64) {
	u, scale, _ = columnMeasure(s)
	return u, scale
}

var perStartRe = regexp.MustCompile(`(?i)\s?/|\s(?:per|pro|par|por|a|an|each|every|im|al)\s|^per\s`)

func columnMeasure(s string) (u tableUnit, scale float64, per string) {
	s = strings.TrimSpace(strings.ReplaceAll(plainSigns.Replace(s), "per cent", "percent"))
	if got, ok := tableSigns[s]; ok {
		return got, 1, ""
	}
	if h, ok := pieceSays(s, tableUnit{}, tableForm{lang: "en"}); ok && h.unit.known() && strings.ContainsAny(s, "$€£¥₹") { // US$bn, $/million tokens
		return h.unit, h.times, h.per
	}
	for _, at := range perStartRe.FindAllStringIndex(s, -1) {
		if by, for1, n := perAhead(s[at[0]:], false); n > 0 {
			u, scale = plainMeasure(s[:at[0]])
			if for1 != "" {
				return u, scale, for1
			}
			u, per = inProportion(u, by)
			return u, scale, per
		}
	}
	if u, scale = plainMeasure(s); u.of == tokensCounted {
		return tableUnit{}, scale * u.times, ""
	}
	return u, scale, ""
}

// plainMeasure is a unit and its million, wherever in some words they stand.
func plainMeasure(s string) (u tableUnit, scale float64) {
	scale = 1
	f := strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("(),;", r) })
	for i := range f {
		f[i] = strings.TrimPrefix(strings.TrimPrefix(f[i], "d'"), "d’") // "millions d'euros"
	}
	if len(f) > 0 && f[0] != "in" {
		u = tableSigns[f[0]] // "m above the sea"
	}
	for i := range f {
		if t := timesWord(f[i], tableForm{}); t > 1 && len(f[i]) > 2 {
			scale *= t
			continue
		}
		if u.known() {
			continue
		}
		if got, n := oneUnit(strings.Join(f[i:], " "), tableUnit{}); n > 0 && !(i > 0 && got.of == "a time") {
			u = got
		}
	}
	return u, scale
}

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
	if x == 0 || math.IsInf(x, 0) || math.IsNaN(x) {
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
