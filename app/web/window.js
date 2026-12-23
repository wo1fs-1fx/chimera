// window.js: what Settings says under "Open in its own window" on a Linux computer, seen in a browser there.
// Chimera has a window of its own on Linux (linux_window.go) once the system has the package for it: the line says
// so, or which package that is. In that window itself, on a phone and on other systems the line stays as it is.
// Loaded after app.js and phone.js, whose helpers it uses (api, esc, setHTML; html.remote).

(function () {
  const box = document.querySelector('[data-setting="app_window"]');
  const line = box && box.closest(".row").nextElementSibling;
  if (!line || window.chimeraApp || document.documentElement.classList.contains("remote")) return;
  const plain = line.innerHTML;
  // Each time it comes into sight: the package may have been installed since.
  new IntersectionObserver(async (seen) => {
    if (!seen.some((e) => e.isIntersecting)) return;
    let w;
    try { w = await api("GET", "/api/window"); } catch { return; } // it asks again the next time
    if (w.os !== "linux") return;
    const needs = (w.needs || []).join(" ");
    setHTML(line, w.own ? "Opens in Chimera’s own window. With this off, in your browser."
      : needs ? `${plain} For a window of its own: <span class="mono">sudo apt install ${esc(needs)}</span>` : plain);
  }).observe(line);
})();
