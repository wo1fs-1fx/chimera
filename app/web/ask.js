// A question from a model's tools (permit.go): a box on the reply being written, until you answer it, the
// reply is stopped or its time runs out. The words are Chimera's own; what the model says it's for stands
// below them, in quotes.

// askedIn says whether a chat's model waits for your answer.
const askedIn = (id) => !!(S && (S.asks || []).some((a) => a.session === id));

// asksChanged marks the chats in the list again when one starts or stops waiting (from render(), with each state).
let asksDrawn = "";
function asksChanged() {
  const now = (S.asks || []).map((a) => a.session).join();
  if (now === asksDrawn) return;
  asksDrawn = now;
  if (LIVE_ASK.list.held()) liveMark("list"); else renderSessions(); // not under a title being typed, say
}

// thinksNow says whether a reply's model thinks at this moment, with nothing else said yet.
const thinksNow = (m) => m.status === "pending" && !m._ask && !!m.thinking && !(m.content || "").trim() && /^Thinking/.test(m._runner || "");
// runnerLine is the status line of a reply being written. What its tool is about to do hasn't begun while it asks you.
// While its model thinks it says for how long, and Answer now stands beside it where that would end it (think_enough.go).
const runnerLine = (m) => (m._ask ? "Waiting for your answer…" : thinksNow(m) && m._thinkStart ? `Thinking… ${fmtDur((Date.now() - m._thinkStart) / 1000)}` : m._runner || "Sending…");

// answerNow has the reply being written end its thinking and go on with what it has.
async function answerNow(el) {
  const m = el._m, b = $(".answer-now", el);
  if (!m.gen_id) return;
  b.disabled = true; // till it's gone: once is enough
  try { await api("POST", `/api/chat/${m.gen_id}/answer-now`); } catch (e) { toast(e.message, true); b.disabled = false; }
}
function syncAnswerNow(el, m) {
  const b = $(".answer-now", el), on = thinksNow(m) && !!m._canAnswer;
  if (!b || b.hidden === !on) return;
  b.hidden = !on;
  b.disabled = false;
}

// A box of words that's cut says so (fillAsk): what you're asked about may go on below its edge.
const askMore = `<div class="ask-why" hidden>It goes on: scroll it to see the rest.</div>`;

// askCovers is what the yeses for longer than once cover, by their buttons, to read without resting a mouse on them.
function askCovers(a, onPhone) {
  const chat = a.chat && ["“Allow in this chat”", a.chat], always = a.always && !onPhone && ["“Always allow”", a.always];
  const words = chat && always && chat[1] === always[1] ? [`${chat[0]} and ${always[0]} cover ${chat[1]}.`]
    : [chat, always].filter(Boolean).map(([button, what]) => `${button} covers ${what}.`);
  return words.length ? `<div class="ask-covers">${esc(words.join(" "))}</div>` : "";
}

function askHTML(a, onPhone) {
  const lines = (a.lines || []).map((l) => `<li>${esc(l)}</li>`).join("");
  const ticks = (a.ticks || []).map((t) => `<label class="check"><input type="checkbox" data-ask-tick="${esc(t.id)}" ${t.on ? "checked" : ""}> <span>${esc(t.label)}</span></label>`).join("");
  return `<div class="ask-title">${esc(a.title)}</div>`
    + (a.code ? `<pre class="ask-code">${esc(a.code)}</pre>${askMore}` : "")
    + (a.picture ? `<a class="ask-pic" href="/api/ask-picture/${encodeURIComponent(a.picture)}" target="_blank" rel="noopener" title="Open it large"><img src="/api/ask-picture/${encodeURIComponent(a.picture)}" alt="The picture it would get"></a>` : "")
    + (lines ? `<ul class="ask-lines">${lines}</ul>${askMore}` : "")
    + ((a.list || []).length ? `<details class="ask-list"><summary>Show them all</summary><ul class="ask-lines">${a.list.map((l) => `<li>${esc(l)}</li>`).join("")}</ul>${askMore}</details>` : "")
    + (a.why ? `<div class="ask-why">It says: “${esc(a.why)}”</div>` : "")
    + ticks + askCovers(a, onPhone)
    + `<div class="ask-do"><button type="button" class="btn small primary" data-ask="once">${esc(a.yes)}</button>`
    + (a.chat ? `<button type="button" class="btn small" data-ask="chat" title="${esc(a.chat)}">Allow in this chat</button>` : "")
    + (a.always && !onPhone ? `<button type="button" class="btn small" data-ask="always" title="${esc(a.always)}">Always allow</button>` : "")
    + `<button type="button" class="btn small quiet" data-ask="no">Don't allow</button></div>`;
}

function fillAsk(el, m) {
  const box = $(".ask", el);
  if (!box) return;
  const a = m.status === "pending" && m._ask ? m._ask : null, id = a ? a.id : "";
  if ((box._id || "") === id) return;
  box._id = id;
  box.hidden = !a;
  box.innerHTML = a ? askHTML(a, document.documentElement.classList.contains("remote")) : "";
  if (!a) return;
  const cut = new ResizeObserver((all) => { for (const { target: t } of all) if (t.isConnected) t.nextElementSibling.hidden = t.scrollHeight <= t.clientHeight + 2; });
  for (const t of $$(".ask-code, .ask-lines", box)) cut.observe(t);
  // A click meant for something else mustn't land on a button that has just come up under it.
  const buttons = $$("[data-ask]", box);
  for (const b of buttons) b.disabled = true;
  setTimeout(() => { if (box._id === id) for (const b of buttons) b.disabled = false; }, 700);
  box.onclick = async (e) => {
    const b = e.target.closest("[data-ask]"), gen = chat.busy && chat.busy.id;
    if (!b || b.disabled || !gen) return;
    for (const x of buttons) x.disabled = true;
    const ticks = {};
    for (const t of $$("[data-ask-tick]", box)) ticks[t.dataset.askTick] = t.checked;
    const said = b.dataset.ask;
    try {
      await api("POST", `/api/chat/${gen}/answer`, { ask: id, yes: said !== "no", for: said === "chat" || said === "always" ? said : "", ticks });
      if (said === "chat" && chat.current) setTimeout(loadSessFields, 300, chat.current); // Session lists it, with Take back
    } catch (err) {
      toast(err.message, true);
      if (box._id === id) for (const x of buttons) x.disabled = false;
    }
  };
}
