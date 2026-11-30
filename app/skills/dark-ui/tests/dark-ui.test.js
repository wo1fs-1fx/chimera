// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
T.assert(window.ui && ["openModal", "closeModal", "toast", "setTab", "setBar"].every((f) => typeof ui[f] === "function"), "window.ui has its functions");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");

// The colours read well: WCAG contrast of the tokens.
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7, "text on a card reads at 7:1 or more");
T.assert(contrast("--muted", "--surface") >= 4.5, "muted text on a card reads at 4.5:1 or more");
T.assert(contrast("--accent-ink", "--accent") >= 4.5 && contrast("--danger-ink", "--danger") >= 4.5, "the primary and danger buttons' text reads");
T.assert(document.querySelectorAll(".btn-primary, .btn-secondary, .btn-ghost, .btn-danger").length >= 4 && document.querySelector(".btn[disabled]"), "every kind of button is there, one disabled");

// Tabs: a click, the arrow keys, and ui.setTab.
const shown = (id) => !document.getElementById(id).hidden;
await T.click('[role=tab][aria-controls="tab-2"]');
T.assert(shown("tab-2") && !shown("tab-1") && !shown("tab-3"), "a tab shows its panel and hides the others");
document.querySelector('[role=tab][aria-controls="tab-2"]').focus();
await T.key("ArrowRight");
T.assert(shown("tab-3") && document.activeElement.getAttribute("aria-controls") === "tab-3", "the arrow keys move between tabs");
ui.setTab("tab-1");
T.assert(shown("tab-1") && !shown("tab-3"), "ui.setTab picks a tab");

// The switch flips.
const sw = document.querySelector(".switch");
const was = sw.getAttribute("aria-checked");
await T.click(".switch");
T.assert(sw.getAttribute("aria-checked") !== was, "the switch flips");

// The menu: open, Esc, a choice, a click elsewhere.
const menu = document.getElementById("menu");
await T.click("#menu-btn");
T.assert(!menu.hidden && menu.contains(document.activeElement), "the menu opens with its first item focused");
await T.key("Escape");
T.assert(menu.hidden && document.activeElement.id === "menu-btn", "Esc closes the menu");
await T.click("#menu-btn");
await T.key("ArrowDown");
T.assert(document.activeElement.textContent === "Duplicate", "the arrow keys move through the menu");
await T.click('#menu [data-say="Duplicated"]');
T.assert(menu.hidden && [...document.querySelectorAll(".toast")].some((t) => t.textContent === "Duplicated"), "choosing an item closes the menu and says so");
await T.click("#menu-btn");
await T.tap(4, 4);
T.assert(menu.hidden, "a click elsewhere closes the menu");

// The dialog: a modal, focus inside it, Esc closes it, Save closes it and says so.
const dlg = document.getElementById("dialog");
await T.click('[data-open-modal="dialog"]');
T.assert(dlg.open && dlg.matches(":modal"), "the dialog opens as a modal (the page behind can't be reached)");
T.assert(dlg.contains(document.activeElement), "focus moves into it");
await T.key("Escape");
T.assert(!dlg.open, "Esc closes it");
ui.openModal();
document.getElementById("save-name").value = "Boss fight";
await T.click("#save");
T.assert(!dlg.open && [...document.querySelectorAll(".toast")].some((t) => /Boss fight/.test(t.textContent)), "Save closes it and says what it saved");

// A toast goes by itself.
const toast = ui.toast("A short one", "", 400);
T.assert(toast.isConnected, "a toast shows");
await T.until(() => !toast.isConnected, 3000, "a toast goes by itself");

// Bars: the value, and the health bar's colours.
const hp = document.getElementById("hp");
ui.setBar(hp, 20);
const fill = () => getComputedStyle(hp.firstElementChild).backgroundColor;
T.assert(hp.style.getPropertyValue("--value") === "20%" && hp.classList.contains("low") && fill() === "rgb(255, 107, 107)", "a low health bar turns red");
ui.setBar(hp, 45);
T.assert(hp.classList.contains("mid") && fill() === "rgb(255, 200, 87)", "a middling one turns amber");
ui.setBar(hp, 90);
T.assert(!hp.classList.contains("mid") && !hp.classList.contains("low") && fill() === "rgb(87, 217, 163)", "a full one is green");
await T.click("#take-hit");
T.assert(hp.getAttribute("aria-valuenow") === "45", "the HUD's demo button takes health off");
T.assert(/Score/.test(document.querySelector(".hud").textContent) && document.getElementById("lives").textContent === "♥♥♥", "the HUD shows score, lives and health");
return "contrast ok, buttons, tabs (click, arrows, setTab), switch, menu (Esc, arrows, choice, outside click), modal dialog (focus, Esc, Save), toast, bars, HUD";
