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

// heldFigure is an answer, the words it's said to stand in, and what the cell holds then, "" for an empty one.
type heldFigure struct {
	form               tableForm
	c                  *tableColumn
	value, words, want string
}

func holdFigures(t *testing.T, all []heldFigure) {
	t.Helper()
	for i, x := range all {
		h, why := x.c.check(x.value, x.words, x.form)
		if why != "" {
			h.cell.Value = ""
		}
		if h.cell.Value != x.want {
			t.Errorf("%d. %s (%s), %q in %q: %q and not %q. %s", i+1, x.c.Name, x.c.Unit, x.value, x.words, h.cell.Value, x.want, why)
		}
	}
}

var germanForm = tableForm{lang: "de", mark: ',', sure: true}

func figureColumn(name, unit string, look ...string) *tableColumn {
	return aColumn(tableNumber, name, unit, look...)
}

// The cell holds the figure the reader gave. Another one of the line takes its place only where it says the same, as far as
// both are rounded: in the column's millions, or in its unit.
func TestAnotherFigureOfTheLine(t *testing.T) {
	en, billion, visitors := pointForm, figureColumn("Parameters", "billion", "parameters"), figureColumn("Visitors", "million visitors a year", "visitors")
	revenue, ounces, miles := figureColumn("Revenue", "billion US dollars", "revenue"), figureColumn("Weight", "ounces", "weight"), figureColumn("Area", "square miles", "area")
	holdFigures(t, []heldFigure{
		{en, billion, "1.6T", "Harbor V4 has 1.6T parameters (49B activated), and Harbor V4 Flash has 284B parameters (13B activated)", "1,600"},
		{en, billion, "2.8T total", "Parameters: 2.8T total / 104B active", "2,800"},
		{en, billion, "31,577,937,344", "Total parameters: 31,577,937,344, 3B of them active", "31.58"},
		{en, figureColumn("Context", "thousands of tokens", "context"), "1M tokens", "Context: 1M tokens, 128K of them for output", "1,000"},
		{en, visitors, "2,498,075", "It had 2,498,075 visitors in 2024, and 4.5 million in 2019.", "2.498"},
		{en, visitors, "652,503", "The city has 652,503 people, and 1 million live around it.", "0.6525"},
		{en, revenue, "$383,285 million", "Revenue rose to $391.0 billion in 2024 from $383,285 million in 2023.", "383.3"},
		{en, revenue, "$980 million", "It made $980 million in 2024 and $1.0 billion in 2023.", "0.98"},
		{en, ounces, "450 g", "Weight: 440 g (15.5 oz) body only, 450 g (15.9 oz) with battery", "15.9"},
		{en, ounces, "440 g", "Weight: 440 g, 450 g (15.9 oz) with battery", "15.5"},
		{en, miles, "437,367 km2", "Country: Harland | Total: 438,317 km2 (169,235 sq mi) | Land: 437,367 km2 (168,868 sq mi)", "168,868"},
		// that one is still taken where it's the same
		{en, billion, "56,823,261,843", "Parameters counted in its files: 56,823,261,843 (56.8 billion)", "56.8"},
		{en, billion, "35", "Harbor has 35 layers and 35B parameters.", "35"},
		{en, billion, "5", "It has a 5-layer drafter with 0.85B parameters.", ""}, // no five billionths
		{en, miles, "380 km2", "Its area is 380 km2 (150 sq mi).", "150"},
		{en, figureColumn("Distance", "km"), "100 miles", "It lies 100 miles (160 km) from here.", "160"},
		{en, figureColumn("Height", "m"), "2,227", "Name: Harbor Tower | Height m: 678.9 | Height ft: 2,227", "678.9"},
	})
}

