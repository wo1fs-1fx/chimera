package main

import (
	"strings"
	"testing"
)

// Figures as pages in many languages write them, each line as it stood on one on Dec 29 2026 (with made-up names), and what
// a reader answers. want is what the cell holds then, "" for an empty one: what nobody is sure of stays out.
func TestFiguresOfTheWorld(t *testing.T) {
	de, fr, es, it, pt := tableForm{lang: "de", mark: ',', sure: true}, tableForm{lang: "fr", mark: ','}, tableForm{lang: "es", mark: ','}, tableForm{lang: "it", mark: ','}, tableForm{lang: "pt", mark: ',', sure: true}
	nl, sv, en, ja := tableForm{lang: "nl", mark: ',', sure: true}, tableForm{lang: "sv", mark: ','}, tableForm{lang: "en", mark: '.', sure: true}, tableForm{lang: "ja", mark: '.'}
	ch, in, au, ca, tw, za := tableForm{lang: "de", region: "ch"}, tableForm{lang: "en", region: "in", mark: '.', sure: true}, tableForm{lang: "en", region: "au", mark: '.', sure: true}, tableForm{lang: "en", region: "ca", mark: '.'}, tableForm{lang: "zh", region: "tw", mark: '.'}, tableForm{lang: "en", region: "za"}
	pl, cs, ru, cn, none := tableForm{lang: "pl", mark: ','}, tableForm{lang: "cs", mark: ','}, tableForm{lang: "ru", mark: ','}, tableForm{lang: "zh", region: "cn", mark: '.'}, tableForm{}
	number := func(name, unit string, look ...string) *tableColumn { return aColumn(tableNumber, name, unit, look...) }
	area, hectares, people, year := number("Area", "km²"), number("Area", "hectares"), number("People", ""), number("Visitors", "visitors a year")
	dollars, billions, euros := number("Price", "US dollars"), number("Revenue", "billion US dollars"), number("Price", "euros")
	tokens := number("Input price", "US dollars per million tokens")
	minutes, kg, m, cm, density := number("Running time", "minutes"), number("Weight", "kg"), number("Height", "meters"), number("Height", "cm"), number("Density", "people per km²")
	for i, x := range []struct {
		form         tableForm
		c            *tableColumn
		value, words string
		want, more   string
	}{
		// the million in the heading, or in the caption of the table
		{en, billions, "7,645.80", "Rank: 1 | Bank name: Harbor Bank | Total assets (April 2026) (US$ billion): 7,645.80", "7,645.8", "April 2026"},
		{en, billions, "$7.6 trillion", "Rank: 1 | Bank name: Harbor Bank | Total assets (April 2026) (US$ billion): 7,645.80", "7,645.8", "April 2026"},
		{en, billions, "717", "Ranks: 1 | Name: Acme | Revenue USD (in billions): 717 | Profit USD (in billions): 77.7 | Employees: 1,576,000", "717", ""},
		{en, people, "1,576,000", "Ranks: 1 | Name: Acme | Revenue USD (in billions): 717 | Profit USD (in billions): 77.7 | Employees: 1,576,000", "1,576,000", ""},
		{en, billions, "$416.2", "Rank: 1 | Company: Acme | Revenue ($B) USD: $416.2 | Profit ($B) USD: $112.0 | Country (origin): US", "416.2", ""},
		{en, number("Box office", "US dollars"), "59.5", "Title: The Lamp | Year: 1962 | Box office (millions) Actual $: 59.5 | Box office (millions) Adjusted $ (2025): 739.8", "59,500,000", ""},
		{en, number("GDP", "billion US dollars"), "5,471,299", "GDP forecast or estimate (million US$) by country | Country/Territory: Harland | IMF ( 2026 ): 5,471,299 | World Bank (2025): 5,050,923", "5,471", "in 2026"},
		{en, billions, "94.19", "Largest medicine makers ranked by revenue in billion USD. | Rank: 1 | Company: Acme | Traded on: NYSE: ACM | 2025: 94.19 | 2024: 88.82", "94.19", ""},
		{en, people, "8.4", "City: Cedar | Population (millions): 8.4", "8,400,000", ""},
		{en, people, "8.4", "City: Cedar | Population (M): 8.4", "", ""}, // may be the men
		{en, people, "8.4 million", "City: Cedar | Population (M): 8.4", "8,400,000", ""},
		{en, people, "1,250", "Company: Acme | Employees (000s): 1,250", "1,250,000", ""},
		{en, number("Parameters", "billion"), "35", "Model: Harbor | Params (B): 35 | Context: 128K", "35", ""},
		{de, billions, "716,924", "Rang: 1. | Name: Acme | Umsatz (Mrd. $): 716,924 | Gewinn (Mrd. $): 77,670 | Mitarbeiter: 1.576.000", "716.924", ""},
		{de, billions, "716.924", "Rang: 1. | Name: Acme | Umsatz (Mrd. $): 716,924 | Gewinn (Mrd. $): 77,670 | Mitarbeiter: 1.576.000", "716.924", ""},
		{de, people, "390.000", "Rang: 4. | Name: Acme | Umsatz (Mrd. $): 447,567 | Mitarbeiter: 390.000", "390,000", ""},
		{de, number("Umsatz", "Millionen Euro"), "1.234,5", "Kennzahl: Umsatz in Mio. € | 2024: 1.101,2 | 2025: 1.234,5", "1,234.5", ""},
		{en, people, "585,708", "City: Cedar, MD | Population (2020): 585,708", "585,708", "in 2020"},
		{de, number("Umsatz", "Millionen Euro"), "1.234,5", "Firma: Acme | Umsatz in Mio. €: 1.234,5", "1,234.5", ""},
		{de, number("Umsatz", "Millionen Euro"), "845", "Firma: Acme | Umsatz (T€): 845.000", "", ""},
		{de, number("Umsatz", "Millionen Euro"), "845.000", "Firma: Acme | Umsatz (T€): 845.000", "845", ""},

		// ranges, and measures in two parts
		{en, year, "3 to 4 million", "The park receives 3 to 4 million visitors a year.", "3,000,000", "to 4,000,000"},
		{en, year, "2.5–3 million", "It has 2.5–3 million visitors a year.", "2,500,000", "to 3,000,000"},
		{en, year, "between 2 and 3 million", "Between 2 and 3 million people come each year.", "2,000,000", "to 3,000,000"},
		{en, number("Cost", "billion US dollars"), "$1.5 to $2 billion", "It cost $1.5 to $2 billion.", "1.5", "to 2"},
		{de, year, "3 bis 4 Millionen", "Jährlich kommen 3 bis 4 Millionen Besucher.", "3,000,000", "to 4,000,000"},
		{in, number("Gross", "crore rupees"), "₹1,968–2,054 crore", "Rank: 1 | Title: The Lamp | Worldwide gross: ₹1,968–2,054 crore | Language: Hindi", "1,968", "to 2,054"},
		{en, minutes, "2h 15m", "Runtime: 2h 15m", "135", ""},
		{fr, minutes, "1h52", "Durée : 1h52", "112", ""},
		{en, number("Duration", "hours"), "8 days, 3 hours, 18 minutes, 35 seconds", "Mission duration: 8 days, 3 hours, 18 minutes, 35 seconds", "195.31", ""},
		{en, cm, "6 ft 8 in (203 cm)", "Listed height: 6 ft 8 in (203 cm)", "203", ""},
		{en, m, "6 ft 8 in", "Height: 6 ft 8 in", "2.03", ""},
		{en, kg, "3 lb 5 oz", "Weight: 3 lb 5 oz", "1.5", ""},

		// thousands and decimals, by language
		{de, area, "11.487 km²", "Einzugsgebiet: 11.487 km²", "11,487", ""},
		{de, m, "395,23 m", "Höhe über Meeresspiegel: 395,23 m", "395.23", ""},
		{de, hectares, "24.850", "Name: Nationalpark Elchgrund | Land: BY BY | Gründung: 07.10.1970 | Größe [ha]: 24.850 | Bemerkung: vor 1997: 13.042 ha", "24,850", ""},
		{de, year, "1,33 Millionen", "Es kommen 1,33 Millionen Besucher im Jahr.", "1,330,000", ""},
		{de, euros, "1.299 €", "Preis: 1.299 €", "1,299", ""},
		{de, euros, "1.299,00 €", "Preis: 1.299,00 € inkl. MwSt.", "1,299", "inkl. MwSt"},
		{de, kg, "1.250 g", "Gewicht: 1.250 g", "1.25", ""},
		{fr, m, "2 460 m", "Longueur: 2\u202f460 m", "2,460", ""},
		{fr, m, "244,96", "P1: 94,501 m | P2: 244,96 m | P3: 221,05 m", "244.96", ""},
		{fr, euros, "1 299,95 €", "Prix : 1 299,95 €", "1,299.95", ""},
		{fr, year, "4 984 525", "Visiteurs : 4 984 525 par an", "4,984,525", ""},
		{es, area, "189,9 km²", "Superficie | 189,9 km²", "189.9", ""},
		{es, year, "4,2 millones", "Recibe unos 4,2 millones de visitantes al año.", "4,200,000", ""},
		{es, people, "25 mil", "El parque tiene unos 25 mil habitantes.", "25,000", ""},
		{it, area, "2 260 km²", "Bacino idrografico: 2\u202f260 km²", "2,260", ""},
		{it, density, "489,96", "Comune: Cedro | Popolazione: 29\u202f318 | Superficie (km²): 59,26 | Densità (ab/km²): 489,96", "489.96", ""},
		{it, people, "29.318", "Comune: Cedro | Popolazione: 29\u202f318 | Superficie (km²): 59,26", "29,318", ""},
		{pt, area, "8 510 417,771 km2", "Área, Total: 8\u202f510\u202f417,771 km2 (5.º)", "8,510,417.771", ""},
		{pt, number("PIB", "billion US dollars"), "US$ 5,27 trilhões", "Total: US$ 5,27 trilhões * (8.º)", "5,270", ""},
		{pt, number("Preis", "reais"), "R$ 1.234.567,89", "Valor: R$ 1.234.567,89", "1,234,567.89", ""},
		{nl, people, "918.117", "Inwoners (2023-01-01): 918.117 (4.880 inw./km²)", "918,117", "2023-01-01"},
		{nl, density, "4.880", "Inwoners (2023-01-01): 918.117 (4.880 inw./km²)", "4,880", "2023-01-01"},
		{sv, area, "5 450 km²", "Areal: 5\u202f450 km²", "5,450", ""},
		{pl, area, "211,97 km²", "Powierzchnia: 211,97 km²", "211.97", ""},
		{pl, year, "3,8 mln", "Park odwiedza 3,8 mln turystów rocznie.", "3,800,000", ""},
		{cs, year, "1,2 mil.", "Ročně přijede 1,2 mil. návštěvníků.", "1,200,000", ""},
		{ru, area, "31 722 км²", "Площадь: 31 722 км²", "31,722", ""},
		{ja, m, "3776.12 m", "標高: 3776.12 m", "3,776.12", ""},
		{ja, hectares, "20,702 ha", "面積: 20,702 ha （緩衝地域 49,628 ha ）", "20,702", ""},
		{ja, year, "360万", "年間360万人が訪れる。", "3,600,000", ""},
		{ch, number("Preis", "CHF"), "CHF 1'299.00", "Preis: CHF 1'299.00", "1,299", ""},
		{ch, number("Preis", "Franken"), "Fr. 1’299.–", "Aktueller Preis Fr. 1’299.–", "1,299", ""},
		{in, number("Price", "rupees"), "₹1,29,999", "Price: ₹1,29,999", "129,999", ""},
		{in, number("Price", "rupees"), "₹1.3 lakh", "It launched at ₹1.3 lakh in India.", "130,000", ""},
		{in, number("Gross", "crore rupees"), "₹1,852.44 crore", "Rank: 3 | Title: The Lamp: The Return | Worldwide gross: ₹1,852.44 crore", "1,852.44", ""},
		{none, euros, "1.299 €", "Preis: 1.299 €", "", ""}, // nobody can tell
		{none, euros, "1299 €", "Preis: 1.299 €", "1,299", ""},
		{en, euros, "1.299 €", "It sells for 1.299 € in shops", "1.299", ""},
		{za, number("Price", "ZAR"), "ZAR 21 999", "Now ZAR 21 999,00", "21,999", ""},

		// other countries' money
		{en, dollars, "$1,299", "Price: $1,299 CAD", "", ""},
		{en, dollars, "$2,199", "Price: $2,199 (AUD) body only", "", ""},
		{en, dollars, "NT$35,900", "Price: NT$35,900", "", ""},
		{en, dollars, "S$1,299", "Price: S$1,299", "", ""},
		{en, dollars, "NZ$1,299", "Price: NZ$1,299", "", ""},
		{en, dollars, "R$ 7,999", "Price: R$ 7,999", "", ""},
		{en, dollars, "$1,299", "Price: XQ$1,299", "", ""}, // whatever that is
		{au, dollars, "$2,199", "Body only: $2,199", "", ""},
		{au, number("Price", "Australian dollars"), "$2,199", "Body only: $2,199", "2,199", ""},
		{ca, dollars, "US$999", "Launched at US$999 ($1,299 here)", "999", "$1,299 here"},
		{tw, dollars, "$35,900", "售價 $35,900", "", ""},
		{cn, number("Price", "yen"), "¥8,999", "售价：¥8,999", "", ""},
		{sv, number("Price", "Swedish kronor"), "14 990 kr", "Pris: 14 990 kr", "14,990", ""},
		{en, dollars, "$1,299", "Intro price: USD 1,299 JPY 199,000", "1,299", ""},

		// units one language has and the other doesn't, and ones in proportion
		{en, number("Größe", "Quadratkilometer"), "35,835 acres", "Area: 35,835 acres", "145.02", ""},
		{en, number("Gewicht", "Gramm"), "1.2 kg", "Weight: 1.2 kg", "1,200", ""},
		{en, number("Bandwidth", "GB/s"), "3.35 TB/s", "Memory bandwidth: 3.35 TB/s", "3,350", ""},
		{en, density, "19,428", "Location: Harbor City | Density /km2: 19,428 | Density /mi2: 50,320 | Population: 38,857", "19,428", ""},
		{en, density, "50,320", "Location: Harbor City | Density /mi2: 50,320", "19,429", ""},
		{en, density, "232 people per km2", "It has 232 people per km2.", "232", ""},
		{en, number("Fuel economy", "miles per gallon"), "30 mpg", "Fuel economy: 30 mpg", "30", ""},
		{en, number("Speed", "km/h"), "9.68 km/s", "Average orbital speed: 9.68 km/s", "34,848", ""},
		{en, area, "4.27×10^10 km2", "Surface area: 4.27×10^10 km2 83.703 Earths", "42,700,000,000", ""},
		{en, number("Radius", "km"), "60,268", "Equatorial radius: 60\u202f268 ± 4 km 9.449 Earths", "60,268", ""},
		{en, number("Weight", "tons"), "5,000 tonnes", "It weighs 5,000 tonnes.", "", ""}, // there are three kinds of tons
		{en, number("Drag", ""), "0", "Marking: 0", "0", ""},
		{en, number("Price per night", "US dollars per night"), "$35", "Camping: $35 per week", "", ""},
		{en, number("Fee", "US dollars"), "$35", "Entrance: $35 per vehicle", "35", "per vehicle"},

		{en, number("Box office", "US dollars"), "$2.924 billion", "Box office: $2.924 billion", "2,924,000,000", ""},
		{fr, number("Coût", "millions d'euros"), "312,5 millions d'euros", "Il a coûté 312,5 millions d'euros.", "312.5", ""},
		{es, number("Coste", "euros"), "1,5 mil millones de euros", "Costó 1,5 mil millones de euros.", "1,500,000,000", ""},
		{in, number("Cost", "crore rupees"), "₹1.08 lakh crore", "It costs ₹1.08 lakh crore.", "108,000", ""},
		{nl, euros, "1.299,-", "Nu voor € 1.299,- in de winkel", "1,299", ""},
		{en, cm, "24.5", "Size: 24.5 × 36 cm", "24.5", ""},
		{en, number("Temperature", "°C"), "-15.4", "Month: Lowest (°C) | Jan: −15.4 | Feb: −15", "-15.4", ""},
		{nl, number("Temperature", "°C"), "−15,4", "Maand: Laagste minimum (°C) | jan: −15,4 | feb: −15", "-15.4", ""},
		{en, number("Temperature", "°C"), "59 °F", "Average high: 59 °F", "15", ""},
		{en, year, "over 3 million", "Over 3 million people come each year.", "3,000,000", "more than that"},
		{en, number("Share", "%"), "<0.05%", "Salinity: <0.05% (fresh water)", "0.05", "less than that, fresh water"},
		{en, people, "4.2", "It had 4.2 m visitors", "", ""},
		{en, people, "4.2 million", "It had 4.2m visitors", "4,200,000", ""},
		{en, number("Capacity", "GB"), "128 GB", "Harbor 12 128 GB, Harbor 12 256 GB", "128", ""},

		{de, number("Entnahme", "m³"), "135 Millionen Kubikmetern", "Die Entnahme liegt bei 135 Millionen Kubikmetern pro Jahr.", "135,000,000", "pro Jahr"},
		{de, number("Umsatz", "Milliarden US-Dollar"), "100,0 Milliarden US-Dollar", "Er lag bei 100,0 Milliarden US-Dollar im Jahr 2010.", "100", ""},
		{de, number("Niederschlag", "km³"), "0,45 km³", "Der Niederschlag beträgt 0,45 km³/a.", "0.45", "/a"},
		{pt, density, "23,86", "Tem uma densidade de 23,86 habitantes por quilômetro quadrado.", "23.86", ""},
		{ja, number("Distance", "km"), "2 km", "山頂は火口の北側2 kmのところにある。", "2", ""},
		{ja, number("Price", "yen"), "1,299円", "価格は1,299円です。", "1,299", ""},
		{tw, number("Price", "Taiwan dollars"), "35,900元", "售價35,900元", "35,900", ""},
		{ja, people, "919m", "花塚山（標高919m）", "", ""},
		{en, number("Gravity", "m/s²"), "8.96 m/s2", "It is 8.96 m/s2 (29.4 ft/s2) at the equator.", "8.96", ""},
		{en, number("Power", "W"), "15 W", "Wireless charging (15 W/12 W (Mini))", "15", ""},
		{en, number("Version", ""), "10", "Harbor 10 Pro was the last one", "10", ""},
		{en, area, "593.26 km²", "Its area is 593.26 km² (229 sq mi).", "593.26", ""},
		{en, area, "10,000 m²", "Area: 10,000 m²", "0.01", ""},
		{en, area, "593 km", "Length: 593 km", "", ""},
		{en, number("Volume", "km³"), "12 km³", "Volume: 12 km³", "12", ""},
		{en, year, "900,000 to 1.2 million", "It has 900,000 to 1.2 million visitors.", "900,000", "to 1,200,000"},
		{en, kg, "50 to 80 lb", "Weight: 50 to 80 lb (23 to 36 kg)", "23", "to 36"},
		{en, kg, "50 to 80 lb", "Weight: 50 to 80 lb", "22.7", "to 36.3"},
		{en, cm, "10 m", "It is 10 m long, 3 m wide.", "1,000", ""}, // two things said one after the other
		{en, tokens, "$3.00", "Input price: $3.00 per 1M tokens", "3", ""},
		{en, tokens, "$0.003", "Input price: $0.003 per 1K tokens", "3", ""},
		{en, tokens, "3.00", "Model: Harbor | Input price ($/million tokens): 3.00", "3", ""},
		{en, tokens, "$3.00", "Model: Harbor | Price (USD per million tokens): $3.00", "3", ""},
		{en, tokens, "$3.00", "Model: Harbor | Price per million tokens: $3.00", "3", ""},
		{en, tokens, "€3.00", "Input price: €3.00 per 1M tokens", "", ""},
		{en, tokens, "$20", "Harbor Plus: $20 per month", "", ""},
		{en, dollars, "$3.00", "Input price: $3.00 per 1M tokens", "3", "per 1M tokens"},
		{en, dollars, "$3.00", "Model: Harbor | Price per million tokens: $3.00", "3", ""},
		{en, number("Height", "m"), "594", "Lake: Cedar | Height (m): 594", "594", ""},
		{en, density, "283.9/sq mi", "Density: 283.9/sq mi", "109.6", ""},
		{en, density, "593 km2", "Area: 593 km2", "", ""},
		{en, number("Speed", "miles per hour"), "100 km/h", "Top speed: 100 km/h", "62.1", ""},
		{en, number("Deaths", "deaths per 100,000 people"), "12.3", "It had 12.3 deaths per 100,000 people in 2020.", "12.3", "in 2020"},
		{en, dollars, "$1,299", "MSRP$1,299", "1,299", ""},
		{en, dollars, "$1,299", "Price: $1,299 CAD 1,749", "1,299", ""}, // the code is the next one's

		{en, tokens, "$3.00", "Harbor Large: $3.00/1M tokens in, $15.00/1M tokens out", "3", ""},
		{en, tokens, "$0.25", "Harbor Small: $0.25 / 1M input tokens", "0.25", ""},
		{en, tokens, "$3", "Model: Harbor | Input ($/MTok): $3 | Output ($/MTok): $15", "3", ""},
		{en, tokens, "$3.00", "Prices per 1M tokens | Model: Harbor | Input: $3.00", "3", ""},
		{de, number("Umsatz", "Milliarden Euro"), "1.33 billion euros", "Der Umsatz lag bei 1,33 Milliarden Euro.", "1.33", ""}, // answered in English
		{en, number("Version", ""), "8.4", "It needs PHP 8.4 or later", "8.4", ""},
		{en, number("Profit", "million US dollars"), "-1,234", "Company: Acme | Net income (US$, millions): (1,234)", "-1,234", ""},
		{en, number("Profit", "million US dollars"), "(1,234)", "Company: Acme | Net income (US$, millions): (1,234)", "-1,234", ""},
		{en, number("Profit", "million US dollars"), "1,234", "Company: Acme | Net income (US$, millions): (1,234)", "", ""},
		{en, number("Revenue", "US$bn"), "$5.3 billion", "Revenue: $5.3 billion (2024)", "5.3", "in 2024"},
		{en, number("Income", "million euros"), "845", "Company: Acme | Sales (€ '000): 845,000", "", ""},
		{en, number("Income", "million euros"), "845,000", "Company: Acme | Sales (€ '000): 845,000", "845", ""},

		{en, number("Weight", "grams"), "385 g", "Weight: body 385 g with 14–45mm lens 638 g", "385", ""},
		{en, dollars, "$649.99", "It has a retail price of $649.99 body-only, £599.99 / $699.99 for the kit.", "649.99", "body-only"},

		{en, number("Employees", "people"), "76,000", "Number of employees: +76,000+ (2026)", "76,000", "in 2026"},

		// what is no figure, or not that one
		{en, minutes, "9:58", "Length: 9:58", "", ""},
		{en, number("Shutter", "s"), "1", "Shutter: 1/4000 s", "", ""},
		{en, people, "12", "Weight: 12: 162 g", "12", ""},
		{en, m, "3.15.3", "Version 3.15.3 m", "", ""},
		{de, people, "7", "Gründung: 07.10.1970", "", ""},
		{en, m, "5", "It rose 5 smoots", "", ""},
	} {
		h, why := x.c.check(x.value, x.words, x.form)
		if h.cell.Value != x.want || x.want != "" && h.cell.More != x.more || x.want == "" && why == "" {
			t.Errorf("%d. %s (%s), %q in %q: %q (%q) and not %q (%q). %s", i, x.c.Name, x.c.Unit, x.value, x.words, h.cell.Value, h.cell.More, x.want, x.more, why)
		}
	}
}

