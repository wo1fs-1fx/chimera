_Development notes from testing the page edits behind Ask it to fix that and Change it (December 2026), kept for reference. They aren't user documentation: start with the [user guide](guide.md)._

# Edits instead of the whole page: the live check (Dec 3, 2026)

**Ask it to fix that** and **Change it** now get FIND/REPLACE edits from the model, not the whole
page again. This note compares the built feature, run live through Chimera's own chat code, with
the mend lab that designed it (its scripts and results are kept locally, outside the repo).

Everything ran on this Mac only, against a private Ollama (Ollama.app's own binary, 0.40.19) on
127.0.0.1:11555. No hub or pool was used, and no network model was called. The live runs drove
Chimera's chat code directly; only the browser check ran a scratch Chimera server, with pool
auto-join off.

## What was built

- **The applier** (`app/page_edit.go`, next to Hydra's `applyEdits`, which is unchanged).
  It finds an edit's lines in four steps: whole lines, then a unique piece of one line (12+
  characters, trimmed), then the same lines spaced differently, then line by line.
  - **One place only.** A FIND that matches twice is refused, also when it's a line of its own
    in one place and part of a longer line in another, however short it is, and spaced
    differently ("lives  =  3;", "lives=3;") too.
  - **All or nothing.** That includes an edit it can't read, such as one whose `<<<<<<< FIND`
    comes after other text on its line ("1. <<<<<<< FIND"), one in a quote, `<<<<<<< SEARCH`,
    conflict markers with other words (`<<<<<<< HEAD`) or fewer brackets (`<<<< FIND`), or a
    `=======` that no edit read: then none go in. Such an edit in an html block isn't a page
    written whole, even when it changes `<body>` or `<html>`: a page is one apart from what an
    edit's markers enclose, so a page showing a conflict in its `<pre>` still is. Words naming the
    form in a sentence ("I used one <<<<<<< FIND block per change") aren't an edit, nor is what a
    page written whole in the reply holds. A whole page written instead of edits is taken as it
    is when no edit was read, whatever its words say of the form ("I didn't use `<<<<<<< FIND`.").
    Beside markers it can't read, it's taken only when it's for the page and not another file,
    and no edit in another form stands apart from it (a `<<<<<<< SEARCH` block with its `=======`
    and `>>>>>>> REPLACE`), unless the page is the page sent with that edit's change in: then the
    edit only shows what changed. Otherwise such a page may be a new page the edit links to, or the
    page as it was, quoted before the change: taken as the page, it dropped the change. Where the
    whole page can't be asked for (the model's window can't hold one, or the next reply writes it
    anyway), the page is taken as before.
  - **Guards.** It refuses a REPLACE that leaves lines out.
    - **A line of dots** that isn't one of the lines it finds, whatever else on the page has dots:
      also `...rest`, `. . .`, `{...}`, or dots with a comment after them. A line of script that
      spreads a value (`...defaults,`) goes in where a spread stands, in a list, a call or an
      object.
    - **A comment standing for lines,** in an edit that drops a line it finds. When the edit
      leaves lines out with nothing in their place, that's any comment speaking of lines still
      there or elsewhere ("// Draw the ship here", "// remaining draw calls as before", "// ship
      and stars kept"). That's counted place by place, between the lines it keeps as they were or
      changed: four new lines of a gradient at the top of `draw()` no longer let "// then draw the
      ship and stars as before" stand for the two calls at its end. When it gives a new line
      wherever it drops one, only one that can mean nothing else: "// ... rest unchanged", "// rest
      of the code remains the same", "<!-- existing cards -->", "// existing code for drawing the
      ship", "// code unchanged", or one saying lines it left out stay, naming them ("<!--
      engraving and warranty cards as before -->", "// existing ship and star drawing", where new
      lines took their place), also when it says something else was replaced. Words in brackets
      ("// <existing code>") and code with such a comment after it ("// drawShip(); drawStars();
      // unchanged") count too. "// Remaining lives" or "// Original code used COLOURS, which
      isn't defined" goes in beside the line it changes, and so does any comment in an edit that
      keeps every line it finds.
    - **The first version's words still count** in any edit that drops or changes a line it
      finds: "unchanged", "stays the same", "as before", "existing code", "everything else",
      "rest of the function", and the like. Rules that read lines changed in place let "//
      Everything below stays the same" and "// existing code for drawing the ship" through where
      new lines of the same kind stood in for the ship's (the ground's `fillStyle` and `fillRect`),
      and the page lost the ship with nothing said. Nothing in the new lines tells a line changed in
      place from another of its kind put in its place (the 27B put a new card in place of the one
      it found), so a comment with those words beside a line it changes ("// Speed stays the
      same") costs a whole page, as it did at first. Where a line of code it drops doesn't come
      back changed in place at all (no new line begins the same way, up to its first sign, and
      keeps half its words), more words count, which the first version let through: "the rest",
      "nothing below", "is the same", "identical to before", "as in the original", "no other
      changes", or a comment that is only "same", "as is" or "ditto".
    - **A comment at the end of a piece's new text,** where the page line goes on after the piece
      ("drawMoon(); // moved" before " drawHUD();"): it would comment out the rest of the line.
    - It also refuses a cut-off reply, a missing `=======`, and an added line of backticks.
      Deleted lines leave no blank line behind.
  - **A dropped anchor** (the 27B putting a new card in place of the one it found) is named in
    the reply's note: "Its edits took these words off the page: …". It names text whose words
    mostly left the page's visible text (scripts, styles and comments aside), so a word added,
    bolded or linked, or a typo fixed, isn't named. A tag with a stray quote in it is still read
    as a tag, so its markup isn't named either.
  - It also reads an insert-only `<<<<<<< AFTER` form. The edit line doesn't offer it (see the A/B
    below).
