// window.js: what the page says about Chimera's own window on a Linux computer (linux_window.go), and the packages it
// needs there. On a phone and on other systems nothing here does anything.
// Loaded after app.js, whose helpers it uses (api, esc, setHTML).

// Under "Open in its own window" in Settings: that Chimera has one here, or which package gives it one.
(function () {
  const box = document.querySelector('[data-setting="app_window"]');
  const line = box && box.closest(".row").nextElementSibling;
  const here = window.chimeraApp ? window.chimeraApp.kind : ""; // which window this is, if it isn't a browser's
  if (!line || here && here !== "linux") return;
  const plain = line.innerHTML, own = "Opens in Chimera’s own window. With this off, in your browser.";
  if (here) { setHTML(line, own); return; }
  // Each time it comes into sight: the package may have been installed since.
  new IntersectionObserver(async (seen) => {
    if (!seen.some((e) => e.isIntersecting) || document.documentElement.classList.contains("remote")) return; // (remote: a phone, phone.js)
    let w;
    try { w = await api("GET", "/api/window"); } catch { return; } // it asks again the next time
    if (w.os !== "linux") return;
    const needs = (w.needs || []).join(" ");
    setHTML(line, w.own ? own
      : needs ? `${plain} For a window of its own: <span class="mono">sudo apt install ${esc(needs)}</span>` : plain);
  }).observe(line);
})();

// In that window: a browser brings what reads an MP4 video (H.264), and WebKitGTK takes the system's. Without it the
// player under a reply stays empty, or has only sound: a line there says which package it is.
(function () {
  if (!window.chimeraApp || window.chimeraApp.kind !== "linux") return;
  document.documentElement.classList.add("on-linux"); // app.css: what breathes does so in steps
  const look = (e) => {
    const v = e.target, figure = v instanceof HTMLVideoElement && v.closest("figure.video");
    if (!figure || figure.querySelector(".needs") || !/\.mp4\b/i.test(figure.textContent)) return;
    if (e.type === "loadedmetadata" && v.videoWidth || v.canPlayType('video/mp4; codecs="avc1.42E01E"')) return;
    figure.insertAdjacentHTML("beforeend", '<p class="fine needs">To play it here: <span class="mono">sudo apt install gstreamer1.0-libav</span>, then open this window again.</p>');
  };
  for (const type of ["error", "loadedmetadata"]) document.addEventListener(type, look, true);
})();
