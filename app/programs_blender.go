package main

// Blender in Chimera's words, for a chat that works in it (programs_chat.go): what its tools are called and do, and what a
// model needs to know to get somewhere with them. Its server's own names and words are for whoever programs with it. As of
// its server 1.0.1 and the add-on 1.0.3, tried on Dec 29 2026 with a Blender 5.2 without a window: there the two renders
// work, and nothing that needs a window does (the screenshots, moving the view).

import (
	"regexp"
	"strings"
)

var blenderWords = map[string]programWords{
	"get_objects_summary": {
		Name: "blender_list_objects", Also: []string{"get_scene_info"},
		What: "List what's in the scene that's open in Blender: its collections, and each object's name, type and parent, and whether it's hidden or selected. Look here first.",
		Mute: map[string]string{"selected": "false", "visible": "true", "hide_viewport": "false", "exclude": "false", "children": "none", "data_name": "*"},
		Do:   "list the scene", Now: "Looking at what's in Blender's scene…", Did: "Looked at what's in Blender's scene", Does: "lists what's in the scene"},
	"get_object_detail_summary": {
		Name: "blender_object_details", Also: []string{"get_object_info"},
		What: "Look closely at one object in Blender: where it is, its rotation, its scale, its size in metres, its modifiers and materials.",
		Args: map[string]string{"name": "The object's name, exactly as the scene has it."},
		Do:   "look at an object", Now: "Looking at an object in Blender…", Did: "Looked at `{name}` in Blender", Does: "looks closely at one object"},
	"execute_blender_code": {
		What: "Run Python (bpy) in the Blender the person has open: it's the only way to change the scene. One part of the work to a script. " +
			"To hear something back, print it, or put a dict in result, like result = {\"objects\": len(bpy.data.objects)}. When it goes wrong you're told at which line.",
		Args: map[string]string{"code": "The Python to run."},
		Do:   "run this script", Now: "Running a script in Blender…", Did: "Ran a script in Blender", Does: "runs scripts, asking you first"},
	"get_screenshot_of_area_as_image": {
		Name: "blender_screenshot", Also: []string{"get_viewport_screenshot"},
		What: "See a part of Blender's window as the person sees it now: its 3D view, unless you name another part.",
		Args: map[string]string{"area_ui_type": "Which part. VIEW_3D, the 3D view, is the default."},
		Fill: orchArgs{"area_ui_type": "VIEW_3D"},
		Do:   "take a picture", Now: "Taking a picture of Blender's window…", Did: "Took a picture of Blender's window", Does: "sees its 3D view"},
	"get_screenshot_of_window_as_image": {
		Name: "blender_window_screenshot",
		What: "See all of Blender's window as the person sees it now.",
		Do:   "take a picture", Now: "Taking a picture of Blender's window…", Did: "Took a picture of Blender's window", Does: "sees its window", For: []string{"screenshot window", "blender interface"}},
	"render_viewport_to_path": {
		Name: "blender_render",
		What: "Render the scene through its camera, with the scene's own render settings, and see the picture. While you build, keep the picture small and the samples few.",
		Args: map[string]string{"output_path": "A name for the picture, like \"look-1.png\"."},
		Fill: orchArgs{"output_path": "look.png"},
		Do:   "render the scene", Now: "Rendering in Blender…", Did: "Rendered the scene in Blender", Does: "renders the scene, asking you first"},
	"render_thumbnail_to_path": {
		Name: "blender_quick_render",
		What: "Render the scene through its camera, small and quick (320 pixels), and see the picture.",
		Args: map[string]string{"output_path": "A name for the picture, like \"small-1.png\"."},
		Fill: orchArgs{"output_path": "small.png"},
		Do:   "render a small picture", Now: "Rendering a small picture in Blender…", Did: "Rendered a small picture in Blender", Does: "renders a small picture, asking you first"},
	"search_api_docs": {
		Name: "blender_search_docs",
		What: "Search the documentation of Blender's Python, as this Blender has it: for when a name or an argument was wrong.",
		Args: map[string]string{"query": "A name, like \"primitive_cylinder_add\", or a few words."},
		Fill: orchArgs{"max_results": 4.0},
		Mute: map[string]string{"score": "*", "index": "*", "truncated": "false"},
		Do:   "search its documentation", Now: "Searching Blender's documentation…", Did: "Searched Blender's documentation for `{query}`", Does: "searches its Python documentation"},
	"get_python_api_docs": {
		Name: "blender_read_docs",
		What: "Read what the documentation of Blender's Python says of one thing.",
		Args: map[string]string{"identifier": "Its full name, like \"bpy.ops.mesh.primitive_cube_add\" or \"bpy.types.Material\"."},
		Mute: map[string]string{"found": "true", "examples": "none"},
		Do:   "read its documentation", Now: "Reading Blender's documentation…", Did: "Read of `{identifier}` in Blender's documentation", Does: "reads its Python documentation"},
	"search_manual_docs": {
		Name: "blender_search_manual",
		What: "Search Blender's manual: how something is done in Blender, and what a setting means.",
		Args: map[string]string{"query": "A few words."},
		Fill: orchArgs{"max_results": 4.0},
		Mute: map[string]string{"score": "*", "index": "*", "truncated": "false"},
		Do:   "search its manual", Now: "Searching Blender's manual…", Did: "Searched Blender's manual for `{query}`", Does: "searches its manual", For: []string{"manual"}},
	"get_blendfile_summary_missing_files": {
		Name: "blender_missing_files",
		What: "List the files the open Blender file uses that aren't there any more: pictures, libraries, fonts, sounds.",
		Do:   "look for missing files", Now: "Looking for files Blender misses…", Did: "Looked for files Blender misses", Does: "finds missing files", For: []string{"missing files", "missing file", "missing textures", "missing images"}},
	"get_blendfile_summary_path_info": {
		Name: "blender_file_info",
		What: "Where the open Blender file is saved, and whether it has changes that aren't.",
		Do:   "look at its file", Now: "Looking at Blender's file…", Did: "Looked at where Blender's file is saved", Does: "sees where its file is saved", For: []string{"file saved", "unsaved changes"}},
	"get_blendfile_summary_datablocks": {
		Name: "blender_file_contents",
		Do:   "look at its file", Now: "Looking at Blender's file…", Did: "Looked at what's in Blender's file", Does: "counts what's in its file", For: []string{"datablocks"}},
	"get_blendfile_summary_of_linked_libraries": {
		Name: "blender_linked_files",
		Do:   "look at its file", Now: "Looking at Blender's file…", Did: "Looked at the files Blender's is linked to", Does: "lists the files it's linked to", For: []string{"file linked", "files linked", "linked libraries", "linked library"}},
	"get_blendfile_summary_usage_guess": {
		Name: "blender_file_use",
		Do:   "look at its file", Now: "Looking at Blender's file…", Did: "Looked at what Blender's file is for", Does: "guesses what its file is for"},
	"get_screenshot_of_window_as_json": {
		Name: "blender_window_layout",
		Do:   "look at its window", Now: "Looking at Blender's window…", Did: "Looked at how Blender's window is laid out", Does: "sees how its window is laid out", For: []string{"window layout"}},
	"jump_to_tab_by_name": {
		Name: "blender_go_to_tab",
		Do:   "switch to another tab", Now: "Switching to another tab in Blender…", Did: "Switched to another tab in Blender", Does: "switches its tabs, asking you first", For: []string{"tab"}},
	"jump_to_tab_by_space_type": {
		Name: "blender_go_to_editor",
		Do:   "switch to another tab", Now: "Switching to another tab in Blender…", Did: "Switched to another tab in Blender", Does: "switches its tabs, asking you first"},
	"jump_to_view3d_object_by_name": {
		Name: "blender_go_to_object",
		Do:   "bring an object into view", Now: "Bringing an object into view in Blender…", Did: "Brought `{name}` into view in Blender", Does: "brings an object into view, asking you first", For: []string{"focus view", "zoom view"}},
	"jump_to_view3d_object_data_by_name": {
		Name: "blender_go_to_data",
		Do:   "bring an object into view", Now: "Bringing an object into view in Blender…", Did: "Brought `{name}` into view in Blender", Does: "brings an object into view, asking you first"},
}