// A page's form comes from its figures, else from its language, whatever its tag says.
func TestTheFormOfAPage(t *testing.T) {
	german := strings.Repeat("Der Park wurde für die Pflanzen und Tiere in der Region gegründet und ist mit dem Zug zu erreichen. ", 6)
	english := strings.Repeat("The park was made for the plants and animals of the region, and it is easy to reach by train from here. ", 6)
	for i, x := range []struct {
		tag, url string
		lines    []string
		want     tableForm
	}{
		{"de", "https://de.example.org/a", []string{german, "Fläche: 24.850 ha", "Besucher: 1.330.000", "Preis: 1.299,00 €"}, tableForm{"de", "", ',', true}},
		{"en", "https://www.example.de/a", []string{german, "Fläche: 24.850 ha"}, tableForm{"de", "de", ',', false}}, // its maker never looked at the tag
		{"en-AU", "https://example.com/a", []string{english, "Price: $1,299.00"}, tableForm{"en", "au", '.', true}},
		{"en", "https://shop.example.com.au/a", []string{english, "Price: $1,299"}, tableForm{"en", "au", '.', false}},
		{"en", "https://example.co/a", []string{english, "9.5 and 12.25 and 3.75 km"}, tableForm{"en", "", '.', true}},
		{"es-MX", "https://example.com/a", []string{"Precio: $1,299"}, tableForm{"es", "mx", '.', false}},
		{"es", "https://example.com/a", []string{"Superficie: 189,9 km²", "Visitantes: 4,330,994"}, tableForm{"es", "", ',', false}}, // it writes both
		{"de-CH", "https://example.ch/a", []string{"Preis: Fr. 1'299.00"}, tableForm{"de", "ch", '.', true}},
		{"sv", "https://sv.example.org/a", []string{"58.9°N 13.4°Ö / 58.9; 13.4 (Sjön)", "Version 8.1, 10.2, 11.5"}, tableForm{"sv", "", ',', false}}, // places and versions say nothing
		{"", "https://example.com/a", []string{"$1,299.00 or 1,499.00"}, tableForm{"", "", '.', true}},
		{"", "https://example.com/a", []string{"Nothing here"}, tableForm{}},
	} {
		if got := formOfPage(x.tag, x.url, x.lines); got != x.want {
			t.Errorf("%d. %s %s: %+v and not %+v", i, x.tag, x.url, got, x.want)
		}
	}
}

