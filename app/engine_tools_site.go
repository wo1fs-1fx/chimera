package main

// check_site (tool set 12, Dec 22 2026): the walk through a site's pages (page_walk.go) as an engine's
// tool. One call goes through every page of the chat's folder the way a careful visitor would and gives
// back what's wrong, where a model had opened each page at one size, looked at its picture and found it good.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
)

func (ts *toolSet) checkSite(ctx context.Context, a toolArgs) (string, string, bool) {
	const couldnt = "Couldn't walk through the pages"
	if ts.folder == "" {
		return "This chat has no folder yet, so there are no pages to walk through: write them with write_file first (that makes the chat its folder).", couldnt + ": the chat has no folder", true
	}
	raw := a.Paths
	if len(raw) == 0 && strings.TrimSpace(a.Path) != "" {
		raw, _ = json.Marshal([]string{a.Path})
	}
	asked, err := wordList(raw)
	if err != nil {
		return "paths has to be a list of pages in the chat's folder, like [\"index.html\", \"world.html\"]. Leave it out for every page there.", couldnt, true
	}
	var pages []string
	for _, p := range asked {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		p, _, _ = strings.Cut(p, "#")
		full, rel, err := ts.where(p)
		if err != nil {
			return err.Error(), couldnt, true
		}
		st, err := os.Stat(full)
		switch {
		case err != nil:
			return fmt.Sprintf("`%s` can't be opened: %v", rel, err), couldnt, true
		case st.IsDir():
			for _, in := range sitePages(full) {
				if in = path.Join(rel, in); !slices.Contains(pages, in) {
					pages = append(pages, in)
				}
			}
		case !isPageFile(rel):
			return fmt.Sprintf("`%s` isn't a page: check_site walks through .html files.", rel), couldnt + ": not a page", true
		case !slices.Contains(pages, rel):
			pages = append(pages, rel)
		}
	}
	if len(pages) == 0 {
		pages = sitePages(ts.folder)
	}
	if len(pages) == 0 {
		return "There's no .html page in the chat's folder to walk through.", couldnt + ": there are none", true
	}
	s := walkSite(ctx, ts.folder, pages, ts.webBefore || ts.webSeen, ts.say)
	if ctx.Err() != nil {
		return "Stopped.", "Stopped walking through the pages", true
	}
	if s.Why != "" {
		return s.told(), couldnt + ": " + s.Why, true
	}
	n := len(s.joined())
	shown := fmt.Sprintf("Walked through %s: %s to fix", countOf(len(s.Pages), "page", "pages"), countOf(n, "thing", "things"))
	end := "\nFix them: one that every page has usually sits in the shared style sheet or script, where one change does it. Then walk through again. " +
		"This measures and presses; how the pages look and read it can't tell, so look at them with check_page too."
	if n == 0 {
		shown = fmt.Sprintf("Walked through %s: nothing to fix", countOf(len(s.Pages), "page", "pages"))
		end = "\nThat's what can be measured: how the pages look and read is yours to judge, with check_page."
	}
	if n := ts.assets.canPaint(); n > 0 {
		if wants := s.wantsPictures(); wants != "" {
			end += fmt.Sprintf("\nPictures the site could do with: %s. make_assets has them painted in its look, in about half a minute each while you go on (kind picture, %d more in this reply).", wants, n)
		}
	}
	read := ts.proofread(s, a.Proofread)
	if strings.Contains(read, "\n- ") {
		shown += "; another computer reads their words through"
	}
	return capResult(s.told() + end + read), shown, false
}

// picsFill is how many places on a site pictures fill before it counts how few they are.
const picsFill = 8

// wantsPictures is where a site has room for pictures of its own ("" for none): people or places told of in words
// alone (two judges took such cards for missing portraits), a few pictures cut up to fill the whole site (Dec 22
// 2026: one site filled 20 places with three landscapes, and showed its four characters by corners of them), and a
// picture shown twice.
func (s siteWalk) wantsPictures() string {
	var wants []string
	for _, c := range s.Cast[:min(len(s.Cast), 3)] {
		more := ""
		if c.N > len(c.Names) {
			more = fmt.Sprintf(" and %d more", c.N-len(c.Names))
		}
		wants = append(wants, fmt.Sprintf("`%s` tells of “%s”%s in words alone", c.page, strings.Join(c.Names, "”, “"), more))
	}
	places := 0
	for _, n := range s.pics {
		places += n
	}
	if places >= picsFill && places >= 3*len(s.pics) {
		wants = append(wants, fmt.Sprintf("%s %d places on %s, where people and places could each have their own",
			map[bool]string{true: "one picture fills", false: fmt.Sprintf("the same %d pictures fill", len(s.pics))}[len(s.pics) == 1], places, countOf(s.picsOn, "page", "pages")))
	} else if slices.ContainsFunc(s.Faults, func(f walkFault) bool { return f.Kind == "twice" }) {
		wants = append(wants, "a picture is shown twice where another could be")
	}
	return strings.Join(wants, "; ")
}