// blenderThings are what people have built in Blender, by what they call it, and what's done to it: a message that asks for
// one of them to be made or changed is about the scene (programs_slips.go). One that's missing costs a model a reminder.
var blenderThings = regexp.MustCompile(`\b(?:` +
	`(?:house|hut|cabin|cottage|villa|castle|tower|church|temple|barn|shed|garage|building|skyscraper|shop|store|caf[eé]|bar|tavern|restaurant|hotel|office|school|library|museum|factory|workshop|station|bridge|tunnel|` +
	`room|bedroom|bathroom|kitchen|hall|corridor|hallway|corner|attic|basement|cellar|balcony|terrace|porch|interior|exterior|apartment|studio|stage|dungeon|treehouse|lighthouse|` +
	`scene|landscape|terrain|island|mountain|hill|valley|forest|garden|park|yard|street|road|town|village|river|lake|pond|waterfall|ocean|sky|sun|moon|planet|cloud|tree|plant|flower|bush|rock|stone|mushroom|` +
	`fence|gate|fountain|harbou?r|pier|wall|floor|ceiling|roof|door|window|staircase|column|pillar|beam|chimney|fireplace|arch|railing|handrail|tile|brick|frame|` +
	`table|chair|stool|sofa|armchair|desk|bed|bookcase|cupboard|cabinet|wardrobe|drawer|dresser|counter|sink|stove|oven|fridge|bathtub|shower|toilet|mirror|lamp|light|chandelier|candle|rug|carpet|curtain|blind|pillow|cushion|` +
	`blanket|clock|vase|pot|cup|mug|bottle|bowl|plate|painting|tv|television|computer|laptop|monitor|headboard|` +
	`car|truck|van|train|bike|bicycle|motorbike|ship|boat|plane|aircraft|airplane|helicopter|rocket|spaceship|robot|drone|machine|gear|wheel|sword|shield|axe|chest|crate|barrel|basket|toy|ball|statue|sculpture|sign|` +
	`flag|tent|umbrella|camera|guitar|piano|cake|donut|doughnut|character|person|animal|dog|cat|horse|bird|dragon|monster|dinosaur|skeleton|skull|` +
	`object|mesh|3d model|cube|sphere|cylinder|cone|torus|curve|shape|edge|leg|material|texture|shader|modifier|bevel|bone|rig|armature|animation|collection|viewport|background|shadow|unit)s?` +
	`|bench(?:es)?|couch(?:es)?|bus(?:es)?|box(?:es)?|cit(?:y|ies)|beach(?:es)?|(?:book)?shel(?:f|ves)|lea(?:f|ves)|stairs|grass|furniture|water|fog|smoke|fire|fish(?:es)?|sheep|fox(?:es)?|people|glass(?:es)?|lighting|scenery|torii)\b`)

