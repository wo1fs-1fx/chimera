---
name: dark-ui
description: Dark style kit (CSS tokens and components) for pages and game menus. One HTML file with design tokens (dark greys, one accent, type, spacing, radius, shadows) and the components built on them, buttons, inputs, select, checkbox, switch, tabs, cards, a dropdown menu, a modal dialog, toasts, progress and health bars, a table and a game HUD, with the little JavaScript they need.
metadata:
  look: "true"
  keywords: dark mode, dark theme, ui, ui kit, style, styling, css, design system, components, buttons, menu, modal, dialog, hud, website style, settings page, game menu, pause menu
---

# Dark UI kit

A tested one-file style kit: `templates/dark-ui.html`. Its tokens and components make any page, app or game menu look finished and consistent in a dark style.

## When to use
- A page, app, dashboard, form or settings screen that should look clean and dark.
- A game's menus, pause screen, dialogs and HUD on top of a canvas (the game skills draw the game; this styles what's around it).
- Restyling a page someone wrote: put the tokens in and swap its colours and sizes for them.

## Procedure
1. Take the `:root` tokens whole. To change the look, change only them: `--accent` (and `--accent-ink`, its text colour) sets the mood; `--bg`, `--surface`, `--raised` and `--overlay` are the greys from the page up to menus.
2. Copy the CSS of the components you use (Base and Components) and their HTML from the page: `.btn` with `.btn-primary`, `.btn-secondary`, `.btn-ghost` or `.btn-danger`; `.field` with `.input` or `.select`; `.check`; `.switch` (a button with `role="switch"` and `aria-checked`); `.tablist` and `.tab` with their panels; `.card`; `.menu-wrap` and `.menu`; `dialog.modal`; `.toasts`; `.bar` (and `.bar.health`); `.table`; `.hud`.
3. Copy `window.ui` and the event wiring for the components that need it: `ui.setTab(id)`, `ui.openModal(id)`, `ui.closeModal(id)`, `ui.toast(text, "ok" | "danger", ms)` and `ui.setBar(el, 0 to 100)`.
4. Leave out "This page's layout" (`.page`, `.grid`, `.row`, `.stack`) or keep the last two as small helpers.
5. For a game: put the HUD and menus in HTML over the canvas (`position: fixed`), and pause the game while `dialog.modal` is open.

## Pitfalls
- Use the tokens (`var(--surface)`), never new colours in components: that's what keeps the page consistent, and the token pairs are checked for contrast.
- Keep `--muted` for secondary text only; `--faint` is for placeholders and disabled things, too faint for anything to read.
- Use a real `<dialog>` with `showModal()`: the page behind can't be clicked or tabbed to. Its Esc handler also closes it when the key comes from a script.
- Give a menu `hidden` (not `display: none` in CSS), so the code that opens and closes it works.
- Keyboard: tabs move with the arrow keys, menus with the arrow keys and Esc, and `:focus-visible` shows a ring; keep those when you change the HTML.
- System fonts only: a web font would need the internet and slows the first paint.
- Don't load `localStorage` or anything else that a sandboxed page refuses; this kit needs neither.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/dark-ui.test.js`: it loads with no errors, the page is dark, text on a card reads at 7:1 or more and muted text at 4.5:1 or more (as do the primary and danger buttons), every kind of button is there with one disabled, tabs change by click, by the arrow keys and by `ui.setTab`, the switch flips, the menu opens with its first item focused, moves with the arrow keys, closes on Esc, a choice or a click elsewhere, the dialog opens as a true modal with focus inside, closes on Esc and on Save (which says what it saved in a toast), a toast goes by itself, and the health bar turns amber and red as it falls.
