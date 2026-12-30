---
name: kanban-board
description: Kanban board in one HTML file: drag cards, WIP limits, undo. Columns (To do, Doing, Done) to add, rename or delete; cards with notes, a priority, a due date (overdue shown) and labels, dragged by mouse or finger or moved with the arrow keys, edited in place, deleted with Undo; search, a priority or label filter, saved locally, JSON export and import.
metadata:
  keywords: kanban, kanban board, kanban app, task board, scrum board, sprint board, project board, issue board, agile board, trello, trello board, trello clone, wip limit, work in progress limit, to do doing done
---

# Kanban board

A tested one-file board: `templates/kanban-board.html`, a product launch in dark-ui's kind of tokens with one accent colour.

## When to use
- A kanban, scrum, sprint, project or Trello-style board: cards that move through columns.
- Not for one list to tick off (list-app), or a page of figures (dashboard).

## Procedure
1. Copy `templates/kanban-board.html` whole. Its parts: Tokens, Layout, Parts (CSS); Settings, The board, Drawing, Input (script).
2. Put the board's name in `<title>` and `<h1>`, then change the Settings: `STORE_KEY` (one per board), `PRIORITIES` (id and label; each id has a colour token of its name, `--low` and so on) and `SAMPLE` (the first visit's columns and cards; `limit` is a column's work-in-progress limit, 0 for none; the last column holds finished cards, never overdue).
3. The board is `cols` (`{ id, name, limit }`) and `cards` (`{ id, col, title, notes, priority, due, labels }` in board order, `col` its column's id). A new card field goes in `card()` (which checks every field), the editor in `cardHTML()` (a box with that `name`) and the card's chips.
4. Change the board only through its functions: `addCard(col, fields)`, `editCard(id, fields)`, `moveCard(id, col, before)`, `deleteCard`, `addColumn`, `editColumn(id, name, limit)`, `deleteColumn`, `importJSON`; each goes through `change()`, which keeps the board before it for Undo (the toast's button and Ctrl+Z), saves and draws.
5. Colours only in the tokens: `--accent` (and `--accent-ink` on it) for focus, Save and Undo; `--low`, `--med`, `--high`, `--urgent` for the priorities.
6. Keep `window.board` (those functions, `undo`, `exportJSON`, `edit(id)` to open a card's editor, `day(n)` and `state()`).

## Pitfalls
- `localStorage` can throw in a sandboxed page, and in Chimera's chat what it holds is gone with the page: only touch it inside `try`, as the loading line and `save` do, and keep `LASTS`, by which the page says when nothing can be kept.
- Put every bit of text through `esc()` before it goes into HTML.
- Drag with pointer events, placing the card on `pointermove` (a script's `pointerup` comes where the press began), listening on the window. A finger drags only by the grip (`touch-action: none`), so touching a card still scrolls; on a phone the next column peeks in to drop on.
- Arrows, Enter and Delete act only on a focused card; nothing fires while typing in a box.
- No `alert`, `confirm` or `prompt`: offer Undo in the toast.
- Import replaces the board only after `readBoard` checks it; it never trusts the file.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800, where nothing saved lasts), by `tests/kanban-board.test.js`: no errors, dark, contrast checked, says it can't save; three columns and four cards; overdue in red, never in the last column; Enter in a column's box adds a card; a click opens the editor, Save keeps every field, a blank title isn't saved, Esc drops changes; Delete (button or key) undoes by toast and Ctrl+Z; arrows move a focused card up, down and across; dragging moves a card within and between columns, a finger only by the grip; over its limit a column's count turns red, and a new limit is kept; columns are renamed, added and deleted with Undo; search and Show filter by text, notes, priority and label; export and import (a picked file too) round-trip and junk is refused; at phone width nothing sticks out.
