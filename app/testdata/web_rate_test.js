// Run by offline_test.go with Node. The thumbs under a reply (fillRate, rateMessage and sendRateNote
// in web/app.js). In a network a thumbs up asks what worked, for the library, and says it was shared.
// A reply written Offline is rated here and nowhere else (handleFeedback), so the page asks nothing
// about it and says the rating was kept on this computer.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (name) => {
  const at = app.search(new RegExp(`(async )?function ${name}\\(`));
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

const S = { network: { joined: true } };
let sent = [], answer = {}, toasts = [];
const env = {
  S, chat: { current: "c1" }, THUMB_UP: "<svg up>", THUMB_DOWN: "<svg down>",
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  $: (q, el) => (q === ".rate-wrap" ? el : q === ".rate-note input" && el.html.includes("data-rate-note") ? { focus() {} } : null),
  setHTML: (el, html) => { el.html = html; el.drawn.push(html); },
  api: async (method, url, body) => { sent.push({ method, url, body }); if (answer instanceof Error) throw answer; return answer; },
  toast: (t) => toasts.push(t),
};
const { fillRate, rateMessage, sendRateNote } = new Function(...Object.keys(env),
  [fn("fillRate"), fn("rateMessage"), fn("sendRateNote")].join("\n") + "\nreturn { fillRate, rateMessage, sendRateNote };")(...Object.values(env));

// A reply as the page has it, drawn once. said is what's beside its thumbs now; asks, whether it ever asked what worked.
const reply = (m) => { const el = { dataset: { index: "1" }, html: "", drawn: [] }; el._m = { role: "assistant", content: "Three birds.", ...m }; fillRate(el, el._m); return el; };
const said = (el) => (/<span class="rdone"[^>]*>([^<]*)<\/span>/.exec(el.html) || ["", ""])[1];
const asks = (el) => el.drawn.some((h) => h.includes("data-rate-note") || /what worked/i.test(h));
const lit = (el) => (/data-star="(\d)" aria-pressed="true"/.exec(el.html) || [])[1] || "";
const KEPT = "Kept on this computer";

(async () => {
  // Written Offline, on a computer in a network and on one in none.
  for (const joined of [true, false]) {
    S.network.joined = joined;
    const where = joined ? "in a network" : "in no network";
    for (const n of [5, 1]) {
      sent = []; answer = { ok: true, joined, offline: true };
      const el = reply({ offline: true });
      check(!said(el) && !lit(el), `an Offline reply not rated yet says nothing, ${where}: ${el.html}`);
      await rateMessage(el, n);
      check(!asks(el), `${n} stars Offline, ${where}: the page asked what worked`);
      check(said(el) === KEPT && lit(el) === String(n), `${n} stars Offline, ${where}: "${said(el)}", thumb ${lit(el)}`);
      check(!el.drawn.some((h) => /shared|library|sending/i.test(h.replace(/title="[^"]*"/g, ""))), `${n} stars Offline, ${where}: the page spoke of sharing`);
      check(sent.length === 1 && sent[0].url === "/api/feedback" && sent[0].body.rating === n && sent[0].body.index === 1, `${n} stars Offline, ${where}: Chimera was told ${JSON.stringify(sent)}`);
    }
    for (const r of [5, 4, 1]) { // the chat opened again
      const el = reply({ offline: true, rating: r });
      check(!asks(el) && said(el) === KEPT, `an Offline reply rated ${r} before, ${where}: "${said(el)}"`);
    }
    check(!asks(reply({ offline: true, rating: 5, plugin: "draws" })), `a Head's reply Offline, ${where}: the page asked what worked`);
  }

  // Any other reply, as before.
  S.network.joined = true;
  let el = reply({});
  sent = []; answer = { ok: true, joined: true, waiting: true };
  await rateMessage(el, 5);
  check(el.html.includes("data-rate-note") && el.html.includes("It helps the network reuse it"), `a thumbs up asks what worked: ${el.html}`);
  answer = { ok: true, joined: true, sent: true, queued: true };
  await sendRateNote(el, "the names alone");
  check(said(el).includes("save what worked to the library") && !el.html.includes("data-rate-note"), `what worked was sent: ${said(el)}`);
  check(sent.length === 2 && sent[1].body.send === true && sent[1].body.note === "the names alone", `Chimera was told ${JSON.stringify(sent)}`);
  el = reply({});
  answer = { ok: true, joined: true, sent: true };
  await rateMessage(el, 1);
  check(!asks(el) && said(el) === "Thanks", `a thumbs down: "${said(el)}"`);
  check(said(reply({ rating: 5, rating_sent: true })) === "Shared with the library", "a thumbs up sent before");
  check(said(reply({ rating: 5, rating_sent: true, plugin: "draws" })) === "Counted toward the Head's rating", "a Head's rating sent before");
  check(reply({ rating: 5 }).html.includes("data-rate-note"), "a thumbs up not sent yet still asks");
  S.network.joined = false;
  el = reply({});
  answer = { ok: true, joined: false };
  await rateMessage(el, 5);
  check(!asks(el) && said(el) === "Saved. Join a network to share what works.", `in no network: "${said(el)}"`);

  // A reply the page didn't know was Offline: Chimera says so as it's rated, and the question goes.
  S.network.joined = true;
  for (const n of [5, 1]) {
    el = reply({});
    answer = { ok: true, joined: true, offline: true };
    await rateMessage(el, n);
    check(!el.html.includes("data-rate-note") && said(el) === KEPT, `told by Chimera, ${n} stars: ${el.html}`);
  }

  // A reply being written is Offline when its message is sent so: sent, written again, or its message
  // changed. (One picked up again, or Chimera's next, comes from the chat as it's saved.)
  for (const name of ["send", "regenerate", "editMessage"]) check(/role: "assistant", status: "pending", content: "", think_level: body\.thinking, offline: body\.offline \}/.test(fn(name)), `${name} makes its reply without saying whether it's Offline`);
  check(fn("chatBody").includes("b.offline = true"), "chatBody says a message is sent Offline");

  if (toasts.length) { fails++; console.log("FAIL: errors shown:", toasts); }
  if (fails) process.exit(1);
  console.log(`ok, ${checks} checks`);
})().catch((e) => { console.log("FAIL:", e.stack); process.exit(1); });
