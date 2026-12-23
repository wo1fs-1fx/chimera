/*! chimera-logo-3d.js - the Chimera mark in 3D for the app UI: pre-rendered, transparent, no dependencies.
 *
 *   <button class="mark-switch" id="switch"> <span class="well"></span>
 *     <div class="logo3d" id="logo3d"></div>            <!-- in place of the <svg> -->
 *     <span class="ring"></span> </button>
 *
 *   const logo3d = ChimeraLogo3D.mount(document.getElementById('logo3d'), { base: 'chimera-3d/', state: 'disconnected' });
 *   logo3d.setState('connecting');   // disconnected | connecting | connected | busy | draining | paused
 *   logo3d.play('logo_intro');       // any clip once (returns a Promise), e.g. a splash; { loop: true } to loop it
 *   ChimeraLogo3D.mount(el, { state: null }).play('logo_spin_loop', { loop: true });   // a loader anywhere
 *   logo3d.sleep(true);              // nobody can see it: nothing plays until sleep(false) (awake.js says when)
 *
 * Every clip has the same framing: the square is the 172 px switch button and the logo sits exactly where the app's
 * SVG draws it, so the element just fills the button (position: absolute; inset: 0).
 * When the state changes it plays that transition (the app's CSS timing), then the state's loop; a change with no
 * clip of its own goes through the states in between (disconnected -> connected plays both halves). A change that
 * arrives mid-transition waits for it to finish. Formats: HEVC with alpha in Safari / WKWebView, WebM VP9 with alpha
 * in Chrome, Edge, Electron and Firefox, animated WebP anywhere else; stills only if the system asks for reduced motion.
 */
