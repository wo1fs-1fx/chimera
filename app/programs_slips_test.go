package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A small model that writes the script into its answer, or says that it can't work in Blender, is told to call the tool.
func TestASmallModelIsToldToWorkInBlender(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	openBlender(t, a, "window")
	person(t, a, yesFor("chat"))
	script := "Here's a script for the Scripting tab:\n\n```python\nimport bpy\nbpy.ops.mesh.primitive_cube_add()\n```"
	o.next(toolsSay(script), callsTool("execute_blender_code", `{"code":"import bpy\nadd(\"Table\")"}`), toolsSay("It's there."))
	_, reply := send(chatReq{Message: "Build a table.", Model: "tiny:4b", Here: true, WorkIn: []string{"blender"}})
	if p := reply.Rounds[0].PickUp; !strings.HasPrefix(p, undoneMark) || !strings.Contains(p, "the script in your answer didn't run") || !strings.Contains(p, "Call execute_blender_code now") || reply.Content != "It's there." {
		t.Errorf("a script in its answer: %q, %q", p, reply.Content)
	}
	o.next(toolsSay("I'm sorry, but I can't directly work in Blender for you."), callsTool("blender_list_objects", `{}`), toolsSay("A cube."))
	_, reply = send(chatReq{Message: "What's in my scene?", Model: "tiny:4b", Here: true, WorkIn: []string{"blender"}})
	if p := reply.Rounds[0].PickUp; !strings.HasPrefix(p, cantMark) || !strings.Contains(p, "Blender is open on the person's computer") || !strings.Contains(p, "Call blender_list_objects now") {
		t.Errorf("one that says it can't: %q", p)
	}
	// One that only looked, or whose script broke, and says that it's built all the same.
	o.next(callsTool("blender_list_objects", `{}`), toolsSay("I've added a table beside the cube."), callsTool("execute_blender_code", `{"code":"import bpy\nadd(\"Table\")\nSpecular\nadd(\"Leg\")"}`), toolsSay("Done, it has four legs."))
	_, reply = send(chatReq{Message: "Build a table.", Model: "tiny:4b", Here: true, WorkIn: []string{"blender"}})
	if p := reply.Rounds[1].PickUp; !strings.HasPrefix(p, undoneMark) || !strings.Contains(p, "your calls only looked, and nothing was changed in Blender. Call execute_blender_code now") {
		t.Errorf("one that only looked: %q", p)
	}
	o.next(callsTool("execute_blender_code", `{"code":"import bpy\nadd(\"Table\")\nSpecular\nadd(\"Leg\")"}`), toolsSay("The table is ready, with its legs."), callsTool("execute_blender_code", `{"code":"import bpy\nadd(\"Leg\")"}`), toolsSay("Now it is."))
	_, reply = send(chatReq{Message: "Build a table.", Model: "tiny:4b", Here: true, WorkIn: []string{"blender"}})
	if p := reply.Rounds[1].PickUp; !strings.Contains(p, "your last script went wrong in Blender, and what comes after that line wasn't done. Call execute_blender_code now") || reply.Content != "Now it is." {
		t.Errorf("one whose script broke: %q, %q", p, reply.Content)
	}
	// One that says so once more all the same: the person is told, but not when a script that broke had done some of it.
	const untrue = "Nothing in Blender was changed in this reply, whatever tiny:4b says of it."
	o.next(toolsSay("I've added a table to your scene."), toolsSay("The table has been added."))
	if _, reply = send(chatReq{Message: "Build a table.", Model: "tiny:4b", Here: true, WorkIn: []string{"blender"}}); reply.Note != untrue {
		t.Errorf("one that goes on claiming it: %q", reply.Note)
	}
	o.next(callsTool("execute_blender_code", `{"code":"import bpy\nadd(\"Table\")\nSpecular"}`), toolsSay("The table is ready."), toolsSay("The table is ready."))
	if _, reply = send(chatReq{Message: "Build a table.", Model: "tiny:4b", Here: true, WorkIn: []string{"blender"}}); reply.Note != "" {
		t.Errorf("one whose script did some of it: %q", reply.Note)
	}
	// What a script did before it broke may be looked at again each time.
	looks := func() toolsReply { return callsTool("blender_list_objects", `{}`) }
	var tries []toolsReply
	for i := range 5 {
		tries = append(tries, callsTool("execute_blender_code", fmt.Sprintf(`{"code":"import bpy\nadd(\"Part %d\")\nSpecular"}`, i)), looks())
	}
	o.next(append(tries, toolsSay("It didn't work."))...)
	_, reply = send(chatReq{Message: "Build a table.", Model: "tiny:4b", Here: true, WorkIn: []string{"blender"}})
	for i, r := range reply.Rounds {
		if c := r.Calls[0]; i%2 == 1 && (c.Error || !strings.Contains(c.Result, fmt.Sprintf("Part %d", i/2))) {
			t.Errorf("look %d: %s", i/2+1, c.Result)
		}
	}
	names := []string{"blender_list_objects", "execute_blender_code"}
	for _, c := range []struct {
		asked, says  string
		called, made bool
		tools        []string
		want         string
	}{
		{"Build a table.", "I've added a table to your scene.", false, false, names, "execute_blender_code"},
		{"Furnish the living room.", "Done!", false, false, names, "execute_blender_code"},
		{"List what's in the scene.", "There's a cube.", false, false, names, "blender_list_objects"},
		{"Build a table.", "How big should it be?", false, false, names, ""},
		{"Build a table.", script, true, false, names, "execute_blender_code"},
		{"Build a table.", script, true, true, names, ""},
		{"Write a script that builds a table.", script, false, false, names, ""},
		{"How do I bevel an edge in Blender?", "Press Ctrl+B.", false, false, names, ""},
		{"Write me a poem.", "Roses are red.", false, false, names, ""},
		{"Make a page about foxes.", "It's done.", false, false, append([]string{"write_file"}, names...), ""},
		{"Add a table in Blender.", "It's done.", false, false, append([]string{"write_file"}, names...), "execute_blender_code"},
	} {
		l, got := newProgramLoop(c.asked, c.tools), ""
		if l.tooSoon(c.says, c.called, c.made) {
			got = l.call
		}
		if got != c.want {
			t.Errorf("%q, %q: %q", c.asked, c.says, got)
		}
	}
	wrong := ToolCall{Name: "execute_blender_code", Error: true, Shown: "Ran a script in Blender (4 lines): it went wrong at line 3 (KeyError)"}
	shut := ToolCall{Name: "blender_list_objects", Error: true, Shown: "Couldn't list the scene in Blender" + programShut}
	for _, c := range []struct {
		did  []ToolCall
		says string
		made bool
		want bool
	}{
		{[]ToolCall{wrong}, "I've built the table and its legs.", false, true},
		{[]ToolCall{wrong}, "I've built the table and its legs.", true, true},
		{[]ToolCall{wrong}, "I built the table, but the lamp didn't work: its name is wrong.", true, false},
		{[]ToolCall{wrong, {Name: "execute_blender_code"}}, "I've built the table and its legs.", true, false},
		{[]ToolCall{wrong, {Name: "blender_list_objects"}}, "I've built the table and its legs.", true, true},
		{[]ToolCall{{Name: "blender_list_objects"}}, "There's a cube in the scene, a camera and a light.", false, false},
		{[]ToolCall{{Name: "blender_list_objects"}}, "All done! The table is in place.", false, true},
		{[]ToolCall{shut}, "Here's what I'd run:\n```python\nimport bpy\n```\nOpen Blender first.", false, false},
		{[]ToolCall{shut}, "I've built the table.", false, false},
		{[]ToolCall{shut, {Name: "blender_list_objects"}}, "I've built the table.", false, true},
	} {
		l := newProgramLoop("Build a table with four legs.", names)
		for _, d := range c.did {
			l.did(d)
		}
		if got := l.tooSoon(c.says, true, c.made); got != c.want {
			t.Errorf("after %d calls, made %v, %q: %v", len(c.did), c.made, c.says, got)
		}
	}
	// A no isn't argued with, and what's said to have changed in Blender isn't taken for a file.
	loop := func(asked string) *ollamaLoop {
		return newOllamaLoop(EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}, asked, append([]string{"read_file", "edit_file"}, names...)...)
	}
	no, says := loop("Build a table in Blender."), "Here it is, to run yourself:\n```python\nimport bpy\n```"
	if !no.tooSoon(says) {
		t.Error("a script in the answer isn't noticed")
	}
	no.did(ToolCall{Name: "execute_blender_code", Args: json.RawMessage(`{"code":"x"}`), Error: true, Shown: "Didn't run this script in Blender: you said no"})
	if no.tooSoon(says) {
		t.Error("asked again after a no")
	}
	looked := loop("Add a table to the scene in my file in Blender.")
	looked.did(ToolCall{Name: "blender_list_objects"})
	if !looked.wants {
		t.Fatal("not a message that could be about a file")
	}
	if got := looked.claimsMore("There's a cube in the file, and I've added a table beside it."); got != "" {
		t.Errorf("it's told to edit a file: %q", got)
	}
	if newProgramLoop("Build a table.", []string{"read_file"}) != nil {
		t.Error("a chat that works in no program is watched for one")
	}
}