- **The hook** (`applyPageEdits` in `GenManager.run`), after the reply ends and before the page
  play.
  - **The base** is the newest page the model was sent.
  - **When the edits fit,** a `replay` swaps the reply for the model's words plus the whole page in
    a `tickFence`d html block, thinking kept. The page is always played, unless the reply also
    asked for things to be made (below).
  - **The edits go with the code blocks they're in,** whatever the fence: `` ```` ``, `~~~`,
    `` ``` html ``, `` ```html:index.html ``, a line before the first FIND, or a block never
    closed. What stands between the edits goes too, but for a request for things to be made (a
    `chimera-assets` block), which stays after the page. The model's other words and code blocks
    stay, and a block left open is closed. A block that one of the chat's readers could take for a
    page, or open or close in another place, goes as well: also one whose fence comes after a
    space only Go or only JavaScript takes for one (U+0085, U+FEFF). A carriage return of its own
    ends a line, as it does in the chat. So the reply holds that page and only that one, for the
    play, Change it and the next change. Before, a fence left open swallowed the page, and the
    next change went into the page from before the edits.
  - **A page for another file** beside the edits (a new about.html under its own label, and an
    edit linking to it) stays, after the page if it stood between the edits, when it's smaller
    than the edited page, which readers that take a reply's biggest page still find. It went with
    the blocks above, so the nav linked to a file the chat never offered to save. A block of the
    edits isn't one, whatever its label: an edit to `<body>` under "**game.html**" stayed as raw
    edits, and Save files saved them as game.html. A message typed as usual answered so has its
    edits put in too: they were left out, and the next change went into the other page.
  - **On any miss,** the page stays as it was and the same message is asked again for the whole
    page, in the same reply. A note says why. Stop ends the play of that page, also on a model
    reached through the network, where Stop used to go to the finished step that wrote it.
  - **Stopped before its edits went in** (Stop pressed as the step that wrote them finished), a
    reply is kept as stopped, with a note that the page stays as it was. It was kept as a finished
    reply of raw edits, with no note.
  - **Edits sent back for the whole page** go into the same page, all or nothing, like the first
    ones. If they don't fit either, the page stays as it was and the note says so. Before, they
    were kept as written: not put in, not played, and the next change went into the old page.
  - **Beside a request for things to be made** (a game skill's `chimera-assets` block), the edits
    go in all the same. Before, they were dropped whenever nothing was made (Detail off, say).
    When something is made, Chimera's next message asks for the whole game with it, from the
    edited page, so edits that don't fit don't ask for the whole page here as well. Such a reply
    isn't played, as before: its page needs what it asked for.
- **Storage (S1b).**
  - `Edits` keeps the reply as the model wrote it, and `EditsFailed` keeps edits that didn't fit.
    `AsWritten` stays for hand edits.
  - Later turns send a reply to a request for edits as its `Edits`, attach the page as it stands
    now to the newest message, and replace older copies with a one-line note.
  - **Only older copies of that page.** A page made from the one before it (its edits went in, or
    its message asked for a change) is an older copy whatever its title. Otherwise a page is one
    when it names the same file (in the same folder: snake/index.html isn't tetris/index.html), or
    else has the same `<title>`; pages with neither count as one. A page told by its file from one
    told by its title, or from one with neither, is another page. Another page goes whole, as
    before edits: a chat with snake.html and tetris.html used to send no snake page after one edit
    to tetris, and tell the model it was an older tetris. A page renamed in a message typed as
    usual can't be told from a new one, so it goes whole too.
  - A message answered with a whole page is re-sent asking for one, so the model never sees itself
    answer an edit request with a page. A message answered with edits, also when they came back
    for the whole page, is re-sent asking for edits.
  - **A message typed as usual** in a chat with edits goes with "If you change the page, send the
    whole page again, as one HTML file, not edits." (`pageTypedAsk`), which later turns send too.
    Shown its own edits, a model answers in their form. The words aren't read to tell a change
    from a question, so the line asks for the whole page only if the reply changes it, and a
    question still gets words. Before, nothing asked for the whole page. A chat with edits is one
    whose model is shown its own: also edits kept as written, that never went in (they didn't fit,
    nor those sent for the whole page, or things were made beside them). Only a reply whose edits
    went in counted, so the message after such a change went with no line.
  - **Edits sent all the same**, for such a message or for Chimera's own after things were made,
    go into the page as it stands now, with the same applier and fallback as Change it's, and are
    played. Edits in a form it can't read (`<<<<<<< SEARCH`, in a quote) ask for the whole page,
    as they do for Change it. So do edits in a chat that sends another page whole: the message
    isn't read, so nothing says which page they're for, and a change typed about snake.html, after
    one to tetris.html, went into tetris. Later turns send that reply as the chat shows it, with
    the whole page, as its message asked. Before, they were kept as written: the page didn't
    change, nothing said so, and the next change went into the page without them.
  - **The line stays last.** Skills and docs found for the message go before it, as later turns
    send them.
- **The instruction.**
  - `EditLine`, stored like `SkillLine`, holds the lab's edit text word for word.
  - The fix text ends "Fix that.". As the version before wrote it, it ends "Fix that and send the
    whole page again, as one HTML file." Such a message (from a chat saved then, or a tab not
    reloaded since) asks for the whole page in its own words, so it goes as it is, with the
    thinking picked. It used to go asking for edits after those words, with thinking off. So does
    a fix whose added words ask, in a sentence, for the whole page to be sent ("Then rewrite the
    whole page", "send the full page again", "Can you send the whole page again?", "I need the
    whole page back", "Send the whole page again with the fix, please"), but not one saying not
    to ("Do not, under any circumstances, send the whole page"). Any line that named the whole
    page after "send", "give" or "show" counted, so "give the whole page a dark background" went
    with no line at all, and "send the full page" went asking for edits after it.
  - **Under an older page,** one a change doesn't go into, Ask it to fix that's message ends with
    that sentence still, so the whole page is asked for. Its edits went into the newest page, and
    the page that broke stayed as it was. The server tells a fix's page by the play that found the
    problems it lists, so a fix sent from anywhere goes the same way; when no kept play found
    them, it asks for edits only in a chat with no other page.
  - **Engines and long tasks** don't answer with edits, and their replies aren't put into the
    page. So Ask it to fix that, or a change asked for to the page, sent to an engine or as a long
    task goes with "Send the whole page again, as one HTML file." (`wholePageLine`), kept with the
    message, as it does to a chat model when no page is sent to put edits in. An engine's later
    turns send that line too, never the one asking for edits: it's sent each reply as the chat
    shows it, with the whole page. Before, only a chat model got the line, so an engine or a long
    task asked to fix a page was asked for no page at all. The context panel counts what's sent
    the same way: it counted an engine without tools as a chat model, and left the line out for
    one with tools.
  - Edit requests go with thinking off on 12B-and-up models, at the window the chat already uses,
    so the model isn't loaded again.
  - **Change it** under the newest page is the only way to ask for a typed change as edits.
    Nothing is guessed from wording.
  - **Where Change it shows.** Under the reply whose page a change goes into: the newest page of
    what the model is sent, read as the server reads pages (app.js's `holdsPage` reads them the
    same way, Go's line ends included), a long task's or a Head's too, but not one a compaction
    sums up. It shows only when that's also the newest page the chat shows. So a newer page in a
    block Chimera doesn't play (`~~~html`, `` ```html:index.html ``) leaves it out, and a change
    typed in the message box starts from that page. Before, it went by the pages the chat shows,
    and the change went elsewhere:
    - under such a page, into an older one;
    - under a page summed up by a compaction, into no page at all;
    - under an older page, into a long task's newer one;
    - under an older reply's page, after an engine wrote a newer one into the chat's folder (shown
      under its reply from there), into the older page, dropping the engine's. Now no page is sent
      to put edits in, and there's no Change it, until a reply holds a page again.

    A fence indented four spaces or more is text to every reader, as it is to the chat: a code
    sample's fence in a page's `<pre>` doesn't end the page, and a page indented as code, which
    the chat shows as words, isn't one. The server ended the page at such a fence, so a change
    went into a page cut short that the chat showed whole, and the reply lost the page's end.
    The spaces before and after a fence are the ones the chat takes too: after U+0085, a space to
    Go only, a fence is text, and after U+FEFF, a space to JavaScript only, it's a fence. The
    server ended a page at the first, and the chat at the second.

    A message changed in the summed-up part sends the whole chat again, as the server does, and
    the dimming goes at once. A test runs app.js's own code with Node against `pageInReply` and
    `newestPage`.

    It hides while a reply is on its way, and comes back as soon as none is: after a reply or a
    long task, also when a frame was drawn before the stream ended, and after a send that failed
    (a reply another window started, a lost connection). Before, those left it hidden until the
    chat was opened again.
  - **Change it's box** sends what's typed in it and nothing else: files left in the message box
    stay there for the next message, and don't stop the change. The box goes once the change is
    sent, and a change that can't go keeps it, with what was typed. Before, files in the message
    box that the model couldn't take stopped the change with a note about them, and the box was
    already gone with what was typed in it.
  - **No Change it with an engine,** whether you pick it or Chimera does: Offline and Hydra each
    keep their own pick, and a model list that changes can change it. A box left open hides, with
    what was typed, until another model is picked. Before, only a pick made by hand showed or hid
    Change it, so after a switch to Offline it stayed for Offline's engine, which isn't asked for
    edits, and after switching back it stayed hidden. A box with words in it also waits, hidden,
    while a reply is on its way, and comes back under the same page after it; a message sent to the
    engine meanwhile took it away, with what was typed.

## The lab's saved replies, through the new applier

No model was called here. The lab's saved replies went through `parsePageEdits` and `editPage`
(the 45 first replies with thinking off, the hard fix, the thinking-on runs, and the second
follow-ups in a row), and the pages were scored with the lab's own checks.

- **Edit blocks.** 90 of 93 went in, the same as the lab's forgiving prototype.
- **Edits alone.** 8 / 14 / 14 passed on gemma4:e4b / 12B / 27B, the same as the prototype.
- **As the pipeline** (all or nothing, the lab's whole-page run on a miss):

  | model | passed | fell back | output tokens vs whole pages | lab |
  |---|---|---|---|---|
  | gemma4:e4b | 9 of 15 | 2 | 24.9% | 9 of 15, 25% |
  | 12B | 14 of 15 | 0 | 4.5% | 14 of 15, 4.5% |
  | 27B | 15 of 15 | 1 (Arc → Halo) | 10.4% | 15 of 15, 10% |

- **Second follow-ups in a row.** S1, S1b and S2 passed exactly as in the lab. Under S0 the 27B's
  five whole pages are now taken as written and all pass; the lab scored them as failed edits.
- **One reply scores differently from the prototype:** the 27B's hard fix with thinking on.
  - Its first edit's lines weren't together on the page.
  - The prototype put in the second edit alone, and that happened to fix the page.
  - All or nothing refuses the reply, and the pipeline takes the whole page, which passed.
- **The dropped card** (27B, S1b) now shows as "Its edits took these words off the page: “Free
  engraving”, …".

## Live, through Chimera's own chat code

The lab's 15 follow-ups and its 5 pairs went through `GenManager.Start` on the private Ollama, so
they used the real history, edit line, thinking switch, hook, fallback and page play. Each chat was
seeded with the lab's canned first exchange. "Ask it to fix that" was sent as its new text; the
tweaks were sent as **Change it**. The pages were scored with the lab's own checks.

Chimera's defaults applied, not the lab's: no temperature or seed (the lab used 0.2 and seed 7),
and the chat's own window. One run each, so a difference of one pass is noise.

**The lab's layout** (first message without a skill line, as in the lab):

| | 27B live | 27B lab pipeline | 12B live | 12B lab pipeline |
|---|---|---|---|---|
| passed, single follow-ups | **15 of 15** | 15 of 15 | **12 of 15** | 14 of 15 |
| edits that went in / fell back to a whole page | 14 / 1 | 14 / 1 | 15 / 0 | 15 / 0 |
| output tokens vs the lab's whole pages | **11.5%** (9.7K of 84K) | 10% | **4.3%** (3.8K of 88K) | 4.5% |
| wait per follow-up, median (page play included) | 37 s | 31 s, no play | 25 s | 12.5 s, no play |
| passed, two in a row (S1b) | **5 of 5** | 4 of 5 | **4 of 5** | 5 of 5 |
| second request's prompt vs the first's | +5% | (S1b) | +5% | (S1b) |

- **Thinking was off** on every edit request (no thinking characters), and every page was played
  (about 6 s each). All 30 single pages ran without errors.
- **The 27B's one fallback** (sr-card) gave each edit as two FIND blocks, before and after, with
  no `=======`. All or nothing refused it, the same message was asked again for the whole page,
  and that page passed. That follow-up cost 6.7K tokens and 147 s in all. The 14 that went in as
  edits took 65 to 1,154 tokens each.
- **The 12B's three misses all ran without errors**, so the page play can't see them:
  - **cg-rename:** it renamed the game and left `<title>`. The lab's 12B did the same.
  - **sr-rename:** "Arc → Halo everywhere" left one Arc. Renames everywhere are the lab's "not a
    fit".
  - **sr-card:** the dropped anchor, now from the 12B: the new card went in place of "Free
    engraving". The note under the reply named it: "Its edits took these words off the page:
    “Free engraving”, …".
  - Its failed pair is the same `<title>` miss.
- **The waits differ from the lab's for known reasons.**
  - The page play adds about 6 s.
  - The 12B read each prompt fresh at about 470 tokens a second. Its lab runner often reused what
    it had already read.

**With the skill line** that real chats carry. The first message also carried the skill's notes and
template (15–20K characters, ending "as one complete HTML file"), which the lab left out. Prompts
were 9.6–14K tokens.

| | 27B | 12B |
|---|---|---|
| passed, single follow-ups | **15 of 15** | **13 of 15** |
| edits that went in / fell back | 15 / 0 | 14 / 1 |
| output tokens vs the lab's whole pages | **4.4%** | **6.8%** |
| wait per follow-up, median | 52 s | 40 s |
| passed, two in a row (S1b) | 3 of 5 | **5 of 5** |

- **The skill line didn't pull either model back to whole pages.** All 50 requests were answered
  with edits; one of them (the 12B's rename, below) was cut off by its window.
- **The 27B's two failed pairs both ran.**
  - One set the countdown about 20 minutes high.
  - The other was the dropped card again; the note named "Free engraving".
- **The 12B's misses:**
  - The `<title>` miss again.
  - **A rename with no room for a page.** This 12B runs with a 16K window here, and the forced skill
    line left about 2K tokens for the reply. Its rename edits ran out of room, and so did the
    whole page asked for after them, so the reply had no page. In a real chat Chimera leaves a
    skill out that the window can't hold. But a long chat can reach the same point. So Chimera now
    keeps the page and says why, without asking for a page that can't fit (commit `e77afc2`).

## The dropped card: offering `<<<<<<< AFTER`

Asked to add a fifth card, the 27B and sometimes the 12B put it in place of the card they found.
The page still runs. The lab's other option is an insert-only form: `<<<<<<< AFTER` the lines that
stay, then the new ones.

The test compares the lab's edit line with one that offers AFTER "to add lines without changing
any" in place of its sentence "To add lines, FIND the line they go after and put it back with
them". Both ran through Chimera in the lab's layout. The bar was set before the run: switch AFTER
on only if each model passes as many follow-ups as with the lab's line (give or take one), no fix
or copy change misuses it, and the pairs don't get worse.

**All 15 follow-ups and the 5 pairs, once each:**

| | lab's edit line | AFTER offered |
|---|---|---|
| 27B | **20 of 20** | 18 of 20 |
| 12B | 16 of 20 | 16 of 20; **17** with the fix below |
| AFTER used on a fix, a copy change or a rename | n/a | never |

**A first A/B, three times each, on the requests that add something** (sr-card alone and after
sr-ribbon, three times each, plus lp-footer and db-range once): 12 of 16 both ways.

What both runs show:

- **No misuse.** Across 10 uses, AFTER only ever went with a request that adds something.
- **One new hazard, now handled.** Once in its five uses, the 12B gave AFTER's new lines starting with
  the card it found, as FIND would. The card came out twice. The applier now drops such a repeat,
  and that reply then passes.
- **Where it helps and where it hurts.** Counting every live run today, on "add a fifth card":

  | the 27B dropped the card | lab's edit line | AFTER offered |
  |---|---|---|
  | as a single follow-up | 0 of 5 | **3 of 4** |
  | as the second in a row | **4 of 5** | 0 of 4 |

  As a single follow-up the 27B mostly ignored AFTER and used FIND, now without the "put it back"
  sentence. Second in a row it used AFTER, and that fixed it.
- **So AFTER stays off.** The 27B's −2 is outside the bar, and the mechanism is plain: taking out
  "put it back with them" costs single requests what AFTER wins on second requests.
- **The next thing to try** keeps that sentence and offers AFTER as well. The parser and applier
  already take AFTER, and the repeat is handled, so it's one constant (`pageEditAsk`) and a run
  of the live harness with it.
- **Until then, the guard is the note.** It named the lost card in every run where a card was lost:
  "Its edits took these words off the page: “Free engraving”, …".

## The page in a browser

A scratch Chimera on its own data folder (pool auto-join off, port 7591) showed the live runs' chats
in the browser pane.

- **Ask it to fix that's message** ends "Fix that." and shows "Sent as a change to the page".
- **The edited reply** shows the model's line, the whole page as a normal html block (Preview,
  Edit, Copy, Download, Save to folder), the play's result, and "What it wrote: N edits to the
  page" with the raw edits.
- **Change it** shows only under the newest page. It opens a box, and Escape closes it.
- **One real Change it, sent with the 12B,** came back as 1 edit in 164 tokens. The page played,
  and Change it moved to the new reply.
- **The console** showed only the two errors from before this change (a missing icon and the
  service worker).

## What this doesn't cover

- **The first page here is the skill's template,** as in the lab. In real chats the model's own
  page differs from the template the skill line still carries. FINDs copied from the template would
  miss and fall back to a whole page: safe, but slower. Not measured.
- **Silent misses are still possible.** The page play only catches errors that are thrown:
  - the 12B's missed `<title>` (3 times in 4 tries);
  - partial renames everywhere;
  - the dropped card (named in the note);
  - one wrong countdown.

  Renames everywhere remain a poor fit for edits. Change it's fine print says to type those in the
  message box.
- **gemma4:e4b wasn't run live.** Its thinking stays as you picked. The replay matched the lab's
  9 of 15 pipeline.
- **The prompt cache.** Each edit reply moves the one copy of the page, so the history changes from
  that point on every turn. Not measured.
- **One run each, at Chimera's default temperature,** so a difference of one pass is noise.

## Where things are

- Branch `edit-followups` (from `main`): `ddcb6c4` (the feature), `e77afc2` (two fixes from the live
  runs), `b24aa8a` (this note), then the AFTER run with the applier's fix for a repeated anchor.
- The replay, live and A/B scripts, and every run's replies, pages and scores, are kept locally,
  outside the repo. The scripts are Go test files added with `go test -overlay`, so nothing in the
  repo changes.
- `go test ./...` in `app/` passes (467 s). New tests are in `app/page_edit_test.go`.
