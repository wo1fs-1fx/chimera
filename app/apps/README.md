# Cards: apps a chat's model can use

Chimera can hand the apps on a computer to its models as tools. What it needs is a **card**: one small JSON file that
says what the app is, where it's kept, what a model may ask of it, and which program Chimera runs for that. Nothing
in Chimera has to change for a new app.

A model gets one tool an app, with an `action` and the parameters of its actions. Chimera reads the call, asks the
person where the action needs their yes, runs the program without a window, moves the files it made into the chat's
folder, and tells the model what came of it.

Chimera comes with cards for its own family (the folders beside this file). Yours can come from two places:

- **inside your app**, as `Contents/Resources/chimera-card.json`. For one of the apps here, your card then takes the
  place of Chimera's, so you can change it with your app. It can't say less of what an action does than Chimera's, and
  a fence it leaves out is Chimera's.
- **in the person's data folder**, as `apps/<id>/card.json` (on a Mac in `~/Library/Application Support/Chimera`), for
  an app that isn't one of these.

A card runs programs, so one for any other app counts only once the person has switched that app on, in Settings,
**Apps your models may use**.

## A card

```json
{
  "format": 1,
  "id": "paint_box",
  "name": "Paint Box",
  "what": "paints on pictures",
  "find": {"mac": {"bundle": ["com.example.paintbox"], "paths": ["{applications}/Paint Box.app"]}},
  "program": "{app}/Contents/Helpers/paintbox",
  "run": ["--picture", "{picture}", {"if": "colour", "args": ["--colour", "{colour}"]}, "--out", "{new}"],
  "fence": {},
  "answer": {"kind": "text"},
  "params": [
    {"name": "picture", "type": "file", "ends": ["png", "jpg"]},
    {"name": "colour", "what": "A name or #hex.", "also": ["color"]}
  ],
  "actions": [
    {"name": "tint", "what": "a new picture washed in a colour", "effect": "makes", "needs": ["picture"], "may": ["colour"], "new": "{picture}-tinted.png"}
  ]
}
```

Try it as a model would use it, with the questions in the terminal:

```
chimera --try-app path/to/the/folder
chimera --try-app path/to/the/folder '{"action": "tint", "picture": "beach.png", "colour": "orange"}'
```

The first prints what a model reads of the app, and how long that is: it's read again with every message, so keep it
near 500 bytes. It also names a field of the card that Chimera doesn't know, which it would pass over.

## The fields

| Field | What it is |
|---|---|
| `format` | `1` |
| `id` | The tool's name: small letters, digits, `-` and `_` |
| `name`, `what` | The app's name, and what it is in a few words |
| `own` | What of the person's work it keeps, for the questions: `"boards"` |
| `find` | Where it is, for each of `mac`, `linux` and `windows`: `paths`, the first that's there, and on a Mac `bundle`, its bundle ids. A path may start with `{applications}` (both Applications folders), `{clones}` (where people keep copies of code), `~` or `$A_SETTING` |
| `version` | For an app with no Info.plist: a file with a line like `version = "1.2"` |
| `program` | What's started: something in `{app}`, or `{venv}` (the Python in the app's `.venv`), `{node}` or `{python}`, which Chimera finds. One text, or one for each system |
| `node` | The oldest Node.js that will do, like `20` |
| `needs` | What else has to be there: `[{"path": "{app}/x", "for": ["tint"], "why": "It needs its brushes: open it once."}]`. Without `for` it's needed for everything |
| `home` | `"person"`: the program finds the person's own home folder, for an app whose work is there. Otherwise it has one of its own that Chimera keeps for it |
| `env` | Settings for the program: `{"PYTHONPATH": "{app}"}`. It gets hardly any others |
| `fence` | `{}` holds the program in: the home folders are hidden, nothing is written but its own folders, and there's no network. `read` and `write` open folders (`["~/Library/Application Support/Paint Box"]`, `["{app}/.."]`), `net` opens `"this computer"` (its own servers) or `"open"`. Without a `fence` the program can reach whatever the person can: say so only when it has to |
| `run` | The program's arguments, below |
| `send` | What it gets on its standard input, below |
| `answer` | How what it prints is read, below |
| `seconds` | How long a call may take (120) |
| `params`, `actions` | Below |