// "Total in km2 (mi2)" over "17,098,246 (6,601,667)": the unit in the brackets is that of the figure in brackets.
func TestTwoUnitsInOneHeading(t *testing.T) {
	en, area, areaMiles := pointForm, figureColumn("Area", "km²", "total area"), figureColumn("Area", "square miles", "total area")
	row, month := "1 | Country: Harland | Total in km2 (mi2): 17,098,246 (6,601,667) | Land in km2 (mi2): 16,376,870 (6,323,142)", "Month: Lowest °C (°F) | Jan: −15.4 (4.3) | Feb: −15 (5)"
	holdFigures(t, []heldFigure{
		{en, area, "17,098,246", row, "17,098,246"},
		{en, area, "17,098,246 km2", row, "17,098,246"},
		{en, area, "17,098,246 (6,601,667)", row, "17,098,246"},
		{en, areaMiles, "6,601,667", row, "6,601,667"},
		{en, areaMiles, "17,098,246", row, "6,601,667"},
		{en, figureColumn("Height", "m"), "828", "Name: Harbor Tower | Height m (ft): 828 (2,717) | Year: 2010", "828"},
		{en, figureColumn("Height", "feet"), "2,717", "Name: Harbor Tower | Height ft (m): 2,717 (828) | Year: 2010", "2,717"},
		{en, figureColumn("Low", "°C"), "−15.4", month, "-15.4"}, // it may stand in the row's own name
		{en, figureColumn("Low", "°F"), "4.3", month, "4.3"},
		{en, figureColumn("Density", "people per km²"), "19,428", "City: Cedar | Density per km2 (per sq mi): 19,428 (50,320)", "19,428"},
		{en, figureColumn("Speed", "km/h"), "130", "Name: Harbor | Top speed km/h (mph): 130 (81)", "130"},
		{en, area, "17,098", "Lakes by area in km2 (sq mi) | Lake: Cedar | Area: 17,098 (6,601)", "17,098"},
		{en, areaMiles, "6,601", "Lakes by area in km2 (sq mi) | Lake: Cedar | Area: 17,098 (6,601)", "6,601"},
		{en, figureColumn("Result", "m"), "8.95", "Name: Alex | Result/m: 8.95", "8.95"},
		{en, area, "593", "Park: Cedar | Area km2 (2020): 593", "593"},
	})
}

