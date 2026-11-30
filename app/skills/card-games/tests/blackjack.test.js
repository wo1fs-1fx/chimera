// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
T.assert(window.game && game.state === "betting", "it opens ready for a bet");
game.bank = 1000;
const deck = game.shuffle(game.newDeck());
T.assert(deck.length === 52 && new Set(deck).size === 52, "a shuffled deck is 52 different cards");
T.assert(game.total(["AS", "KH"]) === 21 && game.total(["AS", "AD", "9C"]) === 21 && game.total(["AS", "KH", "5C"]) === 16,
  "aces count as 11, or 1 when 11 would bust");

// The bet, with the chips (mouse or touch)
await T.click("#clear");
await T.click('[data-chip="25"]');
await T.click('[data-chip="25"]');
T.assert(game.bet === 50, "two 25 chips make a bet of 50, not " + game.bet);

// Play one hand from a known deck (first card dealt first: you, dealer, you, dealer, then hits).
const hand = async (cards, ...moves) => {
  game.stack(cards);
  const before = game.bank;
  await T.key("Space");
  await T.until(() => game.state === "player" || game.state === "done", 4000, "the cards are dealt");
  for (const move of moves) await move();
  await T.until(() => game.state === "done", 6000, "the hand ends");
  return game.bank - before;
};
const msg = () => document.getElementById("msg").textContent;

let d = await hand("AS 9C KH 7D");
T.assert(d === 75 && game.result === "blackjack" && /Blackjack/.test(msg()), "blackjack pays 3 to 2 (75 on 50), got " + d);
d = await hand("10H 10C 6D 7S 5C", () => T.click("#hit"));
T.assert(d === 50 && game.result === "win" && game.dealer.length === 2, "hit to 21 beats the dealer's 17, who stands: +" + d);
d = await hand("5H 10C 6D 7S 10D", () => T.key("KeyD"));
T.assert(d === 100 && game.player.length === 3, "a double on 11 takes one card and doubles the win: " + d);
d = await hand("10H 6C 7D 10S 2C", () => T.key("KeyS"));
T.assert(d === -50 && game.dealer.length === 3 && game.total(game.dealer) === 18, "the dealer draws on 16 (to 18) and wins: " + d);
d = await hand("10H 9C 6D 8S KC", () => T.key("KeyH"));
T.assert(d === -50 && game.result === "lose" && game.dealer.length === 2 && /Bust/.test(msg()), "going over 21 loses at once: " + d);
d = await hand("10H 10C 8D 8S", () => T.key("KeyS"));
T.assert(d === 0 && game.result === "push", "18 against 18 is a push: " + d);
d = await hand("10H 10C 8D 6S 9D", () => T.click("#stand"));
T.assert(d === 50 && game.total(game.dealer) > 21 && /busts/.test(msg()), "the dealer busts and you win: " + d);

// A deck running low is shuffled anew before the next hand.
game.deck = game.deck.slice(-8);
const n = game.shuffles;
await T.key("Space");
await T.until(() => game.state === "player" || game.state === "done", 4000, "the cards are dealt");
T.assert(game.shuffles === n + 1 && game.deck.length === 48, "a low deck is shuffled anew: " + game.deck.length + " left");
return "chips 25+25, blackjack +75, hit and win +50, double +100, dealer draws to 18, bust, push, dealer busts, reshuffle; chips now " + game.bank;