(function (global) {
  'use strict';
  var FPS = 30;
  // name: [kind, frames]   (renders/ui3d, chimera_ui3d.py)
  var CLIPS = {
    sw_disconnected_idle: ['loop', 120], sw_connecting_loop: ['loop', 60], sw_connected_idle: ['loop', 120],
    sw_busy_loop: ['loop', 72], sw_draining_loop: ['loop', 48],
    sw_disconnected_to_connecting: ['once', 24], sw_connecting_to_connected: ['once', 30],
    sw_connecting_to_disconnected: ['once', 24], sw_connected_to_draining: ['once', 24],
    sw_draining_to_disconnected: ['once', 24], sw_draining_to_connected: ['once', 24],
    sw_connected_to_disconnected: ['once', 24], sw_connected_to_paused: ['once', 24],
    sw_paused_to_connected: ['once', 24], sw_paused_to_disconnected: ['once', 24],
    setup_gather: ['once', 33], logo_intro: ['once', 90], logo_glint_loop: ['loop', 90],
    logo_roll_loop: ['loop', 60], logo_spin_loop: ['loop', 60]
  };
  // the app's states (app.js lendState) -> the plates' resting pose (busy rests where connected does)
  var POSE = { disconnected: 'disconnected', connecting: 'connecting', connected: 'connected', busy: 'connected',
               draining: 'draining', paused: 'paused' };
  var REST = { disconnected: 'sw_disconnected_idle', connecting: 'sw_connecting_loop', connected: 'sw_connected_idle',
               busy: 'sw_busy_loop', draining: 'sw_draining_loop', paused: null };
  var STILL = { disconnected: 'sw_disconnected', connecting: 'sw_connecting', connected: 'sw_connected',
                busy: 'sw_connected', draining: 'sw_draining', paused: 'sw_paused' };
  var EDGES = [['disconnected', 'connecting'], ['connecting', 'connected'], ['connecting', 'disconnected'],
               ['connected', 'draining'], ['draining', 'disconnected'], ['draining', 'connected'],
               ['connected', 'disconnected'], ['connected', 'paused'], ['paused', 'connected'],
               ['paused', 'disconnected']];

  function route(a, b) {                       // shortest chain of transition clips from pose a to pose b
    if (a === b) return [];
    var prev = {}, seen = {}, q = [a];
    seen[a] = true;
    while (q.length) {
      var p = q.shift();
      for (var i = 0; i < EDGES.length; i++) {
        if (EDGES[i][0] !== p || seen[EDGES[i][1]]) continue;
        var n = EDGES[i][1];
        seen[n] = true; prev[n] = p;
        if (n === b) {
          var path = [], c = b;
          while (c !== a) { path.unshift([prev[c], c]); c = prev[c]; }
          return path;
        }
        q.push(n);
      }
    }
    return null;
  }

  function pickFormat() {
    var ua = navigator.userAgent || '';
    var v = document.createElement('video');
    var webkit = /AppleWebKit\//.test(ua) && !/(Chrome|Chromium|CriOS|Edg|EdgiOS|OPR|Firefox|FxiOS)\//.test(ua);
    if (webkit && v.canPlayType('video/mp4; codecs="hvc1"')) return 'hevc';   // Safari / WKWebView: HEVC + alpha
    if (!webkit && v.canPlayType('video/webm; codecs="vp9"')) return 'webm';  // Chromium, Firefox: VP9 + alpha
    return 'webp';
  }

  function Player(el, opt) {
    opt = opt || {};
    this.el = el;
    this.base = opt.base != null ? String(opt.base) : 'chimera-3d/';      // '' = next to the page
    if (this.base && this.base.slice(-1) !== '/') this.base += '/';
    this.format = opt.format || pickFormat();
    var rm = global.matchMedia && global.matchMedia('(prefers-reduced-motion: reduce)');
    this.reduced = !!(rm && rm.matches) && !opt.ignoreReducedMotion;
    this.layers = {};
    this.top = null;
    this.z = 1;
    this.token = 0;
    this.busy = false;
    this.asleep = !!opt.asleep;                 // it starts where nobody can see it
    this.state = POSE[opt.state] ? opt.state : 'disconnected';
    this.pose = POSE[this.state];
    var blank = opt.state === null;             // { state: null }: start empty (a splash or a loader, not the switch)
    if (global.getComputedStyle(el).position === 'static') el.style.position = 'relative';
    el.classList.add('chimera3d');
    el.dataset.format = this.reduced ? 'still' : this.format;
    if (opt.preload !== false && !blank && !this.reduced) {
      for (var k in CLIPS) if (k.indexOf('sw_') === 0) this._el(k);
    }
    if (!blank) this._rest(0);
  }

  Player.prototype._src = function (name) {
    if (!CLIPS[name]) return this.base + 'stills/' + name + '.png';
    if (this.format === 'hevc') return this.base + 'hevc/' + name + '.mov';
    if (this.format === 'webm') return this.base + 'webm/' + name + '.webm';
    return this.base + 'webp/' + name + '.webp';
  };

  Player.prototype._el = function (name) {
    if (this.layers[name]) return this.layers[name];
    var c = CLIPS[name], e;
    if (!c || this.format === 'webp' || this.reduced) {
      e = new Image();
      e.decoding = 'async';
      e.alt = '';
      e.src = this._src(name);                  // stills, and animated WebP (preloads; play restarts it)
    } else {
      e = document.createElement('video');
      e.muted = true; e.defaultMuted = true; e.playsInline = true;
      e.setAttribute('muted', ''); e.setAttribute('playsinline', ''); e.setAttribute('aria-hidden', 'true');
      e.disablePictureInPicture = true;
      e.preload = 'auto';
      e.loop = c[0] === 'loop';
      e.src = this._src(name);
      try { e.load(); } catch (_) {}
    }
    var s = e.style;
    s.position = 'absolute'; s.left = '0'; s.top = '0'; s.width = '100%'; s.height = '100%';
    s.opacity = '0'; s.pointerEvents = 'none'; s.objectFit = 'contain';
    this.el.appendChild(e);
    this.layers[name] = e;
    return e;
  };

  // bring a clip to the top with a short cross-fade; onEnd once a one-shot finishes
  Player.prototype._show = function (name, fade, onEnd, loopOverride) {
    var self = this, c = CLIPS[name], tok = ++this.token, prev = this.top;
    var e = this._el(name);
    e.style.zIndex = String(++this.z);
    e.style.transition = 'opacity ' + (fade | 0) + 'ms linear';
    this.top = e;
    var shown = false;
    function reveal() {
      if (shown || tok !== self.token) return;
      shown = true;
      e.style.opacity = '1';
      if (prev && prev !== e) {
        setTimeout(function () {
          if (self.top !== prev) { prev.style.opacity = '0'; if (prev.pause) prev.pause(); }
        }, (fade | 0) + 40);
      }
    }
    var once = c && (loopOverride === undefined ? c[0] === 'once' : !loopOverride);
    if (e.tagName === 'VIDEO') {
      e.loop = !once;
      e.onended = once ? function () { if (tok === self.token && onEnd) onEnd(); } : null;
      try { e.currentTime = 0; } catch (_) {}
      if (e.requestVideoFrameCallback) e.requestVideoFrameCallback(reveal);
      else e.addEventListener('playing', reveal, { once: true });
      setTimeout(reveal, 400);                 // never leave a layer hidden if no frame callback comes
      if (this.asleep) { reveal(); return; }   // its first frame, until it wakes
      var p = e.play();
      if (p && p.catch) p.catch(function () { reveal(); });
    } else {
      if (c && !this.reduced) e.src = this._src(name) + '?r=' + tok;   // a fresh URL restarts an animated WebP
      reveal();
      if (once) setTimeout(function () { if (tok === self.token && onEnd) onEnd(); }, c ? c[1] / FPS * 1000 : 0);
    }
  };

  // what the state shows once it's reached: its loop, or its still
  Player.prototype._loop = function () {
    return this.reduced || !REST[this.state] ? STILL[this.state] : REST[this.state];
  };
  Player.prototype._rest = function (fade) { this._show(this._loop(), fade); };

  // Asleep, nothing plays: the clip on top stops at the frame it's at, and a state set meanwhile is only kept.
  // Awake again, the clip goes on from that frame, or the state set meanwhile shows its loop at once.
  Player.prototype.sleep = function (on) {
    on = !!on;
    if (on === this.asleep || this.gone) return this;
    this.asleep = on;
    var e = this.top, k;
    if (on) {
      for (k in this.layers) if (this.layers[k].pause && !this.layers[k].paused) this.layers[k].pause();
    } else if (this._late) {
      this._late = false;
      this._rest(0);
    } else if (e && e.play && e.paused && !e.ended) {
      var p = e.play();
      if (p && p.catch) p.catch(function () {});
    }
    return this;
  };

  Player.prototype._go = function () {
    var self = this, want = POSE[this.state];
    if (this.reduced) { this.pose = want; this._rest(160); return; }
    if (want === this.pose) { this._rest(this._fromTransition ? 40 : 160); this._fromTransition = false; return; }
    var path = route(this.pose, want);
    if (!path) { this.pose = want; this._rest(200); return; }
    var leg = path[0];
    this.busy = true;
    this._show('sw_' + leg[0] + '_to_' + leg[1], 110, function () {
      self.busy = false;
      self.pose = leg[1];
      self._fromTransition = true;
      self._go();
    });
  };

  Player.prototype.setState = function (st) {
    if (!POSE[st]) return this;
    if (this.asleep) {                         // nobody sees the change: its loop shows when it wakes
      this.state = st; this.pose = POSE[st];
      this.busy = false; this._playing = null; this._fromTransition = false;
      this._late = !this.top || this.top !== this.layers[this._loop()];
      if (this._late) this.token++;            // a change it was in the middle of ends here
      return this;
    }
    if (st === this.state && !this.busy && this.top && this.top !== this._playing) return this;
    this.state = st;
    this._playing = null;
    if (!this.busy) this._go();
    return this;
  };

  // play any clip (once unless { loop: true }); resolves when a one-shot ends. setState() takes the element back.
  Player.prototype.play = function (name, opt) {
    var self = this;
    opt = opt || {};
    return new Promise(function (resolve) {
      if (!CLIPS[name] || self.reduced) { self._show(self.reduced ? 'logo_lit' : name, 120); resolve(); return; }
      self.busy = false;
      self._show(name, opt.fade == null ? 120 : opt.fade, resolve, !!opt.loop);
      self._playing = self.top;
    });
  };

  Player.prototype.destroy = function () {
    this.gone = true;
    for (var k in this.layers) {
      var e = this.layers[k];
      if (e.pause) { e.pause(); e.removeAttribute('src'); try { e.load(); } catch (_) {} }
      if (e.parentNode) e.parentNode.removeChild(e);
    }
    this.layers = {};
    this.token++;
  };

  global.ChimeraLogo3D = {
    mount: function (el, opt) { return new Player(el, opt); },
    clips: CLIPS, route: route, pickFormat: pickFormat, states: Object.keys(POSE)
  };
})(typeof window !== 'undefined' ? window : this);