// blenderFile is the file that's open in Blender, as something is said to be in it.
var blenderFile = regexp.MustCompile(`\b(?:in|into|to|from|of) (?:(?:the|my|this|that|a) )?(?:open )?(?:\.?blend(?:er)? (?:files?|project)\b|(?:file|project) (?:that's |i have )?(?:open )?in blender\b)`)

// blenderNote is what a chat's model is told of Blender: a few lines, since a small one follows no more. What they say is
// what models get wrong with it: all of a room in one script, sizes in centimetres, no look at what came of it, and after an
// error all of it once more, so that every chair stands there twice.
func blenderNote(called func(tool string) string) string {
	say := func(words string, tools ...string) string { // unless the chat lacks one of the tools it speaks of
		for _, t := range tools {
			if called(t) == "" {
				return ""
			}
			words = strings.Replace(words, "%", called(t), 1)
		}
		return words
	}
	parts := []string{
		"You work in Blender, which is open on the person's computer, in the scene they see there. " + say("Look first: % lists what's in it. ", "get_objects_summary") +
			say("Only % changes anything there: code you just write in your reply does nothing.", "execute_blender_code"),
		"Build in small steps, one part to a script: the floor and the walls, then a table, then its chairs. Blender counts in metres and z is up: give things their real size (a door is 2 m high, a table 0.75 m) and stand them on the floor, z = 0. Name everything you make, and find it again by that name.",
	}
	look := "After each step look at a picture of it, and put right what looks wrong before you go on"
	view, small := say("% shows the 3D view", "get_screenshot_of_area_as_image"), say("% what the scene's camera sees", "render_thumbnail_to_path")
	if small == "" {
		small = say("% what the scene's camera sees", "render_viewport_to_path")
	}
	switch {
	case view != "" && small != "":
		look += ": " + view + ", " + small
	case view+small != "":
		look += ": " + strings.Replace(view+small, " what the scene's", " shows what the scene's", 1)
	}
	return strings.Join(append(parts, look+".",
		"When a script goes wrong you're told the line. What stands before it was done, so mend that line and go on from there: all of it once more would make things twice. Leave what was in the scene before you as it is, unless the person asks for it to change."), "\n\n")
}
