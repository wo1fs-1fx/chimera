---
name: docs-site
description: Documentation site in one HTML file: sidebar, search, API. A dark docs or wiki site, one Markdown block a page: a sidebar of sections and pages, Markdown pages with code to copy, tables and callouts, API endpoint cards, an outline, previous and next, a search that marks what it finds, #/page addresses, a menu on phones.
metadata:
  keywords: documentation site, documentation website, docs website, wiki, knowledge base, knowledgebase, api docs, user guide, user manual, product manual
---

# Docs site

A tested one-file documentation site for a made-up API, Larkspur, dark with one accent. `templates/docs-site.html` loads nothing: each page is Markdown in a `<script type="text/markdown">` block of its own, read into `DOCS` and turned into HTML by the page.

## When to use
- Documentation, a wiki, a knowledge base or help centre, API docs, a user guide or manual: pages in sections, with search.
- For one long product page start from landing-page; for a dashboard, dashboard.

## Procedure
1. Copy `templates/docs-site.html` whole and keep its parts in its order: the one-line guard script in `<head>`, the CSS from Tokens to Narrower, the layout, the script's Markdown (`md`, `endpoint`), the reader (`readPage`, `docsFrom`: once the page has loaded they make `DOCS` and `PAGES`) and sidebar, routing and search with `window.docs`, and then the page blocks, last in the body.
2. Set the look in the `:root` tokens only: `--accent` (links, the current page, found words) and `--accent-ink`; `--ok`, `--warn` and `--danger` colour the methods and callouts.
3. Write each page as one block, after the main `<script>` and before `</body>`, in the order the pages go: `<script type="text/markdown" data-id="install" data-title="Installation" data-section="Getting started">`, then its Markdown, then `</script>`. `data-id` is the page's address, `#/id`; `data-title` its title (its heading and its link); `data-section` its group in the sidebar. Sections come in the order they first appear, and a block with no `data-section` goes in the section of the one before it. Pages aren't nested in anything, so there are no brackets or commas to balance between them; add, remove or move a page by its block alone. Rename the brand in `.brand` and `<title>`.
4. API endpoints are Markdown too: in a page, a heading `## GET /v1/things` (or `POST`, `PUT`, `PATCH`, `DELETE`, then a path starting with `/`) starts a card with the method in its colour, and what follows up to the next `##` heading goes in it: a line about it, a parameter table (`| Parameter | Type | About |`, each name in backticks, `(required)` after a required one, shown as a badge) and `~~~Request` and `~~~Response` code blocks. `###` headings and code blocks stay in the card.
5. The Markdown it reads: `##` and `###` headings (the outline lists them), paragraphs, `-` (or `*`) and `1.` lists, code blocks fenced with `~~~lang` (three backticks work too; each gets Copy), tables (`| a | b |`, then `|---|---|`), callouts (`> [!NOTE]`, `> [!TIP]` or `> [!WARNING]`, then `>` lines), `` `code` ``, `**bold**`, `(required)` and links: `[text](#/id)` to a page, `#/id/heading-id` to a heading; other links open in a new tab. A block's lines may be indented: the indent they all share is taken off.
6. `docs.go(id, heading)` (through the address), `docs.show(id)`, `docs.search(words)` and `docs.menu(open)` drive it.

## Pitfalls
- The one rule: a block is plain text, so backticks, `${`, quotes and apostrophes go in as they are, with nothing escaped. Only a closing script tag would end a block early, so inside one write it `<\/script>` (in `` `code` `` and code blocks too): the page shows `</script>`. Likewise write `<\!--` for the start of an HTML comment, or close the comment in the same block: an open `<!--` before a `<script` tag swallows the rest of the page. When a block breaks either way, the page says so in the console, and Chimera's play reports it.
- Fence code with `~~~`: three backticks work in the page, but a line of only backticks would end the ```html block your answer puts the page in.
- Keep `type="text/markdown"` on every block and end each with its own `</script>`: without the type the browser runs the Markdown as JavaScript. Keep the blocks after the script: then a block left open takes only the end of the file with it, and the page still runs.
- A page's title is its `data-title`, so start its Markdown at `##` (a `#` line is not a heading). The attributes are HTML: write `&quot;` for a `"` in a title.
- Ids: unique, lowercase, no spaces or `/`. A heading's id is made from its words, so keep a page's headings different.
- In a table every `|` starts a new cell, even inside `` `code` ``: put such code in a code block.
- Everything is escaped first, so HTML in a page shows as text; keep `esc()`.
- A sandboxed preview refuses the clipboard: Copy then selects the code instead (keep its `try`).
- Keep `[hidden] {display: none !important;}`: search hides pages and sections with `hidden`.
- `localStorage`, if you add it, only inside `try`.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/docs-site.test.js`: dark from its tokens, text at 7:1, muted text, links, found words, method and callout colours at 4.5:1 or more; the pages are the page's blocks, each with its id, title and section, after the script that reads them (a block left open to the end of the file reads without the file's closing tags), `DOCS`'s sections come in the order the blocks first name them, and no block's words are left on the page; the sidebar has DOCS's sections and pages and opens on the first, marked current; `go`, a sidebar link, Back and an unknown address all route by `#/page`; `md()` reads headings, bold, code, page and site links, both lists, code blocks with their language and Copy, tables and the three callouts, and shows written HTML as text; a block's words come through as written (backticks, `${`, quotes, an apostrophe, `<\/script>` back as a closing tag, the shared indent off, code fenced with three backticks too), and a block with no section joins the one before; Copy copies or selects the code; the API page has a card for each `## GET /path` heading in its Markdown with its method in colour, path, a row a parameter (required ones marked), request and response as written; a card holds `###` headings and code with `##` in it and ends at the next `##` heading, and a heading like `## GET requests` stays a heading; the outline lists the headings and a click brings one under the top bar; previous and next follow the order; a search keeps only the pages with the words, shows them marked in context and on the page (code too), hides empty sections, says when nothing matches and clears; in a 390 px frame nothing sticks out sideways, the sidebar folds behind the menu button, which slides it in, Esc closes it and a chosen page closes it.
