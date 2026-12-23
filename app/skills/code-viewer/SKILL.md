---
name: code-viewer
description: Code viewer in one HTML file: highlighting, diff, JS runner. Syntax highlighting for JavaScript, Python, HTML (with its CSS and JS), CSS and JSON by a small tokenizer in the page, line numbers, Copy, a tab per file and Edit; a side-by-side or unified line diff (longest common subsequence) with changed words marked; Run for JavaScript in a sandboxed frame, its console shown.
metadata:
  keywords: code viewer, code snippet viewer, code snippets page, source code viewer, syntax highlighting, syntax highlighter, syntax highlight, code highlighter, diff viewer, code diff, compare code
---

# Code viewer

A tested one-file page: `templates/code-viewer.html`, five files in tabs and a diff of a function's two versions, in dark-ui's kind of tokens and one accent colour.

## When to use
- Showing code: a snippet or a few files, docs or a tutorial's code, in colour with line numbers.
- A diff of two versions. Its Run shows what a JavaScript sample prints; for a playground to type and run JavaScript in, start from code-playground.
- Not for running other languages, or a full editor.

## Procedure
1. Copy `templates/code-viewer.html` whole. Its parts: Tokens, Layout, Parts (CSS); Settings, the sample blocks after `</main>`; then the script: the three lines that read the blocks, Highlighting, The diff, The page.
2. Change the Settings, the samples. A file is a `<script type="text/plain" data-file="app.js">` block, a tab each in their order; its name's ending is its language: `.js`, `.py`, `.html`, `.css` or `.json` (Run is for `.js`). The diff's two versions are the `data-before="price.js"` and `data-after="price.js"` blocks. The script builds `FILES` (`{ name, lang, code }`) and `DIFF` (`{ name, lang, before, after }`) from them: put new samples in blocks like these, never into JavaScript strings, and keep the blocks before that script and their `type="text/plain"` (without it the browser runs a sample as the page's own script).
3. Write the code in its block exactly as it is: backticks, `${…}`, quotes, backslashes, `<` and `&` need no escaping. The one rule: write a closing script tag as `<\/script>` (so an HTML sample's own `<script>` closes with `<\/script>`); it shows and runs as `</script>`. Start the code on the line after the block's tag (that newline is dropped).
4. Colours are tokens: `--kw`, `--str`, `--num`, `--com`, `--fn`, `--prop`, `--tag`, `--attr`, and `--del`, `--add` for the diff (a changed word gets its line's tint twice).
5. Another language: a `RULES` entry of `[class, regex]` pairs tried in order at each place (regex literals, written with one backslash as in `/\d+/`; no capturing groups); a `"word"` is a keyword when its `KW` set has it, a call when `(` follows. A file whose name ends in the entry's name uses it.
6. For code only, leave out the diff's section, its two blocks, its script part and CSS; for a diff only, the files'.
7. Keep `window.viewer` (`FILES`, `DIFF`, `read`, `tokens`, `lcs`, `rows`, `wordMarks`, `show(i)`, `showDiff(mode)`, `run(code)`, `copy`, `ui`).

## Pitfalls
- A sample block is raw text to the browser, which ends it at the first `</script>`, even one in a string or a `//` comment: so a sample (an HTML page, or JavaScript that writes one) writes `<\/script>`, which `read()` turns back. Nothing else is touched, so write the code as it would be in a file of its own: an escape added for the page's sake (`` \` ``, `\${`, `&lt;`, a backslash doubled again) shows and runs as typed. A `<!--` in a sample needs its `-->` before any `<script` in it, or the block runs on past its own end.
- The script's regexes are regex literals, not strings: one backslash each (`/\/\/.*/`, `/\s+/`); doubled, they break or match something else.
- Code goes through `esc()` before it's HTML, and a token over several lines is cut at each line's end so every line closes its own tags.
- The box typed in is a transparent textarea over the coloured `<pre>`, with the same font, padding and `white-space: pre`: change one, change both, or the caret drifts off the text.
- Run makes a fresh `<iframe sandbox="allow-scripts">` from `srcdoc`: no `allow-same-origin`, so the code can't reach the page or its storage. `prelude()` goes first on one line (no `//` comments in it), then the code as a script of its own from a `data:` address, so an error comes with its words and the code's own line (of a frame's inline script Safari only says "Script error."); its `onerror` returns true and `onunhandledrejection` calls `preventDefault()`, so errors show on the page, not in the page's console. An endless loop still freezes the tab.
- An `onclick` that returns `false` cancels the click; `navigator.clipboard` may be refused in a sandbox, and Copy says so.
- The diff's table is lines × lines numbers: fine up to a few thousand lines.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/code-viewer.test.js`: no errors, dark, every code colour reads at 4.5:1; the samples come from their blocks as written (a template literal with `${…}`, a regex, quotes and backslashes; an HTML sample's `<\/script>` as `</script>`), each starting on its first line, and such a sample, read from a block as the browser parsed it, shows and runs as written; the tokenizer gives keywords, strings, numbers, comments, calls, properties, tags and attributes in all five languages, CSS and JS inside HTML too, and the text back whole; a tab a file, a numbered line a line, colours drawn, the typing box exactly over the code; Copy takes the file's text; Edit lets you type and the colours follow; Run shows logs, warnings, objects, an error with its line, a rejected promise, a syntax error and `</script>` in a string, from a frame that can't reach the page and leaks nothing into its console; the diff pairs changed lines, marks the added words, keeps the colours, side by side and unified; at phone width the cards fit and the diff scrolls inside its own.
