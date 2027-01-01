package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// Places on a map in a table's rows (hydra_table_places.go), as the pages of the night to Jan 1 2027 wrote them.

func aDegree(name, unit string) *tableColumn {
	return &tableColumn{Name: name, Kind: tableNumber, Unit: unit}
}

// South and west are below 0, however a page writes them, and minutes and seconds count.
func TestWhichSideOfTheEquator(t *testing.T) {
	lat, lon := aDegree("Latitude", "degrees"), aDegree("Longitude", "degrees")
	for _, x := range []struct {
		c           *tableColumn
		said, words string
		want        float64
	}{
		{lat, "8.31°S", "USGS places the epicenter at 8.31°S, 121.35°E, 68 km NNW of Ende, at a depth of about 10 km.", -8.31},
		{lon, "121.35°E", "USGS places the epicenter at 8.31°S, 121.35°E, 68 km NNW of Ende, at a depth of about 10 km.", 121.35},
		{lat, "8.31", "USGS places the epicenter at 8.31°S, 121.35°E, 68 km NNW of Ende.", -8.31}, // the side is the page's, also where the reader left it out
		{lat, "10.595° N", "Epicenter: 10.595° N, 67.221° W", 10.595},
		{lon, "67.221° W", "Epicenter: 10.595° N, 67.221° W", -67.221},
		{lon, "-67.221", "Coordinates: 10.595, -67.221", -67.221},
		{lon, "67.221° W", "Coordinates: 10.595, -67.221", -67.221},
		{lat, "52.530°N", "Location: 52.530°N 160.165°E (USGS)", 52.53},
		{lon, "160.165°E", "Location: 52.530°N 160.165°E (USGS)", 160.165},
		{lat, `57° 00' 0.00" N`, `Latitude: 57° 00' 0.00" N`, 57},
		{lat, `-6° 06' 7.20" S`, `Latitude: -6° 06' 7.20" S`, -6.102},
		{lon, `105° 25' 22.80" E`, `Longitude: 105° 25' 22.80" E`, 105.423},
		{lat, "27°42′09″N", "Coordinates: 27°42′09″N 88°08′48″E", 27.7025},
		{lon, "88.1467", "Coordinates: 27°42′09″N 88°08′48″E", 88.146667},
		{lat, "-6.101", "Coordinates: -6.101 , 105.423", -6.101},
		{lat, "-6.1020", "From GPS coordinates of Krakatoa, Indonesia. Latitude: -6.1020 Longitude: 105.4230", -6.102},
		{lat, "8.31 S", "Epicentre: 8.31 S 121.35 E", -8.31},
		{lat, "8,31° südlicher Breite", "Das Epizentrum lag bei 8,31° südlicher Breite und 121,35° östlicher Länge.", -8.31},
		{lon, "67,22° Ouest", "L'épicentre : 10,60° Nord, 67,22° Ouest", -67.22},
		{lat, "33,45° de latitud sur", "El epicentro: 33,45° de latitud sur y 70,66° de longitud oeste", -33.45},
		{lat, "8.31", "Place: Ende | Latitude (°S): 8.31 | Longitude (°E): 121.35", -8.31},
		{lat, "12.900°", "Philippines · Asia 12.900°, 121.800°", 12.9},
		{lon, "121.8", "Philippines · Asia 12.900°, 121.800°", 121.8},
		{lon, "W 155.28°", "Summit: N 19.42° W 155.28°", -155.28},
		{lat, "-8,31", "Ort: Ende | Breitengrad: -8,31 | Längengrad: 121,35", -8.31},
		{lon, "160.165", "52.53,160.165", 160.165},
		{lat, "S8.31", "Epicentre S8.31 E121.35, depth 10 km", -8.31},
		{lat, "30 00 S", "Geographic coordinates: 30 00 S, 71 00 W", -30}, // as an almanac has it
		{lon, "70 40 W", "Santiago 33 27 S, 70 40 W", -70.666667},
		{lat, "33,92° ZB", "Kaapstad: 33,92° ZB, 18,42° OL", -33.92},
		{lat, "34° S", "It lies between 33–34° S", -34},
		{lat, "55° N", "It lies between 47–55° N", 55},
		{lat, "33", "Santiago: 33° 27′ S, 70° 40′ W", -33.45},
		{lat, "10° S", "It reaches from 10° N to 10° S", -10},
		{lat, "10° N", "It reaches from 10° S to 10° N", 10},
		{lon, "312.05° E", "Viking 1 stands at 22.27° N, 312.05° E", 312.05}, // on Mars they count all around
		{lon, "47.95° W", "Viking 1 stands at 22.27° N, 312.05° E (47.95° W)", -47.95},
	} {
		h, why := x.c.check(x.said, x.words)
		if why != "" || math.Abs(h.cell.Num-x.want) > 1e-6 {
			t.Errorf("%s %q in %q is %v (%s), not %v", x.c.Name, x.said, x.words, h.cell.Num, why, x.want)
		}
	}
	// What isn't there isn't there, and nobody puts it on the other side.
	for _, x := range [][3]string{{"Latitude", "8.9° S", "Epicenter: 8.31° S, 121.35° E"}, {"Latitude", "121.35", "Epicenter: 8.31° S, 121.35° E"}, {"Longitude", "unknown place", "Epicenter: 8.31° S, 121.35° E"},
		{"Latitude", "8.3", "On average it's 8.3 °C there."}, {"Latitude", "10", "at a depth of 10 km"}, {"Latitude", "12", "12 km S of Ende"}, {"Latitude", "8.31", "8.31 million people live there"}} {
		if h, why := aDegree(x[0], "degrees").check(x[1], x[2]); why == "" {
			t.Errorf("%s %q in %q is %s", x[0], x[1], x[2], h.cell.Value)
		}
	}
	// A cell shows how the page has it.
	if h, _ := lat.check("8.31°S", "The epicenter was at 8.31°S, 121.35°E."); h.cell.Value != "-8.31" || h.cell.Was != "8.31°S" || h.doubt != "" {
		t.Errorf("%+v, %q", h.cell, h.doubt)
	}
	if h, _ := lat.check("0° S", "It lies at 0° S, 78° W."); h.cell.Value != "0" {
		t.Errorf("the equator is %q", h.cell.Value)
	}
	// What a model knows by heart is held against it by how far apart they are, with or without its side.
	for knows, want := range map[string]bool{"-8.5": true, "8.5°S": true, "8.5": true, "8.5°N": false, "-38.5": false, "3.9° S": true, "?": false} {
		cell := tableCell{Value: "-8.31", Num: -8.31, Words: "at 8.31° S, 121.35° E"}
		if times, ok := lat.timesOf(cell, byHeart(knows)); ok && farness(times) < tableFarOff != want || ok == (knows == "?") {
			t.Errorf("-8.31 and what's known, %q: %v times", knows, times)
		}
		if n, again := lat.readAgain(cell, byHeart(knows)); again {
			t.Errorf("it's read again as %v, since somebody knows %q", n, knows)
		}
	}
	// An O is the east in German and the west in Spanish: a second reader looks at it.
	if h, _ := lon.check("70,66° O", "Santiago: 33,45° S, 70,66° O"); h.doubt == "" {
		t.Errorf("nobody doubts the side of %s", h.cell.Value)
	}
	// Breite and Länge are a width and a length, unless they're in degrees, and a temperature is none.
	for _, x := range []struct {
		name, unit string
		is         byte
	}{{"Latitude", "degrees", 'N'}, {"Longitude", "°", 'E'}, {"Breitengrad", "Grad", 'N'}, {"Breite", "cm", 0}, {"Breite", "Grad", 'N'}, {"Länge", "km", 0}, {"Länge", "Grad", 'E'}, {"Long", "m", 0}, {"Temperature", "°C", 0}, {"Coordinates", "degrees", 0}, {"Flat size", "m²", 0}, {"Longest river", "km", 0},
		{"Lat", "degrees", 'N'}, {"Long", "°", 'E'}, {"Long passes", "passes", 0}, {"Lat pulldown", "times", 0}, {"Landing longitude", "", 'E'}} {
		p := &tablePlan{message: "x", One: "thing", Columns: []*tableColumn{aDegree(x.name, x.unit)}}
		if p.tidy(); p.Columns[0].axis() != x.is {
			t.Errorf("%s in %s: %q", x.name, x.unit, p.Columns[0].axis())
		}
	}
}

