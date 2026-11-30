---
name: link-in-bio
description: Link-in-bio page: avatar, links, socials, sign-up, share. One phone-first HTML file from PROFILE, FEATURED, LINKS and SOCIALS: avatar initials, link buttons with SVG icons, a featured card with canvas art, social icons, a newsletter sign-up, a share button that falls back to copying, three themes.
metadata:
  keywords: link in bio, linkinbio, bio link page, linktree, link tree, link hub, links page, page of links, all my links, creator page, social links page, digital business card
---

# Link in bio

A tested one-file link page for a made-up illustrator, Wren Halloway: `templates/link-in-bio.html`. Phone first (one column, 560 px at most, centred on wide screens), dark with one accent colour. It loads nothing: icons are SVG paths and the art is drawn on a canvas.

## When to use
- A link-in-bio or links page for a creator, artist, band, shop or small business; a digital business card, with contact links.
- A site with sections and pricing: landing-page. An app's screens: dark-ui.

## Procedure
1. Copy `templates/link-in-bio.html` whole and keep its parts: Tokens, Base, the parts' CSS; in the script Settings, Helpers, Render, The featured animation, Sign-up, Share, Start and `window.bio`.
2. Change the Settings: `THEME` (`"dusk"` violet, `"moss"` green, `"ember"` orange), `PROFILE` (`name`, whose initials the avatar shows, `handle`, `bio`, `url`: what Share sends), `FEATURED` (`tag`, `title`, `text`, `cta`, `url`), `LINKS` (`title`, `url`, `icon`, optional `sub` and `badge`), `SOCIALS` (`label` for screen readers, `url`, `icon`).
3. `icon` names one of `ICONS`, a 24 × 24 line drawing as one SVG path; add one there for a new kind of link.
4. A new theme: a `[data-theme="name"]` rule with `--bg`, `--surface`, `--text`, `--muted`, `--accent` and `--accent-ink`, and its name in `THEMES`.
5. The art is `draw()`: stars, a moon and waves in the accent colour, moved by `anim.t` (seconds). Change what it draws, not the loop: `animate(on)` plays and pauses it.
6. The sign-up checks the email (`EMAIL`) and thanks; there's no server, so post it to the mailing list once there is one.

## Pitfalls
- No picture, font or script files: social marks are simple glyphs named by `label`.
- Words go on the page through `textContent` or `esc()`, never raw into `innerHTML`.
- The chat's sandboxed preview refuses `navigator.share` and `navigator.clipboard`: `share()` asks the frame's permissions policy first (so Chrome logs nothing), catches every refusal and ends by showing the link selected in a box. Keep that order; no `alert` or `prompt`.
- Web links open in a new tab (`rel="noopener"`); mail links don't.
- The art toggles on `click`, not `pointerdown`: a finger scrolling over it isn't a tap. Moving art needs its pause button.
- Inputs need 16 px words, or phones zoom in on them.
- `localStorage`, if you add it, only inside `try`.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/link-in-bio.test.js`: nothing is loaded; each theme is dark, text at 7:1, muted text, accent, buttons and messages at 4.5:1; initials, name, handle and bio come from PROFILE; a button per link with its address, words, badge, SVG icon and new tab, stacked and tall enough to tap, and one added after `render()` shows, escaped; one row of labelled social icons; the art is sharp, moves, pauses and plays by button or tap, and takes a theme's accent; the sign-up marks an empty or bad email and thanks a good one; Share uses the sheet, does nothing when it's closed, copies when sharing is refused, shows the link selected when copying is too (Escape and Done close it), tries neither where the frame forbids them; at 390 px nothing sticks out sideways and links, socials and sign-up fit; with reduced motion the art starts paused on a still frame.
