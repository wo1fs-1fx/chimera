---
name: portfolio-site
description: Portfolio and résumé site in one HTML file: projects, CV. A dark personal site: avatar of initials, role and links, projects with tag filters, SVG art and a details dialog, a job timeline, skill levels, a résumé that prints cleanly, and a contact form that checks itself.
metadata:
  keywords: portfolio, portfolio website, portfolio page, online portfolio, personal portfolio, developer portfolio, designer portfolio, artist portfolio, photography portfolio, resume website, resume site, online resume, résumé website, cv website, cv site, online cv, personal site, personal website
---

# Portfolio site

A tested one-file portfolio and résumé for a made-up designer, Mira Castell, dark with one accent. `templates/portfolio-site.html` loads nothing: the avatar is CSS and each project's art is SVG made in code.

## When to use
- A personal portfolio, résumé or CV site: someone's work, jobs and skills, and a way to reach them.
- For a product or company site start from landing-page; for documentation, docs-site; for a shop, storefront.

## Procedure
1. Copy `templates/portfolio-site.html` whole and keep its parts: the CSS sections from Tokens to Contact form, and the script's content, art, building and `window.site`.
2. Set the look in the `:root` tokens only: `--accent`, `--accent-2` (its gradients' second colour) and `--accent-ink` (text on them).
3. Change the content, not the code: the name in `#name` (it makes the initials), `.role`, `.lead`, the links and the `.print-only` contact line; `PROJECTS` (title, year, role, tags, `art: [hue, seed]`, about, points), `JOBS` (newest first), `SKILLS` (`[name, level 1 to 5]`); the résumé's Education, Languages and Recognition.
4. The filters come from the projects' tags. `site.filter(tag)`, `site.openProject(i)`, `site.closeProject()`, `site.print()` and `site.submitForm(values)` drive the page.
5. A new section: an `id`, an `h2` and a link in `.links` (few links: on a phone they share a row with the initials); add its id to the `@media print` list to keep it off paper.
6. A new form field: an input with a `name`, `required` or a `type` to check, and a `small.err` after it.

## Pitfalls
- No picture, font or script files: draw with SVG and CSS (a photo only if the person gives one).
- Keep `[hidden] { display: none !important }`: the filters hide cards with `hidden`, which `.grid` would override.
- The details view is a real `<dialog>` (`showModal()`): its keydown handler also closes it on a scripted Esc, and a click on its backdrop closes it; keep its content inside `#d-body`.
- The form has `novalidate`: the page checks it by the browser's rules (`required`, `type="email"`) and writes under the fields, with no bubbles. Show what a person typed with `textContent`; content goes through `esc()`.
- Print turns the tokens black on white and hides the nav, work, form and buttons.
- `localStorage`, if you add it, only inside `try`: the chat's preview is a sandbox.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/portfolio-site.test.js`: dark from its tokens, text at 7:1, muted text, the accent, buttons, initials and faults at 4.5:1; the avatar a circle of the name's initials, a role and links, no pictures; a card a project, each with its own SVG art, three columns; a tag's filter shows only its projects, All all of them; a card opens a modal dialog with focus inside, on screen, closed by Esc, its × or a click outside; every job on the timeline, the current one filled; a labelled meter a skill, filled to its level; printed, the nav, work, form, footer, avatar and buttons go and the rest is black on white; Print calls the browser's print; the form sent empty marks all three fields, catches a bad email and a blank name, then thanks the person by name; in a 390 px frame nothing sticks out sideways, the nav folds to the initials with every link in view, all stacks in one column and the dialog fits.