// A row may have its place in two columns or in the words of one.
func TestWhereARowSaysThatItIs(t *testing.T) {
	words := func(name, s string) *factPlace {
		p := &tablePlan{message: "x", One: "eruption", Columns: []*tableColumn{{Name: name, Kind: tableWords, Asked: "latitude and longitude"}}}
		p.tidy()
		if p.Columns[0].Asked = ""; name == "Coordinates" {
			p.Columns[0].Asked = "latitude and longitude"
		}
		return p.placeOf(&tableThing{tableRead: tableRead{cells: []tableCell{{Value: s}}}})
	}
	for s, want := range map[string][2]float64{
		"20.437° N, 145.030° E":               {20.437, 145.03},
		"18.992° S, 174.775° W":               {-18.992, -174.775},
		`6° 06' 7.20" S, 105° 25' 22.80" E`:   {-6.102, 105.423},
		"19° 24' N, 155° 17' W":               {19.4, -155.283333},
		"1.699°N, 127.878°E (~1°42′N)":        {},
		"12.900°, 121.800°":                   {12.9, 121.8},
		"-6.101, 105.423":                     {-6.101, 105.423},
		"19.406893,-155.283386":               {19.406893, -155.283386},
		"155.28° W, 19.42° N":                 {19.42, -155.28},
		"Kīlauea, Hawaii, United States":      {},
		"10.4111° N":                          {},
		"somewhere between 10° N and 20° N":   {},
		"at 4,848 m, 200 km from the capital": {},
		"22.27° N, 312.05° E":                 {22.27, -47.95},
	} {
		at := words("Coordinates", s)
		if want == ([2]float64{}) != (at == nil) || at != nil && (math.Abs(at.Lat-want[0]) > 1e-5 || math.Abs(at.Lon-want[1]) > 1e-5) {
			t.Errorf("%q is at %+v", s, at)
		}
	}
	if at := words("Summary", "The plume rose 12.5, 14.2 km."); at != nil {
		t.Errorf("a summary's figures are a place: %+v", at)
	}
	if at := words("Address", "55 S 100 E, Springdale"); at != nil {
		t.Errorf("a street is a place in the ocean: %+v", at)
	}
	if at := words("Location", "Home Reef, Tonga (18.992° S, 174.775° W)"); at == nil || at.Lat != -18.992 {
		t.Errorf("the place in a location's words is %+v", at)
	}
	r := quakes(t, 0)
	if at := r.p.placeOf(quake("Flores", "2026-08-15 | Ende | 7.8 | 10 | -8.31 | 121.35 | –")); at == nil || *at != (factPlace{Lat: -8.31, Lon: 121.35}) {
		t.Errorf("two columns give %+v", at)
	}
	if at := r.p.placeOf(quake("Cebu", "2025-09-30 | Cebu | 6.9 | 10 | 11.1 | – | –")); at != nil {
		t.Errorf("half a place is one: %+v", at)
	}
	if d := (&factPlace{Lat: 57, Lon: 160}).kmTo(&factPlace{Lat: 52.53, Lon: 160.165}); d < 480 || d > 510 {
		t.Errorf("from the middle of Kamchatka to its quake it's %.0f km", d)
	}
}

