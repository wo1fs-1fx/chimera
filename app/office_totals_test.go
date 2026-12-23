package main

import (
	"strings"
	"testing"
)

// A total that isn't what the numbers above it add up to is found, and nothing is said where it can't be known.
func TestTotalsThatDontAddUp(t *testing.T) {
	for in, want := range map[string]string{
		"Item,Cost\nSoil,150\nSeeds,35\nTools,90\nFence,80\nTotal,365\n":                    "the total says 365, and the numbers above it, B2 to B5, add up to 355. Write that row as Total,=SUM(B2:B5)",
		"Item,Cost\nSoil,150\nSeeds,35\nTools,90\nFence,80\n\nTotal: $365.00\n":             "the total says $365.00, and the numbers above it, B2 to B5, add up to 355. Write that row as Total,=SUM(B2:B5)",
		"Item,Hours,Amount\nWork,3,\"$1,350.50\"\nLamps,2,$60\n**Total**,5,\"$1,400.50\"\n": "the total says $1,400.50, and the numbers above it, C2 to C3, add up to $1,410.50. Write that row as **Total**,5,=SUM(C2:C3)",
		"Item,Cost\nSoil,150\nSeeds,35\nTools,90\nTotal,=SUM(B2:B3)\n":                      "the total says 185, and the numbers above it, B2 to B4, add up to 275. Write that row as Total,=SUM(B2:B4)",
		"# May\nItem,Cost\na,1\nb,2\nTotal,4\n# June\nItem,Cost\na,1\nTotal,1\n":            "the total in May says 4, and the numbers above it, B2 to B3, add up to 3. Write that row as Total,=SUM(B2:B3)",
		// Two tables in one sheet: the numbers closest to what it says are meant.
		"Item,Cost\na,500\nb,700\n\nItem,Cost\nc,10\nd,20\nTotal cost,31\n": "the total says 31, and the numbers above it, B6 to B7, add up to 30. Write that row as Total cost,=SUM(B6:B7)",
		// Several of them wrong, under years, and without headings.
		"Region,2025,2026\nNorth,100,110\nSouth,200,230\nWest,50,65\nTotal,360,415\n": "the total says 360, and the numbers above it, B2 to B4, add up to 350. Write that row as Total,=SUM(B2:B4),=SUM(C2:C4)",
		"Tape,6\nHook,7\nSaw,8\nTotal,22\n":                                           "the total says 22, and the numbers above it, B1 to B3, add up to 21. Write that row as Total,=SUM(B1:B3)",
		"#,Item,Cost\n1,Soil,150\n2,Seeds,35\n,Total,205\n":                           "the total says 205, and the numbers above it, C2 to C3, add up to 185. Write that row as ,Total,=SUM(C2:C3)",
		"Item,Qty,Price,Cost\nA,2,5,10\nB,3,3,9\nTotal,5,,29\n":                       "the total says 29, and the numbers above it, D2 to D3, add up to 19. Write that row as Total,5,,=SUM(D2:D3)",
		"What,Cost\nSoil,150\nSeeds,35\nTotal,195\nBudget,200\nRemaining,5\n":         "the total says 195, and the numbers above it, B2 to B3, add up to 185. Write that row as Total,=SUM(B2:B3)",
		"Item,Weight\na,40.50\nb,30.25\nc,28.00\nTotal,100.00\n":                      "the total says 100.00, and the numbers above it, B2 to B4, add up to 98.75. Write that row as Total,=SUM(B2:B4)",
		"Venue,$2500\nCatering,$3200\nMusic,$800\nFlowers,$450\nTotal,$6150\n":        "the total says $6150, and the numbers above it, B1 to B4, add up to $6,950. Write that row as Total,=SUM(B1:B4)",
		"Date,What,Cost\n2026-05-01,Soil,150\n2026-05-02,Seeds,35\n,Total,205\n":      "the total says 205, and the numbers above it, C2 to C3, add up to 185. Write that row as ,Total,=SUM(C2:C3)",
		"Item,Hours,Amount\nWork,3,$150\nLamps,2,$35\n\nTotal: $195\n":                "the total says $195, and the numbers above it, C2 to C3, add up to $185. Write that row as Total,,=SUM(C2:C3)",
		// The row is told as its file is written.
		"Item;Hours;Cost\nWork;3;150\nLamps, two;2;35\nTotal;5;195\n":                                               "",
		"Item;May;Cost\nWork;3;150\nLamps, two;2;35\nTotal;5;195\n":                                                 "the total says 195, and the numbers above it, C2 to C3, add up to 185. Write that row as Total;5;=SUM(C2:C3)",
		"Item,May,June\nWork,700,150\nLamps,500,35\nTotal,\"1,200\",195\n":                                          "the total says 195, and the numbers above it, C2 to C3, add up to 185. Write that row as Total,\"1,200\",=SUM(C2:C3)",
		"Item\tMay\tJune\nWork\t3\t150\nLamps\t2\t35\nTotal\t5\t195\n":                                              "the total says 195, and the numbers above it, C2 to C3, add up to 185. Write that row as Total\t5\t=SUM(C2:C3)",
		"| Item | Cost | |\n|---|---|---|\n| Soil | 150 | |\n| Seeds | 35 | |\n| **Total** | **195** | a \\| b |\n": "the total says 195, and the numbers above it, B2 to B3, add up to 185. Write that row as | **Total** | **=SUM(B2:B3)** | a \\| b |",
		`[["Item","Cost"],["Soil",150],["Seeds",35],["Total",195]]`:                                                 "the total says 195, and the numbers above it, B2 to B3, add up to 185. Put =SUM(B2:B3) there",
		// Right, or not to be known.
		"Item,Cost\nSoil,150\nSeeds,35\nTotal,185\n":                                      "",
		"Item,Cost\nSoil,150.4\nSeeds,35.3\nTotal,186\n":                                  "",
		"Item,Cost\na,1\nb,2\nTotal,=SUM(B2:B3)\n":                                        "",
		"Item,Cost\na,1\nb,2\nTotal: 3\n":                                                 "",
		"Item,Rate,Cost\na,10,1\nb,20,2\nTotal,15,3\n":                                    "", // their average
		"Item,Cost,Of\na,1,x\nb,5,y\nTotal,2,\n":                                          "", // how many
		"Food,\napples,3\nbread,4\nTravel,\nbus,5\nTotal,12\n":                            "",
		"Item,Cost\na,500\nb,700\n\nItem,Cost\nc,10\nd,20\nTotal,30\n":                    "",
		"Item,Cost\na,10\nb,20\nSubtotal,30\nTax,3\nTotal,33\n":                           "",
		"Item,Cost\na,10\nb,20\nDiscount,5\nTotal,25\n":                                   "",
		"Item,Cost\na,10\nTotal,12\n":                                                     "", // one number
		"What,Millimetres\nJune rain,10\nJuly rain,20\nTotal rain so far this year,400\n": "",
		"Item,Share\na,40%\nb,60%\nTotal,100%\n":                                          "",
		"Item,Net,Tax\na,10,\nb,20,\nTotal,=AVERAGE(B2:B3),\n":                            "",
		"When,What\n2026-01-01,a\n2026-01-02,b\nTotal,2026-01-05\n":                       "",
		"Item,Cost\na,1\nb,2\nTotal,3\nc,4\nd,5\nTotal,9\n":                               "", // two of them
		"What,When\nfirst,2026-01-01\nsecond,2026-01-02\nTotal due,2026-01-05\n":          "", // a day, not a sum
		"a,b\n1,2\n": "",
		"Total\n":    "",
	} {
		d := madeOf(t, ".xlsx", in, "")
		if d.off != want {
			t.Errorf("%q:\n%s\nnot\n%s", in, d.off, want)
		}
	}
	// A very wide row isn't told whole; numbers a formula gives may be rounded by hand.
	wide := strings.Repeat(",1", 45) + "\n"
	if d := madeOf(t, ".xlsx", "Item"+strings.Repeat(",x", 45)+"\na"+wide+"b"+wide+"c"+wide+"Total,9"+strings.Repeat(",3", 44)+"\n", ""); d.off != "the total says 9, and the numbers above it, B2 to B4, add up to 3. Put =SUM(B2:B4) there" {
		t.Error(d.off)
	}
	if d := madeOf(t, ".xlsx", "Item,Cost\na,=10/3\nb,=10/3\nTotal,6.66\n", ""); d.off != "" {
		t.Error(d.off)
	}
	const bill = "# Bill\n\n| What | Amount |\n|---|--:|\n| Work | $135.00 |\n| Lamps | $60.00 |\n| **Total** | **$205.00** |\n"
	for _, ext := range []string{".docx", ".pptx"} {
		if d := madeOf(t, ext, bill, ""); d.off != "the total in its table says $205.00, and the numbers above it add up to $195.00" {
			t.Errorf("%s: %q", ext, d.off)
		}
		if d := madeOf(t, ext, strings.Replace(bill, "205", "195", 1), ""); d.off != "" {
			t.Errorf("%s: %q", ext, d.off)
		}
	}
}