// "(In millions, except per share amounts)" stands over the figures of nearly every American company: in a caption, in a
// title, in the corner of the headings or in the line above the table.
func TestInMillionsOverAWholeTable(t *testing.T) {
	en, income, billions, share := pointForm, figureColumn("Net income", "US dollars", "net income"), figureColumn("Net income", "billion US dollars", "net income"), figureColumn("Earnings per share", "US dollars", "earnings per share", "diluted")
	corner, sold := "($ in millions, except earnings per share) | ", "Sales of cameras (in thousands) | Model: Harbor X1 | Price: $1,299 | Units: 45"
	holdFigures(t, []heldFigure{
		{en, income, "$101,832", "INCOME STATEMENTS (In millions, except per share amounts) (Unaudited) | Net income | June 30, 2025: $101,832 | June 30, 2024: $88,136", "101,832,000,000"},
		{en, billions, "$101,832 million", "INCOME STATEMENTS (In millions) (Unaudited) | Net income | June 30, 2025: $101,832 | June 30, 2024: $88,136", "101.8"},
		{en, billions, "$31,910", corner + "Net income | $31,910 | $26,422 | $19,309 | 21% | 65%", "31.91"},
		{en, share, "$1.30", corner + "Diluted earnings per share | $1.30 | $1.08 | $0.78 | 20% | 67%", "1.3"}, // no million dollars a share
		{en, share, "$13.64", "INCOME STATEMENTS (In millions, except per share amounts) (Unaudited) | Diluted | June 30, 2025: $13.64 | June 30, 2024: $11.80", "13.64"},
		{en, share, "$6.11", "(In billions, except per share data) | Diluted | 2025: $6.11 | 2024: $6.16", ""}, // nobody can tell
		{en, figureColumn("Net sales", "US dollars", "net sales"), "$391.0", "(In billions, except per share data) | Net sales | 2025: $391.0 | 2024: $383.3", "391,000,000,000"},
		{en, figureColumn("GDP", "billion US dollars", "gdp"), "$5,471,299", "GDP (million US$) by country | Country: Harland | 2026: $5,471,299", "5,471"},
		{en, income, "(1,234)", "($ in millions) | Net income | (1,234 | ) | (1,100 | )", "-1,234,000,000"},
		{en, income, "1,234", "($ in millions) | Net income | (1,234 | ) | (1,100 | )", ""},
		{en, figureColumn("Revenue", "US dollars", "revenue"), "$5,200", "(in millions of Canadian dollars) | Revenue | 2025: $5,200 | 2024: $4,900", ""},
		{tableForm{lang: "fr", mark: ',', sure: true}, figureColumn("Ventes", "millions d'euros", "ventes"), "312,5", "Société: Acme | Ventes (en millions d'euros): 312,5", "312.5"},
		{en, figureColumn("Revenue", "US dollars", "revenue"), "391,035", "(in millions) | Year: 2025 | Revenue (US$): 391,035 | Net income (US$): 112,010", "391,035,000,000"},
		// what the caption says may be meant for another column than this one
		{en, figureColumn("Employees", "employees", "employees"), "161,000", "Largest companies by revenue (in billions) | Name: Acme | Revenue: 391 | Employees: 161,000", ""},
		{en, figureColumn("Price", "US dollars", "price"), "$1,299", sold, ""},
		{en, figureColumn("Units sold", "", "units", "sales"), "45", sold, "45,000"},
		{en, figureColumn("Inhabitants", "people", "inhabitants"), "652", "Towns (in thousands) | Town: Cedar | Inhabitants: 652", ""},
		{en, figureColumn("Inhabitants", "people", "inhabitants"), "652 thousand", "Towns (in thousands) | Town: Cedar | Inhabitants: 652", "652,000"},
		{en, figureColumn("Population", "people", "population"), "652", "Population (in thousands) | Town: Cedar | 2020: 652 | 2010: 640", "652,000"},
		{en, figureColumn("Length", "m", "length"), "1,250", "Golden Mile | 1,250 | 12", ""},
	})
	row := func(cells ...string) string {
		return "<tr><td>" + strings.Join(cells, "</td><td>") + "</td></tr>"
	}
	head := "<tr><th></th><th>2025</th><th>2024</th></tr>"
	body := row("Net sales", "$416,161", "$391,035") + row("Net income", "$112,010", "$93,736") + row("Basic", "$7.49", "$6.11") + row("Diluted", "$7.46", "$6.08")
	for name, table := range map[string]string{
		"a caption":          "<table><caption>INCOME STATEMENTS (In millions, except per share amounts) (Unaudited)</caption>" + head + body,
		"a line above it":    "<p>(In millions, except per share amounts)</p><table>" + head + body,
		"titles over it":     `<table><tr><td colspan="3">ACME</td></tr><tr><td colspan="3">STATEMENTS OF INCOME</td></tr><tr><td colspan="3">(In millions, except per share data)</td></tr>` + row("", "2025", "2024") + body,
		"its corner":         "<table>" + row("($ in millions, except per share amounts)", "FY 2025", "FY 2024") + body,
		"a corner as such":   "<table><tr><th>($ in millions, except per share amounts)</th><th>2025</th><th>2024</th></tr>" + body,
		"a row under those":  "<table>" + head + `<tr><td></td><td colspan="2">(in millions)</td></tr>` + body,
		"a long caption":     "<table><caption>Acme CONDENSED CONSOLIDATED STATEMENTS OF OPERATIONS AND COMPREHENSIVE INCOME FOR THE YEARS SHOWN (Unaudited) (In millions, except number of shares, which are reflected in thousands, and per-share amounts)</caption>" + head + body,
		"a title with words": `<table><tr><th colspan="3">Acme Annual Income (Millions of US $)</th></tr>` + head + body,
	} {
		p, err := readTablePage(tableAnswer{url: "https://acme.example/income", kind: "text/html", body: []byte(`<html lang="en"><body><h1>Acme</h1><p>` + strings.Repeat("Acme makes boats, in good years and in bad ones. ", 8) + "</p>" + table + "</table></body></html>")})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range p.lines {
			if strings.Contains(l, "$112,010") {
				holdFigures(t, []heldFigure{{p.form, income, "$112,010", l, "112,010,000,000"}})
			} else if strings.Contains(l, "$7.46") { // two of them don't say that a share is something else, and then nobody can tell
				holdFigures(t, []heldFigure{{p.form, share, "$7.46", l, map[bool]string{true: "7.46"}[name != "a title with words" && name != "a row under those"]}})
			}
		}
		if !strings.Contains(strings.ToLower(strings.Join(p.lines, "\n")), "millions") {
			t.Errorf("with %s nobody is told that they're millions: %q", name, p.lines)
		}
	}
	// and what says it only of a part of them
	for table, want := range map[string]string{
		"<p>This park attracts millions.</p><table><tr><th>Year</th><th>Rangers</th></tr>" + row("2025", "45") + row("2024", "44") + row("2023", "40") + row("2022", "38"):                                                              "Year: 2025 | Rangers: 45",
		"<table>" + head + `<tr><td colspan="3">Sales (in millions)</td></tr>` + row("North", "$391", "$383") + `<tr><td colspan="3">Employees</td></tr>` + row("North", "1,200", "1,100"):                                              "Employees | North | 2025: 1,200 | 2024: 1,100",
		"<table><tr><th>Population (in thousands)</th><th>Town</th><th>Schools</th></tr>" + row("652", "Cedar", "12") + row("512", "Elk", "9") + row("333", "Oak", "7") + row("111", "Moss", "3"):                                       "Population (in thousands): 652 | Town: Cedar | Schools: 12",
		"<p>(in millions)</p><table>" + head + row("Net sales", "$416,161", "$391,035") + row("Net income", "$112,010", "$93,736") + "</table><table><tr><th>Model</th><th>Price</th></tr>" + row("X1", "$1,299") + row("X2", "$1,499"): "Model: X1 | Price: $1,299",
	} {
		lines, _ := linesAndLists(table+"</table>", "https://acme.example/")
		if !strings.Contains("\n"+strings.Join(lines, "\n")+"\n", "\n"+want+"\n") {
			t.Errorf("%q isn't in %q", want, lines)
		}
	}
}