// A model that answers rightly in words isn't sent into Blender: they asked for a plan, a list or an opinion, or for something
// this chat may not do. An order to run a script would have it change their scene, or delete files, with nobody asked.
func TestNoModelIsSentIntoBlenderForNothing(t *testing.T) {
	const script = "Here:\n\n```python\nimport bpy\nbpy.ops.mesh.primitive_cube_add()\n```"
	for _, c := range []struct {
		asked, says string
		looked      bool
	}{
		{"Make a plan first.", "First the floor and the walls, then the bed at the north wall, then the lamp.", false},
		{"Make a plan first.", "This is how I'd begin with the floor. " + script, false},
		{"Give me a list of furniture a kitchen needs.", "A table, four chairs, a counter, a fridge and an oven.", false},
		{"Create a plan for a house interior: living room and kitchen.", "The living room lies south, and the kitchen beside it.", false},
		{"Build the room, but make a plan first.", "First the floor, then the walls, then the bed.", false},
		{"Don't build anything yet, just tell me how you'd light the room.", "With one warm lamp in the corner.", false},
		{"I'd like a round table, but don't build anything yet.", "A round one would suit the room.", false},
		{"Build a table and tell me what you think of oak.", "Oak is hard, and it lasts.", false},
		{"Remind me what we did so far.", "We built a table and four chairs.", false},
		{"Take a look at the room and tell me what you think.", "The lamp is placed low over the table. Otherwise it's a calm room.", true},
		{"Go through the room and tell me what you'd improve.", "The sofa is rotated away from the window.", true},
		{"Look at the table and fix what's wrong with it.", "The legs are set at the corners and it stands on the floor.", true},
		{"What is 4.2 times 5.1?", "It's 21.42.", false},
		{"Delete the old renders in my Downloads folder.", "I'm not able to do that from this chat: here I only work in Blender.", false},
		{"Delete the old renders in my Downloads folder.", "They're deleted.", false},
		{"Delete everything in the scene.", "That takes away all 120 objects, and there's no way to undo it from here.", false},
		{"Delete everything in the scene.", "That's 120 objects, the tower and its rig among them.", false},
		{"Delete everything in the scene.", "Sure, I'll delete all 120 objects. Careful: they're gone for good then.", false},
		{"What's in my Downloads folder?", "I can't access your files from here.", false},
		{"Find my lease.", "I don't have access to your files, only to Blender.", false},
		{"Add eggs to my shopping list.", "I can't open your shopping list, I only work in Blender.", false},
		{"Clear the chat.", "Sure, a fresh start.", false},
		{"Move the meeting to Friday.", "Friday it is.", false},
		{"Build a table.", "I can't: that needs a wood I don't know. Pick one.", false},
		{"Build a table.", "There's one already, beside the cube.", false},
		{"Build a table.", "I'd run this. Shall I go ahead?\n\n```python\nimport bpy\n```", false},
	} {
		l := newOllamaLoop(EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}, c.asked, blenderChatTools...)
		if c.looked {
			l.did(ToolCall{Name: "blender_list_objects", Args: []byte(`{}`), Shown: "Looked at what's in Blender's scene"})
		}
		if l.tooSoon(c.says) {
			t.Errorf("%q, %q: %s", c.asked, c.says, l.undoneLine())
		}
		if l.saidItCant(c.says) {
			t.Errorf("%q, %q: %s", c.asked, c.says, l.cantLine(c.says, blenderChatTools))
		}
	}
	// And none is sent to a tool this chat doesn't have: not to look for the file, nor to change it.
	for asked, says := range map[string]string{"What's in my Downloads folder?": "There are three files in it.", "Add eggs to my shopping list.": "I've added eggs to your shopping list, the file is updated.",
		"Rename the photos in my Pictures folder.": "The files have been renamed."} {
		l := newOllamaLoop(EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}, asked, blenderChatTools...)
		line := ""
		if l.tooSoon(says) {
			line = l.undoneLine()
		} else if claim := l.claimsMore(says); claim != "" {
			line = l.claimLine(claim, blenderChatTools)
		}
		for _, no := range []string{"list_files", "search_files", "edit_file", "write_file", "organize_files", "execute_blender_code"} {
			if strings.Contains(line, no) {
				t.Errorf("%q, %q: it's told to call %s: %s", asked, says, no, line)
			}
		}
	}
	// With this computer's tools beside Blender's they do what's theirs.
	l := newOllamaLoop(EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}, "What's in my Downloads folder?", append([]string{"list_files"}, blenderChatTools...)...)
	if says := "I can't access your files from here."; !l.saidItCant(says) || !strings.Contains(l.cantLine(says, append([]string{"list_files"}, blenderChatTools...)), `call list_files with path "~/Downloads"`) {
		t.Error("a chat that may use this computer isn't told that it can look")
	}
}

