---
name: landing-page
description: Dark one-page website: hero, features, pricing, contact. One HTML file for a product or company: a sticky nav with a menu button on phones, a hero with two calls to action, six features with SVG icons, a showcase drawn in CSS and SVG, testimonials, three price tiers, an FAQ accordion, a contact form that checks itself and says thanks, a footer, design tokens and reveal on scroll.
metadata:
  look: "true"
  keywords: landing page, website, web site, company website, company site, product page, marketing page, marketing site, homepage, home page, one page site, one-page website, startup site, business website, saas website
---

# Landing page

A tested one-file website for a made-up product, Corvio, dark with one accent colour. `templates/landing-page.html` loads nothing: its icons and showcase are inline SVG and CSS.

## When to use
- A landing page, product or company site, startup or business homepage, a one-page site.
- For an app's screens or a game's menus start from dark-ui; for 3D on a page, from three-scene; a portfolio or résumé, from portfolio-site; documentation or a wiki, from docs-site; a shop, from storefront; a page of links, from link-in-bio.

## Procedure
1. Copy `templates/landing-page.html` whole and keep its parts: Tokens, Base, Nav, Hero, Showcase, the other sections' CSS, Reveal on scroll, and the script's `window.site` and its events.
2. Set the look in the `:root` tokens only: `--accent` and `--accent-ink` (text on it) set the mood; `--bg`, `--surface`, `--raised` and the borders are the greys.
3. Rewrite the words: the brand, the hero's `h1` (its `span` is the accent part) and `.lead`, the six `#features` cards (each a 24 × 24 inline SVG), the `#showcase` stats and chart, the quotes, the three `.tier`s (one `.featured`), the FAQ's `.q` buttons and answers, the footer. Keep each section's `id`: the nav links and `site.goTo(id)` use them.
4. A new section: an `id`, an `h2`, a `.grid` of `.card`s; add `reveal` to what should fade in, and a link in `.links`.
5. A new form field: an input with a `name`, a `small.err` after it and a rule in `RULES` ([check, message]). `site.submitForm(values)` fills, checks and thanks; there's no server, so send it somewhere once there is one.

## Pitfalls
- No picture, font or script files: draw with inline SVG and CSS.
- Keep `.js .reveal`: things are hidden only once the script runs, and the `prefers-reduced-motion` rule shows them at once and turns smooth scrolling off.
- `scroll-margin-top` keeps headings out from under the sticky nav; change `--nav-h` with the nav.
- The links fold behind the menu button under 760 px (the `@media` rule); open and close it with `site.menu()`, which keeps `aria-expanded` in step.
- The form has `novalidate`: the page checks it and writes under the fields. Don't add `required`, or the browser's bubbles show instead.
- Put what a person typed on the page with `textContent` (the thank-you does), never `innerHTML`.
- `localStorage`, if you add it, only inside `try`: the chat's preview is a sandbox.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/landing-page.test.js`: dark from its tokens, text at 7:1 or more, muted text and the accent buttons at 4.5:1; a hero with two calls to action, six features with SVG icons, a showcase in CSS and SVG, three quotes, three tiers (one featured), an FAQ and a footer, and no pictures loaded; the nav stays at the top; `site.goTo` and a nav link scroll smoothly to a section just under it; cards fade in as they come into view, and a reduced-motion rule turns both off; the menu opens and closes on Escape and a click outside; one answer opens at a time; the form sent empty marks all three fields and focuses the first, catches a bad email, then thanks the person by name; in a 390 px frame nothing sticks out sideways, the links fold behind the menu button, features, prices and the form stack in one column, and the button opens the menu and a link closes it.
