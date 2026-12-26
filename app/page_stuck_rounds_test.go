package main

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A loop that never ends says why: what it goes by is the same each time round, or runs away. Its line alone wasn't
// enough: Qwen 4 was told it twice, and changed the condition both times.
func TestALoopThatNeverEndsSaysWhy(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := func(script string) string {
		return "<!doctype html><html><head><title>Sky</title></head><body><h1>Stars</h1><canvas id=\"c\"></canvas>\n" + script + "\n</body></html>"
	}
	for name, c := range map[string]struct {
		page string
		want []string
		not  []string
	}{
		"the same place every time": {page(`<script type="module">
const R=(x,y)=>{const s=Math.sin(x*127.1+y*311.7)*43758.5453;return s-Math.floor(s);};
{
  const n=340,a=new Float32Array(n*3);
  for(let i=0;i<n;i++){
    let x,y,z;do{x=R(i,1)*2-1;y=R(i,2);z=R(i,3)*2-1;}while(x*x+y*y+z*z>1||y<0.04);
    a[i*3]=x;a[i*3+1]=y;a[i*3+2]=z;
  }
}
</script>`),
			[]string{"it was stopped in (the page, line 7, column ", "; each time round `x` is ", "`y` is ", "`i` is 2 and `n` is 340, so nothing changes and it never ends", "Line 7 is `let x,y,z;do{"}, []string{"`R`", "Math"}},
		"a counter nobody moves": {page(`<script>
const words = ["a", "b (while)", "c"]; // while (nothing) here
function show(list) {
  let i = 0;
  while (i < list.length) {
    document.title = "word " + list[i]; // i goes up
  }
}
show(words);
</script>`),
			[]string{"; each time round `i` is 0 and `list.length` is 3, so nothing changes and it never ends"}, []string{"document", "`word`", "`goes`"}},
		"a counter that runs away": {page(`<script>
function fill(ctx, step) {
  for (let y = 10; y < 400; y -= step) {
    ctx.fillRect(0, y, 10, 1);
  }
}
setTimeout(() => fill(document.getElementById("c").getContext("2d"), 2), 200);
</script>`),
			[]string{"in `fill` (the page, line ", "; each time round `step` is 2, while `y` goes on and on (it was -", ", then -"}, []string{"nothing changes"}},
		"a search that can't find a place": {page(`<script>
const trees = [];
const rnd = (() => { let s = 7; return () => (s = s * 16807 % 2147483647) / 2147483647; })();
function plant(want) {
  while (trees.length < want) {
    const x = rnd() * 4, z = rnd() * 4;
    let free = true;
    for (const t of trees) {
      if (Math.hypot(t.x - x, t.z - z) < 3) free = false;
    }
    if (free) trees.push({ x, z });
  }
}
plant(60);
</script>`),
			[]string{"in `plant` (the page, line ", "; each time round `trees.length` is ", "`want` is 60", ", and only ", " change"}, []string{"nothing changes", "`rnd`", "goes on"}},
		"a long loop in one that never ends": {page(`<script>
class Maze {
  constructor() { this.left = 12; this.sum = 0; }
  dig(rooms) {
    while (this.left > 0 && rooms.size < 9) { // until all of it is dug (or so)
      if (rooms.has("a")) {
        for (let k = 0; k < 200000; k++) {
          this.sum = (this.sum + k * 7) % 1000;
        }
      }
    }
  }
}
new Maze().dig(new Set(["a", "b"]));
</script>`),
			[]string{"in `dig` (the page, line ", "; each time round `this.left` is 12 and `rooms.size` is 2, and only ", "`k`"}, []string{"nothing changes", "goes on"}},
		"a loop in a library": {page(`<script src="data:text/javascript,function spin(n){while(n>0){}}"></script>
<script>
const turns = 5;
spin(turns);
</script>`),
			[]string{"it was stopped in (the page, line 5, column 1). Line 5 is `spin(turns);`"}, []string{"each time round"}},
		"nothing to go by": {page(`<script>
function wait() {
  for (;;) { if (Math.random() > 2) return; }
}
wait();
</script>`),
			[]string{"it was stopped in `wait` (the page, line 4, column "}, []string{"each time round", "goes on", "Math"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pc := playPage(context.Background(), c.page, t.TempDir(), false)
			said := strings.Join(pc.Problems, "\n")
			if pc.OK || len(pc.Problems) != 1 {
				t.Errorf("the play: %+v", pc)
			}
			for _, w := range append([]string{"script error: a script on it runs without end, so the page froze and nobody can use it: "}, c.want...) {
				if !strings.Contains(said, w) {
					t.Errorf("lacks %q:\n%s", w, said)
				}
			}
			for _, w := range c.not {
				if strings.Contains(strings.Split(said, ". Line ")[0], w) {
					t.Errorf("says %q:\n%s", w, said)
				}
			}
			if m := regexp.MustCompile(`it was (-?\d+), then (-?\d+)`).FindStringSubmatch(said); m != nil { // looked at again after a stretch at full speed
				was, _ := strconv.Atoi(m[1])
				is, _ := strconv.Atoi(m[2])
				if was-is < 5000 {
					t.Errorf("from %d to %d says little of how it runs away", was, is)
				}
			}
		})
	}
}