// engineToolDefsSite is tool set 12 (Dec 22 2026, from the overnight tests): set 11's sixteen, the same bytes
// but for start_jobs', which says what the other models are good for and that a job's page comes back walked
// through (job_mend.go), edit_file's, which takes several changes at once, and check_page's, which can have the
// page's code read through (code_read.go), and make_assets', which makes pictures for a page (assets_picture.go);
// and check_site. Fixed from its first release, like the others.
var engineToolDefsSite = addDef(swapDefs(engineToolDefsSteps, map[string]string{"start_jobs": startJobsWholeDef, "edit_file": editFileManyDef, "check_page": checkPageReadDef, "make_assets": makeAssetsPageDef}), checkSiteDef)

// engineToolDefsSeesSite is set 12 for a chat whose engine sees pictures.
var engineToolDefsSeesSite = swapDefs(engineToolDefsSite, map[string]string{"look_at": lookAtPDFSeeingDef, "check_page": checkPageReadSeeingDef})

// checkPageReadDef is set 11's check_page with read_code; checkPageReadSeeingDef the same for an engine that sees.
var checkPageReadDef, checkPageReadSeeingDef = withReadCode(checkPageStepsDef), withReadCode(checkPageStepsSeeingDef)

func withReadCode(def string) string {
	const end, typed = `},"required":["path"]}}}`, `type text in the field at on, in place of what it holds;`
	def = strings.Replace(def, typed, strings.TrimSuffix(typed, ";")+` (in a drop-down list, the words of the one to pick);`, 1)
	return strings.TrimSuffix(def, end) + `,"read_code":{"type":"boolean","description":"Have a model on another of the person's computers read the page's own code through while you go on, as a tester would: for rules it doesn't always keep, places and moments that break it, and code that never does anything. job_results gives what it finds, with the lines. Default: done by itself the first time a page that's mostly script, like a game or a tool, runs without errors, and again when much of its code is new."}` + end
}

// addDef is a set's definitions with one more at their end.
func addDef(defs json.RawMessage, def string) json.RawMessage {
	return json.RawMessage(strings.TrimSuffix(string(defs), "\n]") + ",\n" + def + "\n]")
}

