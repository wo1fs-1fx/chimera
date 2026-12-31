// Run by engine_tools_facts_test.go with Node, with a chat's messages as Chimera saved them: a page that a model wrote as a
// file is shown under its reply by itself (pagesHTML in web/app.js), as one in the reply would be.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8"), held = fs.readFileSync(path.join(__dirname, "..", "web", "held.js"), "utf8");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const from = app.indexOf("// The pages an engine wrote or changed"), to = app.indexOf("// A page from the chat's folder:");
if (!escLine || from < 0 || to < from) throw new Error("app.js has moved: the page parts aren't where this check looks");
const waits = held.slice(held.indexOf("const WAITS"), held.indexOf("// Why a message's pages wait"));
const { pagesHTML, markLaterPages, markHeldPages } = new Function(escLine + "\n" + waits + app.slice(from, to) + "\nreturn { pagesHTML, markLaterPages, markHeldPages };")();
const { messages, page } = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
markLaterPages(messages);
markHeldPages(messages);
const last = messages[messages.length - 1], html = pagesHTML(last, last._held);
if (!html.includes(`data-preview="auto" data-page-path="${page}"`) || (html.match(/class="pagefile"/g) || []).length !== 1) throw new Error("it isn't shown by itself: " + html);
console.log("shown by itself");