// A loss is no profit, and it freezes at −5 degrees, whichever sign a page writes and wherever its money stands.
func TestAMinusBeforeAFigure(t *testing.T) {
	en, fr := pointForm, tableForm{lang: "fr", mark: ',', sure: true}
	profit, heat, growth, height := figureColumn("Net income", "billion US dollars", "profit"), figureColumn("Temperature", "°C"), figureColumn("Growth", "%"), figureColumn("Height", "m")
	loss := "Net income: US$−8.162 billion (2025)"
	holdFigures(t, []heldFigure{
		{en, profit, "US$−8.162 billion", loss, "-8.162"},
		{en, profit, "−8.162 billion USD", loss, "-8.162"},
		{en, profit, "-US$8.162 billion", loss, "-8.162"},
		{en, profit, "8.162 billion", loss, ""},
		{en, profit, "–$8.162 billion", "Net income: –$8.162 billion (2025)", "-8.162"},
		{en, profit, "$-8.162 billion", "Net income: $-8.162 billion (2025)", "-8.162"},
		{en, profit, "− 0.3", "Year: 2023 | Net profit (US$ bn): − 0.3", "-0.3"},
		{germanForm, heat, "–5 °C", "Mittlere Temperatur im Januar: –5 °C", "-5"},
		{fr, heat, "– 5 °C", "Température moyenne : –\u00a05 °C", "-5"},
		{fr, heat, "5 °C", "Température moyenne : –\u00a05 °C", ""},
		{en, growth, "–1.2", "Company: Acme | Growth (%): –1.2", "-1.2"},
		{en, growth, "(1.2)", "Company: Acme | Growth (%): (1.2)", "-1.2"},
		{en, height, "-423 m", "Elevation: -423 m (-1,388 ft)", "-423"},
		// and what is no minus
		{germanForm, figureColumn("Umsatz", "Milliarden US-Dollar"), "US-$ 5,2 Mrd.", "Umsatz: US-$ 5,2 Mrd. (2025)", "5.2"},
		{en, height, "300 m", "It stands 200–300 m high.", "300"},
		{en, height, "300 m", "It stands 200−300 m high.", "300"},
		{en, height, "670 m", "It stands 658 –670 m high.", "670"},
		{en, height, "828 m", "Harbor Tower – 828 m", "828"},
		{en, height, "5 mm", "Accuracy: +/-5 mm", "0.005"},
		{en, profit, "$6 billion", "It made $5-$6 billion.", "6"},
		{en, figureColumn("Rooms", ""), "5", "– 5 rooms and 3 baths", "5"},
	})
}

