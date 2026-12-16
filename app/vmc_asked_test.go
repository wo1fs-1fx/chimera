package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func vmcCmpNamedParts(names ...string) []VMCPart {
	var parts []VMCPart
	for _, n := range names {
		parts = append(parts, VMCPart{Name: n, Type: "MESH"})
	}
	return parts
}

// An excavator's parts, as a person would name them.
var vmcCmpExcavator = vmcCmpNamedParts("Track_L", "Track_R", "Boom_Body", "Arm_Body", "Bucket", "Bucket_Teeth", "Cab",
	"Cab_Door_L", "Cab_Window_L", "Cab_Window_R", "Counterweight", "Blade")

func TestAPersonsWordsNameAMachinesParts(t *testing.T) {
	for _, c := range []struct {
		words string
		want  []string
	}{
		{"the boom is too long", []string{"Boom_Body"}},
		{"make the cab windows shorter", []string{"Cab_Window_L", "Cab_Window_R"}},
		{"the left door's on the wrong side", []string{"Cab_Door_L"}},
		{"teeth face the wrong way", []string{"Bucket_Teeth"}},
		{"tracks are too wide", []string{"Track_L", "Track_R"}},
		{"the right track is too short", []string{"Track_R"}},
		{"make the bucket a bit bigger", []string{"Bucket"}},
		{"the counterweight is too round", []string{"Counterweight"}},
		{"lower the blade", []string{"Blade"}},
		{"the arm should bend more", []string{"Arm_Body"}},
		{"the cab is too tall", []string{"Cab"}},
		{"the bucket teeth are too long", []string{"Bucket_Teeth"}},
		{"the bucket's teeth point backwards", []string{"Bucket_Teeth"}},
		{"move the left window up a little", []string{"Cab_Window_L"}},
		{"the right window is cracked", []string{"Cab_Window_R"}},
		{"Boom_Body should be 2.6 m", []string{"Boom_Body"}},
		{"the boom and the arm are too thin", []string{"Boom_Body", "Arm_Body"}},
		{"both tracks need to be longer", []string{"Track_L", "Track_R"}},
		{"the left and right tracks are too far apart", []string{"Track_L", "Track_R"}},
		{"the door handle is missing", []string{"Cab_Door_L"}},
		{"the blade and the bucket teeth", []string{"Bucket_Teeth", "Blade"}}, // the fuller match first
		{"the right door is missing", nil},                                    // there's only a left one: it isn't this
		{"make it a bit darker", nil},
		{"make the part bigger", nil},
	} {
		if got := vmcAskedParts(c.words, vmcCmpExcavator); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
	// A singular word with two parts to it names both, after a part named for sure.
	if got := vmcAskedParts("the window is too big, and the cab", vmcCmpExcavator); !reflect.DeepEqual(got, []string{"Cab", "Cab_Window_L", "Cab_Window_R"}) {
		t.Errorf("a window of two: %q", got)
	}
	if got := vmcAskedParts("", vmcCmpExcavator); got != nil {
		t.Errorf("no words named %q", got)
	}
}

func TestWordsNameOtherMachinesParts(t *testing.T) {
	loader := vmcCmpNamedParts("Rear_Wheels", "Front_Wheels", "Front_Frame", "Cab", "Engine_Hood", "Lift_Arms", "Tilt_Ram", "Lift_Ram", "Bucket")
	excavator := vmcCmpNamedParts("Tracks", "Swing_Ring", "Engine_House", "Counterweight", "Boom", "Stick", "Boom_Ram", "Stick_Ram", "Bucket", "Bucket_Ram")
	forwarder := vmcCmpNamedParts("Stake_Rear_Left", "Stake_Rear_Right", "Stake_Front_Left", "Stake_Front_Right", "Crane_Arm", "Crane_Ram")
	kit := vmcCmpNamedParts("cab roof", "cab post", "window", "window.001", "window.002", "tooth", "tooth.001", "seat")
	camel := vmcCmpNamedParts("TrackL", "TrackR", "Cab.Window.001", "CabWindowLeft")
	for _, c := range []struct {
		parts []VMCPart
		words string
		want  []string
	}{
		{loader, "the back wheels are too big", []string{"Rear_Wheels"}},
		{loader, "the wheels", []string{"Front_Wheels", "Rear_Wheels"}},
		{loader, "the rams", []string{"Lift_Ram", "Tilt_Ram"}},
		{loader, "the tilt ram is missing", []string{"Tilt_Ram"}},
		{loader, "the engine is too long", []string{"Engine_Hood"}}, // a word only some names have, nothing else naming it
		{excavator, "the boom ram should be thicker", []string{"Boom_Ram"}},
		{excavator, "the boom and its ram", []string{"Boom_Ram", "Boom"}},
		{excavator, "the counterweight sticks out too much", []string{"Counterweight"}},
		{forwarder, "the rear left stake is too tall", []string{"Stake_Rear_Left"}},
		{forwarder, "the front stakes", []string{"Stake_Front_Left", "Stake_Front_Right"}},
		{kit, "the windows are too dark", []string{"window", "window.001", "window.002"}},
		{kit, "the teeth", []string{"tooth", "tooth.001"}},
		{kit, "the cab roof is too thin", []string{"cab roof"}},
		{camel, "the left track", []string{"TrackL"}},
		{camel, "Cab.Window.001 is cracked", []string{"Cab.Window.001", "CabWindowLeft"}},
	} {
		if got := vmcAskedParts(c.words, c.parts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
	// At most twelve.
	var many []VMCPart
	for i := 0; i < 20; i++ {
		many = append(many, VMCPart{Name: "Stake." + string(rune('A'+i))})
	}
	if got := vmcAskedParts("all the stakes", many); len(got) != 12 {
		t.Errorf("20 stakes named %d", len(got))
	}
}

func TestWordsNameAPagesLandmarks(t *testing.T) {
	page := []VMCPart{
		{Name: "header > nav", Type: "nav", Text: "Home Menu Order"},
		{Name: "#hero > h1", Type: "h1", Text: "Fresh bread every morning"},
		{Name: "#hero > a.button", Type: "a", Text: "Order now"},
		{Name: "main > section#pricing", Type: "section", Text: "Pricing Simple plans for every family"},
		{Name: "main > section#pricing > h2", Type: "h2", Text: "Pricing"},
		{Name: "main > section#features", Type: "section", Text: "Why our bread"},
		{Name: "main > section#features > h2", Type: "h2", Text: "Why our bread"},
		{Name: "footer", Type: "footer", Text: "Contact us"},
	}
	for _, c := range []struct {
		words string
		want  []string
	}{
		{"the hero heading is too big", []string{"#hero > h1"}},
		{"the pricing section needs more space", []string{"main > section#pricing"}},
		{"the nav", []string{"header > nav"}},
		{"the menu wraps on the phone", []string{"header > nav"}},
		{"make the order button bigger", []string{"#hero > a.button"}},
		{"the footer", []string{"footer"}},
		{"the pricing heading", []string{"main > section#pricing > h2"}},
		{"the headings are too small", []string{"#hero > h1", "main > section#features > h2", "main > section#pricing > h2"}},
	} {
		if got := vmcAskedParts(c.words, page); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
}

// The landmarks of the landing-page skill's own template, as its visual memory measures them: its hero is a
// section known by its class, which a landmark's name doesn't carry, and its header and nav have links that
// read Pricing and FAQ. "The hero's heading" there named twelve of its fifteen headings, and "the pricing
// cards" the header and the nav too: the next brief then said each of them was asked about and not done yet,
// for the model to go and change (the final check, Dec 15).
func TestWordsOnTheLandingPageTemplateNameWhatTheyMean(t *testing.T) {
	page := []VMCPart{
		{Name: "header#top", Type: "header", Text: "Corvio Features Product Pricing FAQ Contact us"},
		{Name: "nav#links", Type: "nav", Text: "Features Product Pricing FAQ Contact us"},
		{Name: "nav#links > a(Contact us)", Type: "a", Text: "Contact us"},
		{Name: "button#menu-btn", Type: "button", Text: ""},
		{Name: "main", Type: "main", Text: "Plan, ship and measure in one calm place Your team's plans, "},
		{Name: "main > section", Type: "section", Text: "Plan, ship and measure in one calm place Your team's plans, "},
		{Name: "main > section > h1", Type: "h1", Text: "Plan, ship and measure in one calm place"},
		{Name: "section#features", Type: "section", Text: "Everything a small team needs Plans that stay true Goals bre"},
		{Name: "section#features > h2", Type: "h2", Text: "Everything a small team needs"},
		{Name: "section#features > div > article(Plans that stay true)", Type: "article", Text: "Plans that stay true Goals break into tasks that update as p"},
		{Name: "section#features > div > article(Plans that stay true) > svg", Type: "svg", Text: ""},
		{Name: "section#features > div > article(Plans that stay true) > h3", Type: "h3", Text: "Plans that stay true"},
		{Name: "section#features > div > article(Releases in a click)", Type: "article", Text: "Releases in a click Bundle finished work and tell everyone w"},
		{Name: "section#features > div > article(Releases in a click) > svg", Type: "svg", Text: ""},
		{Name: "section#features > div > article(Releases in a click) > h3", Type: "h3", Text: "Releases in a click"},
		{Name: "section#features > div > article(Numbers you trust)", Type: "article", Text: "Numbers you trust Cycle time and on-time rate, counted for y"},
		{Name: "section#features > div > article(Numbers you trust) > svg", Type: "svg", Text: ""},
		{Name: "section#features > div > article(Numbers you trust) > h3", Type: "h3", Text: "Numbers you trust"},
		{Name: "section#features > div > article(Made for teams)", Type: "article", Text: "Made for teams Roles, mentions and handoffs without the nois"},
		{Name: "section#features > div > article(Made for teams) > svg", Type: "svg", Text: ""},
		{Name: "section#features > div > article(Made for teams) > h3", Type: "h3", Text: "Made for teams"},
		{Name: "section#features > div > article(Private by default)", Type: "article", Text: "Private by default Your data is encrypted and never sold."},
		{Name: "section#features > div > article(Private by default) > svg", Type: "svg", Text: ""},
		{Name: "section#features > div > article(Private by default) > h3", Type: "h3", Text: "Private by default"},
		{Name: "section#features > div > article(Fast everywhere)", Type: "article", Text: "Fast everywhere Opens in a blink on a laptop or a phone."},
		{Name: "section#features > div > article(Fast everywhere) > svg", Type: "svg", Text: ""},
		{Name: "section#features > div > article(Fast everywhere) > h3", Type: "h3", Text: "Fast everywhere"},
		{Name: "section#showcase", Type: "section", Text: "The whole week at a glance Shipped 128 On time 94% Cycle 3.2"},
		{Name: "section#showcase > h2", Type: "h2", Text: "The whole week at a glance"},
		{Name: "section#showcase > div > div > svg", Type: "svg", Text: ""},
		{Name: "section#testimonials", Type: "section", Text: "Teams ship calmer “We stopped holding status meetings. The b"},
		{Name: "section#testimonials > h2", Type: "h2", Text: "Teams ship calmer"},
		{Name: "section#pricing", Type: "section", Text: "Plans that grow with you Try any plan free for 14 days. No c"},
		{Name: "section#pricing > h2", Type: "h2", Text: "Plans that grow with you"},
		{Name: "section#pricing > div > div(Starter) > h3", Type: "h3", Text: "Starter"},
		{Name: "section#pricing > div > div(Team) > h3", Type: "h3", Text: "Team"},
		{Name: "section#pricing > div > div(Business) > h3", Type: "h3", Text: "Business"},
		{Name: "section#faq", Type: "section", Text: "Questions, answered Is there a free plan? Can I change plans"},
		{Name: "section#faq > h2", Type: "h2", Text: "Questions, answered"},
		{Name: "section#faq > div > div(Is there a free plan?) > button", Type: "button", Text: "Is there a free plan?"},
		{Name: "section#faq > div > div(Can I change plans later?) > button", Type: "button", Text: "Can I change plans later?"},
		{Name: "section#faq > div > div(Where is my data kept?) > button", Type: "button", Text: "Where is my data kept?"},
		{Name: "section#contact", Type: "section", Text: "Talk to a person A demo, a question or a hello: we answer wi"},
		{Name: "section#contact > div(Talk to a person) > h2", Type: "h2", Text: "Talk to a person"},
		{Name: "form#contact-form", Type: "form", Text: "Name Email Message Send message"},
		{Name: "form#contact-form > label(Name) > input", Type: "input", Text: ""},
		{Name: "form#contact-form > label(Email) > input", Type: "input", Text: ""},
		{Name: "form#contact-form > label(Message) > textarea", Type: "textarea", Text: ""},
		{Name: "form#contact-form > button", Type: "button", Text: "Send message"},
		{Name: "div#thanks", Type: "div", Text: "Thanks, !We'll write back to within a day."},
		{Name: "div#thanks > h3", Type: "h3", Text: "Thanks, !"},
		{Name: "span#thanks-name", Type: "span", Text: ""},
		{Name: "span#thanks-email", Type: "span", Text: ""},
		{Name: "footer", Type: "footer", Text: "© 2026 Corvio"},
		{Name: "span#year", Type: "span", Text: "2026"},
	}
	for _, c := range []struct {
		words string
		want  []string
	}{
		{"Make the hero's heading bigger.", []string{"main > section > h1"}},
		{"make the hero heading bigger", []string{"main > section > h1"}},
		{"the title is too small", []string{"main > section > h1"}},
		{"Put more space between the pricing cards.", []string{"section#pricing"}},
		{"the features need more room", []string{"section#features"}},
		{"make the button blue", []string{}}, // six buttons and links, nothing telling which: none
		// Told apart, or meant all together, as before.
		{"the pricing heading", []string{"section#pricing > h2"}},
		{"Make the FAQ questions bold.", []string{"section#faq"}},
		{"make the send message button bigger", []string{"form#contact-form > button"}},
		{"the menu wraps on the phone", []string{"nav#links"}},
	} {
		got := vmcAskedParts(c.words, page)
		if got == nil {
			got = []string{}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
	if got := vmcAskedParts("make the headings bigger", page); len(got) != vmcCmpAskedMax || !slices.Contains(got, "main > section > h1") {
		t.Errorf("the headings, all of them: %q", got)
	}
}

func TestPartsNamesAreSplitIntoWords(t *testing.T) {
	for name, want := range map[string]string{
		"Boom_Body": "boom body", "TrackL": "track l", "Cab.Window.001": "cab window", "XMLParser": "xml parser",
		"cab post.001": "cab post", "Stake_Rear_Left": "stake rear left", "Wheel2Front": "wheel front",
	} {
		if got := strings.Join(vmcCmpSplitName(name), " "); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	for w, want := range map[string]string{"tracks": "track", "teeth": "tooth", "batteries": "battery", "boxes": "box",
		"glass": "glass", "axis": "axis", "lens": "lens", "wheels": "wheel", "colours": "color"} {
		if got, _ := vmcCmpSingular(w); got != want {
			t.Errorf("%s is %q in the singular, want %q", w, got, want)
		}
	}
}

// vmcCmpTestMarkupScene writes a view's ids pass (200 × 150: a part on the left, one on the right, one along the
// bottom, a small one beside the left one) and gives its colours.
func vmcCmpTestMarkupScene(t *testing.T, p string) map[string]string {
	t.Helper()
	ids := map[string]string{"Bucket": "#c82828", "Boom_Body": "#28c828", "Tracks": "#2828c8", "Bucket_Ram": "#c8c828"}
	rects := map[string][4]int{"Bucket": {20, 20, 50, 50}, "Boom_Body": {120, 30, 50, 40}, "Tracks": {10, 110, 180, 30}, "Bucket_Ram": {80, 30, 12, 30}}
	img := image.NewRGBA(image.Rect(0, 0, 200, 150))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	for n, r := range rects {
		c, _ := vmcCmpHexColour(ids[n])
		for y := r[1]; y < r[1]+r[3]; y++ {
			for x := r[0]; x < r[0]+r[2]; x++ {
				img.Set(x, y, color.RGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255})
			}
		}
	}
	if err := vmcWritePNG(p, img); err != nil {
		t.Fatal(err)
	}
	return ids
}

// vmcCmpTestMarkup is a markup of size w × h (the view at scale s) with pen strokes drawn on it.
type vmcCmpTestMarkup struct {
	img *image.NRGBA
	s   float64
}

func newVMCCmpTestMarkup(w, h int, s float64) *vmcCmpTestMarkup {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 140, 140, 140, 255
	}
	return &vmcCmpTestMarkup{img, s}
}

// ring draws a circle round (cx, cy) of radius r, in view pixels.
func (m *vmcCmpTestMarkup) ring(cx, cy, r float64, c color.NRGBA) {
	for a := 0.0; a < 2*math.Pi; a += 0.002 {
		m.dot(cx+r*math.Cos(a), cy+r*math.Sin(a), c)
	}
}

// line draws a stroke from (x0, y0) to (x1, y1), in view pixels.
func (m *vmcCmpTestMarkup) line(x0, y0, x1, y1 float64, c color.NRGBA) {
	for k := 0.0; k <= 1; k += 0.002 {
		m.dot(x0+(x1-x0)*k, y0+(y1-y0)*k, c)
	}
}

func (m *vmcCmpTestMarkup) dot(x, y float64, c color.NRGBA) {
	X, Y := int(x*m.s), int(y*m.s)
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if X+dx >= 0 && Y+dy >= 0 && X+dx < m.img.Rect.Dx() && Y+dy < m.img.Rect.Dy() {
				m.img.SetNRGBA(X+dx, Y+dy, c)
			}
		}
	}
}

func TestMarkupNamesThePartsUnderItsStrokes(t *testing.T) {
	dir := t.TempDir()
	idsPNG := filepath.Join(dir, "three-quarter.ids.png")
	ids := vmcCmpTestMarkupScene(t, idsPNG)
	red := color.NRGBA{235, 30, 30, 255}
	green := color.NRGBA{40, 200, 60, 255}

	// Drawn at twice the view's size: a red circle round the bucket (it clips the edge of the ram beside it), a
	// red stroke across the boom, a green outline along the tracks (a true outline names nothing).
	m := newVMCCmpTestMarkup(400, 300, 2)
	m.ring(45, 45, 35, red)
	m.line(110, 50, 180, 50, red)
	m.line(10, 108, 190, 108, green)
	markup := filepath.Join(dir, "markup.png")
	if err := vmcWritePNG(markup, m.img); err != nil {
		t.Fatal(err)
	}
	if got := vmcMarkupParts(markup, idsPNG, ids); !reflect.DeepEqual(got, []string{"Bucket", "Boom_Body"}) {
		t.Errorf("the markup named %q", got)
	}
	// A circle round the ram alone names it, small as it is.
	m = newVMCCmpTestMarkup(200, 150, 1)
	m.ring(86, 45, 11, red)
	if err := vmcWritePNG(markup, m.img); err != nil {
		t.Fatal(err)
	}
	if got := vmcMarkupParts(markup, idsPNG, ids); !reflect.DeepEqual(got, []string{"Bucket_Ram"}) {
		t.Errorf("a circle round the ram named %q", got)
	}
	// The changes picture's own red boxes, drawn over, name nothing; nor does a markup with no red.
	m = newVMCCmpTestMarkup(200, 150, 1)
	for x := 10; x < 190; x++ {
		for _, y := range []int{108, 109, 140, 141} {
			m.img.SetNRGBA(x, y, vmcCmpChangeRed)
		}
	}
	vmcWritePNG(markup, m.img)
	if got := vmcMarkupParts(markup, idsPNG, ids); len(got) != 0 {
		t.Errorf("the changes picture's boxes named %q", got)
	}
	// A markup half the view's size still finds its strokes.
	m = newVMCCmpTestMarkup(100, 75, 0.5)
	m.line(110, 50, 180, 50, red)
	vmcWritePNG(markup, m.img)
	if got := vmcMarkupParts(markup, idsPNG, ids); !reflect.DeepEqual(got, []string{"Boom_Body"}) {
		t.Errorf("a small markup named %q", got)
	}
	if got := vmcMarkupParts(filepath.Join(dir, "none.png"), idsPNG, ids); got != nil {
		t.Errorf("a markup that isn't there named %q", got)
	}
}

// A ```vmc note's line that says how a part is now ("Counterweight: bigger, as asked") is a claim of a change
// like one with a verb, and checked: the final check's chat had it dropped, so a note's "Boom: longer" went
// unchecked. A line that only says how a part could be, or is too much of something, isn't one.
func TestANoteThatSaysHowAPartIsNowIsAClaim(t *testing.T) {
	changes := []VMCChange{
		{Part: "Counterweight", Kind: "resized", Words: "X size 2.70 to 3.02 m"},
		{Part: "Cab", Kind: "resized", Words: "Z size 1.65 to 1.98 m"},
	}
	note := strings.Join([]string{
		"```vmc",
		"Counterweight: bigger, as asked",
		"Boom_Body: longer",
		"- Cab: taller now",
		"Track_L: could be wider",
		"Blade: too high still",
		"Bucket: fine as it is",
		"```",
	}, "\n")
	got := vmcClaims(note, vmcCmpExcavator, changes)
	want := []VMCClaim{
		{Said: "Counterweight: bigger, as asked", Part: "Counterweight", Done: true},
		{Said: "Boom_Body: longer", Part: "Boom_Body", Done: false},
		{Said: "Cab: taller now", Part: "Cab", Done: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the claims are\n%+v\nwant\n%+v", got, want)
	}
}

func TestAModelsClaimsAreCheckedAgainstWhatChanged(t *testing.T) {
	parts := vmcCmpExcavator
	changes := []VMCChange{
		{Part: "Boom_Body", Kind: "resized", Words: "X size 2.90 to 2.60 m"},
		{Part: "Bucket_Teeth", Kind: "moved", Words: "moved with Boom_Body", Followed: "Boom_Body"},
		{Part: "Beacon", Kind: "added", Words: "added at 0, 0, 3 m"},
		{Part: "Exhaust", Kind: "removed", Words: "removed"},
	}
	note := strings.Join([]string{
		"```vmc",
		"- Shortened Boom_Body to 2.60 m because the person said it was too long",
		"- Rotated the bucket teeth to face forward, as asked",
		"* Moved the counterweight back: it hit the cab",
		"- Left the cab alone",
		"- Didn't move the tracks",
		"- Kept the blade as it was, though I adjusted nothing else",
		"1. Added a beacon on the cab roof",
		"2. Removed the exhaust",
		"Changed: the blade is now 3.2 m wide",
		"Note: the windows could be shorter next time",
		"```",
	}, "\n")
	got := vmcClaims(note, parts, changes)
	want := []VMCClaim{
		{Said: "Shortened Boom_Body to 2.60 m because the person said it was too long", Part: "Boom_Body", Done: true},
		{Said: "Rotated the bucket teeth to face forward, as asked", Part: "Bucket_Teeth", Done: false}, // it only went along with the boom
		{Said: "Moved the counterweight back: it hit the cab", Part: "Counterweight", Done: false},
		{Said: "Added a beacon on the cab roof", Part: "Beacon", Done: true},
		{Said: "Removed the exhaust", Part: "Exhaust", Done: true},
		{Said: "the blade is now 3.2 m wide", Part: "Blade", Done: false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the claims are\n%+v\nwant\n%+v", got, want)
	}
	// A part named by its old name and its new one is one claim, under its new name.
	renamed := append([]VMCChange{{Part: "Bucket_Main", Kind: "renamed", Words: "renamed from Bucket"}}, changes...)
	parts2 := append(vmcCmpNamedParts("Bucket_Main"), parts...)
	got = vmcClaims("Renamed the bucket to Bucket_Main", parts2, renamed)
	if !reflect.DeepEqual(got, []VMCClaim{{Said: "Renamed the bucket to Bucket_Main", Part: "Bucket_Main", Done: true}}) {
		t.Errorf("a rename claimed: %+v", got)
	}
	// A line that names no part is checked against the round as a whole.
	got = vmcClaims("Removed a part that was in the way\nRotated the parts a little", parts, changes)
	if len(got) != 2 || got[0].Part != "" || !got[0].Done || got[1].Done {
		t.Errorf("claims naming no part: %+v", got)
	}
	if got := vmcClaims("", parts, changes); got != nil {
		t.Errorf("no note gave %+v", got)
	}
}

func TestACircleRoundAPartNamesItNotItsNeighbours(t *testing.T) {
	dir := t.TempDir()
	// The arm runs behind the bucket, the teeth below it, all in one view (drawn in this order).
	ids := map[string]string{"Arm_Body": "#28c828", "Bucket": "#c82828", "Bucket_Teeth": "#c8c828"}
	img := image.NewRGBA(image.Rect(0, 0, 200, 150))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	for _, r := range []struct {
		part string
		box  [4]int
	}{{"Arm_Body", [4]int{0, 55, 140, 10}}, {"Bucket", [4]int{40, 40, 40, 40}}, {"Bucket_Teeth", [4]int{50, 82, 20, 4}}} {
		c, _ := vmcCmpHexColour(ids[r.part])
		for y := r.box[1]; y < r.box[1]+r.box[3]; y++ {
			for x := r.box[0]; x < r.box[0]+r.box[2]; x++ {
				img.Set(x, y, color.RGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255})
			}
		}
	}
	idsPNG := filepath.Join(dir, "side.ids.png")
	if err := vmcWritePNG(idsPNG, img); err != nil {
		t.Fatal(err)
	}
	m := newVMCCmpTestMarkup(200, 150, 1)
	m.ring(60, 60, 32, color.NRGBA{230, 30, 30, 255})
	markup := filepath.Join(dir, "markup.png")
	vmcWritePNG(markup, m.img)
	// The arm's stretch inside the circle is under a quarter of the bucket's, and a third of the arm: not named.
	// The teeth are wholly inside: named, small as they are.
	if got := vmcMarkupParts(markup, idsPNG, ids); !reflect.DeepEqual(got, []string{"Bucket", "Bucket_Teeth"}) {
		t.Errorf("a circle round the bucket named %q", got)
	}
}

// A circle drawn round a small part takes in the edge of the big part beside it (as a person's circle round a
// boom takes in a strip of the cab): the cab isn't named. A loop round two parts names both, and a stroke
// across two parts names both.
func TestALoopRoundAPartDoesntNameTheBigPartItClips(t *testing.T) {
	dir := t.TempDir()
	ids := map[string]string{"Boom_Body": "#28c828", "Cab": "#c82828", "Hood": "#2828c8", "Seat": "#c8c828"}
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	for _, r := range []struct {
		part string
		box  [4]int
	}{{"Boom_Body", [4]int{20, 57, 70, 20}}, {"Cab", [4]int{90, 30, 100, 100}}, {"Hood", [4]int{200, 140, 40, 40}}, {"Seat", [4]int{245, 140, 40, 40}}} {
		c, _ := vmcCmpHexColour(ids[r.part])
		for y := r.box[1]; y < r.box[1]+r.box[3]; y++ {
			for x := r.box[0]; x < r.box[0]+r.box[2]; x++ {
				img.Set(x, y, color.RGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255})
			}
		}
	}
	idsPNG := filepath.Join(dir, "side.ids.png")
	if err := vmcWritePNG(idsPNG, img); err != nil {
		t.Fatal(err)
	}
	red := color.NRGBA{230, 30, 30, 255}
	markup := filepath.Join(dir, "markup.png")
	try := func(what string, draw func(m *vmcCmpTestMarkup), want []string) {
		t.Helper()
		m := newVMCCmpTestMarkup(300, 200, 1)
		draw(m)
		if err := vmcWritePNG(markup, m.img); err != nil {
			t.Fatal(err)
		}
		got := vmcMarkupParts(markup, idsPNG, ids)
		if got = slices.Sorted(slices.Values(got)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s named %q, want %q", what, got, want)
		}
	}
	// The circle holds all of the boom and a strip of the cab: more pixels than a third of the boom's, but
	// under a tenth of the cab.
	try("a circle round the boom", func(m *vmcCmpTestMarkup) { m.ring(55, 67, 45, red) }, []string{"Boom_Body"})
	try("a circle round the hood and the seat", func(m *vmcCmpTestMarkup) { m.ring(242, 160, 48, red) }, []string{"Hood", "Seat"})
	try("a stroke across the boom and the cab", func(m *vmcCmpTestMarkup) { m.line(40, 67, 130, 67, red) }, []string{"Boom_Body", "Cab"})
}

// Words that keep a part or praise it don't ask about it ("don't touch the boom", "the boom looks perfect now",
// "make the arm as long as the boom"): it's kept, and settling leaves it guarded. Asking about it in another
// clause, or praise turned round ("isn't right", "good but too long"), still asks.
func TestWordsThatKeepOrPraiseAPartArentAskingAboutIt(t *testing.T) {
	for _, c := range []struct {
		words       string
		asked, kept []string
		asks        bool
	}{
		{"don't touch the boom this time, just make the arm a bit longer", []string{"Arm_Body"}, []string{"Boom_Body"}, true},
		{"great, the boom is perfect now. make the cab windows shorter", []string{"Cab_Window_L", "Cab_Window_R"}, []string{"Boom_Body"}, true},
		{"leave the bucket alone and fix the tracks", []string{"Track_L", "Track_R"}, []string{"Bucket"}, true},
		{"the counterweight is fine", nil, []string{"Counterweight"}, false},
		{"keep the boom as it is", nil, []string{"Boom_Body"}, false},
		{"the boom's fine", nil, []string{"Boom_Body"}, false},
		{"the boom and the arm look great", nil, []string{"Boom_Body", "Arm_Body"}, false},
		{"don't touch the boom or the bucket", nil, []string{"Boom_Body", "Bucket"}, false},
		{"you don't need to touch the boom", nil, []string{"Boom_Body"}, false},
		{"make the arm as long as the boom", []string{"Arm_Body"}, []string{"Boom_Body"}, true},
		{"the arm is fine, the boom's too long", []string{"Boom_Body"}, []string{"Arm_Body"}, true},
		{"the bucket is ok but the teeth are wrong", []string{"Bucket_Teeth"}, []string{"Bucket"}, true},
		// Praise turned round, or a complaint, asks.
		{"the boom isn't right yet", []string{"Boom_Body"}, nil, true},
		{"the boom is almost perfect", []string{"Boom_Body"}, nil, true},
		{"the boom is good but too long", []string{"Boom_Body"}, nil, true},
		{"the boom looks great. make it a bit darker", []string{"Boom_Body"}, nil, true},
		{"the boom stays too long", []string{"Boom_Body"}, nil, true},
		{"I don't like the boom", []string{"Boom_Body"}, nil, true},
		{"the tracks don't touch the ground", []string{"Track_L", "Track_R"}, nil, true},
		{"keep making the boom longer", []string{"Boom_Body"}, nil, true},
		{"fine-tune the boom", []string{"Boom_Body"}, nil, true},
		{"is the boom right?", []string{"Boom_Body"}, nil, true},
		// No part: whether it asks for anything.
		{"looks good, thanks", nil, nil, false},
		{"make it a bit longer again", nil, nil, true},
	} {
		r := vmcCmpReadRequest(c.words, vmcCmpExcavator)
		if !reflect.DeepEqual(r.asked, c.asked) || !reflect.DeepEqual(r.kept, c.kept) || r.asks != c.asks {
			t.Errorf("%q: asked %q kept %q asks %v, want %q %q %v", c.words, r.asked, r.kept, r.asks, c.asked, c.kept, c.asks)
		}
	}
	if got := vmcAskedParts("the boom looks perfect now", vmcCmpExcavator); got != nil {
		t.Errorf("praise asked about %q", got)
	}
}

// "Right" that means correct or a direction isn't a side; "the X one" and "the other one" are the kind named
// before; a section's own id ("the about section") tells it from the rest, though "about" is a common word.
func TestWordsThatArentSidesAndKindsNamedBefore(t *testing.T) {
	for _, c := range []struct {
		words       string
		asked, kept []string
	}{
		{"make the tracks the right width", []string{"Track_L", "Track_R"}, nil},
		{"the tracks are the right length now, make the cab windows shorter", []string{"Cab_Window_L", "Cab_Window_R"}, []string{"Track_L", "Track_R"}},
		{"get the windows right", []string{"Cab_Window_L", "Cab_Window_R"}, nil},
		{"the left track is fine, fix the right one", []string{"Track_R"}, []string{"Track_L"}},
		{"the left track is fine, fix the other one", []string{"Track_R"}, []string{"Track_L"}},
		{"make the left window bigger and the right one smaller", []string{"Cab_Window_L", "Cab_Window_R"}, nil},
		{"move the cab to the right", []string{"Cab"}, nil},
		{"the right track is too short", []string{"Track_R"}, nil},
	} {
		r := vmcCmpReadRequest(c.words, vmcCmpExcavator)
		if !reflect.DeepEqual(r.asked, c.asked) || !reflect.DeepEqual(r.kept, c.kept) {
			t.Errorf("%q: asked %q kept %q, want %q %q", c.words, r.asked, r.kept, c.asked, c.kept)
		}
	}
	page := []VMCPart{
		{Name: "header", Type: "header", Text: "Made-up studio"},
		{Name: "section#hero", Type: "section", Text: "We build small things"},
		{Name: "section#about", Type: "section", Text: "About us We are three people who make tools."},
		{Name: "section#about > h2", Type: "h2", Parent: "section#about", Text: "About us"},
		{Name: "section#pricing", Type: "section", Text: "Plans"},
	}
	for words, want := range map[string][]string{
		"write a longer intro in the about section":             {"section#about"},
		"the about section needs more air":                      {"section#about"},
		"don't touch the hero, make the pricing section darker": {"section#pricing"},
	} {
		if got := vmcAskedParts(words, page); !reflect.DeepEqual(got, want) {
			t.Errorf("%q named %q, want %q", words, got, want)
		}
	}
}

// A claim names what it says was changed, before where it went and why: "added a beacon on the cab roof"
// isn't a claim about the cab, nor "made it longer so it reaches the bucket" about the bucket. Naming no part
// there, it's checked by its kind of change.
func TestAClaimNamesWhatWasChangedNotWhereOrWhy(t *testing.T) {
	f := stExcavator()
	cur := stAdd(f, stPart("Light.001", "Cab", [3]float64{-0.3, 0.3, 2.6}, [3]float64{0.1, 0.1, 0.1}))
	cur = stEdit(cur, "Arm_Body", stSize(0, 2.2))
	changes, _, _ := vmcCompare(f, cur, "", "", VMCRig{Kind: "blend"}, "")
	for note, want := range map[string]VMCClaim{
		"- added a beacon on the cab roof":              {Said: "added a beacon on the cab roof", Done: true},
		"- made it longer so it reaches the bucket":     {Said: "made it longer so it reaches the bucket", Done: true},
		"- lengthened the arm so it reaches the bucket": {Said: "lengthened the arm so it reaches the bucket", Part: "Arm_Body", Done: true},
		"- turned the bucket to face the cab":           {Said: "turned the bucket to face the cab", Part: "Bucket", Done: false},
		"- removed the exhaust because it was too tall": {Said: "removed the exhaust because it was too tall", Done: false},
	} {
		got := vmcClaims(note, cur.Parts, changes)
		if len(got) != 1 || got[0] != want {
			t.Errorf("%q: %+v, want %+v", note, got, want)
		}
	}
}

// A markup drawn over brief-2 (the view laid on a canvas of whole tiles, Chimera's red boxes and names on it)
// names only what the person drew: Chimera's boxes, in the red it draws them in now or drew them in before,
// aren't strokes, and the canvas's grey edge is cut away before the markup is laid over the view.
func TestAMarkupOverABriefPictureNamesOnlyThePersonsStrokes(t *testing.T) {
	dir := t.TempDir()
	// The view: 200 × 150, Left_Part at 20-80 × 30-110, Right_Part at 120-180 × 30-110.
	w, h := 200, 150
	ids := image.NewRGBA(image.Rect(0, 0, w, h))
	cols := map[string]color.RGBA{"Left_Part": {200, 40, 40, 255}, "Right_Part": {40, 40, 200, 255}}
	boxes := map[string]image.Rectangle{"Left_Part": image.Rect(20, 30, 80, 110), "Right_Part": image.Rect(120, 30, 180, 110)}
	for name, r := range boxes {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				ids.SetRGBA(x, y, cols[name])
			}
		}
	}
	idsPNG := filepath.Join(dir, "view.ids.png")
	if err := vmcWritePNG(idsPNG, ids); err != nil {
		t.Fatal(err)
	}
	idsHex := map[string]string{}
	for name, c := range cols {
		idsHex[name] = fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	// brief-2: the view on its canvas (224 × 160: 12 px each side, 5 px top and bottom), Chimera's red boxes
	// round both parts, one in the red briefs were drawn in before.
	area, ok := vmcShotArea(224, 160, w, h)
	if !ok || area != image.Rect(12, 5, 212, 155) {
		t.Fatalf("the view's place on its canvas: %v %v", area, ok)
	}
	brief := image.NewNRGBA(image.Rect(0, 0, 224, 160))
	for i := 0; i < len(brief.Pix); i += 4 {
		brief.Pix[i], brief.Pix[i+1], brief.Pix[i+2], brief.Pix[i+3] = 128, 128, 128, 255
	}
	frame := func(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
		for t := 0; t < 2; t++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.SetNRGBA(x, r.Min.Y+t, c)
				img.SetNRGBA(x, r.Max.Y-1-t, c)
			}
			for y := r.Min.Y; y < r.Max.Y; y++ {
				img.SetNRGBA(r.Min.X+t, y, c)
				img.SetNRGBA(r.Max.X-1-t, y, c)
			}
		}
	}
	frame(brief, boxes["Left_Part"].Add(area.Min).Inset(-3), color.NRGBA{vmcBoxRed.R, vmcBoxRed.G, vmcBoxRed.B, 255})
	frame(brief, boxes["Right_Part"].Add(area.Min).Inset(-3), color.NRGBA{255, 24, 24, 255})
	briefPNG := filepath.Join(dir, "brief-2.png")
	if err := vmcWritePNG(briefPNG, brief); err != nil {
		t.Fatal(err)
	}
	// The person rings the right part, on brief-2.
	mk := image.NewNRGBA(brief.Rect)
	copy(mk.Pix, brief.Pix)
	cx, cy := float64(area.Min.X+150), float64(area.Min.Y+70)
	for a := 0.0; a < 6.3; a += 0.005 {
		for d := -1.0; d <= 1.0; d++ {
			mk.SetNRGBA(int(cx+(45+d)*math.Cos(a)), int(cy+(52+d)*math.Sin(a)), color.NRGBA{230, 20, 20, 255})
		}
	}
	markupPNG := filepath.Join(dir, "markup.png")
	if err := vmcWritePNG(markupPNG, mk); err != nil {
		t.Fatal(err)
	}
	if got := vmcMarkupPartsOver(markupPNG, briefPNG, idsPNG, idsHex); !reflect.DeepEqual(got, []string{"Right_Part"}) {
		t.Errorf("a ring round the right part on brief-2 names %q", got)
	}
	// Read without knowing it was drawn on brief-2, Chimera's own reds still aren't strokes.
	if got := vmcMarkupParts(markupPNG, idsPNG, idsHex); slices.Contains(got, "Left_Part") {
		t.Errorf("Chimera's box round the left part read as a stroke: %q", got)
	}

	// A narrow view (66 × 150) has a wide grey edge on its canvas (96 × 160): laid over the view as it is, a
	// ring round the part at its right edge would land on the part beside it.
	nw, nh := 66, 150
	nids := image.NewRGBA(image.Rect(0, 0, nw, nh))
	nboxes := map[string]image.Rectangle{"Left_Part": image.Rect(36, 60, 48, 90), "Right_Part": image.Rect(54, 60, 64, 90)}
	for name, r := range nboxes {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				nids.SetRGBA(x, y, cols[name])
			}
		}
	}
	nidsPNG := filepath.Join(dir, "narrow.ids.png")
	if err := vmcWritePNG(nidsPNG, nids); err != nil {
		t.Fatal(err)
	}
	narea, ok := vmcShotArea(96, 160, nw, nh)
	if !ok || narea != image.Rect(15, 5, 81, 155) {
		t.Fatalf("the narrow view's place on its canvas: %v %v", narea, ok)
	}
	nbrief := image.NewNRGBA(image.Rect(0, 0, 96, 160))
	for i := 0; i < len(nbrief.Pix); i += 4 {
		nbrief.Pix[i], nbrief.Pix[i+1], nbrief.Pix[i+2], nbrief.Pix[i+3] = 128, 128, 128, 255
	}
	nbriefPNG := filepath.Join(dir, "narrow-brief-2.png")
	if err := vmcWritePNG(nbriefPNG, nbrief); err != nil {
		t.Fatal(err)
	}
	nmk := image.NewNRGBA(nbrief.Rect)
	copy(nmk.Pix, nbrief.Pix)
	ncx, ncy := float64(narea.Min.X+59), float64(narea.Min.Y+75)
	for a := 0.0; a < 6.3; a += 0.005 {
		for d := -1.0; d <= 1.0; d++ {
			nmk.SetNRGBA(int(ncx+(6.5+d)*math.Cos(a)), int(ncy+(19+d)*math.Sin(a)), color.NRGBA{230, 20, 20, 255})
		}
	}
	nmarkupPNG := filepath.Join(dir, "narrow-markup.png")
	if err := vmcWritePNG(nmarkupPNG, nmk); err != nil {
		t.Fatal(err)
	}
	if got := vmcMarkupPartsOver(nmarkupPNG, nbriefPNG, nidsPNG, idsHex); !reflect.DeepEqual(got, []string{"Right_Part"}) {
		t.Errorf("a ring round the right part of a narrow view, on its brief-2, names %q", got)
	}
}
