---
name: data-table
description: Data table in one HTML file: sort, filter, search and CSV. Rows from a ROWS array shaped by a COLUMNS spec (text, number, date, currency, tag): sort by a column (more with Shift), a filter under each, search over all, pages, columns to show or hide, row selection, CSV export and import (pasted or a file), a header that stays put and cards on phones.
metadata:
  keywords: data table, sortable table, filterable table, searchable table, table with search, table with filters, paginated table, data grid, datagrid, csv viewer, csv table, spreadsheet view, records table, admin table
---

# Data table

A tested one-file data table: `templates/data-table.html`, a shop's customers, in dark-ui's kind of tokens with a sea-green accent.

## When to use
- Records to sort, filter, search, page through, select and export: customers, orders, inventory, a CSV.
- A dashboard of charts is the dashboard or charts skill; a to-do list, list-app.

## Procedure
1. Copy `templates/data-table.html` whole. Its parts: Tokens, Layout, Parts, A phone (CSS); Settings, Helpers, Filters, search and sorting, CSV in and out, Drawing, Input (script).
2. Settings: `TITLE`, `FILE_NAME` (Export's file), `LOCALE`, `CURRENCY`, `PAGE_SIZES` (it starts on the first).
3. `COLUMNS`: `{ key, label, type }`, type `text`, `number`, `date` (`"YYYY-MM-DD"`), `currency` or `tag`. Order them as they should show.
4. `ROWS`: objects by key, or arrays in the order of `COLUMNS`. Numbers as numbers (no `$` or commas), dates as `"YYYY-MM-DD"`, a missing value `""`. Use the person's real rows, never made-up ones.
5. Change through `table` and redraw: `sortBy(key, add)`, `state` (`sort`, `filters`, `q`, `page`, `size`, `hidden`), `importCSV(text, replace)`, `exportCSV()`, then `drawHead()`, which draws it all.
6. Colours only in the tokens: `--accent` (`--accent-ink` on it) for Export, focus and selected rows.
7. Keep `window.table` (`rows`, `COLUMNS`, `state`, `selected`, `view()`, `passes()`, `parseCSV()`, `toCSV()` and the moves).

## Pitfalls
- Typing in a filter redraws only the body (`drawBody`); redrawing the header would take the focus from the box.
- Put every value through `esc()` before it goes into HTML; `show()` formats it by its column's type.
- A filter is words to find, or `> 100`, `<= 50`, `= 12` for numbers and dates (`= 2024-05` is that month). Search looks in each value as shown and as stored, without case or accents.
- Import matches the CSV's header to the columns by label or key; it reads quotes, line breaks in quotes and tab-separated lines from a spreadsheet, and drops columns it hasn't got.
- Export is a Blob download (the sandbox allows it), with a byte-order mark so spreadsheets read UTF-8. No `alert`, `confirm` or `prompt`.
- Phone cards come from a container query on `main` and each cell's `data-label`.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/data-table.test.js`: no errors, dark, contrast checks pass; page 1 of 2, values formatted by type, numbers on the right, tags as pills; a click sorts up, again down, Shift-click sorts within the first column, a plain click starts over; filters find words without accents, take > <= = < on numbers and dates, combine, keep the focus, go back to page 1; search finds a tag, a value as shown and a name without accents, and says when nothing matches; pages and 25 a page; the Columns menu hides and shows a column, closes on Esc and a click elsewhere, keeps the last one; a row's box, the header box (what the filters show, a dash for some), selection through a sort; Export writes quoted CSV with a byte-order mark, only selected rows and shown columns; import adds pasted rows matched by header, tabs, quotes, numbers with commas, refuses junk, sorts empties last, reads back its own export, and a chosen file replaces every row; the header stays put while rows scroll; on a phone rows become cards and nothing sticks out.
