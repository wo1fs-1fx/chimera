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
		"Item,Hours,Amount\nWork,3,\"$1,350.50\"\nLamps,2,$60\n**Total**,5,\"$1,400.50\"\n": "the total says $1,400.50, and the numbers above it, C2 to C3, add up to $1,410.50. Write that row as Total,,=SUM(C2:C3)",
		"Item,Cost\nSoil,150\nSeeds,35\nTools,90\nTotal,=SUM(B2:B3)\n":                      "the total says 185, and the numbers above it, B2 to B4, add up to 275. Write that row as Total,=SUM(B2:B4)",
		"# May\nItem,Cost\na,1\nb,2\nTotal,4\n# June\nItem,Cost\na,1\nTotal,1\n":            "the total in May says 4, and the numbers above it, B2 to B3, add up to 3. Write that row as Total,=SUM(B2:B3)",
		// Two tables in one sheet: the numbers closest to what it says are meant.
		"Item,Cost\na,500\nb,700\n\nItem,Cost\nc,10\nd,20\nTotal cost,31\n": "the total says 31, and the numbers above it, B6 to B7, add up to 30. Write that row as Total,=SUM(B6:B7)",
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
