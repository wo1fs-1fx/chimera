---
name: timeline-stepper
description: Timeline and stepper in one HTML file: a roadmap, a how-to. A timeline from an EVENTS array (date, title, text, tag) with a tag filter and a today marker, down the page on a phone and across it on a wide screen; and a stepper from a STEPS array with Next and Back, a progress bar, a check on each step before going on, a finished state and keys. A roadmap and a tutorial as examples.
metadata:
  keywords: timeline, history timeline, project timeline, company timeline, event timeline, product roadmap, project roadmap, roadmap page, roadmap timeline, milestones page, milestone timeline, stepper, step by step guide, onboarding steps, onboarding flow, setup wizard, form wizard, multi step form, process steps, tutorial steps
---

# Timeline and stepper

A tested one-file page: `templates/timeline-stepper.html`, an app's roadmap (a timeline) and a first-brew tutorial (a stepper), in dark-ui's kind of tokens with one accent colour. Use either part alone or both.

## When to use
- A timeline: a history, a project or product roadmap, milestones, a changelog, a company's story.
- A stepper: a tutorial, an onboarding or setup flow, a recipe, a process, a multi-step form that checks each step.
- Not for a quiz scored at the end (quiz-app), or a list to tick off (list-app).

## Procedure
1. Copy `templates/timeline-stepper.html` whole; to keep one part, drop the other's section, CSS and script part. Its parts: Tokens, Layout, The timeline, The stepper (CSS); Settings, The timeline, The stepper (script).
2. Put the page's words in the HTML (`<title>`, `<h1>`, the two `<h2>`) and the done message in `drawStep()`.
3. `EVENTS`, oldest first: `{ date, title, text, tag }`, the date "YYYY", "YYYY-MM" or "YYYY-MM-DD"; the tag buttons come from the tags used. Events before today get a filled dot, and "Today" sits before the first one to come.
4. `STEPS`: `{ title, text, check }`, a check being `{ type: "tick", label }`, `{ type: "choice", label, options, answer: index }` or `{ type: "number" | "text", label, answer }` (text compared in any case), with a `hint` shown when Next comes before it's met; a step with nothing to do has no `check`.
5. The timeline turns across when its card is 720 px wide (`@container` on `.card`); change that number, not a media query.
6. Keep `window.timeline` (`EVENTS`, `shown`, `when`, `setTag`, `tag`) and `window.stepper` (`STEPS`, `next`, `back`, `go(i)`, `reset`, `passes(i)`, `answer(value)`, `at`, `done`).

## Pitfalls
- An `onclick = …` handler that returns `false` cancels the click, so a checkbox won't tick: give handlers braces.
- Steps come in order: `go(i)` refuses while a step before `i` isn't met, and Start again clears every answer.
- Keys act in the stepper or with nothing focused: ← and → step, Enter in an answer is Next; arrows in a text box or among radio buttons are left alone.
- `[hidden] { display: none !important }`, or a hidden element with a display rule still shows.
- Dates are local: "2026-03" is 1 March 2026 at 00:00 here.
- No `localStorage`, `alert` or library is needed.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/timeline-stepper.test.js`: no errors, dark, contrast checked; the timeline shows six events with their dates, done ones before today and "Today" before the first to come; a tag shows only its events, All shows all; it runs across a wide card and down a 360 px one with nothing sticking out; the stepper starts on step 1 of 5 with Back off and later steps locked; Next before a check is met stays, shows the hint and focuses the check; a tick, a typed number (wrong, then right with Enter) and a choice (wrong, then right) each open the way on; the bar and dots follow; Back keeps answers; ← and → step, but not when the focus is elsewhere on the page; Finish shows the done state with every dot to go back to; Start again clears it all; at phone width nothing sticks out.
