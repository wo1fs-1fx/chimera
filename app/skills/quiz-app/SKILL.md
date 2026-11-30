---
name: quiz-app
description: Quiz and trivia app in one HTML file: timer, score, review. Questions from one QUESTIONS array (multiple choice or true or false), asked one at a time with a timer bar and feedback, points for speed and streaks, a results screen reviewing every answer, and a saved best score.
metadata:
  keywords: quiz, quiz app, quiz game, trivia, trivia game, trivia quiz, pub quiz, multiple choice, question game, exam practice, test yourself, knowledge test, revision quiz
---

# Quiz app

A tested one-file quiz: `templates/quiz-app.html`, eight general-knowledge questions in a card, in dark-ui's kind of tokens and one accent.

## When to use
- A quiz, trivia game, exam or revision practice, a "test yourself" page: questions asked one at a time and scored.
- Flip cards studied again and again (spaced repetition): start from flashcards.
- Not for a survey with no right answers (dark-ui), or an arcade game (canvas-game).

## Procedure
1. Copy `templates/quiz-app.html` whole. Its parts: Tokens, The card and its three screens (CSS); Settings, Best score, The quiz, Drawing, Input (script).
2. Write the questions in `QUESTIONS`: `q`, `choices` (2 to 4; true or false is `["True", "False"]`), `answer` (the right choice's index, from 0) and `why` (a line shown after the answer and in the review). Check every fact.
3. Change the Settings: `TITLE`, `BEST_KEY` (one per quiz), `TIME` (seconds a question), `POINTS`, `SPEED_BONUS`, `STREAK_BONUS`, `STREAK_MAX` and `SHUFFLE`. The start screen's words come from them (`drawStart`).
4. An exam with no clock: a large `TIME`, `.timer` hidden.
5. Everything goes through `quiz`: `start()`, `answer(i)` (-1 is time's up), `next()`; its `state` is start, question, feedback or results, and every move checks it first, so a double tap or a late key does nothing. Draw only in `drawQuestion`, `drawFeedback`, `drawResults` and `drawTop`.
6. Colours only in the tokens: `--accent` for buttons and focus, `--ok` and `--danger` for right and wrong, `--warn` for the timer's last half.
7. Keep `window.quiz` (`state`, `question`, `index`, `score`, `streak`, `best`, `answers`, `deadline`, `QUESTIONS` and the moves).

## Pitfalls
- `localStorage` throws in a sandboxed page, as in Chimera's chat: only touch it inside `try`, as `loadBest` and `saveBest` do; the best score still lasts the visit.
- Keys go by `e.code` (`Digit1`, `Numpad1`, `Enter`, `Space`, arrows). Enter acts on the screen and stops the button's own click; Space acts unless a focused button presses itself, so nothing happens twice.
- The timer runs off `performance.now()` in one `requestAnimationFrame` loop and stops while the page is hidden; not `setInterval`.
- The screens switch with `hidden`; keep `[hidden] { display: none !important; }`, or a `display` rule shows them all at once.
- Put question and choice text through `esc()` (or `textContent`) before it goes into HTML.
- Taps are `click` handlers on buttons (mouse, touch and keys all give one). No `alert` or `confirm`.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/quiz-app.test.js`: it loads with no errors on its start screen alone, is dark and passes contrast checks; every question has 2 to 4 choices with a right one and a why, true or false among them; Space starts a game asking each question once, with a shrinking timer; the right number key scores 100 plus up to 50 for speed, locks the choices and says why, and a second answer doesn't count; a tap, then the arrow keys and Enter, score streaks of +20 and +40; a wrong answer scores 0, ends the streak and shows the right one; running out of time counts as missed with the bar red; a number past the choices does nothing; Enter and → go on; the results give the score, right count and best streak, review every answer and keep the best score; Enter plays again, and a worse game keeps the best; choices sit two a row, one at phone width.
