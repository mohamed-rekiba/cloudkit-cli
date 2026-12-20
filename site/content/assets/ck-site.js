/* Cloud Kit site script. Vanilla JS, no dependencies.
 *
 * 1. Terminals: each `.ck-term` holds its final text as real HTML. This script
 *    arms it (hides every line), then plays a timeline from the data
 *    attributes: data-at (a line shows), data-type (a line types its command),
 *    data-until (a line goes away), and `.ck-seq` with `.ck-f[data-t]` frames
 *    (a line that changes). The state is a pure function of the time, so a
 *    pause and a replay need no bookkeeping.
 * 2. Tabs: the install box and the "See it run" demo.
 * 3. Copy buttons, the fade at the edge of a scrolling line, and the small
 *    fade-up of a section.
 *
 * It runs on each page change of navigation.instant, through document$.
 */
(function () {
  "use strict";
  if (window.__ckSite) return;
  window.__ckSite = true;

  var BRAILLE = ["⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"];
  var SPIN_MS = 80;
  var TYPE_MS = 45;
  var reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
  var terms = [];
  var observers = [];
  var ICON_CHECK =
    '<svg class="ck-ico" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M20 6 9 17l-5-5"/></svg>';
  var ICON_COPY =
    '<svg class="ck-ico" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>';

  function all(root, sel) {
    return Array.prototype.slice.call(root.querySelectorAll(sel));
  }

  /* ---------- terminals ---------- */

  function Term(root) {
    var self = this;
    this.root = root;
    this.t = 0;
    this.raf = 0;
    this.last = null;
    this.visible = false;
    this.started = false;
    this.items = all(root, "[data-at],[data-until]").map(function (el) {
      var cmd = el.hasAttribute("data-type") ? el.querySelector(".ck-cmd") : null;
      return {
        el: el,
        hasAt: el.hasAttribute("data-at"),
        at: +el.getAttribute("data-at") || 0,
        until: el.hasAttribute("data-until") ? +el.getAttribute("data-until") : Infinity,
        cmd: cmd,
        text: cmd ? cmd.textContent : "",
        speed: +el.getAttribute("data-speed") || TYPE_MS,
        shown: -1
      };
    });
    this.seqs = all(root, ".ck-seq").map(function (el) {
      var frames = all(el, ".ck-f").map(function (f) {
        return { el: f, t: +f.getAttribute("data-t") || 0 };
      });
      return { el: el, frames: frames, cur: -1 };
    });
    this.spins = all(root, ".ck-sp");
    this.duration = 0;
    this.items.forEach(function (it) {
      var end = Math.max(it.hasAt ? it.at : 0, isFinite(it.until) ? it.until : 0);
      if (it.cmd) end = Math.max(end, it.at + it.text.length * it.speed);
      if (end > self.duration) self.duration = end;
    });
    this.seqs.forEach(function (s) {
      s.frames.forEach(function (f) {
        if (f.t > self.duration) self.duration = f.t;
      });
    });
    this.duration += 600;
    this.btn = root.querySelector(".ck-replay");
    if (this.btn) {
      this.btn.addEventListener("click", function () {
        self.visible = true;
        self.play();
      });
    }
    this.io = null;
    this.onTick = function (now) {
      self.tick(now);
    };
    root.__ck = this;
  }

  Term.prototype.arm = function () {
    this.root.classList.add("is-armed");
    this.render(0);
  };

  Term.prototype.disarm = function () {
    this.stop();
    this.root.classList.remove("is-armed");
    this.items.forEach(function (it) {
      it.el.classList.remove("is-on", "is-gone", "is-typing");
      if (it.cmd) it.cmd.textContent = it.text;
    });
    this.seqs.forEach(function (s) {
      s.frames.forEach(function (f) {
        f.el.classList.remove("is-cur");
      });
      s.cur = -1;
    });
  };

  Term.prototype.render = function (t) {
    this.items.forEach(function (it) {
      if (it.hasAt) it.el.classList.toggle("is-on", t >= it.at);
      it.el.classList.toggle("is-gone", t >= it.until);
      if (it.cmd) {
        var n = t < it.at ? 0 : Math.min(it.text.length, Math.floor((t - it.at) / it.speed));
        if (n !== it.shown) {
          it.cmd.textContent = it.text.slice(0, n);
          it.shown = n;
        }
        it.el.classList.toggle("is-typing", t >= it.at && t < it.at + it.text.length * it.speed + 250);
      }
    });
    this.seqs.forEach(function (s) {
      var idx = 0;
      for (var i = 0; i < s.frames.length; i++) if (s.frames[i].t <= t) idx = i;
      if (idx !== s.cur) {
        if (s.cur >= 0) s.frames[s.cur].el.classList.remove("is-cur");
        s.frames[idx].el.classList.add("is-cur");
        s.cur = idx;
      }
    });
    var ch = BRAILLE[Math.floor(t / SPIN_MS) % BRAILLE.length];
    this.spins.forEach(function (sp) {
      if (sp.textContent !== ch) sp.textContent = ch;
    });
    fade(this.root.querySelector(".ck-term__body"));
  };

  Term.prototype.tick = function (now) {
    this.raf = 0;
    if (!this.visible || document.hidden) {
      this.last = null;
      return;
    }
    var dt = this.last === null ? 0 : Math.min(now - this.last, 100);
    this.last = now;
    this.t += dt;
    if (this.t >= this.duration) {
      this.t = this.duration;
      this.render(this.t);
      this.last = null;
      return;
    }
    this.render(this.t);
    this.raf = requestAnimationFrame(this.onTick);
  };

  Term.prototype.wake = function () {
    if (!this.raf && this.visible && !document.hidden && this.t < this.duration) {
      this.last = null;
      this.raf = requestAnimationFrame(this.onTick);
    }
  };

  Term.prototype.stop = function () {
    if (this.raf) cancelAnimationFrame(this.raf);
    this.raf = 0;
    this.last = null;
  };

  Term.prototype.play = function () {
    this.stop();
    this.t = 0;
    this.items.forEach(function (it) {
      it.shown = -1;
    });
    this.arm();
    this.started = true;
    this.wake();
  };

  Term.prototype.destroy = function () {
    this.stop();
    if (this.io) this.io.disconnect();
  };

  function setupTerms() {
    terms.forEach(function (t) {
      t.destroy();
    });
    terms = [];
    all(document, ".ck-term").forEach(function (root) {
      var term = new Term(root);
      terms.push(term);
      if (reduced.matches) {
        if (term.btn) term.btn.hidden = true;
        return;
      }
      term.arm();
      if ("IntersectionObserver" in window) {
        term.io = new IntersectionObserver(
          function (entries) {
            var e = entries[entries.length - 1];
            term.visible = e.isIntersecting;
            if (term.visible && !term.started) term.play();
            else if (term.visible) term.wake();
            else term.stop();
          },
          { threshold: 0.3 }
        );
        term.io.observe(root);
      } else {
        term.visible = true;
        term.play();
      }
    });
  }

  document.addEventListener("visibilitychange", function () {
    terms.forEach(function (t) {
      if (!document.hidden) t.wake();
    });
  });

  function onMotionChange() {
    terms.forEach(function (t) {
      if (reduced.matches) {
        t.disarm();
        if (t.btn) t.btn.hidden = true;
      } else {
        if (t.btn) t.btn.hidden = false;
        t.arm();
        t.play();
      }
    });
  }
  if (reduced.addEventListener) reduced.addEventListener("change", onMotionChange);

  /* ---------- a soft fade where a line scrolls ---------- */

  function fade(el) {
    if (!el) return;
    var more = el.scrollWidth - el.clientWidth - el.scrollLeft > 2;
    el.classList.toggle("has-more", more);
    el.classList.toggle("has-before", el.scrollLeft > 2);
  }

  function setupFades() {
    all(document, ".ck-term__body, .ck-line code, .ck-tabs").forEach(function (el) {
      if (el.__ckFade) return;
      el.__ckFade = true;
      el.addEventListener("scroll", function () {
        fade(el);
      }, { passive: true });
      if ("ResizeObserver" in window) {
        var ro = new ResizeObserver(function () {
          fade(el);
        });
        ro.observe(el);
        observers.push(ro);
      }
      fade(el);
    });
  }

  /* ---------- tabs ---------- */

  function buildTabs(box, panels, labels, ids, label, onSelect) {
    var list = document.createElement("div");
    list.className = "ck-tabs";
    list.setAttribute("role", "tablist");
    list.setAttribute("aria-label", label);
    var tabs = panels.map(function (panel, i) {
      var tab = document.createElement("button");
      tab.type = "button";
      tab.className = "ck-tab";
      tab.setAttribute("role", "tab");
      tab.id = "ck-tab-" + ids[i];
      tab.setAttribute("aria-controls", "ck-panel-" + ids[i]);
      tab.textContent = labels[i];
      panel.id = "ck-panel-" + ids[i];
      panel.setAttribute("role", "tabpanel");
      panel.setAttribute("aria-labelledby", tab.id);
      tab.addEventListener("click", function () {
        select(i, false);
      });
      tab.addEventListener("keydown", function (ev) {
        var n = tabs.length;
        var to = -1;
        if (ev.key === "ArrowRight") to = (i + 1) % n;
        else if (ev.key === "ArrowLeft") to = (i + n - 1) % n;
        else if (ev.key === "Home") to = 0;
        else if (ev.key === "End") to = n - 1;
        if (to >= 0) {
          ev.preventDefault();
          select(to, true);
        }
      });
      list.appendChild(tab);
      return tab;
    });
    box.insertBefore(list, box.firstChild);
    box.classList.add("is-tabs");
    function select(i, focus) {
      tabs.forEach(function (tab, j) {
        var on = i === j;
        tab.setAttribute("aria-selected", on ? "true" : "false");
        tab.tabIndex = on ? 0 : -1;
        panels[j].hidden = !on;
      });
      if (focus) tabs[i].focus();
      if (list.scrollWidth > list.clientWidth + 1) {
        list.scrollTo({ left: Math.max(0, tabs[i].offsetLeft - 12), behavior: reduced.matches ? "auto" : "smooth" });
      }
      if (onSelect) onSelect(panels[i], i);
    }
    return select;
  }

  function detectOS() {
    var p = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
    var ua = navigator.userAgent || "";
    if (/win/i.test(p) || /Windows/i.test(ua)) return "windows";
    return "unix";
  }

  function copyText(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text);
    }
    return new Promise(function (resolve, reject) {
      var ta = document.createElement("textarea");
      ta.value = text;
      ta.setAttribute("readonly", "");
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      var ok = false;
      try {
        ok = document.execCommand("copy");
      } catch (e) {
        ok = false;
      }
      document.body.removeChild(ta);
      ok ? resolve() : reject(new Error("copy failed"));
    });
  }

  function setupInstall() {
    var box = document.querySelector("[data-ck-install]");
    if (!box || box.dataset.ready) return;
    box.dataset.ready = "1";
    var panels = all(box, ".ck-panel");
    var live = document.createElement("div");
    live.className = "ck-sr";
    live.setAttribute("role", "status");
    live.setAttribute("aria-live", "polite");
    box.appendChild(live);
    panels.forEach(function (panel) {
      var line = panel.querySelector(".ck-line");
      var btn = document.createElement("button");
      btn.type = "button";
      btn.className = "ck-ib ck-copy";
      btn.setAttribute("data-tip", "Copy");
      btn.setAttribute("aria-label", "Copy the " + panel.getAttribute("data-title") + " command");
      btn.innerHTML = ICON_COPY;
      btn.addEventListener("click", function () {
        var text = line.querySelector("code").textContent.trim();
        copyText(text).then(
          function () {
            done(btn, "Copied", ICON_CHECK, "is-done", "Copied to the clipboard");
          },
          function () {
            done(btn, "Press Ctrl+C", ICON_COPY, "is-fail", "Copy failed. Select the text and press Ctrl+C");
            var r = document.createRange();
            r.selectNodeContents(line.querySelector("code"));
            var s = window.getSelection();
            s.removeAllRanges();
            s.addRange(r);
          }
        );
      });
      line.appendChild(btn);
    });
    function done(btn, tip, icon, cls, say) {
      btn.setAttribute("data-tip", tip);
      btn.innerHTML = icon;
      btn.classList.add(cls);
      live.textContent = say;
      clearTimeout(btn._t);
      btn._t = setTimeout(function () {
        btn.setAttribute("data-tip", "Copy");
        btn.innerHTML = ICON_COPY;
        btn.classList.remove("is-done", "is-fail");
        live.textContent = "";
      }, 1500);
    }
    var ids = panels.map(function (p) {
      return p.getAttribute("data-id");
    });
    var select = buildTabs(
      box,
      panels,
      panels.map(function (p) {
        return p.getAttribute("data-title");
      }),
      ids,
      "Install method"
    );
    var os = detectOS();
    var first = 0;
    ids.forEach(function (id, i) {
      if (id === os) first = i;
    });
    select(first, false);
  }

  function setupDemo() {
    var box = document.querySelector("[data-ck-demo]");
    if (!box || box.dataset.ready) return;
    box.dataset.ready = "1";
    var panels = all(box, ".ck-term");
    var ids = panels.map(function (p, i) {
      return "demo" + i;
    });
    var first = true;
    var select = buildTabs(
      box,
      panels,
      panels.map(function (p) {
        return p.getAttribute("data-title");
      }),
      ids,
      "Demo",
      function (panel) {
        if (first) {
          first = false;
          return;
        }
        var term = panel.__ck;
        if (term && !reduced.matches) {
          term.visible = true;
          term.play();
        }
      }
    );
    select(0, false);
  }

  /* ---------- fade-up of a section ---------- */

  function setupReveal() {
    var els = all(document, ".ck-reveal");
    if (!els.length) return;
    if (reduced.matches || !("IntersectionObserver" in window)) {
      els.forEach(function (el) {
        el.classList.add("is-in");
      });
      return;
    }
    var io = new IntersectionObserver(
      function (entries) {
        entries.forEach(function (e) {
          if (e.isIntersecting) {
            e.target.classList.add("is-in");
            io.unobserve(e.target);
          }
        });
      },
      { threshold: 0.12 }
    );
    els.forEach(function (el) {
      io.observe(el);
    });
    observers.push(io);
  }

  /* ---------- start ---------- */

  function init() {
    observers.forEach(function (o) {
      o.disconnect();
    });
    observers = [];
    setupInstall();
    setupDemo();
    setupTerms();
    setupFades();
    setupReveal();
  }

  if (window.document$ && window.document$.subscribe) window.document$.subscribe(init);
  else if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
  else init();
})();
