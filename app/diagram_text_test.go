package main

import (
	"strings"
	"testing"
)

// grouped is a group as D2 gets it, with these lines in it.
func grouped(name, label string, lines ...string) string {
	if label != "" {
		label = `: "` + label + `"`
	}
	return `"` + name + `"` + label + " {\n  label.near: top-left\n  style.font-size: 18\n  " + strings.Join(lines, "\n  ") + "\n}\n"
}

// What models write, and what D2 gets of it. Each of these stops D2 as it stands, or would draw it wrong.
func TestADiagramsSlipsArePutRight(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"as it should be", "a: \"One\"\nb: \"Two\"\na -> b: \"goes\"", `"a": "One"` + "\n" + `"b": "Two"` + "\n" + `"a" -> "b": "goes"`},
		{"words with no quotes", "a: Step 1: boil water\nb: Cost: $5 (max 50%)\na -> b: send: data {json}",
			`"a": "Step 1: boil water"` + "\n" + `"b": "Cost: \$5 (max 50%)"` + "\n" + `"a" -> "b": "send: data {json}"`},
		{"quotes among the words", `a: "He said "hi" to me"` + "\nb: 'it's fine'", `"a": "He said \"hi\" to me"` + "\n" + `"b": "it's fine"`},
		{"a bracket never closed", "a: \"x\" {\n  b: \"y\"\na -> c", `"a": "x" {` + "\n  label.near: top-left\n  style.font-size: 18\n" + `  "b": "y"` + "\n}\n" + `"a" -> "c"`},
		{"brackets never closed, one in another", "a {\n  b {\n    c\nd -> a.b.c", "\"a\" {\n  label.near: top-left\n  style.font-size: 18\n  \"b\" {\n    label.near: top-left\n    style.font-size: 18\n    \"c\"\n  }\n}\n\"d\" -> \"a\".\"b\".\"c\""},
		{"shapes there aren't", "a: \"x\" { shape: database }\nb: { shape: rounded }\nc.shape: actor", `"a": "x" {` + "\n  shape: cylinder\n}\n" + `"b"` + "\n" + `"c" {` + "\n  shape: person\n}"},
		{"arrows as others write them", "a --> b: \"x\"\nb ->> c\nc <-> d: hi\nd => e\ne → f\nf -- g\ng <- h", `"a" -> "b": "x"` + "\n" + `"b" -> "c"` + "\n" + `"c" <-> "d": "hi"` + "\n" + `"d" -> "e"` + "\n" + `"e" -> "f"` + "\n" + `"f" -- "g"` + "\n" + `"g" <- "h"`},
		{"D2's own words as names", "label -> style: \"x\"\nlink: \"Data link layer\"\nsteps: \"Steps\"\nsteps -> link", `"label" -> "style": "x"` + "\n" + `"link": "Data link layer"` + "\n" + `"steps": "Steps"` + "\n" + `"steps" -> "link"`},
		{"colours, icons, links and files", "direction: down\nvars: { d2-config: { theme-id: 3 } }\nclasses: { big: { style.font-size: 40 } }\nx.style.fill: \"#e8f5e9\"\ny: { style: { fill: lightblue; stroke-dash: 3 }; icon: https://example.com/a.png; link: https://example.com }\nz: @/etc/hosts\n...@../secret\nx -> y: { style.stroke: green; style.animated: true }\n(x -> y)[0].style.opacity: 0.2\n*.style.fill: red\nq: { shape: image; icon: ./a.png }",
			`"x"` + "\n" + `"y" {` + "\n  style.stroke-dash: 3\n}\n" + `"z": "@/etc/hosts"` + "\n" + `"x" -> "y"` + "\n" + `"q"`},
		{"Markdown in a box", "a: |md\n  # Title\n  - **one**\n  - two\n|\nb: |`md hello `| {shape: circle}", `"a": "Title\n• one\n• two"` + "\n" + `"b": "hello" {` + "\n  shape: circle\n}"},
		{"all on one line", "a: \"One\" {shape: circle; style.fill: red}; b: Two; a -> b -> c: then", `"a": "One" {` + "\n  shape: circle\n}\n" + `"b": "Two"` + "\n" + `"a" -> "b" -> "c": "then"`},
		{"a comment, and a number sign that's none", "# how it works\na: Issue #12 is open # not said\nb", `"a": "Issue #12 is open"` + "\n" + `"b"`},
		{"ends of an arrow", "users -> orders: {source-arrowhead: 1; target-arrowhead: \"*\" {shape: cf-many}}", `"users" -> "orders" {` + "\n" + `  source-arrowhead.label: "1"` + "\n" + `  target-arrowhead.label: "*"` + "\n  target-arrowhead.shape: cf-many\n}"},
		{"braces among an arrow's words", "api -> web: JSON {items: 3}\nweb -> api: {\"id\": 1}", `"api" -> "web": "JSON {items: 3}"` + "\n" + `"web" -> "api": "{\"id\": 1}"`},
		{"a table", "users: {shape: sql_table; id: int {constraint: primary_key}; name: text}", `"users" {` + "\n  shape: sql_table\n" + `  "id": "int" {` + "\n    constraint: primary_key\n  }\n" + `  "name": "text"` + "\n}"},
		{"names with spaces and dots", "\"Web server\".\"v1.2\" -> Data base.main store: ask", `"Web server"."v1.2" -> "Data base"."main store": "ask"`},
		{"a box in a group, by its own name", "main: \"main branch\" { c1: \"A\"; c2: \"B\" }\nside: { f1: \"C\" }\nc1 -> C2: \"next\"\nc2 -> f1 -> done\nside.f1 -> main.c2", grouped("main", "main branch", `"c1": "A"`, `"c2": "B"`) + grouped("side", "", `"f1": "C"`) + `"main"."c1" -> "main"."c2": "next"` + "\n" + `"main"."c2" -> "side"."f1" -> "done"` + "\n" + `"side"."f1" -> "main"."c2"`},
		{"a box outside, from in a group", "house: { coil: \"Coil\"; coil -> pump: warm; coil -> tank }\npump: \"Pump\"", grouped("house", "", `"coil": "Coil"`, `"coil" -> "tank"`) + `"pump": "Pump"` + "\n" + `"house"."coil" -> "pump": "warm"`},
		{"a name two groups have", "a: { fan: \"One\" }\nb: { fan: \"Two\"; coil }\nfan -> coil", grouped("a", "", `"fan": "One"`) + grouped("b", "", `"fan": "Two"`, `"coil"`) + `"fan" -> "b"."coil"`},
		{"names that only arrows have", "b -> c\ng: { a -> b }\nh: { a -> d }", `"g"."b" -> "c"` + "\n" + grouped("g", "", `"a" -> "b"`) + strings.TrimSpace(grouped("h", "", `"a" -> "d"`))},
		{"one group in another", "x: { y: { z: \"Z\" }; w -> z }\ny.z -> v\nq: { z -> w }", grouped("x", "", `"y" {`, `  label.near: top-left`, `  style.font-size: 18`, `  "z": "Z"`, `}`, `"w" -> "y"."z"`) + `"x"."y"."z" -> "v"` + "\n" + `"q"` + "\n" + `"x"."y"."z" -> "q"."w"`},
		{"a sequence, where all go by their own names", "shape: sequence_diagram\na: \"A\"\ng: { a -> b: hi }\nb -> a", "shape: sequence_diagram\n" + `"a": "A"` + "\n" + grouped("g", "", `"a" -> "b": "hi"`) + `"b" -> "a"`},
		{"a label of its own inside", "a: { label: \"The first\"; shape: hexagon }", `"a": "The first" {` + "\n  shape: hexagon\n}"},
	} {
		got := strings.TrimSpace(readDiagram(c.in).text(900))
		if got != c.want {
			t.Errorf("%s:\n%s\n--- gives\n%s\n--- not\n%s", c.name, c.in, got, c.want)
		}
	}
}

// On a phone the words stand in shorter lines.
func TestADiagramsWordsBreakSoonerOnAPhone(t *testing.T) {
	g := readDiagram("a: \"Groundwater, stored under the land\"\na -> b: \"seeps slowly to the sea\"")
	for wide, want := range map[int]string{900: `"a": "Groundwater, stored under\nthe land"` + "\n" + `"a" -> "b": "seeps slowly to the sea"`, 350: `"a": "Groundwater,\nstored under the\nland"` + "\n" + `"a" -> "b": "seeps slowly\nto the sea"`} {
		if got := strings.TrimSpace(g.text(wide)); got != want {
			t.Errorf("%d wide:\n%s\n--- not\n%s", wide, got, want)
		}
	}
}

// Few that send each other things are drawn as a sequence, from the top down. More would stand too far apart to read.
func TestOnlyAFewMakeASequence(t *testing.T) {
	turn := "you -> site: ask\nsite -> bank: ask\nbank -> site: yes\nsite -> you: done\n"
	if !readDiagram(turn).backAndForth() {
		t.Error("three that take turns aren't a sequence")
	}
	if readDiagram(turn + "bank -> a: 1\na -> b: 2\nb -> c: 3").backAndForth() {
		t.Error("six are one")
	}
}
