# A model that leads

An orchestrator is a model that splits a request, gives each piece to the computer or tool that fits, and builds the result
from what comes back. Chimera can have any model with tools do that (`app/orchestra_*.go`). It's still in the making: no
release can switch it on until it has been tried with real models (`orchestratorTried`). `trial.py` starts a copy that can, beside
the Chimera that's in use, and ends it again. This folder measures how well a model leads, and has what it takes to teach one to
do it better.

**The order:** measure plain models first. Collect examples and train only if a better model clearly leads better than the
one that runs here.

| | What it does | What it needs |
|---|---|---|
| 1 | `measure.py plans` has a model write plans for the test requests | a model server. No other computer is asked for anything |
| 2 | `trial.py` has requests done from start to end, by a copy of Chimera that's there for as long as it takes | this computer's Ollama, and the other computers it may ask (`--on`), all of them free |
| 3 | `measure.py report` puts models side by side and says whether one is clearly better | |
| 4 | `asks.py` has a teacher write new requests, `trial.py` has it do them, `data.py` keeps what worked | the teacher, for a long time |
| 5 | `train/` teaches Qwen 4 with those | a rented machine: [what, how and what it costs](train/README.md) |

Every program says how it's used with `--help`, writes things down as they come, and goes on where it was after a stop. They
need Python 3.11 or newer and the app's own program, which they build from `../app` with Go unless `--app` names one
(`train/` says what it needs itself). What they make goes in `.work/`, which stays out of git.

    python3 measure.py plans --as plain --model qwen4:q4
    python3 measure.py plans --as other --model another-model
    python3 measure.py report plain other

**What may be learned from:** runs of requests from `asks.py`, never the person's own chats and never a test request. A run
counts only if its plan was carried out, all its checks passed, and so did the request's own checks, which the model never
saw. Nothing that Claude wrote is trained on. `data.py` leaves out what looks private; words of your own, such as names and
clients, go in `.work/private.txt`, a line each.

## A trial

    python3 trial.py --as first --model qwen4:q8 --on "Attic,Laptop" --only text-03,page-01

The copy goes into the network of the Chimera that's running here as one more computer, "Orchestrator trial". It lends nothing,
and it sees and asks only the computers that `--on` names (`app/orchestra_trial.go`); without `--on` it isn't in the network at
all. Its chats and settings are its own, in `.work/trials/<name>/`, and can be watched at the address it says. When it's over it
leaves the network and ends, also when it's stopped or killed. `--by-hand` leaves it on to be tried, until Ctrl-C. With
`--lead alone` the same model does the requests by itself, to see whether splitting them is any better. By itself it has the
tools of its own computer only (`handsShortNames` in `app/engine_tools_hands.go`): it can't have a picture made or ask another
model. The exception is a chat with a skill that has things made, `/atmosphere` with Detail at medium or more and the 3D games:
there its reply asks for them, and Chimera has them made and goes on (`app/assets_reply.go`). Where a request needs what the
model hasn't got, the comparison says what those tools are worth, not what the splitting is.

Ask whoever works on those computers first. `measure.py whole --port …` does the same with a Chimera that's running already, if
that one was built with `go build -tags orchestra` and has it on (`POST /api/settings {"orchestrator": true}`).

## The test requests

50 requests, the same for every model, with the same made-up computers.

| File | What it holds |
|---|---|
| `requests.json` | 35 requests, to try things out with |
| `held-out.json` | 15 more, **only for measuring**: never read them to improve a prompt, and never train on them |
| `files/` | the made-up files that come with some requests |
| `checks/` | small programs for results that words and a browser can't judge, run in the folder with the result |
| `catalogue.json` | made-up computers with Chimera's real tools, Heads and apps: what every plan is written from |

Neither file of requests is training data. Each begins with a canary, a line to search training files for.

A request has these:

- `request`, and `files` that come with it.
- `plan`: what a good plan has, and no more than has to be so. `alone` true means that it shouldn't be split, false that
  it can't be done without pieces; left out, either will do. `uses` are things some piece has to be (`|` between those
  that do as well), `never` what none may be, `most` how many pieces at most.
- `gives`: the files the request asks for by name. `result`: the checks of them, or of the answer when there are none.
- `script`: a program from `checks/`, for some.

What a piece can be: `job`, `job:web_search` (any tool of a job), `job:sees`, `head:songs`, `tool:make_assets`,
`app:chimerafx.apply`, `asset:vehicle`, `from:blender` (a tool of another program), and by what it makes `gives:picture`, `gives:3d`, `gives:sound`, `gives:video`,
`gives:page` or `gives:words`.

The checks are `page`, `runs`, `has`, `lacks`, `length`, `links`, `json`, `rows`, `picture`, `model`, `sound` and `look`, as
a plan's own pieces have them (`orchCheckKinds` in `app/orchestra_plan.go` says what each finds out). Words are compared
without regard to capitals. A script that imports `bpy` runs in Blender. All but `look` are a program's to decide; `look`
asks a model that sees.

## Trying it

    python3 -m unittest tests.test_measure tests.test_trial tests.test_data tests.test_train

With no model and no other computer: stand-ins answer. `tests/test_train.py` says at its top what the training's own tests
need; without that they're left out. The app's side, from `app/`:

    go test -run 'TestTheRequestsCanBeMet|TestTheKeptCatalogueWorks' .

`UPDATE_ORCH_CATALOGUE=1` in front writes `catalogue.json` anew. Results from before then can't be compared with later ones.
