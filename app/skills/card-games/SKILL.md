---
name: card-games
description: Card game base (blackjack) in one HTML file, cards drawn in code. A deck of 52 made and drawn with HTML and CSS (no picture files), a Fisher-Yates shuffle, dealing and flipping animations, chips and bets, and full blackjack rules. Its deck, shuffle, hand and card-drawing parts carry over to other card games.
metadata:
  game: "true"
  keywords: card game, card games, blackjack, twenty-one, poker, solitaire, deck of cards, casino, go fish, crazy eights, gin rummy, baccarat
---

# Card games

A tested one-file blackjack table: `templates/blackjack.html`. Its parts are made to be reused for any game played with a standard deck.

## When to use
- Blackjack, or any game with a 52-card deck: war, crazy eights, go fish, solitaire, poker hands, snap, memory with cards.
- Games with chips or bets.
- Not for board games on a grid (grid-games) or real-time arcade games (canvas-game).

## Procedure
1. Copy `templates/blackjack.html` whole. Its parts: Settings, Cards (deck, shuffle, card values), Saved chips, The game (`window.game`), Drawing the table, and Input.
2. For blackjack, change the Settings (`START_CHIPS`, `MIN_BET`, the pauses, `RESHUFFLE_AT`), the colours in `:root` and the chip values in the footer.
3. For another card game keep `newDeck()`, `shuffle()`, `rankOf()`, `suitOf()`, `cardEl()`, `drawHand()` and the card CSS, and replace `value()`, `total()` and the moves in `game` (`deal`, `hit`, `stand`, `double`, `dealerPlays`, `finish`) with the new game's rules. A card is a string: rank then suit letter (`"AS"`, `"10H"`, `"QD"`); the end of `game.deck` is the top, and `game.draw()` takes it.
4. Every move checks `game.state` first (betting, dealing, player, dealer, done), so a double press or a key during an animation does nothing. Keep that pattern for new moves, and call `render()` after changing anything.
5. Add a button with a `click` handler and an entry in `KEYS` (by `e.code`, like `KeyH`) for each move.
6. `game.stack("AS KH 9C 7D")` puts known cards on top, the first dealt first: use it to try a situation.

## Pitfalls
- `localStorage` throws in a sandboxed page, as in Chimera's chat: only touch it inside `try`, as `loadChips` and `saveChips` do.
- Draw cards with HTML and CSS (or a canvas), not picture files the page would have to load. The suit symbols ♠ ♥ ♦ ♣ are plain text.
- Shuffle with Fisher-Yates as `shuffle()` does; `sort(() => Math.random() - 0.5)` is biased.
- Count aces as 11 and turn them into 1 one at a time while the hand is over 21, as `total()` does.
- Buttons use `click`, which mouse, touch and keyboard all give; `pointerdown` only stops a click taking the keyboard's focus, so Space doesn't press the last button clicked.
- Blackjack pays 3 to 2, so chips can be halves: `fmt()` shows them.
- Animations are CSS only; the rules wait with `await wait(ms)`, so the state is right whether or not the animation shows (and with reduced motion none does).

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/blackjack.test.js`: it loads with no errors, a shuffled deck holds 52 different cards, aces count 11 or 1, the chips make the bet, and from known decks a blackjack pays 75 on 50, a hit to 21 wins against the dealer's 17, a double on 11 takes one card and pays double, the dealer draws on 16 and stands on 18, a bust loses at once, 18 against 18 pushes, the dealer can bust, and a deck running low is shuffled anew before the next hand. Moves were made with the buttons and with the H, S, D and Space keys.
