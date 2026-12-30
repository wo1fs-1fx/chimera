---
name: list-app
description: To-do and notes list app in one HTML file, saved locally. Add, edit, mark done, delete with Undo, drag to reorder, filters, search, counts, keyboard shortcuts and JSON import and export; it keeps the list in localStorage where it can and works without it.
metadata:
  keywords: todo, todo list, to do list, to-do list, todo app, to-do app, task list, task manager, task tracker, checklist, check list, notes app, note taking app, shopping list, grocery list, packing list, reading list, watch list, habit tracker, list app
---

# List app

A tested one-file list app: `templates/list-app.html`, a to-do list whose items can carry a note, in dark-ui's kind of tokens with one accent colour.

## When to use
- A to-do list, task list, checklist, notes app, shopping, packing, reading or watch list: anything people add to, tick off, sort and search.
- Not for a game (the game skills) or a page of figures and charts (dashboard).

## Procedure
1. Copy `templates/list-app.html` whole. Its parts: Tokens, Layout, Parts (CSS); Settings, Saved items, The list, Drawing, Input, Toasts (script).
2. Change the Settings first: `TITLE`, `NOUN` (the word for an item: task, item, book), `STORE_KEY` (one per app, so two apps don't share a list), `FILE_NAME`, `SAMPLE` (the list on a first visit) and `FILTERS` (label and test for each filter button).
3. An item is `{ id, text, note, done }`. To give it another field (a quantity, a due date, a tag), add it to `clean()` (loading and import), `edit()` and `saveEdit()`, `itemHTML()` (the row and its editor) and `exportJSON()`.
4. Change the list only through its functions: `add`, `edit`, `toggle`, `remove`, `move`, `importJSON`; each one goes through `change()`, which saves and redraws. `remove` and `importJSON` push the old list on `undos` first, so Undo and Ctrl+Z bring it back.
5. A habit tracker: a `days` list per item and a box per day in its row; a shopping list: a `qty` field.
6. Colours only in the tokens: `--accent` (and `--accent-ink` on it) for the boxes, counts and Add.
7. Keep `window.app` (the functions above, `items`, `saved`, `visible`, `counts`, `setFilter`, `setQuery`, `exportJSON`, `startEdit`).

## Pitfalls
- `localStorage` can throw in a sandboxed page, and in Chimera's chat what it holds is gone with the page: only touch it inside `try`, as `load` and `save` do, and keep `LASTS`, by which the page says when nothing can be kept.
- Put every bit of text through `esc()` before it goes into HTML (a title with `<` or `"` would break the page).
- Drag with pointer events and listen for `pointermove` and `pointerup` on the window: `setPointerCapture` sits in `try`, since a pointer a script made can't be captured.
- Space, Enter, E and Delete act only on a focused row, so a focused button still presses itself; typing in a box never sets off a shortcut.
- No `alert`, `confirm` or `prompt`: a sandboxed page may block them. Ask nothing; offer Undo in a toast.
- Import replaces the list and checks every item (`readList`); it never trusts the file.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800, where nothing saved lasts), by `tests/list-app.test.js`: it loads with no errors, is dark and passes contrast checks, says it can't save there and works anyway; it starts with its 5 samples and right counts; Enter and Add add to the top (not a blank line); a box marks an item done; To do, Done and All filter; search finds text and notes in any case, and says when nothing matches; a double-click or Edit opens the editor, Enter or Save keep the change, Esc drops it; × deletes with a toast whose Undo (and Ctrl+Z) puts it back in place; dragging a row by its grip past the third row moves it there; ↓, Space, Alt+↑, E, Esc, Delete, / and N do what the page says; Export gives every item as JSON, Import reads it back (also from a picked file), skips what isn't an item, refuses junk and can be undone; at phone width nothing sticks out.