const (
	makeAssetsPageDef = `{"type":"function","function":{"name":"make_assets","description":"Have Chimera make pictures for a page, or models and pictures for a game, on the person's computers while you go on: a page's pictures (kind picture: people, places, things, scenes, textures, in the page's own look), and for a game rigged, animated characters, weapons, vehicles, objects, plants, the ground and the sky, each from words. A picture takes about half a minute and a model minutes, several at once, so it answers at once with the path each file will have in this chat's folder and what it will hold: write the page or the game meanwhile, against those paths, and call asset_status before you check a page that loads them. A page built from a few given pictures gets poor when it shows them again and again: have pictures made for the parts that have none of their own. Not of a real product, place or person: a made-up picture would misstate it, so the person's own pictures go there. How many it can make is the chat's Detail, and what goes past it is left out: name what matters most first.","parameters":{"type":"object","properties":{"assets":{"type":"array","description":"What to make: everything the page or the game needs, in one call, as soon as you know it: the other computers have nothing to do while you design.","items":{"type":"object","properties":{"name":{"type":"string","description":"A short name it's saved by, like \"marine\" or \"harbour-dusk\"."},"kind":{"type":"string","enum":["picture","character","weapon","vehicle","object","plant","ground","sky"]},"look":{"type":"string","description":"What it looks like. A picture: two or three full sentences: who or what is in it and what they look like, what they do, where, from how near. How it's painted goes in style, not here. No writing, signs or logos in it: they come out wrong. Give the age of anyone in it under 18: they're always drawn fully dressed. A model: a few words, like \"a rusty wrecked sedan\". A character: a person or creature standing, nothing in its hands."},"shape":{"type":"string","enum":["wide","landscape","square","portrait","tall"],"description":"A picture's shape: wide (1536 × 640), landscape (1344 × 768, the default), square (1024 × 1024), portrait (832 × 1216) or tall (768 × 1344)."},"size":{"type":"number","description":"A model's longest side in metres (a plant: its height). Not for pictures, characters, the ground or the sky."},"shelf":{"type":"string","description":"The id of a model on Chimera's shelf, to use it again instead of making it."}},"required":["name","kind","look"]}},"style":{"type":"string","description":"With pictures: how all of them are painted, said once for the whole page, so that they look like one set and like the person's own (each is made alone and knows nothing of the others). The medium first, in a few words (\"Dark Romantic oil painting\", \"Flat two-colour screen print\"), then a semicolon and the palette, the light, the texture and the mood."}},"required":["assets"]}}}`
	startJobsWholeDef = `{"type":"function","function":{"name":"start_jobs","description":"Give jobs to models on the person's other computers and go on working while they do them: it answers at once, each computer does one job at a time, and job_results gives each answer as soon as it's there. Use it to split big work into whole pieces that can be made alone from a written brief, such as each page of a site, a module, a data file, a long text or each piece of a Blender model, while you do the main part. Start them as soon as what they have to fit is written down, not once your own part is done. The other models see only a job's words and the files you send with it (no pictures, not this chat), so give each one the names, sizes, units and places its part has to fit, and don't ask them how something looks. A page (.html) a job saves is opened here at every size and used before you get it, and its writer fixes what's wrong with it. A job can also read every page's words at the end for names, numbers and facts that don't agree. Jobs still going when your reply ends go on, and your next reply has what they give back. Called with no jobs, it lists the computers that can take some, with their models, their speeds, how jobs went there and how each thinks.","parameters":{"type":"object","properties":{"jobs":{"type":"array","description":"The jobs, all that can be done at the same time.","items":{"type":"object","properties":{"name":{"type":"string","description":"A short name for it, like \"lion-head\"."},"task":{"type":"string","description":"The whole job, with everything the other model needs to know."},"files":{"type":"array","items":{"type":"string"},"description":"Text files from this chat's folder to send with it, by path, like a brief every part has to follow."},"save_as":{"type":"string","description":"Where to save the file it writes, in this chat's folder, like \"heads/lion.py\": you don't have to write it out again. Text files only. Leave it out to get its answer as words."},"computer":{"type":"string","description":"Which computer, by its name. Default: shared out over the free ones, where jobs have gone quickest first."},"model":{"type":"string","description":"Which of its models. Default: its best one."},"think":{"type":"string","description":"How much its model thinks before it answers: \"off\", or a level such as \"low\", \"medium\" or \"high\" (a model without that level gets the nearest it has). Thinking takes a job several times as long: ask for it where the work has to be reasoned out, like finding what's wrong with something or planning it, not where a full brief only has to be written out. Default: as little as it can on an engine another computer lends, and a model's own setting on the rest."}},"required":["name","task"]}}},"required":["jobs"]}}}`
	editFileManyDef   = `{"type":"function","function":{"name":"edit_file","description":"Change one or several parts of a text file in this chat's folder: it finds old_string in the file and puts new_string in its place, so a fix doesn't mean writing the whole file again. Several changes to one file go in one call, in edits. old_string has to match the file's text exactly, spaces and line breaks included, and be found once (take in a line or two around it until it is), unless replace_all is set. Chimera keeps the version it changes, so the person can get it back.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The file's path in the chat's folder, like \"src/main.js\"."},"old_string":{"type":"string","description":"The text to change, exactly as it is in the file now."},"new_string":{"type":"string","description":"What to put in its place (empty to delete it)."},"replace_all":{"type":"boolean","description":"Change every place old_string is found, not just one. Default false."},"edits":{"type":"array","description":"Several changes to make in this file at once, in order, instead of old_string and new_string. The ones that fit are made, and you're told of any that doesn't.","items":{"type":"object","properties":{"old_string":{"type":"string"},"new_string":{"type":"string"},"replace_all":{"type":"boolean"}},"required":["old_string","new_string"]}}},"required":["path"]}}}`
	checkSiteDef      = `{"type":"function","function":{"name":"check_site","description":"Walk through the pages of a website in this chat's folder as a careful visitor would, in a hidden Chrome on this computer: it scrolls each page through, looks at it at ten widths from a small phone to a wide screen, presses its buttons, sends its forms empty and then filled in, and follows its links and menus. It lists what's wrong, the worst first, with the page, the element and the measurements: pages wider than a phone's screen, words and buttons cut off or out of reach, scripts that break when something is pressed, forms that can't be sent, links that go nowhere, words nobody can read, parts no style reaches, markup showing as words. One call does what opening every page at every size would, about 10 seconds a page. How the pages look it can't tell: check_page shows you. Use it once the pages are written, and again after fixing what it found. The first time, a model on another of the person's computers, if one can, also reads all the pages' words through meanwhile for facts, names and numbers that don't agree and promises a page doesn't keep: job_results gives what it finds.","parameters":{"type":"object","properties":{"paths":{"type":"array","items":{"type":"string"},"description":"Only these pages, by their paths in the chat's folder. Default: every .html page there."},"proofread":{"type":"boolean","description":"true has the words read through again, once you've changed much of them; false doesn't have them read. Leave it out to have it done the first time."}},"required":[]}}}`
)
