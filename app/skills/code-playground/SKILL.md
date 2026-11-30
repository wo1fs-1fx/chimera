---
name: code-playground
description: JavaScript playground in one HTML file: an editor and a console. Type JavaScript and Run it (or Ctrl+Enter) in a Web Worker of its own; its console.log, info, warn and error, objects, what it returns and errors with their line show beside it; a loop that never ends can be stopped; examples to pick from, line numbers, Tab.
metadata:
  keywords: code playground, javascript playground, js playground, javascript repl, js repl, javascript console, js console, run javascript, run js, code runner, try javascript, javascript sandbox, practice javascript
---

# Code playground

A tested one-file page: `templates/code-playground.html`, a JavaScript editor beside a console, four examples in a picker, dark with one accent colour. Its runner is done and tested: keep it, and change the examples, the title and the colours.

## When to use
- A playground, REPL, console or sandbox to type JavaScript into and run, a page of runnable examples, or JavaScript practice.
- For showing code in colour, files in tabs or a diff, start from code-viewer. The code here runs apart from the page (no `document`), so for a page that draws, start from a canvas skill.

## Procedure
1. Copy `templates/code-playground.html` whole and keep its parts in its order: Tokens, Layout, Parts (CSS); the header, the two cards; then the script (Settings, The page, Running, and the start at `DOMContentLoaded`); then the example blocks, last in the body.
2. Change the title (`<title>` and the `h1`), `SETTINGS.timeLimit` (seconds before a run is stopped) and the colours, in the `:root` tokens only: `--accent` and `--accent-ink` for Run, `--info`, `--warn`, `--error` and `--result` for the console's lines.
3. Examples: each is a `<script type="text/plain" data-example="Its name">` block after the script, in the picker's order; the first is shown and run when the page opens. Write its JavaScript on the line after the tag, exactly as it would be in a file. Add, remove or reorder examples by their blocks alone; never put code in JavaScript strings.
4. An example's code runs inside an async function, so `await` and `return` work at its top: what it returns shows as `← value`.
5. `window.playground` (`run(code)`, `stop()`, `load(i)`, `read(block)`, `EXAMPLES`, `running`, `SETTINGS`) drives it.

## Pitfalls
- A block is raw text to the browser, which ends it at the first `</script>`, even one in a string or a comment: write it `<\/script>` in a block; `read()` turns it back. Nothing else is touched, so `` ` ``, `${`, quotes, backslashes and regexes such as `/<\/?b>/` go in as they are.
- Keep `type="text/plain"` on every block: without it the browser runs the example as the page's own script.
- The code runs in a Web Worker: no `document`, `window`, `localStorage` or `alert`, and the page can't be reached from it; `console` and `fetch`, `setTimeout`, `Math`, classes, `async` all work. A worker has its own thread, which is why Stop and the time limit can end a loop that never ends without the page freezing.
- `inWorker()` is sent to the worker as text (`"(" + inWorker + ")()"`), so it can use nothing from the page: keep everything it needs inside it. Error lines count from the code's first line (`at()`), whatever `inWorker` holds.
- The script's few regexes are regex literals, one backslash each; most of the reading is done with `split` and `join`, which are hard to get wrong.
- Keep the blocks after the script: then a block left open takes only the end of the file with it.
- In the page's own script too, even in a `//` comment, a closing script tag ends it: no error, the rest just shows as text on the page. Write `<\/script>` there, or reword.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/code-playground.test.js`: dark, text at 7:1, every console colour at 4.5:1 or more; an example a block after the script, named by its `data-example`, listed in the picker, read as written (a template literal, a regex with `<\/`, quotes, backslashes, and `<\/script>` read as `</script>`) and run so, the first run on opening; logs, info, warnings and errors, a short value on one line and a longer one laid out over lines, sets, maps, bigints, an object that holds itself, a function, `await` and `return` at the top; a thrown error, a syntax error, an error from a timer and something thrown that isn't an Error, each with its line, marked beside the code; no `document`, storage or parent in the code; a loop that never ends leaves the page free and is ended by Stop and by the time limit; 5,000 lines cut at 2,000; line numbers, Ctrl+Enter, Tab, Clear, each example loading and running as it should; at phone width nothing sticks out.