// A model does as it's told, so a total that may be right is let be, whatever it's made of.
func TestTotalsThatMayBeRight(t *testing.T) {
	for what, tables := range map[string][]string{
		"headings that are numbers": {
			"Region,2025,2026\nNorth,100,110\nSouth,200,230\nWest,50,65\nTotal,350,405",
			"Region,2025,2026\nNorth,100,110\nSouth,200,230\nWest,50,65\nTotal,=SUM(B2:B4),=SUM(C2:C4)",
			"Quarter,2026\nQ1,10\nQ2,20\nQ3,30\nQ4,40\nTotal,100",
			"Quarter,2026\nQ1,1000\nQ2,2000\nQ3,3000\nTotal,7900", // is 2026 one?
			"Sales by region\nRegion,2024,2025,2026\nNorth,1,2,3\nSouth,4,5,6\nTotal,5,7,9",
			"Item,10,20,30\nTape,4,5,6\nHook,7,8,9\nTotal,11,13,15",
			"Item,2025\nA,1999\nB,2001\nTotal,4000",
		},
		"no headings": {
			"Tape,6\nHook,7\nSaw,8\nTotal,21",
			"North,1,2\nSouth,3,4\nTotal,4,6",
			"Tape,6\nHook,70\nSaw,80\nTotal,151", // is the first row one?
			"Mon,2000,2050\nTue,3000,3100\nWed,1000,1000\nTotal,6000,6150",
		},
		"not a sum": {
			"Item,Price,Cost,Margin\nA,1000,900,10%\nB,3000,2100,30%\nTotal,4000,3000,25%",
			"Product,2025,2026,Growth\nA,100,120,20%\nB,200,220,10%\nTotal,300,340,13.3%",
			"Product,Sales,Growth\nA,100,20%\nB,200,10%\nTotal,300,45%",
			"Work,Rate\nPainting,$50\nWiring,$60\nTotal,$52.50",
			"Month,Paid in,Balance\nMay,200,200\nJune,50,250\nTotal,250,250",
			"Course,Credits,Grade\nMath,3,4.0\nArt,2,3.0\nTotal,5,3.6",
			"Item,Cost,Done\nA,10,x\nB,20,x\nC,30,\nTotal,60,2",
			"Item,Made in\nA,1999\nB,2004\nC,2010\nTotal,3",
			"Who,Unique visitors\nMay,500\nJune,600\nTotal,800",
			"Month,Cumulative\nMay,30\nJune,70\nTotal,75",
			"Shop,Price\nA,20\nB,32\nC,41\nTotal,29.5", // so many of each
			"What,Amount\nSold,1000\nBought,800\nTotal,20%",
			"What,Cost\nFood,500\nHall,300\nTotal,=SUM(B2:B3)*1.19",
		},
		"something taken away, or not counted": {
			"What,Amount\nIncome,5000\nRent,1500\nFood,600\nTotal,2900",
			"What,Amount\nSalary,1000\nRent,1500\nFood,600\nTotal,-1100",
			"What,Cost\nFood,500\nHall,300\nLoyalty points,50\nTotal,750",
			"What,Cost\nFood,500\nHall,300\nLoyalty points,50\nTotal,=SUM(B2:B3)-B4",
			"What,Cost\nFood,500\nHall,300\nVoucher,50\nTip,40\nTotal,790",
			"What,Cost\nBudget,$1000\nFood,$500\nHall,$200\nTotal,$1100", // wrong, but the budget isn't in it
			"What,Cost\nFood,500\nHall,300\nTotal,750\nVoucher,50",
			"What,Cost\nFood,500\nHall,300\nTotal,880\nTax,80",
			"What,Cost\nBudget,1000\nFood,800\nHall,300\nTotal,1100",
			"What,Cost\nParty size,12\nFood,800\nHall,300\nTotal,=SUM(B3:B4)",
			"What,Cost\nFood,$500\nHall,$300\nSavings,$50\nTotal,$800",
			"What,Amount\nFood,500\nTables,12\nHall,300\nTotal,800",
		},
		"shares and what's rounded": {
			"Answer,Share\nYes,33%\nNo,33%\nMaybe,33%\nTotal,100%",
			"Answer,Votes\nYes,33\nNo,33\nMaybe,33\nTotal,100",
			"Answer,Votes\nYes,33.33\nNo,33.33\nMaybe,33.33\nTotal,100.00",
			"City,People (millions)\nA,8.4\nB,3.9\nC,2.7\nTotal,15.1",
			"Item,Revenue ($M)\nA,12\nB,15\nC,18\nTotal,46",
		},
		"so many at so much": {
			"Item,Qty,Price\nNights,4,120\nDinner,2,45\nTotal,,570",
			"Item,Qty,Price\nNights,4,120\nDinner,2,45\nTotal,6,590", // wrong, but what's right is the products'
			"Item,Price,Pieces\nA,5,2\nB,3,3\nTotal,19,5",
			"Who,Shifts,Pay\nA,3,80\nB,2,90\nTotal,5,420",
			"What,Amount\nWeeks away,4\nRooms,2\nRoom,120\nTotal,960",
			"Item,No,Price\nA,1,5\nB,2,3\nTotal,,11",
			"Item,Nights,Rooms,Price\nHotel,3,2,100\nCabin,2,1,80\nTotal,,,760",
			"What,Amount\nTickets,4\nTicket,120\nTotal,480",
			"What,Amount\nTickets,4\nTicket,120\nFlights,300\nTotal,780",
			"What,Amount\nTickets,4\nTicket,$120\nTotal,$480",
		},
		"parts, and what they come to": {
			"What,Cost\nMaterials,300\nWood,200\nNails,100\nLabour,90\nPaint,50\nFit,40\nTravel,20\nTotal,410",
			"What,Cost\nWood,200\nNails,100\nMaterials,300\nPaint,50\nFit,40\nLabour,90\nTravel,20\nTotal,410",
			"What,Cost\nWood,200\nPaint,50\nNails,100\nFit,40\nMaterials,300\nLabour,90\nTotal,390",
		},
		"several columns": {
			"Item,Parts,Labour\nDeck,500,300\nFence,200,100\nTotal,,1100",
			"Item,Parts,Labour\nDeck,500,300\nFence,200,100\nTotal,700,1100",
			"Item,Price,Reduced by\nA,100,10\nB,50,5\nTotal,,135",
			"Income,,Costs,\nSalary,5000,Rent,1500\nBonus,200,Food,600\nTotal,5200,Total,2100",
		},
		"not known": {
			"What,Cost\nFood,500\nHall,about 300\nMusic,200\nTotal,1000",
			"What,Minutes\nWarm up,5 min\nRun,30\nStretch,10\nTotal,45",
			"What,Cost\nFlight,$300\nHotel,€200\nTotal,$520",
			"Food,\napples,6\nTravel,\nbus,70\ntaxi,80\nTotal,151", // of all, or of the travel?
			"Item,Cost\na,10\nb,20\nTotal,30\nc,5\nd,6\nTotal,45",
			"Item,Cost" + strings.Repeat("\na,10", 2100) + "\nTotal,22000", // longer than what a model writes
		},
	} {
		for _, in := range tables {
			if d := madeOf(t, ".xlsx", in+"\n", ""); d.off != "" {
				t.Errorf("%s: %q:\n%s", what, in, d.off)
			}
			if strings.Contains(in, "=") {
				continue
			}
			rows := strings.Split(in, "\n")
			rows[0] += "\n" + strings.Repeat("-|", strings.Count(rows[0], ",")+1)
			if d := madeOf(t, ".docx", strings.ReplaceAll(strings.Join(rows, "\n"), ",", "|")+"\n", ""); d.off != "" {
				t.Errorf("%s: %q in a document:\n%s", what, in, d.off)
			}
		}
	}
}

