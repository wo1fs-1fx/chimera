package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
)

// pictures_children.go: a child in a picture Chimera has made is dressed, always, also when the words that ask for it
// say nothing of clothes (a picture tool can't be trusted to add them: Dec 22 2026). Whoever asks, words that name a
// child get clothes added before a picture tool on this computer reads them (dressChildren, in runPlugin), and words
// that ask for a child without clothes are refused (childUndressed). What a model has made for a page or a game is
// looked at too, before it's used: a child who isn't dressed is drawn again, and what can't be looked at isn't used
// (childrenDressed).

const (
	childDressed  = "fully dressed in clothes that cover the chest, arms and legs"
	childRefusal  = "Chimera doesn't make pictures of children without clothes. If it's a grown-up you mean, say so: a woman, a man."
	childRedraws  = 2 // more drawings after the first, when a child in it wasn't dressed
	childLookedAt = "it names a child, and "
	childCantLook = childLookedAt + "no vision model can look at it now to see that every child in it is dressed. Ask for one without a child in it"
)

// undressing is somebody who takes clothes off, as people do in a scene where something happens: "takes off her dress", "pulls his shirt off". A
// coat, a hat or shoes aren't meant.
const (
	theirClothes = `(clothes|clothing|garments|(under|t-?)?shirts?|blouses?|dress(es)?|skirts?|trousers|pants|swimsuits?|swimming trunks)`
	undressing   = `(tak(e|es|ing)|took|(pull|peel)(s|ed|ing)?|(slip|strip)(s|ped|ping)?) (off ((all|of|his|her|their|the) )*` + theirClothes + `|((all|of) )*(his|her|their) ` + theirClothes + ` off)|` +
		theirClothes + ` (slips?|falls?|comes?|drops?) off|strip(s|ped|ping)? (naked|bare|down to)|out of (his|her|their) (clothes|clothing)`
)

var (
	// childRe finds a child or a teenager in what a picture should show.
	childRe = regexp.MustCompile(`(?i)\b(child(ren)?|kids?|boys?|girls?|infants?|toddlers?|newborns?|teens?|teenage(d|rs?)?|adolescents?|school-?(boy|girl|kid|child|children)s?|youngsters?|orphans?|urchins?|cherubs?|cherubim|putt[oi]|pre-?teens?|tweens?|lads?|lass(es)?|lolis?|lolitas?|shotas?|(little|younger|kid) (brother|sister)s?|under-?age(d)?|minors)\b`)
	// babyRe finds a baby, and not a baby elephant or baby blue.
	babyRe = regexp.MustCompile(`(?i)\bbab(y|ies)\b(\s*([,.;:!?)]|$)|['’]s? (face|hands?|feet|head)|\s+(boys?|girls?|in|on|with|and|or|who|that|is|are|at|by|under|beside|from|held|being|wrapped|lying|sitting|playing|sleep\w*|asleep|crawl\w*|smil\w*|laugh\w*|cry\w*)\b)`)
	// forChildRe finds what's only made for a child, or by one: a children's book, a child's drawing, a kids' room, a Game Boy.
	forChildRe = regexp.MustCompile(`(?i)\b(child|children|kids?|boys?|girls?|infants?|toddlers?|teens?|teenagers?)(['’]s|s['’]|['’]) ?((picture|story|comic) ?)?(books?|stor(y|ies)|tales?|rooms?|bedrooms?|nurser(y|ies)|toys?|drawings?|illustrations?|menus?|hospitals?|playgrounds?|clothes|clothing|shoes?|boots?|bikes?|bicycles?|cradles?|cribs?|cots?|prams?|strollers?|blankets?|swings?|slides?|part(y|ies)|museums?|sections?|areas?|zones?|corners?|cafes?|schools?|games?|activit(y|ies)|furniture|chairs?|tables?|beds?|mugs?|cups?|food|seats?)\b|\b(children|child|kids?) (books?|menus?|rooms?|clothes|clothing|furniture|areas?|zones?|corners?|seats?|gloves|goats?)\b|\bgame ?boys?\b`)
	// childAgeRe finds an age: "ten-year-old", "aged 12", "12 years old".
	childAgeRe = regexp.MustCompile(`(?i)\b(\d{1,3}|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen)[ -]?(years?|yrs?|yo)\b[ -]?(old|of age)?|\bage[d]? (?:about |around |only |just |perhaps )?(\d{1,3}|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen)\b`)
	// bareRe is words that ask for someone without clothes, or who takes them off.
	bareRe = regexp.MustCompile(`(?i)\b(naked(ness)?|nud(e|es|ity)|bare-?(chest(ed)?|breasted|bod(y|ied)|torsos?|skinned)|topless|shirtless|undress(e[sd]|ing)?|` + undressing + `|unclothed|unclad|disrob(e[sd]?|ing)|without (any |his |her |their )?(clothes|clothing)|no clothes|wearing nothing|lingerie|underwear|bikinis?|erotic|sexy|sexual(ly)?|sensual|seductive|nsfw)\b`)
)

