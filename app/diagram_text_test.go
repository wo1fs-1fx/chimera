package main

import (
	"strings"
	"testing"
)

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
		{"a label of its own inside", "a: { label: \"The first\"; shape: hexagon }", `"a": "The first" {` + "\n  shape: hexagon\n}"},
	} {
		got := strings.TrimSpace(readDiagram(c.in).String())
		if got != c.want {
			t.Errorf("%s:\n%s\n--- gives\n%s\n--- not\n%s", c.name, c.in, got, c.want)
		}
	}
}
