# Test requests for an orchestrator

An orchestrator is a model that splits a request, gives each piece to the computer or tool that fits, and builds the
result from what comes back. Chimera has the first parts of one: the form of a plan, a check of it before anything
runs, and a list of what there is to call on (`app/orchestra_*.go`). Nothing in the app uses them yet.

These 50 requests measure how well a model does that, with the same requests and the same catalogue for every model.

| File | What it holds |
|---|---|
| `requests.json` | 35 requests, to try things out with |
| `held-out.json` | 15 more, **only for measuring**: never read them to improve a prompt, and never train on them |
| `files/` | the made-up files that come with some requests |
| `checks/` | small programs for results that words and a browser can't judge, run in the folder with the result |
| `catalogue.json` | made-up computers with Chimera's real tools, Heads and apps: what every plan is written from |

Neither file of requests is training data. Each begins with a canary, a line to search training files for.

## A request

- `request`, and `files` that come with it.
- `plan`: what a good plan has, and no more than has to be so. `alone` true means that it shouldn't be split, false that
  it can't be done without pieces; left out, either will do. `uses` are things some piece has to be (`|` between those
  that do as well), `never` what none may be, `most` how many pieces at most.
- `gives`: the files the request asks for by name. `result`: the checks of them, or of the answer when there are none.
- `script`: a program from `checks/`, for some.

What a piece can be: `job`, `job:web_search` (any tool of a job), `job:sees`, `head:songs`, `tool:make_assets`,
`app:chimerafx.apply`, `asset:vehicle`, `from:blender` (a tool of another program), and by what it makes `gives:picture`, `gives:3d`, `gives:sound`, `gives:video`,
`gives:page` or `gives:words`.

## The checks

`page`, `runs`, `has`, `lacks`, `length`, `links`, `json`, `rows`, `picture`, `model`, `sound` and `look`, as a plan's
own pieces have them (`orchCheckKinds` in `app/orchestra_plan.go` says what each finds out). Words are compared without
regard to capitals. A script that imports `bpy` runs in Blender. All but `look` are a program's to decide; `look` asks a
model that sees.

**What runs today:** whether a plan can work (`check`), whether it's a good one for its request (`judge`), and the
programs in `checks/`. What runs the other checks on a result comes with the path from start to end.

## Trying it

From `app/`:

    go test -run 'TestTheRequestsCanBeMet|TestTheKeptCatalogueWorks' .

`UPDATE_ORCH_CATALOGUE=1` in front writes `catalogue.json` anew. Results from before then can't be compared with later ones.