// Thousands and millions as other languages say them: without them the bare digits stand there, and nobody notices.
func TestThousandsInOtherLanguages(t *testing.T) {
	visitors, people, cost := figureColumn("Visitors", "visitors a year"), figureColumn("People", ""), figureColumn("Cost", "US dollars")
	of := func(lang string) tableForm { return tableForm{lang: lang, mark: ','} }
	east := tableForm{lang: "zh", mark: '.'}
	holdFigures(t, []heldFigure{
		{of("pl"), visitors, "700 tysięcy", "W 2013 roku przyciągnęło 700 tysięcy odwiedzających.", "700,000"},
		{of("pl"), visitors, "700", "W 2013 roku przyciągnęło 700 tysięcy odwiedzających.", ""},
		{of("pl"), visitors, "2,5 miliona", "Muzeum odwiedza rocznie 2,5 miliona osób.", "2,500,000"},
		{of("nb"), visitors, "1,2 mill.", "Museet har 1,2 mill. besøkende i året.", "1,200,000"},
		{of("da"), visitors, "250 tusind", "Museet har 250 tusind besøgende om året.", "250,000"},
		{of("cs"), visitors, "120 tisíc", "Ročně přijede 120 tisíc návštěvníků.", "120,000"},
		{of("ru"), visitors, "5 миллионов", "Ежегодно его посещают 5 миллионов человек.", "5,000,000"},
		{of("hu"), visitors, "1,5 millió", "Évente 1,5 millió látogató jön.", "1,500,000"},
		{of("ro"), visitors, "120 de mii", "Are 120 de mii de vizitatori pe an.", "120,000"},
		{of("tr"), visitors, "120 bin", "Yılda 120 bin ziyaretçi gelir.", "120,000"},
		{of("el"), visitors, "1,2 εκατ.", "Έχει 1,2 εκατ. επισκέπτες.", "1,200,000"},
		{east, people, "1400多万人", "全市人口1400多万人。", "14,000,000"},
		{east, people, "1400", "全市人口1400多万人。", ""},
		{east, people, "3千人", "職員は約3千人である。", "3,000"},
		{east, people, "2兆", "予算は2兆である。", ""},
		{pointForm, cost, "$1.5-million", "The hall cost $1.5-million to build.", "1,500,000"},
		{pointForm, visitors, "between about 2 and 3 million", "Between about 2 and 3 million people come each year.", "2,000,000"},
		{pointForm, visitors, "2 to almost 3 million", "Each year 2 to almost 3 million people come.", "2,000,000"},
		// words that say nothing of the kind in English
		{pointForm, people, "3 mill buildings", "It has 3 mill buildings and a bridge.", "3"},
		{pointForm, people, "4", "It has 4 bin lorries.", "4"},
		{pointForm, people, "10", "It filed its Form 10-K with 10 parts.", "10"},
	})
}

// Much of America writes no zero before a point.
func TestAPointWithoutAZero(t *testing.T) {
	en, average, made := pointForm, figureColumn("Batting average", ""), figureColumn("Field goals", "%")
	holdFigures(t, []heldFigure{
		{en, average, ".371", "Rank: 1 | Player: Alex* | BA: .371", "0.371"},
		{en, average, "0.371", "Rank: 1 | Player: Alex* | BA: .371", "0.371"},
		{en, average, "371", "Rank: 1 | Player: Alex* | BA: .371", ""},
		{en, figureColumn("Blocks per game", "blocks per game", "BPG"), ".7", "Year: Career | GP: 1,622 | BPG: .7 | PPG: 26.8", "0.7"},
		{en, figureColumn("Thickness", "mm"), ".28 in", "Thickness: .28 in", "7.11"},
		{en, figureColumn("Price", "US dollars"), "$.99", "It sells for $.99 each.", "0.99"},
		{en, made, ".417", "Year: 2003 | FG%: .417 | 3P%: 1.000", ""}, // that's 41.7 percent
		{en, made, "1.000", "Year: 2003 | FG%: .417 | 3P%: 1.000", ""},
		{en, figureColumn("Fee", "%"), ".75", "Fund: Harbor | Fee (%): .75", "0.75"},
		{en, figureColumn("Buoys", ""), "5", "It is No.5 of them.", "5"},
	})
}