// What stands over a whole table goes with each of its rows, and a little gap in a figure is no end of it.
func TestWhatARowTakesAlong(t *testing.T) {
	page := `<html lang="en"><body><h1>Lands of the harbor</h1><table class="wikitable"><caption>Income forecast (million US$) by country</caption><tr><th>Country</th><th>Bank (2026)</th></tr>` +
		`<tr><td>Harland</td><td>5,471,299</td></tr><tr><td>Cedarland</td><td>4,341,986</td></tr><tr><td>Elkland</td><td>4,268,446</td></tr><tr><td>Oakland</td><td>861,156</td></tr></table>` +
		`<p>Its radius is <span>60<span style="margin-left:.25em;">268</span> km</span>, and it has 146&#8239;597,5 of them.</p></body></html>`
	p, err := readTablePage(tableAnswer{url: "https://en.example.org/wiki/Lands", kind: "text/html", body: []byte(page)})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(p.lines, "\n")
	for _, want := range []string{"\nIncome forecast (million US$) by country | Country: Harland | Bank (2026): 5,471,299\n", "\nIts radius is 60\u202f268 km, and it has 146\u202f597,5 of them."} {
		if !strings.Contains(text, want) {
			t.Errorf("%q isn't in %q", want, text)
		}
	}
	income, all := aColumn(tableNumber, "Income", "billion US dollars", "income"), []*tableThing{{name: "Harland"}, {name: "Cedarland"}}
	for i, want := range []string{"5,471", "4,342"} {
		for n, l := range p.lines {
			if !strings.Contains(l, "Country: "+all[i].name) {
				continue
			}
			cell, why, _ := income.hold(tableSaid{strings.TrimSpace(l[strings.LastIndex(l, ":")+1:]), []int{n + 1}}, []tableLine{{l, p.url}}, all[i], all, map[string]tableForm{p.url: p.form})
			if n >= len(p.lines) || cell.Value != want {
				t.Errorf("%q: %+v, %s", l, cell, why)
			}
		}
		r := &tableRun{p: &tablePlan{rank: 0, Columns: []*tableColumn{income}}} // and a list's own order knows it too
		all[i].facts = []tableLine{{p.lists[0].rows[i].line, p.url}}
		r.forms.Store(p.url, p.form)
		if x, ok := r.ahead(all[i]); !ok || plainFigure(x) != want {
			t.Errorf("%s stands with %v in its list, %v", all[i].name, x, ok)
		}
	}
	long := "Income forecast (million US$) by country | Country: Harland" + strings.Repeat(" | Other: 12", 30) + " | Bank (2026): 5,471,299 | Rank: 3"
	if got := rowPart(long, strings.Index(long, "5,471")); got != "Income forecast (million US$) by country | Country: Harland | … | Bank (2026): 5,471,299 | …" {
		t.Errorf("a long row is shown as %q", got)
	}
}