`run`, `send`, `answer` and `seconds` may stand in an action too, for that one. In the card's own, what names a
parameter an action doesn't take is left out for that action.

### Parameters

`name`, `what` (for the model: only where the name doesn't say it), `also` (other names models give it) and `type`:

| Type | What the program gets |
|---|---|
| `text` (the default), `words` | One line, or as many as there are. `join` is what a list given for it is joined with |
| `number`, `yes` | A number; true or false |
| `choice` | One of the words in `of` |
| `file`, `files` | Full paths of files the model may read, with the endings in `ends` |
| `new_file` | The name for the new file, when the model wants to choose it. `ends` as above |
| `list` | A list of objects, passed on as it is. `paths` are the keys in them that hold files |
| `pick` | One thing of a list the app gives: `from` is the action that gives it (its answer has `each`) |

### Actions

`name`, `what`, `also`, and:

| Field | What it is |
|---|---|
| `effect` | What it does, which decides what the person is asked: `tells` (something about the app, or of a file) and `makes` (new files in the chat's folder) ask nothing; `reads` (the person's own work in the app) asks once a chat; `changes` (that work) and `opens` (a window) ask, and can be allowed for the chat; `sends` (anything, to a person or a computer) asks every time |
| `needs`, `one_of`, `may` | The parameters it can't do without, one or the other but not both, and those it may have |
| `ask`, `yes` | The question for `changes`, `opens` and `sends`: `"put {cards} on the board {board}"` becomes "Let Qwen put 3 cards on the board “Trip” in Paint Box?", and `yes` is its button |
| `new` | The name of the file it makes, when the model gives none: `"{picture}-tinted.png"` |
| `shows` | `true`: that file is a picture for the model to look at, not a result |
| `fix`, `next` | A line for the model after it went wrong, or after it worked |

### What the program is given

In `run` and `send`, `{a_parameter}` is what the model gave. These are Chimera's, there and in `env`: `{app}` the app,
`{card}` the folder of the card, `{out}` an empty folder for what's made, `{new}` the new file's path in it, `{keep}` a
folder kept for the app between calls, `{tmp}` one for this call, and `{model}` the model's name.

An argument with a parameter that wasn't given is left out, and `{"if": "x", "args": [...]}` are arguments only when
`x` was given (`"!x"`: when it wasn't). There is no shell, and no value a model gives is ever read as an option.

`send` is text, or JSON with the same names in it: `{"op": "render", "board": "{board}", "path": "{new}"}`. An object
with an `"if"` goes along only when that holds; a list of such objects is the first that does.

Without a `send`, the program gets one JSON object on its standard input, which is the easiest for a small script of
your own beside the card:

```json
{"action": "tint", "picture": "/a/beach.png", "colour": "orange", "app": "...", "out": "...", "new": "...", "keep": "..."}
```

With a 3D model come the files it names itself, an .obj's materials and pictures: the program may read them where they
are, and `beside` in that object holds their paths, from the model's folder.

### What it answers

The last line it prints is one JSON object:

```json
{"ok": true, "say": "Washed it in orange.", "notes": ["It had no transparency."], "next": "tint again for another."}
{"ok": false, "error": "There's no colour \"oragne\". Try a name like orange, or #ff8800."}
```

Say what went wrong and what would be right: a small model reads it and tries again. Files are what's in `{out}`
afterwards; don't name their folders.

For a program that answers another way, `answer` says how: `ok`, `say` and `notes` name the keys of its own JSON;
`{"kind": "text"}` takes what it prints, and exit code 0 for yes; and for a JSON list, `each` is a line for every
entry (`"{name} ({platform})"`, with `words` for values that need them and `none` for an empty list). For a `pick`,
`key` is what's passed on, `by` the keys a model may name one by, and `shown` how the person is told which it is.

A line like `{"event": "progress", "fraction": 0.4, "message": "listening"}` on its standard error shows on the
reply while it works. When the person stops the reply it gets a SIGTERM, and is ended 5 seconds later.