// A measure in two parts with the points, hyphens and halves people write.
func TestMeasuresInTwoParts(t *testing.T) {
	en, fr := pointForm, tableForm{lang: "fr", mark: ',', sure: true}
	cm, minutes, inches, m := figureColumn("Height", "cm"), figureColumn("Running time", "minutes"), figureColumn("Width", "inches"), figureColumn("Height", "m")
	holdFigures(t, []heldFigure{
		{germanForm, figureColumn("Laufzeit", "Minuten"), "2 Std. 32 Min.", "21. August 2008 | 2 Std. 32 Min. | Action", "152"},
		{en, minutes, "2 hr. 15 min.", "Running time: 2 hr. 15 min.", "135"},
		{fr, minutes, "1 h 52", "Durée : 1 h 52", "112"},
		{fr, minutes, "1 h 05", "Le film dure 1 h 05 en tout.", "65"},
		{en, cm, "6 ft 2 + 1 ⁄ 2 in (189 cm)", "Height: 6 ft 2 + 1 ⁄ 2 in (189 cm)", "189"}, // as Wikipedia's pages come
		{en, cm, "6 ft. 8 in.", "Height: 6 ft. 8 in.", "203"},
		{en, cm, "6-foot-8", "The 6-foot-8 forward joined the team in 2014.", "203"},
		{en, cm, `6'8"`, `Height: 6'8", weight 250 lbs`, "203"},
		{en, figureColumn("Weight", "kg"), "12 lbs. 8 oz.", "Weight: 12 lbs. 8 oz.", "5.67"},
		{en, inches, "5½ in", "Width: 5½ in", "5.5"},
		{en, inches, "12¾", "Width: 12¾ in (324 mm)", "12.75"},
		{en, inches, "5 3/16 in", "Width: 5 3/16 in", "5.1875"},
		{en, figureColumn("Duration", "hours"), "2½ hours", "The tour takes 2½ hours.", "2.5"},
		{en, figureColumn("Visitors", "million visitors a year"), "1½ million", "It has 1½ million visitors a year.", "1.5"},
		// two things said one after the other
		{en, minutes, "2 hours", "It took 2 hours. 30 minutes later all was over.", "120"},
		{en, minutes, "24 h", "It is open 24 h 365 days.", "1,440"},
		{en, m, "200 m", "The tower is 200 m. 50 cm of snow fell.", "200"},
		{en, m, "3 m", `Name: Harbor 5 | Angle: 51° 50' 35" | Height: 3 m`, "3"},
	})
	for _, a := range figuresOf(`Angle: 51° 50' 35", and "Harbor 5" is one`, m.unit, en) {
		if a.unit.known() {
			t.Errorf("%q is taken for %s", a.text, a.unit.of)
		}
	}
}

