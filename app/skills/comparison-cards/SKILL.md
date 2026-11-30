---
name: comparison-cards
description: Compare products or plans side by side: cards and specs. One HTML file from OPTIONS (name, price, rating, best for, pros, cons, specs): cards with rating bars and pros and cons badges, the recommended one highlighted, a spec table marking the best values with a switch for only the rows that differ, sorting by price or rating, 2 to 4 picked, swiping on phones.
metadata:
  keywords: product comparison, comparison table, comparison chart, comparison page, compare page, comparison site, comparison website, comparison matrix, versus page, plan comparison, pricing comparison, feature comparison, spec comparison, specs comparison, side by side comparison, pros and cons page
---

# Comparison cards

A tested one-file comparison page: `templates/comparison-cards.html`, five made-up pairs of headphones, dark with an amber accent. It loads nothing: it's HTML and CSS, made from the arrays in its script.

## When to use
- Comparing products, plans, tools or options: a versus page, a plan or pricing comparison, a feature or spec table, pros and cons side by side.
- A whole website with a pricing section: landing-page. Figures over time: dashboard.

## Procedure
1. Copy `templates/comparison-cards.html` whole and keep its parts: Tokens, Base, Controls, Cards, The spec table and Phones (CSS); Settings, Helpers, Render, What the controls do, Events, Start and `window.compare` (script).
2. Change the Settings first: `TITLE`, `INTRO`, `CURRENCY` and `PRICE_NOTE` (`" / month"` for plans), `MIN_PICK` and `MAX_PICK`, and `START`, the ids picked at first.
3. `SPECS` are the table's rows after price and rating: `key` (in each option's `specs`), `label`, `unit`, and for a number `better: "high"` or `"low"`, which marks the best value.
4. `OPTIONS`: `id`, `name`, `price`, `rating` (0 to 5), `bestFor` (the words after "Best for"), `pros`, `cons`, `specs` (by `SPECS` key; `true` and `false` show as Yes and No) and `recommended: true` on one at most.
5. Choose buttons call `choose(id)`, which marks the card and says so: send people on from there (a shop or a sign-up) once there is one.
6. The look is in the tokens: `--accent` (the pick, rating bars, Best marks, chips), `--pro` and `--con` (the badges).

## Pitfalls
- Every option needs every `SPECS` key: a missing one shows "–" and counts as a difference.
- Keep numbers as numbers (`40` with unit `" h"`, not `"40 h"`): Best marks compare them.
- Words go on the page through `esc()`: names, pros and specs may hold `<` or `&`.
- `.wide` holds the cards and the table to 316 px a pick (`--n`), so two picks aren't stretched across the page.
- The swipe row and the table scroll in their own boxes (`overflow-x: auto`), and `main`'s one column is `minmax(0, 1fr)`: keep both, or something wide pushes a phone's page sideways.
- No `alert`; `localStorage` only inside `try`: the chat's preview is a sandbox.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/comparison-cards.test.js`: nothing is loaded; it's dark, with text at 7:1 and muted text, the accent, its buttons and the pros and cons at 4.5:1; it opens with START picked, side by side; each card has its name, price, best for, a labelled rating bar as long as its rating, and its pros and cons as green and red badges; the recommended one has a ribbon and an accent border; sorting by price both ways and by rating, by function and by the menu, reorders the cards, chips and table columns; a fifth pick and fewer than two are refused, with the reason on the page; the table holds the picks' values with the best marked (none when they're equal); the switch and its words hide the rows the picks share, and a new pick changes which; Choose marks its card; markup in OPTIONS shows as text; at 390 px the cards are one row that swipes and snaps with the next one showing, the table scrolls in its box with its row names fixed, and nothing else sticks out sideways.