// The names a loop goes by: what its heads hold comes first, and what's only words, called or the language's own isn't one.
func TestTheNamesALoopGoesBy(t *testing.T) {
	for code, want := range map[string][]string{
		"while (i < list.length) { say('i of n', \"k\", `m`); /* p */ i = i // q\n }":                     {"i", "list.length"},
		"for (let a = 0; a < Math.PI * 2; a += this.step) { stars.push(p.x, ...rest); draw(ctx, 1.5e3) }": {"a", "this.step", "stars", "p.x", "rest", "ctx"},
		"do { x = R(i, 1); } while (x > 1 || y < .5)":                                                     {"x", "y", "i"},
		"for (;;) { if (done()) break; else return this }":                                                nil,
	} {
		if got := loopNames(code); !slices.Equal(got, want) {
			t.Errorf("%s\n  has %q, want %q", code, got, want)
		}
	}
}

// The loops around a line are found by their blocks, up to the function they're in.
func TestTheLoopsAroundALine(t *testing.T) {
	code := `const far = (a) => { while (a.outside) {
  step(); } };
function place(want) {
  while (placed < want) { // "}" and {
    if (tries > 9) { reset(); }
    for (const [x, z] of spots(")", 3)) {
      do {
        const all = list.map((s) => {
          HERE
        });
        THERE
      } while (busy);
      try { ok(); } catch (e) { WHERE }
    }
  }
}
OUT`
	for word, want := range map[string]string{
		"HERE":  "",
		"THERE": "while(placed < want);\nfor(const [x, z] of spots(   , 3));\n",
		"WHERE": "while(placed < want);\nfor(const [x, z] of spots(   , 3));\n",
		"OUT":   "",
	} {
		lines := strings.Split(code, "\n")
		if got := loopsAround(lines, slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, word) })); got != want {
			t.Errorf("around %s: %q, want %q", word, got, want)
		}
	}
}

// What the rounds say: the place that shows the most, at least two times round.
func TestWhatTheRoundsSay(t *testing.T) {
	const different = ": something in it has to be different each time round, such as a counter that goes up and goes into them"
	at := func(line, col int, kv ...string) stuckRound {
		r := stuckRound{line: line, column: col, vals: map[string]string{}}
		for i := 0; i < len(kv); i += 2 {
			r.vals[kv[i]] = kv[i+1]
		}
		return r
	}
	for _, c := range []struct {
		rounds []stuckRound
		want   string
	}{
		{[]stuckRound{at(3, 1, "x", "0.311712345", "y", "2")}, ""}, // once isn't a round
		{[]stuckRound{at(3, 1, "x", "0.311712345", "y", "2"), at(3, 1, "x", "0.311712345", "y", "2")}, "each time round `x` is 0.3117 and `y` is 2, so nothing changes and it never ends" + different},
		{[]stuckRound{at(3, 1, "x", "1"), at(4, 1, "x", "1", "y", "5"), at(3, 1, "x", "1"), at(4, 1, "x", "1", "y", "6"), at(4, 1, "x", "1", "y", "4")}, "each time round `x` is 1, and only `y` changes"},
		{[]stuckRound{at(3, 1, "x", "1", "y", "7"), at(3, 1, "x", "2", "y", "9"), at(3, 1, "x", "1", "y", "8")}, ""}, // everything changes: nothing to tell
		{[]stuckRound{at(3, 1, "n.length", "1"), at(3, 1, "n.length", "20"), at(3, 1, "n.length", "20"), at(3, 1, "n.length", "33"), at(3, 1, "n.length", "920331")}, "in it `n.length` goes on and on (it was 1, then 920331)"},
		{[]stuckRound{at(3, 1, "x", "1", "y", "4"), at(3, 1, "x", "2", "y", "4")}, "each time round `y` is 4, and only `x` changes"}, // two looks at a number that grew say nothing of where it goes
		{[]stuckRound{at(3, 1, "x", "false", "y", "\"b\""), at(3, 1, "x", "false", "y", "\"b\"")}, "each time round `x` is false and `y` is \"b\", so nothing changes and it never ends" + different},
	} {
		if got := roundWords([]string{"x", "y", "n"}, c.rounds); got != c.want {
			t.Errorf("says %q, want %q", got, c.want)
		}
	}
}