// Whose dollars they are may stand before the sign, or in the heading.
func TestWhoseDollarsTheyAre(t *testing.T) {
	en, price, canadian := pointForm, figureColumn("Price", "US dollars", "price"), figureColumn("Price", "Canadian dollars", "price")
	ca := tableForm{lang: "en", region: "ca", mark: '.'}
	holdFigures(t, []heldFigure{
		{en, price, "CAD $1,299", "Price: CAD $1,299", ""},
		{en, price, "$2,199", "Price: AU $2,199 (body only)", ""},
		{en, price, "NT $35,900", "Price: NT $35,900", ""},
		{en, price, "HK $9,999", "Price: HK $9,999", ""},
		{en, price, "MXN $24,999", "Precio: MXN $24,999", ""},
		{en, price, "$1,299", "Name: Harbor X1 | Price (CAD): $1,299", ""},
		{en, price, "$2,199", "Name: Harbor X1 | Price (AU$): $2,199", ""},
		{en, canadian, "CAD $1,299", "Price: CAD $1,299", "1,299"},
		{en, canadian, "$1,299", "Name: Harbor X1 | Price (CAD): $1,299", "1,299"},
		{ca, price, "$999", "Name: Harbor X1 | Price (USD): $999 | Price (CAD): $1,299", "999"},
		{ca, price, "US $999", "It sells for US $999.", "999"},
		// these are still American
		{en, price, "$1,299", "Price: US $1,299", "1,299"},
		{en, price, "$1,299", "Price: $1,299 (CAD $1,749)", "1,299"},
		{en, price, "$1,299", "RRP $1,299", "1,299"},
		{en, price, "$1,299", "A $1,299 camera", "1,299"},
		{en, price, "$1,299,000", "Los Angeles, CA $1,299,000", "1,299,000"},
	})
}

// A count of 2000 may look like a year, and the year behind it isn't the count.
func TestTheYearBehindACount(t *testing.T) {
	en, employees := pointForm, figureColumn("Employees", "employees", "employees")
	holdFigures(t, []heldFigure{
		{en, employees, "2000 (2019)", "Number of employees: 2000 (2019)", "2,000"},
		{en, employees, "1950 employees in 2021", "It had 1950 employees in 2021.", "1,950"},
		{en, figureColumn("Capacity", "seats"), "2000 (1998)", "Capacity: 2000 (1998)", "2,000"},
		{en, employees, "2000 employees in 3 offices", "It has 2000 employees in 3 offices.", "2,000"},
		{en, employees, "2025: 1,967,367", "Name: Acme | Employees (2025): 1,967,367", "1,967,367"}, // a year in front still only leads in
		{en, employees, "2019: 2000", "2019: 2000 people work there", "2,000"},
		{en, employees, "In 2025 it had 1,967,367", "In 2025 it had 1,967,367 of them.", "1,967,367"},
	})
}

// Answers that were right and never got into the table, most of them seen in real runs.
func TestRightFiguresThatWereThrownAway(t *testing.T) {
	en, employees, age := pointForm, figureColumn("Employees", "employees", "employees"), figureColumn("Age", "years", "age")
	use, speed, share := figureColumn("Verbrauch", "l/100 km"), figureColumn("Speed", "km/h"), figureColumn("Water", "%")
	holdFigures(t, []heldFigure{
		{en, employees, "628,893", "The number of employees fell by 2.7% to 628,893.", "628,893"},
		{en, figureColumn("Visitors", "visitors a year"), "1.2 million", "Visitors rose 12% to 1.2 million in 2024.", "1,200,000"},
		{en, employees, "663,000", "Year: 2025 | Revenue (US$ bn): 363 | Employees (k): 663", "663,000"},
		{en, employees, "663", "Year: 2025 | Revenue (US$ bn): 363 | Employees (k): 663", ""},
		{en, figureColumn("Revenue", "billion US dollars"), "¥48.04 trillion (US$303.42 billion)", "Revenue: ¥48.04 trillion (US$303.42 billion) (2025)", "303.42"},
		{germanForm, use, "5,3 l/100 km", "Verbrauch (kombiniert): 5,3 l/100 km", "5.3"},
		{germanForm, use, "5,3", "Modell: Harbor | Verbrauch (l/100 km): 5,3", "5.3"},
		{en, speed, "12 m/s", "Top speed: 12 m/s", "43.2"},
		{en, speed, "120", "Name: Harbor | Speed (km/h): 120 in 2024", "120"},
		{en, figureColumn("Yield", "t/ha"), "7.5 t/ha", "Yield: 7.5 t/ha", "7.5"},
		{en, age, "42", "Born: December 30, 1984 (age 42)", "42"},
		{germanForm, age, "42", "Name: Harbor | Alter: 42", "42"},
		{en, age, "42", "It stands on page 42.", ""},
		{en, figureColumn("Area", "square feet"), "1,200 sq. ft.", "Size: 1,200 sq. ft.", "1,200"},
		{en, figureColumn("Area", "km²"), "593 sq.km", "Area: 593 sq.km", "593"},
		{en, figureColumn("Display", "inches"), `15.6"`, `Display: 15.6" Full HD`, "15.6"},
		{en, figureColumn("Homicide rate", "homicides per 100,000 people"), "5.8", "It has a rate of 5.8 per 100,000 inhabitants.", "5.8"},
		{en, share, "4.2", "Country: Harland | % water: 4.2", "4.2"},
	})
}