// A year before Christ comes before all others, wherever a table goes by years.
func TestATableWithYearsBeforeChrist(t *testing.T) {
	built := aColumn(tableYear, "Built", "", "built")
	p := &tablePlan{message: "temples built before 1900", One: "temple", Row: "Each row is one temple.", Order: "Built", Limits: []*tableLimit{{Column: "Built", Most: "1900", Asked: "before 1900"}}, Columns: []*tableColumn{built}}
	p.tidy()
	r := &tableRun{p: p}
	var in []*tableThing
	for name, words := range map[string]string{"Harbor Temple": "Built: 1995", "Elk Temple": "Built: 312 AD", "Cedar Temple": "Built: c. 1970–1936 BCE", "Oak Temple": "Built: 2000 BC"} {
		h, why := p.Columns[0].check(strings.TrimPrefix(words, "Built: "), words)
		if why != "" {
			t.Fatal(why)
		}
		in = append(in, aRow(name, h.cell))
		if n, ok := (&tableRun{p: &tablePlan{Columns: p.Columns}}).ahead(&tableThing{facts: []tableLine{{words, "a"}}}); !ok || n != h.cell.Num {
			t.Errorf("%s comes %v in its list, not %v", name, n, h.cell.Num)
		}
	}
	in = r.sorted(in)
	var got []string
	for _, x := range in {
		got = append(got, x.name+" "+x.cells[0].Value+map[bool]string{true: ", too late"}[r.beyond(x) != ""])
	}
	if want := "Oak Temple 2000 BC; Cedar Temple 1970 BC; Elk Temple 312; Harbor Temple 1995, too late"; strings.Join(got, "; ") != want {
		t.Errorf("%q", got)
	}
	if facts := r.tableFacts(in); !strings.Contains(facts[1], "the earliest is 2000 BC (Oak Temple), the latest is 1995 (Harbor Temple)") {
		t.Errorf("%q", facts)
	}
	if page, err := r.page(in, nil, nil, true); err != nil || !strings.Contains(page, `"n":-2000`) {
		t.Errorf("the page can't sort by it: %v", err)
	}
}