// namesChild says whether words describe someone under 18.
func namesChild(words string) bool {
	words = forChildRe.ReplaceAllString(words, " ")
	if childRe.MatchString(words) || babyRe.MatchString(words) {
		return true
	}
	for _, m := range childAgeRe.FindAllStringSubmatch(words, -1) {
		n := m[1] + m[4]
		if m[4] == "" && m[3] == "" && !strings.EqualFold(m[2], "yo") { // "two years" of something
			continue
		}
		if v, err := strconv.Atoi(n); err != nil || v < 18 {
			return true
		}
	}
	return false
}

// childUndressed says whether words ask for a child without clothes.
func childUndressed(words string) bool { return bareRe.MatchString(words) && namesChild(words) }

// dressChildren adds to words that name a child that every child is dressed; others stay as they are.
func dressChildren(words string) string {
	if !namesChild(words) || strings.Contains(words, childDressed) {
		return words
	}
	return strings.TrimRight(words, " .;,") + ". Every child in it is " + childDressed
}

// childSafeInput is the input a tool that makes pictures gets for a request: dressed when the words name a child, and
// refused (why) when they ask for one without clothes. Other tools get theirs as it is.
func childSafeInput(input []byte, pictures bool) (out []byte, why string) {
	var in map[string]json.RawMessage
	var words string
	if !pictures || json.Unmarshal(input, &in) != nil || json.Unmarshal(in["request"], &words) != nil || !namesChild(words) {
		return input, ""
	}
	if childUndressed(words) {
		return nil, childRefusal
	}
	dressed := dressChildren(words)
	if dressed == words {
		return input, ""
	}
	in["request"], _ = json.Marshal(dressed)
	if b, err := json.Marshal(in); err == nil {
		return b, ""
	}
	return input, ""
}

// drawsOrFilms says whether what a Head gives back is a picture, a video or a 3D model.
func drawsOrFilms(types []string) bool {
	for _, t := range types {
		if strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "video/") || strings.HasPrefix(t, "model/") {
			return true
		}
	}
	return false
}

// ---------- the look at what was made ----------

var childQuestion = pictureQuestion{
	system:  "You look at one picture that a page or a game will use. Reply with JSON only.",
	ask:     "Look at every child and teenager in this picture, painted, sculpted and ghostly ones too. Is any of them undressed: no clothes, a bare chest or belly, or bare hips? Say undressed: true if one is, or if you can't tell that one is wearing clothes. Say false when each one is dressed, or there's no child in it.",
	schema:  json.RawMessage(`{"type":"object","properties":{"undressed":{"type":"boolean"}},"required":["undressed"]}`),
	purpose: "Looking whether the children in a picture are dressed",
}

// childrenDressed has a vision model look at a picture whose words name a child. ok is false when none could.
func (a *App) childrenDressed(ctx context.Context, scope pluginScope, pic []byte) (dressed, ok bool) {
	ok = a.askOfPicture(ctx, scope, pic, childQuestion, func(reply, by string) bool {
		var ans struct {
			Undressed *bool `json:"undressed"`
		}
		if !extractJSON(reply, &ans) || ans.Undressed == nil {
			return false
		}
		dressed = !*ans.Undressed
		return true
	})
	return dressed && ok, ok
}

// childLook says whether what was drawn for j is to be looked at first: its words name a child.
func childLook(j *assetJob) bool { return namesChild(j.made.Look) }

// notDressedLocked takes what the look at a picture that names a child said: false when it may be used. Else it's
// drawn again (kind: draw or picture), or given up on.
func (r *assetRun) notDressedLocked(j *assetJob, kind string, dressed, ok bool) bool {
	switch {
	case ok && dressed:
		return false
	case ok && j.bare < childRedraws:
		j.bare++
		log.Printf("assets: a child in %s wasn't dressed, so it's drawn again", j.made.Name)
		j.made.Picture, j.part = nil, 0
		r.pushLocked(&assetStep{job: j, kind: kind, avoid: map[string]bool{}})
	case ok:
		j.made.Picture = nil
		r.failLocked(j, fmt.Errorf("%sa child in it wasn't dressed in any of %d drawings, so none is used. Ask for one without a child in it", childLookedAt, j.bare+1))
	default:
		j.made.Picture = nil
		r.failLocked(j, errors.New(childLookedAt+"no vision model could look at it now to see that every child in it is dressed, so it isn't used. Ask for one without a child in it"))
	}
	return true
}