// An answer that says more than a whole number isn't that number, however near it is: a score beside how many tasks there
// were, a height read as 2.227 beside the rank 2.
func TestAWholeNumberBesideTheAnswer(t *testing.T) {
	en, score := pointForm, figureColumn("Score", "points", "score")
	holdFigures(t, []heldFigure{
		{en, score, "88.7%", "Model: Harbor 2 | Score: 88.7% | Tasks: 89", ""}, // the page has percent, and the column points
		{en, score, "2.8%", "3 | Team: Harbor | Share of titles: 2.8%", ""},
		{en, figureColumn("Height", "", "height"), "2,227", "2 | Name: Harbor Tower | Height ft: 2,227 | Floors: 118", ""},
		{en, score, "4.6", "Rank: 5 | App: Harbor | Score: 4.6 out of 5", "4.6"},
		{en, figureColumn("People", ""), "4,984,525", "It had 5 million people, 4,984,525 to be exact.", "4,984,525"},
	})
}

// "8400/1200 terr./7200 mar." is a park with what of it is land and what is sea: the last one isn't all of it.
func TestSeveralFiguresWithStrokes(t *testing.T) {
	es, size := tableForm{lang: "es", mark: ',', sure: true}, figureColumn("Superficie", "ha")
	holdFigures(t, []heldFigure{
		{es, size, "8400/1200 terr./7200 mar.", "Parque nacional: Cedro | Superficie (ha): 8400/1200 terr./7200 mar.", ""},
		{es, size, "10\u202f021/8703 mar./1318 terr.", "Parque nacional: Alce | Superficie (ha): 10\u202f021/8703 mar./1318 terr.", ""},
		{pointForm, figureColumn("Visitors", "visitors a year"), "2023/24: 1,967,367", "Season 2023/24: 1,967,367 visitors", "1,967,367"},
		{pointForm, figureColumn("Power", "W"), "15 W/12 W", "Wireless charging (15 W/12 W (Mini))", "15"},
	})
}

// What figures are in may stand in a cell of its own: "thousands" in statistics, a $ in the statements of American companies.
func TestAUnitInACellOfItsOwn(t *testing.T) {
	en, people, income := pointForm, figureColumn("Population", "people", "population"), figureColumn("Net income", "billion US dollars", "net income")
	holdFigures(t, []heldFigure{
		{en, people, "652", "Population | thousands | 652 | 640", "652,000"},
		{en, people, "652", "Indicator: Population | Unit: thousands | 2024: 652 | 2023: 640", "652,000"},
		{germanForm, figureColumn("Umsatz", "Milliarden Euro", "umsatz"), "45.332", "Umsatz | Mio. € | 45.332 | 43.210", "45.33"},
		{en, income, "$31,910 million", "(In millions, except per share data) | Net income | $ | 31,910 | $ | 19,309", "31.91"},
		{en, figureColumn("Earnings per share", "US dollars", "diluted"), "$1.30", "(In millions, except per share data) | Diluted | $ | 1.30 | $ | 0.78", "1.3"},
		{en, figureColumn("Margin", "%", "margin"), "12.4", "Million € | Margin before special items | % | 2024: 12.4 | 2023: 11.3", "12.4"},
		{en, figureColumn("Wins", ""), "12", "Name: Alex | Group: B | Wins: 12", "12"}, // no billions
		{en, figureColumn("Floors", ""), "45", "Harbor Tower | Stone | 45 | 1950", "45"},
		{en, figureColumn("Employees", "employees"), "161,000", "Company: Acme | Currency: USD | Employees: 161,000", "161,000"},
	})
}