// What it does ask for there is read from its words: something to be made for sure, when it's a thing that people build in
// Blender; perhaps, when it might be meant otherwise; something to be looked at; or nothing.
func TestWhatAMessageAsksOfBlender(t *testing.T) {
	read := func(s string) string {
		switch a := asksThere(&ownPrograms[0], s); {
		case a.makes && a.sure:
			return "makes"
		case a.makes:
			return "perhaps"
		case a.looks:
			return "looks"
		}
		return "nothing"
	}
	for want, messages := range map[string][]string{
		"makes": {"Build a table.", "hey can u build me a little log cabin with a chimney", "ok now put a rug under the coffee table", "Make the walls a warm off-white and the floor dark oak", "please model a simple coffee mug with a handle",
			"Could you make the room 1 metre longer?", "Replace the lamp with a chandelier.", "Build a rocket on a launch pad, with a tower beside it. Keep it low-poly.", "Put the camera in the corner so that you see the whole room, then render it.",
			"raise the table by 5 cm", "I'd like a round table with four chairs in the middle of the room.", "Remove the second lamp, it's in the way.", "can you please add a door to the left wall?", "Create a bed with a headboard, two pillows and a blanket. No textures needed.",
			"we want a bigger window on the north side", "Build the walls 2.5 m high and 10 cm thick.", "Hide the roof so I can see inside.", "Delete all the lights and add one big softbox.", "Build me a treehouse!", "Take the lamp away.", "Clean up the scene.",
			"Build a house interior with a living room and a kitchen. Don't add a ceiling, so I can look in.", "Build a small living room, about 4 by 5 metres. Nothing should float. Don't stop until all of it is there, and save the file when done.",
			"Create a cozy cabin interior. Use the image as a guide to the area, and render it from the camera.", "Build the house from the plan above.", "Remove the lamp from the ceiling.", "Add a table in my Blender file.", "Make the armchair a bit shorter.",
			"Make it brighter.", "the sofa is too big. make it 20% smaller", "Rotate it a little to the left.", "Render it.", "Can you add four chairs around the table?", "Can you please add chairs around the table?"},
		"perhaps": {"Fix it.", "Move it to Friday.", "Make it 3 times as funny.", "Delete it.", "Move the meeting to Friday.", "Clear the chat.", "Create an account for me.", "Make a quiz about Blender for me.", "Turn the volume down.", "Split the work into phases."},
		"looks":   {"List what's in the scene.", "Take a look at the room and tell me what you think.", "Have a look at my model and see if it's fine for printing.", "Show me what's in the kitchen collection.", "check the size of the table", "Describe the scene to me."},
		"nothing": {"What do you think of the colours?", "Is there a lamp in the room already?", "Give me five ideas for a sci-fi corridor.", "Give me a shopping list for a room like that.", "Make me a step-by-step plan, we'll go through it together.",
			"Create a brief for the kitchen, half a page.", "Before you change anything, ask me.", "don't touch the scene, just tell me what style it is", "Explain how array modifiers work.", "Suggest a colour scheme for the bedroom.", "How would you light a night scene?",
			"Make a guess how long that would take.", "Add those three numbers for me.", "Move my invoices to the archive folder.", "Delete everything in ~/Desktop/old renders.", "Clean up my desktop.", "Copy the text to the clipboard.", "Remove the duplicates from my photo library.",
			"Change the name of the file chair.blend to armchair.blend.", "Delete my .blend file.", "Open the render in Preview.", "Create a name for the café.", "Not yet! First show me what you'd do.", "I want to know what the scene weighs in polygons.", "I need more time to decide.",
			"We need to talk about the budget.", "I'd like to see the plan again.", "Hold on, don't delete anything.", "What if we moved the table?", "Make a table comparing the two layouts.", "Put this in a table: bed 2.0, lamp 1.6, sofa 2.2", "Create a password for my account.",
			"Export a list of the objects to a spreadsheet.", "Make your answers shorter.", "Make it shorter.", "Add me to the list.", "Delete the last message.", "Change your answer.", "Put it in your own words.", "Design ideas for the kitchen?", "Write a script that builds a table.",
			"See you tomorrow.", "Reduce the plan to three steps.", "Paint me a picture of a cat.", "Create a character for my novel: her name, her past and her fears.", "Never delete anything without asking me.", "Is a table 90 cm high too high?",
			"Remove the lamp from the list.", "Take the chair out of your last message.", "Group the chairs by price in your overview.", "Can you build houses?", "Could you also add textures and lights?", "Build the room, but make a plan first."},
	} {
		for _, s := range messages {
			if got := read(s); got != want {
				t.Errorf("%q: %s, not %s", s, got, want)
			}
		}
	}

	// Where it isn't sure a false claim is put right, but with no call to make: "Clear the chat" would have the scene cleared.
	// Nothing is said of an answer in words.
	l := newProgramLoop("Clear the chat.", blenderChatTools)
	if l.tooSoon("Sure, a fresh start.", false, false) {
		t.Errorf("an answer in words: %s", l.undoneLine())
	}
	for says, called := range map[string]bool{"Done! The chat has been cleared.": false, "I've cleaned it all up and removed the rest.": true, "Here it is:\n```python\nimport bpy\n```": false} {
		if !l.tooSoon(says, called, false) {
			t.Fatalf("%q says that it did something", says)
		}
		if line := l.undoneLine(); !strings.HasPrefix(line, claimMark+" in Blender: ") || !strings.Contains(line, "Answer them again, and say plainly what's done and what isn't") || strings.Contains(line, "execute_blender_code") {
			t.Errorf("%q: it's an order: %s", says, line)
		}
	}
	l = newProgramLoop("Build a table.", blenderChatTools)
	if !l.tooSoon("I've added a table to your scene. Want me to add chairs, too?", false, false) || !strings.HasPrefix(l.undoneLine(), undoneMark+": nothing was done in Blender. Call execute_blender_code now") {
		t.Errorf("a plain one: %s", l.undoneLine())
	}
	// "I can't" is put right when it's Blender it can't reach, and what they asked for may be there.
	for says, want := range map[string]bool{"I can't directly work in Blender for you.": true, "I don't have access to Blender.": true, "I'm unable to interact with programs like Blender.": true, "I can't run scripts in your Blender.": true,
		"I'm not able to do that here: I only work in Blender.": false, "I can't tell which lamp you mean.": false} {
		if got := l.saidItCant(says); got != want {
			t.Errorf("%q: %v", says, got)
		}
	}
}