// A page with a map has each thing's place from Wikipedia, and from the thing's own row where that has none. A quake that only led to the article on
// its peninsula isn't in the peninsula's middle.
func TestWhereARowGoesOnAMap(t *testing.T) {
	w := newTableWorld(t)
	w.places = map[string]string{"2026 Flores earthquake": `{"lat": -8.31, "lon": 121.352, "globe": "earth"}`, "Kamchatka Peninsula": `{"lat": 57, "lon": 160, "globe": "earth"}`, "Moor Hill": `{"lat": 10, "lon": 10, "globe": "earth"}`, "Tranquil Base": `{"lat": 0.67, "lon": 23.47, "globe": "moon"}`, "Splash Point": `{"lat": 13.3, "lon": -169.1, "globe": "earth"}`}
	l, _ := tableLead(t)
	put := func(r *tableRun, x *tableThing, article, what string) *tableThing {
		x.what = what
		if article != "" {
			x.article = wikiPageURL(article)
		}
		r.things = append(r.things, x)
		return x
	}
	lines := func(r *tableRun) map[string]string {
		x := &factsList{f: &hydraFacts{g: l.app.gens}, cols: factCols(r.p), where: map[string]*factPlace{}}
		in, _ := r.rows()
		out := map[string]string{}
		for _, row := range x.rowsOf(r, in) {
			i := strings.Index(row.line, `"lat": `)
			out[row.name] = strings.TrimSuffix(row.line[i:strings.Index(row.line, `, "sources"`)], "}") + map[bool]string{true: "", false: " (no place)"}[row.placed]
		}
		return out
	}
	r := quakes(t, 0)
	r.l = l
	put(r, quake("2026 Flores earthquake", "2026-08-15 | Ende, Indonesia | 7.8 | 10 | -8.31 | 121.35 | –"), "2026 Flores earthquake", "Earthquake in Indonesia")
	put(r, quake("Kamchatka Peninsula", "2025-07-30 | Kamchatka, Russia | 8.8 | – | 52.53 | 160.165 | –"), "Kamchatka Peninsula", "Peninsula in the Russian Far East")
	put(r, quake("20 km W of Catia La Mar, Venezuela", "2026-06-24 | Catia La Mar, Venezuela | 7.5 | 10 | 10.595 | -67.221 | –"), "", "")
	put(r, quake("2025 Kunar earthquake", "2025-08-31 | Kunar, Afghanistan | 6 | 8 | – | – | –"), "", "")
	for name, want := range map[string]string{
		"2026 Flores earthquake":             `"lat": -8.31, "lon": 121.352`, // Wikipedia's, a little finer
		"Kamchatka Peninsula":                `"lat": 52.53, "lon": 160.165`,
		"20 km W of Catia La Mar, Venezuela": `"lat": 10.595, "lon": -67.221`,
		"2025 Kunar earthquake":              `"lat": null, "lon": null (no place)`,
	} {
		if got := lines(r)[name]; got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
	// A hill is where its article has it, whatever a page says of it.
	r = &tableRun{l: l, p: aPlanOf(t, "Hills with Latitude and Longitude", "hill", "Each row is one hill.", []string{"it is one"}, "Latitude|number|degrees", "Longitude|number|degrees")}
	put(r, aRow("Moor Hill", aFigure(-44), aFigure(170)), "Moor Hill", "Hill in Norland")
	if got := fmt.Sprint(lines(r)); got != `map[Moor Hill:"lat": 10, "lon": 10]` {
		t.Error(got)
	}
	// And nobody lands on the Earth who landed on the Moon.
	r = &tableRun{l: l, p: aPlanOf(t, "Landings with Date, Latitude and Longitude", "landing", "Each row is one landing.", []string{"it is one"}, "Date|date", "Latitude|number|degrees", "Longitude|number|degrees")}
	put(r, aRow("First landing", tableCell{Value: "1969-07-20"}, aFigure(.67), aFigure(23.47)), "Tranquil Base", "Landing site on the Moon")
	put(r, aRow("Return", tableCell{Value: "1969-07-24"}, aFigure(13.32), aFigure(-169.15)), "Splash Point", "Place in the Pacific Ocean")
	if got := lines(r); got["First landing"] != `"lat": null, "lon": null (no place)` || got["Return"] != `"lat": 13.3, "lon": -169.1` {
		t.Error(got)
	}
}
