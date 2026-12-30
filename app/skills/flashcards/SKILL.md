---
name: flashcards
description: Flashcard app in one HTML file: flip cards, Leitner boxes. A CARDS deck on cards that turn over in 3D, spaced repetition in five Leitner boxes (due cards first), a typing mode that checks answers forgivingly, shuffle, progress, a streak, keys, stats per deck and cards added from pasted lines.
metadata:
  keywords: flashcards, flash cards, flashcard, flash card, flashcard app, spaced repetition, study cards, memorize, memorise, vocabulary cards, vocab cards, anki, leitner, revision cards, cue cards
---

# Flashcards

A tested one-file flashcard app: `templates/flashcards.html`, a small deck of Spanish words, in dark-ui's kind of tokens with an amber accent.

## When to use
- Flashcards, study, revision or vocabulary cards, spaced repetition, Anki or Leitner practice.
- Not for a scored quiz with choices and a timer (quiz-app), or a list to tick off (list-app).

## Procedure
1. Copy `templates/flashcards.html` whole. Its parts: Tokens, Layout, Parts, The card (CSS); Settings, Saved progress, Typed answers, The deck, Drawing, Input (script).
2. Write the deck in `CARDS`: `front`, `back` and an optional `note` shown on the back. Alternatives go in `back` split by `/` or `;` ("hello / hi"); words in brackets are optional when typing ("(the) water"). Check every fact.
3. Change the Settings: `TITLE`, `STORE_KEY` (one per deck, so decks don't share boxes and stats), `DAYS` (when each box is due again), `AGAIN_AFTER`, `SHUFFLE` and `IGNORE` (words a typed answer may leave out: the answer language's articles).
4. Everything goes through `cards`: `flip()`, `check(text)` (typing mode), `grade(know)`, `setTyping(on)`, `build(shuffle)` (today's queue), `next()`, `addLines(text)`. `grade` works only once the back was seen (`seen`); each move redraws with `draw()`.
5. A card is `{ front, back, note, key, box, due }`, `due` in milliseconds. Boxes, added cards and `stats` are saved under `STORE_KEY`. Pasted lines: "front | back | note", or two tab-separated columns from a spreadsheet.
6. Colours only in the tokens: `--accent` (`--accent-ink` on it), and `--ok` and `--danger` for knew it and missed it.
7. Keep `window.cards` (`deck`, `queue`, `current`, `seen`, `suggest`, `stats`, `streak`, `saved`, `boxes()`, `compare()`, `now()` and the moves).

## Pitfalls
- `localStorage` can throw in a sandboxed page, and in Chimera's chat what it holds is gone with the page: touch it only inside `try`, as `load` and `save` do, and keep `LASTS`, by which the stats line says when progress can't be kept.
- A new card goes up without a turn (the `instant` class): turning while its words change would show the next answer.
- Keys go by `e.code`. Space and Enter act unless a focused button presses itself or someone types; the answer box handles its own Enter.
- The screens switch with `hidden`; keep `[hidden] { display: none !important; }`.
- Card words go in by `textContent`, never `innerHTML`. No `alert`, `confirm` or `prompt`.
- Time comes from `cards.now()`, so a test can move the clock: don't call `Date.now()` elsewhere.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800, where nothing saved lasts), by `tests/flashcards.test.js`: no errors, dark, contrast checks pass, it says it can't save there; every card starts due in box 1, front up, back hidden; grading before turning does nothing; Space, Enter, a tap and Show answer turn the card in 3D and back; 1, → and Knew it move it to box 2, due in a day; 2, ← and Missed it send it to box 1, back after 3 others; the next card never shows its back; streak, counts and bar follow; typing takes a right answer in any case, a typo as close enough, says what a wrong one was, and Enter takes the suggestion; 15 comparisons come out right; Shuffle reorders today's cards, lowest box first; a day on, box 2 is due, then box 3 in 3 days; the done screen says when the next card is due; pasted lines add 3 cards, leaving out one with no | and a repeat; the stats count every review; nothing sticks out on a phone.
