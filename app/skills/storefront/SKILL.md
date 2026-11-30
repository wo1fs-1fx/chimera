---
name: storefront
description: Online store in one HTML file: products, cart, checkout. A dark shop from one PRODUCTS array: product art in SVG, category and price filters, sorting and search, a product view with colours and quantity, a cart drawer with quantities, removal and the sums, a checkout form (no payment) and an order-placed screen; the cart kept in localStorage.
metadata:
  keywords: online store, online shop, ecommerce, e-commerce, shop website, shop site, web shop, webshop, product catalog, product catalogue, shopping cart, add to cart, merch store, merch shop, sell products online
---

# Storefront

A tested one-file shop for made-up homeware, Fern & Kiln, dark with one accent. `templates/storefront.html` loads nothing: each product is drawn in SVG in the colour chosen.

## When to use
- An online shop, a product catalogue with a cart, a merch shop, a small e-commerce site.
- For one product's marketing page, start from landing-page.

## Procedure
1. Copy `templates/storefront.html` whole and keep its parts: the CSS from Tokens to the cart, and the script's shop data, helpers, `render`, `drawCart` and `window.shop` with its events.
2. Set the look in the `:root` tokens only: `--accent` and `--accent-ink` (buttons, the chosen filter, the cart count).
3. Change the shop in its data: `PRODUCTS` (`id`, `name`, `price` in dollars, `category`, `rating`, `stock` (0 is sold out), `art`, `colors: [[name, hex]]`, `about`), `TAX`, `SHIPPING`, `FREE_FROM` (free shipping from this subtotal), `KEY` (the saved cart's name); the brand, `<title>` and `h1`.
4. A new kind of product: a shape in `ART` (a 100 × 100 box, `fill` or `stroke` in `currentColor`) named in its `art`. The category chips come from the products.
5. `shop.set({ cat, max, sort, q })`, `open(id)`, `close()`, `add(id, colour, n)`, `setQty(i, n)`, `totals()` (cents), `cart(open)`, `step(name)` and `place(values)` drive it.

## Pitfalls
- No picture files: draw products in `ART`. Money is counted in cents (`cents`, `money`), so sums don't drift.
- `localStorage` only inside `try` (`load`, `save`): the chat's preview refuses it, and the cart then lasts while the page is open.
- The filters are one `<form id="filters">`, read with `FormData`; the search box joins it with `form="filters"` and is heard through `document.oninput`.
- The product view is a real `<dialog>`: its Esc handler stops the key, so Esc closes only the top layer.
- The cart drawer slides by `transform`, hides with `visibility` and makes `#page` `inert` while open. Keep `[hidden] { display: none !important }`.
- Checkout uses the browser's checks (`required`, `type="email"`, `reportValidity()`): call `shop.place()` only while the form shows. It takes no payment; say so.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/storefront.test.js`: dark from its tokens, text at 7:1, muted text, buttons and the tick at 4.5:1; no pictures; a card a product in its first colour, with name, category, rating and price or Sold out, four to a row; a category, a top price, sorting (price both ways, rating, featured) and search (name, category, words, any case) narrow the grid, and nothing found says so; a card opens a modal view where a colour changes the picture; Add puts that colour and number in the cart, which slides in over an inert page; sold out can't be added; Esc closes only the view, as do a click outside and ×; stock caps a line; subtotal, shipping (paid, then free over the line), tax and total match a count in cents; quantities change, Remove and 0 take lines out; Esc and a click beside close the cart; checkout sent empty or with a bad email isn't placed, a good one shows its number, total and email and empties the cart; storage is refused here and the shop works, and a stand-in storage saves each change and reads it back; at 390 px nothing is wide, two to a row, the search on its own row, the view fits and the cart is full width.