// write_file says so before it writes, once: a model that means it makes the same call again.
func TestADocumentWhoseTotalIsWrongIsWrittenAgain(t *testing.T) {
	b := newDeskBench(t)
	const call = `{"path": "budget.xlsx", "content": "Item,Cost\nSoil,150\nSeeds,35\nTotal,195\n"}`
	res, shown, bad, _ := b.call("write_file", call)
	if !bad || shown != "Didn't write `budget.xlsx` yet: its total didn't add up" || b.read(chatHome+"/budget.xlsx") != "" ||
		res != "`budget.xlsx` wasn't written yet: the total says 195, and the numbers above it, B2 to B3, add up to 185. Write that row as Total,=SUM(B2:B3). If it's right as it is, make the same call again." {
		t.Fatalf("%s | %s", res, shown)
	}
	if res, _, bad, _ = b.call("write_file", `{"path": "budget.xlsx", "content": "Item,Cost\nSoil,150\nSeeds,35\nTotal,=SUM(B2:B3)\n"}`); bad || !strings.Contains(res, "B4 =SUM(B2:B3) gives 185") {
		t.Fatalf("put right: %s", res)
	}
	if res, _, bad, _ = b.call("write_file", strings.Replace(call, "budget", "other", 1)); !bad {
		t.Fatalf("another one: %s", res)
	}
	if res, _, bad, _ = b.call("write_file", strings.Replace(call, "budget", "other", 1)); bad || !strings.Contains(res, " The total says 195, and the numbers above it, B2 to B3, add up to 185.") {
		t.Fatalf("meant: %s", res)
	}
	// The person's own table is converted as it is.
	b.put(chatHome+"/theirs.csv", "Item,Cost\nSoil,150\nSeeds,35\nTotal,195\n")
	if res, _, bad, _ = b.convert(`{"path": "theirs.csv", "save_as": "theirs.xlsx"}`); bad || strings.Contains(res, "add up") {
		t.Fatalf("theirs: %s", res)
	}
}
