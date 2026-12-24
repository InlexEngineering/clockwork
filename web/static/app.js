// Collapsible groups on Today and Stale: click a group's title to fold it.
// Folded groups are remembered per page in this browser. Other code uses
// ClockworkFold to fold groups it creates or to fold many at once.
var ClockworkFold = (function () {
  var KEY = "clockwork.folded." + location.pathname;
  var folded = {};
  try { (JSON.parse(localStorage.getItem(KEY)) || []).forEach(function (id) { folded[id] = true; }); } catch (e) {}
  function save() {
    try { localStorage.setItem(KEY, JSON.stringify(Object.keys(folded))); } catch (e) {}
    document.dispatchEvent(new CustomEvent("clockwork:folded"));
  }
  function show(g, on) {
    g.classList.toggle("folded", on);
    g.querySelectorAll(":scope > header button.fold").forEach(function (b) { b.setAttribute("aria-expanded", on ? "false" : "true"); });
  }
  function set(g, on) {
    show(g, on);
    if (on) folded[g.id] = true; else delete folded[g.id];
  }
  // init shows g as it was left. A group with the running timer starts open.
  function init(g) { show(g, !!folded[g.id] && !g.querySelector("li.is-running")); }
  document.querySelectorAll("section.collapsible").forEach(init);
  document.addEventListener("click", function (e) {
    var b = e.target.closest && e.target.closest("button.fold");
    if (!b) return;
    var g = b.closest("section.collapsible");
    if (!g) return;
    set(g, !g.classList.contains("folded"));
    save();
  });
  return {
    init: init,
    setAll: function (list, on) { list.forEach(function (g) { set(g, on); }); save(); }
  };
})();

// ClockworkPop is a small panel under a text box: the time picker or the task
// list. It sits in the box's dialog, if any, so that it shows above it.
function ClockworkPop(input, cls) {
  var pop = document.createElement("div");
  pop.className = "pop " + cls;
  pop.hidden = true;
  (input.closest("dialog") || document.body).appendChild(pop);
  var self = {
    el: pop,
    place: function () {
      var r = input.getBoundingClientRect(), w = pop.offsetWidth, h = pop.offsetHeight;
      var below = r.bottom + 4, above = r.top - 4 - h;
      pop.style.left = Math.max(8, Math.min(r.left, innerWidth - w - 8)) + "px";
      pop.style.top = (below + h <= innerHeight - 8 ? below : above >= 8 ? above : Math.max(8, innerHeight - 8 - h)) + "px";
    },
    show: function () { pop.hidden = false; self.place(); },
    hide: function () { pop.hidden = true; }
  };
  // Clicks in the panel keep the typing in the box.
  pop.addEventListener("mousedown", function (e) { e.preventDefault(); });
  input.addEventListener("blur", self.hide);
  // Follow the box when what it is in scrolls, until it is out of sight.
  document.addEventListener("scroll", function (e) {
    if (pop.hidden || e.target === input || !e.target.contains(input)) return;
    var r = input.getBoundingClientRect();
    if (r.bottom < 0 || r.top > innerHeight) self.hide(); else self.place();
  }, true);
  window.addEventListener("resize", self.hide);
  input.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && !pop.hidden) {
      e.preventDefault(); // closes the panel, not the dialog around it
      e.stopPropagation();
      self.hide();
    }
  });
  return self;
}

// Time boxes: type a time, or pick the hour and then the minute in steps of
// 5. Times show as 14:30, or 2:30 pm if Settings says so. The server reads
// what is typed the same way as parse does (review.ParseClock).
var ClockworkTime = (function () {
  var h12 = document.documentElement.dataset.clock === "12";
  function pad(n) { return (n < 10 ? "0" : "") + n; }
  // text shows minutes since midnight; parse reads them, or gives null.
  function text(min) {
    var h = Math.floor(min / 60), m = pad(min % 60);
    return h12 ? (h % 12 || 12) + ":" + m + (h % 24 < 12 ? " am" : " pm") : pad(h) + ":" + m;
  }
  function parse(s) {
    var p = /^\s*(\d{1,2})(?:[:.]?(\d{2}))?\s*(?:([ap])\.?m?\.?)?\s*$/i.exec(s);
    if (!p) return null;
    var h = Number(p[1]), m = Number(p[2] || 0);
    if (p[3]) {
      if (h < 1 || h > 12) return null;
      h = h % 12 + (p[3].toLowerCase() === "p" ? 12 : 0);
    }
    return h > 23 || m > 59 ? null : h * 60 + m;
  }
  function check(input) {
    var bad = input.value.trim() && parse(input.value) === null;
    input.setCustomValidity(bad ? "Type a time, such as " + text(570) + "." : "");
  }
  function set(input, value) { input.value = value; check(input); }

  document.querySelectorAll("input.timebox").forEach(function (input) {
    var pop = null;
    function pick(min) {
      set(input, text(min));
      input.dispatchEvent(new Event("input", { bubbles: true }));
      if (pop && !pop.el.hidden) draw();
    }
    function now() { return parse(input.value); }
    function grid(title, list) {
      var t = document.createElement("div"), g = document.createElement("div");
      t.className = "poptitle";
      t.textContent = title;
      g.className = "popgrid";
      list.forEach(function (o) {
        var b = document.createElement("button");
        b.type = "button";
        b.tabIndex = -1; // the box itself takes typing and the arrow keys
        b.textContent = o.label;
        b.classList.toggle("on", o.on);
        b.addEventListener("click", o.go);
        g.appendChild(b);
      });
      pop.el.appendChild(t);
      pop.el.appendChild(g);
      return g;
    }
    function draw() {
      var at = now(), hour = at === null ? -1 : Math.floor(at / 60), min = at === null ? -1 : at % 60;
      var pm = hour >= 12, hours = [], mins = [];
      pop.el.textContent = "";
      for (var i = 0; i < (h12 ? 12 : 24); i++) (function (i) {
        var h = h12 && pm ? i + 12 : i;
        hours.push({ label: h12 ? String(i || 12) : pad(i), on: h === hour, go: function () { pick(h * 60 + Math.max(min, 0)); } });
      })(i);
      for (var j = 0; j < 60; j += 5) (function (m) {
        mins.push({ label: pad(m), on: m === min, go: function () {
          pick((hour < 0 ? new Date().getHours() : hour) * 60 + m);
          pop.hide();
        } });
      })(j);
      grid("Hour", hours);
      if (h12) {
        grid("", ["am", "pm"].map(function (label, i) {
          return { label: label, on: hour >= 0 && pm === !!i, go: function () { pick(Math.max(hour, 0) % 12 * 60 + i * 720 + Math.max(min, 0)); } };
        })).classList.add("two");
      }
      grid("Minute", mins);
      var hint = document.createElement("div");
      hint.className = "pophint";
      hint.textContent = "Or type an exact time, like " + text(572);
      pop.el.appendChild(hint);
    }
    function open() {
      if (!pop) pop = ClockworkPop(input, "timepop");
      if (!pop.el.hidden) return;
      draw();
      pop.show();
    }
    input.addEventListener("click", open);
    input.addEventListener("input", function () {
      check(input);
      if (pop && !pop.el.hidden) draw();
    });
    input.addEventListener("blur", function () { if (now() !== null) set(input, text(now())); });
    input.addEventListener("keydown", function (e) {
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault();
      if (e.altKey) return open();
      var at = now(), up = e.key === "ArrowUp";
      if (at === null) { var d = new Date(); at = d.getHours() * 60 + d.getMinutes(); }
      // To the next 5 minutes that way, within the day.
      pick(Math.max(0, Math.min(1435, up ? Math.floor(at / 5) * 5 + 5 : Math.ceil(at / 5) * 5 - 5)));
    });
    check(input);
  });
  return { text: text, parse: parse, set: set };
})();

// Duration boxes, between a start and an end time box in the same form (named
// by data-from and data-to). Typing a duration works out the end; typing an
// end works out the duration. Changing the start keeps whichever of the two
// was typed last. Only the times are sent to the server.
var ClockworkLength = (function () {
  var LAST = 1439, PICKS = [15, 30, 45, 60, 90, 120, 180, 240], FULLDAY = 456; // 7.6 hours
  // text shows a number of minutes as "1h 30m"; parse reads it, or gives null.
  function text(min) {
    var h = Math.floor(min / 60), m = min % 60;
    return [h ? h + "h" : "", m || !h ? m + "m" : ""].filter(Boolean).join(" ");
  }
  // Reads 1h 30m, 1h30, 1:30, 1.5h, 1.5 (hours), 90m and 90 (minutes).
  function parse(s) {
    s = s.trim().toLowerCase().replace(",", ".");
    var p, min = null;
    if ((p = /^(\d+):([0-5]\d)$/.exec(s))) min = p[1] * 60 + Number(p[2]);
    else if ((p = /^(\d+)\s*(?:m|mins?|minutes?)?$/.exec(s))) min = Number(p[1]);
    else if ((p = /^(\d*\.\d+|\d+(?=\s*h))\s*(?:h|hrs?|hours?)?$/.exec(s))) min = Math.round(p[1] * 60);
    else if ((p = /^(\d+)\s*(?:h|hrs?|hours?)\s*(\d+)\s*(?:m|mins?|minutes?)?$/.exec(s))) min = p[1] * 60 + Number(p[2]);
    return min > 0 ? min : null;
  }
  var boxes = [];
  document.querySelectorAll("input.lenbox").forEach(function (input) {
    var from = input.form.elements[input.dataset.from], to = input.form.elements[input.dataset.to];
    var typed = false; // the duration was typed after the end was
    var pop = null;
    function fromEnd() {
      var a = ClockworkTime.parse(from.value), b = ClockworkTime.parse(to.value);
      typed = false;
      input.value = a !== null && b > a ? text(b - a) : "";
      input.setCustomValidity("");
    }
    function toEnd() {
      var a = ClockworkTime.parse(from.value), len = parse(input.value);
      typed = !!input.value.trim();
      var past = a !== null && len !== null && a + len > LAST;
      input.setCustomValidity(typed && len === null ? "Type a duration, such as 1h 30m or 45m." :
        past ? "That runs past midnight. Add the rest on the next day." : "");
      if (past) ClockworkTime.set(to, "");
      else if (a !== null && len !== null) ClockworkTime.set(to, ClockworkTime.text(a + len));
    }
    function pick(min) {
      input.value = text(min);
      toEnd();
      if (pop && !pop.el.hidden) draw();
    }
    function draw() {
      var g = document.createElement("div"), hint = document.createElement("div"), len = parse(input.value);
      g.className = "popgrid lens";
      PICKS.concat(FULLDAY).forEach(function (min) {
        var b = document.createElement("button");
        b.type = "button";
        b.tabIndex = -1; // the box itself takes typing and the arrow keys
        b.textContent = min === FULLDAY ? "Full day (7.6h)" : text(min);
        b.classList.toggle("wide", min === FULLDAY);
        b.classList.toggle("on", min === len);
        b.addEventListener("click", function () { pick(min); pop.hide(); });
        g.appendChild(b);
      });
      hint.className = "pophint";
      hint.textContent = "Or type one, like 1h 20m, 1:20 or 80";
      pop.el.textContent = "";
      pop.el.appendChild(g);
      pop.el.appendChild(hint);
    }
    function open() {
      if (!pop) pop = ClockworkPop(input, "lenpop");
      if (!pop.el.hidden) return;
      draw();
      pop.show();
    }
    input.addEventListener("click", open);
    input.addEventListener("input", function () {
      toEnd();
      if (pop && !pop.el.hidden) draw();
    });
    input.addEventListener("blur", function () {
      var len = parse(input.value);
      if (len !== null) input.value = text(len);
      else if (!input.value.trim()) fromEnd();
    });
    input.addEventListener("keydown", function (e) {
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault();
      if (e.altKey) return open();
      var len = parse(input.value) || 0; // to the next 5 minutes that way
      pick(Math.max(5, Math.min(LAST, e.key === "ArrowUp" ? Math.floor(len / 5) * 5 + 5 : Math.ceil(len / 5) * 5 - 5)));
    });
    from.addEventListener("input", function () { if (typed) toEnd(); else fromEnd(); });
    to.addEventListener("input", fromEnd);
    boxes.push({ form: input.form, sync: fromEnd });
    fromEnd();
  });
  return {
    text: text,
    // sync shows the duration again after a script sets the times.
    sync: function (form) { boxes.forEach(function (b) { if (b.form === form) b.sync(); }); }
  };
})();

// Task boxes: a list of tasks by title, searched by any words of the title
// or the key. The tasks come from the page's datalist. A box marked "full"
// then shows the key and title; the server reads the key at its start.
var ClockworkPick = (function () {
  var source = document.getElementById("tasks"), tasks = [];
  if (source) tasks = Array.prototype.map.call(source.options, function (o) {
    return { key: o.value, title: o.dataset.title, status: o.dataset.status };
  });
  function full(t) { return t.key + (t.title ? " · " + t.title : ""); }
  // set puts a task's key in a box, with its title where there is room.
  function set(input, key) {
    var t = tasks.filter(function (t) { return t.key === key; })[0];
    input.value = t && input.dataset.pick === "full" ? full(t) : key;
  }
  function el(cls, text) {
    var n = document.createElement("span");
    n.className = cls;
    n.textContent = text;
    return n;
  }
  document.querySelectorAll("input[data-pick]").forEach(function (input, n) {
    input.removeAttribute("list"); // this list replaces the browser's own
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-autocomplete", "list");
    input.setAttribute("aria-expanded", "false");
    set(input, input.value);
    var pop = null, rows = [], active = -1;
    function isOpen() { return !!pop && !pop.el.hidden; }
    function mark(i) {
      if (rows[active]) { rows[active].el.classList.remove("on"); rows[active].el.setAttribute("aria-selected", "false"); }
      active = i;
      if (!rows[i]) { input.removeAttribute("aria-activedescendant"); return; }
      rows[i].el.classList.add("on");
      rows[i].el.setAttribute("aria-selected", "true");
      input.setAttribute("aria-activedescendant", rows[i].el.id);
    }
    function choose(t) {
      set(input, t.key);
      input.dispatchEvent(new Event("change", { bubbles: true }));
      if (input.form) input.form.dispatchEvent(new Event("input"));
      pop.hide();
    }
    // Opening the list on a task already picked shows them all.
    function open(typed) {
      if (!pop) {
        pop = ClockworkPop(input, "taskpop");
        pop.el.id = "taskpop" + n;
        pop.el.setAttribute("role", "listbox");
        pop.el.setAttribute("aria-label", "Tasks");
        input.setAttribute("aria-controls", pop.el.id);
        new MutationObserver(function () {
          input.setAttribute("aria-expanded", isOpen() ? "true" : "false");
          if (!isOpen()) input.removeAttribute("aria-activedescendant");
        }).observe(pop.el, { attributes: true, attributeFilter: ["hidden"] });
      }
      var words = typed ? input.value.toLowerCase().split(/[\s·]+/).filter(Boolean) : [];
      var chosen = -1;
      pop.el.textContent = "";
      rows = [];
      active = -1;
      tasks.forEach(function (t) {
        var text = (t.key + " " + t.title).toLowerCase();
        if (!words.every(function (w) { return text.indexOf(w) >= 0; })) return;
        var r = document.createElement("div"), i = rows.length;
        r.className = "taskrow";
        r.id = pop.el.id + "-" + i;
        r.setAttribute("role", "option");
        r.appendChild(el("tname", t.title || t.key));
        r.appendChild(el("tsub", t.key + (t.status ? " · " + t.status : "")));
        r.addEventListener("mousemove", function () { if (active !== i) mark(i); });
        r.addEventListener("click", function () { choose(t); });
        pop.el.appendChild(r);
        rows.push({ el: r, task: t });
        if (input.value === t.key || input.value === full(t)) chosen = i;
      });
      if (!rows.length) pop.el.appendChild(el("pophint", tasks.length ? "None of your tasks match." : "No tasks to pick from."));
      pop.el.style.width = Math.max(input.offsetWidth, Math.min(360, innerWidth - 16)) + "px";
      pop.show();
      mark(typed && rows.length ? 0 : chosen);
      if (rows[active]) rows[active].el.scrollIntoView({ block: "nearest" });
    }
    input.addEventListener("click", function () { if (!isOpen()) { input.select(); open(false); } });
    input.addEventListener("input", function () { open(true); });
    input.addEventListener("keydown", function (e) {
      if (e.isComposing) return;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (!isOpen()) return open(false);
        if (!rows.length) return;
        mark(e.key === "ArrowDown" ? (active + 1) % rows.length : (active <= 0 ? rows.length : active) - 1);
        rows[active].el.scrollIntoView({ block: "nearest" });
      } else if (e.key === "Enter" && isOpen() && rows[active]) {
        e.preventDefault();
        choose(rows[active].task);
      }
    });
  });
  return { set: set };
})();

// The running timer: click the time it started to change it.
(function () {
  var button = document.getElementById("startbtn"), form = document.getElementById("startform");
  if (!button) return;
  var input = form.elements.start, was = input.value;
  function show(on) {
    form.hidden = !on;
    button.hidden = on;
  }
  function cancel() {
    ClockworkTime.set(input, was);
    show(false);
    button.focus();
  }
  button.addEventListener("click", function () {
    show(true);
    input.focus();
    input.select();
    input.click(); // opens the time picker
  });
  document.getElementById("startcancel").addEventListener("click", cancel);
  form.addEventListener("keydown", function (e) { if (e.key === "Escape" && !e.defaultPrevented) cancel(); });
})();

// Live timer and gentle auto-refresh for the Today page.
(function () {
  function fmt(ms) {
    var s = Math.max(0, Math.floor(ms / 1000));
    var h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
    var pad = function (n) { return (n < 10 ? "0" : "") + n; };
    return h + ":" + pad(m) + ":" + pad(sec);
  }
  function tick() {
    document.querySelectorAll("[data-since]").forEach(function (el) {
      el.textContent = fmt(Date.now() - Number(el.getAttribute("data-since")));
    });
  }
  tick();
  setInterval(tick, 1000);

  if (document.getElementById("quick")) return; // quick entry keeps itself up to date, below

  // Reload when the tab comes back into view after a while, so the page
  // picks up a "you were away" question or a timer stopped elsewhere.
  var loaded = Date.now();
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "visible" && Date.now() - loaded > 30000 &&
        !document.querySelector("dialog[open], #startform:not([hidden])") && !(document.getElementById("workq") || {}).value) {
      location.reload();
    }
  });

  // Catch up when the timer changes somewhere else (the tray icon, another
  // window), and go to Today when there is a new question about time away.
  // Something half typed is left alone until it is finished.
  var known = document.documentElement.dataset.timer, leaving = false, edited = false, asking = false;
  window.addEventListener("beforeunload", function () { leaving = true; });
  window.addEventListener("pageshow", function () { leaving = false; });
  document.addEventListener("input", function (e) { if (e.target.form) edited = true; });
  function busy() {
    var at = document.activeElement;
    return leaving || edited || (document.hasFocus() && at && at.matches("input, textarea") && at.value) ||
      (document.getElementById("workq") || {}).value ||
      document.querySelector('dialog[open], #startform:not([hidden]), form[action="/review/apply"]');
  }
  window.ClockworkBusy = busy;
  function catchUp() {
    if (asking || busy()) return;
    asking = true;
    fetch("/state", { cache: "no-store" }).then(function (r) { return r.ok ? r.text() : known; }).then(function (s) {
      asking = false;
      if (s === known || busy()) return;
      var away = s.split("|")[1];
      if (away && away !== known.split("|")[1]) location.href = "/";
      // These pages answer a form, so loading them again would send it again.
      else if (!/^\/(review\/|update|quit|setup)/.test(location.pathname)) location.reload();
    }).catch(function () { asking = false; }); // Clockwork isn't running
  }
  setInterval(catchUp, 3000);
  document.addEventListener("visibilitychange", function () { if (document.visibilityState === "visible") catchUp(); });
  window.addEventListener("focus", catchUp);

  // Stop double submits while a request is in flight.
  document.addEventListener("submit", function (e) {
    var b = e.target.querySelector("button");
    if (b && !b.closest(".seg")) { setTimeout(function () { b.disabled = true; b.textContent = "…"; }, 0); }
  });
})();

// Starting or stopping the timer reloads the page, so ask first if that
// would lose edits in Review.
(function () {
  var forms = document.querySelectorAll("#stoptimer, #startform, #workform, #resumeform");
  var edits = document.getElementById("reviewform"), changed = !!document.querySelector('form[action="/review/apply"]');
  if (edits) edits.addEventListener("input", function () { changed = true; });
  forms.forEach(function (form) {
    form.addEventListener("submit", function (e) {
      if (changed && !confirm((form.id === "stoptimer" ? "Stop" : form.id === "startform" ? "Change" : "Start") + " the timer? Your changes on this page haven't been applied and will be lost.")) {
        e.preventDefault();
        e.stopPropagation();
      }
    });
  });
})();

// "What are you working on?": search your tasks, or pick an EP in the box on
// the left and search everyone's in it, and start a timer on the one you choose. The server
// sends the suggestions already in order; this only matches what is typed.
(function () {
  var bar = document.getElementById("work");
  if (!bar) return;
  bar.hidden = false;
  var input = document.getElementById("workq"), list = document.getElementById("worklist");
  var epBox = document.getElementById("workep"), epClear = document.getElementById("workepx");
  var box = input; // which of the two boxes the list is for
  var form = document.getElementById("workform");
  var all = null;  // your tasks and the EPs: {tasks, eps}
  var after = null; // the entry the timer carries on from: {id, end}
  var ep = null;   // the EP picked, and once loaded its {tasks, epics}
  var rows = [], active = -1, open = false;
  var quick = !!document.getElementById("quick"); // the box has a window to itself

  function load(url, done) {
    fetch(url).then(function (r) {
      if (!r.ok) throw new Error("status " + r.status);
      return r.json();
    }).catch(function () {
      return { error: "Couldn't load suggestions. Is Clockwork still running?" };
    }).then(function (d) {
      done({ error: d.error, tasks: d.tasks || [], eps: d.eps || [], epics: d.epics || [] });
      if (open) draw();
    });
  }
  function loadAll() {
    if (all && !all.error) return;
    all = null;
    load("/work", function (d) { all = d; splitEP(); });
  }

  function pick(e, keep) {
    ep = { n: e.n, title: e.title, data: null };
    input.value = keep;
    input.placeholder = "Search tasks in EP-" + e.n + ", or type a new one";
    nameEP();
    input.focus();
    show();
    var mine = ep;
    load("/work/ep/" + e.n, function (d) { mine.data = d; });
  }
  function unpick() {
    noEP();
    input.focus();
    show();
  }
  function noEP() {
    ep = null;
    input.placeholder = "What are you working on?";
    nameEP();
  }
  // The EP box shows the EP picked, and makes room for typing while in use.
  function nameEP() {
    var name = ep ? "EP-" + ep.n + " " + shortTitle(ep) : "";
    var using = box === epBox;
    epBox.value = using ? "" : name;
    epBox.placeholder = using && name || "All EPs";
    epBox.title = name;
    epBox.classList.toggle("picked", !!ep);
    epClear.hidden = !ep;
  }
  function shortTitle(e) { return e.title.replace(/^\s*EP[-\s]?\d+\s*[-:–]?\s*/i, "") || e.title; }
  // Typing "EP-17 uat" picks EP-17 and searches it for "uat".
  function splitEP() {
    var m = !ep && all && /^\s*ep[-\s]?(\d+)\s+(.*)$/i.exec(input.value);
    if (!m) return;
    all.eps.forEach(function (e) { if (e.n === Number(m[1])) pick(e, m[2]); });
  }

  function words() { return box.value.toLowerCase().split(/\s+/).filter(Boolean); }
  function matches(text, ws) {
    text = text.toLowerCase();
    return ws.every(function (w) { return text.indexOf(w) >= 0; });
  }
  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text) n.textContent = text;
    return n;
  }
  function head(text) { list.appendChild(el("div", "workhead", text)); }
  function note(text) { list.appendChild(el("div", "worknote", text)); }
  function row(parts, go) {
    var r = el("div", "workrow"), i = rows.length;
    r.id = "workrow" + i;
    r.setAttribute("role", "option");
    parts.forEach(function (p) { if (p) r.appendChild(p); });
    r.addEventListener("mousemove", function () { if (active !== i) mark(i); });
    r.addEventListener("click", go);
    list.appendChild(r);
    rows.push({ el: r, go: go });
  }
  function mark(i) {
    if (rows[active]) { rows[active].el.classList.remove("on"); rows[active].el.setAttribute("aria-selected", "false"); }
    active = i;
    if (!rows[i]) { box.removeAttribute("aria-activedescendant"); return; }
    rows[i].el.classList.add("on");
    rows[i].el.setAttribute("aria-selected", "true");
    box.setAttribute("aria-activedescendant", rows[i].el.id);
  }

  var sent = false;
  function send(action, values) {
    if (sent) return;
    form.action = action;
    ["key", "ep", "epic", "summary"].forEach(function (k) { form.elements[k].value = values[k] || ""; });
    form.elements.after.value = after ? after.id : "";
    form.requestSubmit();
  }
  form.addEventListener("submit", function (e) {
    hide();
    if (e.defaultPrevented) return; // kept edits on the Review page
    sent = true;
    input.disabled = epBox.disabled = epClear.disabled = true;
  });

  function taskRows(tasks) {
    var section = "";
    tasks.forEach(function (t) {
      if (t.section !== section) head(section = t.section);
      var badge = el("span", "status " + (t.standing ? "s-standing" : "s-" + t.status.toLowerCase().replace(/ /g, "-")), t.standing ? "Team" : t.status);
      row([el("span", "wkey", t.key), el("span", "wtitle", t.summary),
        el("span", "wsub", t.who || (ep ? "" : t.epic)), badge],
        function () { send("/work/start", { key: t.key }); });
    });
  }
  // With heads, the EPs come under their sections: My week, Recent, then the
  // roadmap's columns, which don't need repeating on each row.
  function epRows(eps, keep, heads) {
    var section = "";
    eps.forEach(function (e) {
      if (heads && e.section !== section) head(section = e.section);
      row([el("span", "wkey", "EP-" + e.n), el("span", "wtitle", shortTitle(e)),
        e.roadmap && !(heads && e.section === e.roadmap) && el("span", "roadmap r-" + e.roadmap.toLowerCase().replace(/ /g, "-"), e.roadmap)],
        function () { pick(e, keep); });
    });
  }

  function drawEP(d, ws) {
    var title = input.value.trim();
    if (!d.epics.length) {
      note("EP-" + ep.n + " has no open delivery epic in Jira, so new tasks can't be added to it here.");
    } else if (!title) {
      note("Type a title to add a new task.");
    } else {
      d.epics.forEach(function (e) {
        row([el("span", "wkey", "+ New task"), el("span", "wtitle", title), d.epics.length > 1 && el("span", "wsub", e.key + " " + e.summary)],
          function () { send("/new", { ep: ep.n, epic: e.key, summary: title }); });
      });
    }
    var first = rows.length;
    var found = d.tasks.filter(function (t) { return matches(t.key + " " + t.summary, ws); });
    taskRows(exactFirst(found));
    if (!found.length) note(d.tasks.length ? "No open tasks in EP-" + ep.n + " match." : "EP-" + ep.n + " has no open tasks.");
    return found.length ? first : 0;
  }
  function exactFirst(tasks) {
    var key = input.value.trim().toUpperCase();
    return tasks.filter(function (t) { return t.key === key; }).concat(tasks.filter(function (t) { return t.key !== key; }));
  }
  function epsMatching(d, ws) {
    return d.eps.filter(function (e) { return matches("EP-" + e.n + " EP" + e.n + " " + e.title, ws); });
  }
  // The EP box's own list: every EP, with the one picked marked.
  function drawEPs(d, ws) {
    if (ep && !ws.length) row([el("span", "wkey", "All EPs"), el("span", "wtitle", "Search all your tasks")], unpick);
    var n = Number(epBox.value.replace(/^\s*ep[-\s]?/i, ""));
    var eps = epsMatching(d, ws), first = rows.length;
    eps = eps.filter(function (e) { return e.n === n; }).concat(eps.filter(function (e) { return e.n !== n; }));
    epRows(eps, input.value, true);
    if (!eps.length) note(ws.length ? "No EPs match." : "No EPs found.");
    if (!ep || ws.length) return 0;
    return first + Math.max(0, eps.findIndex(function (e) { return e.n === ep.n; }));
  }
  function drawAll(d, ws) {
    if (!ws.length) {
      var likely = function (t) { return t.section === "My week" || t.section === "Recent"; };
      taskRows(d.tasks.filter(likely));
      if (d.eps.length) { head("Pick an EP"); epRows(d.eps.slice(0, 6), ""); }
      taskRows(d.tasks.filter(function (t) { return !likely(t); }));
      return 0;
    }
    var tasks = exactFirst(d.tasks.filter(function (t) { return matches(t.key + " " + t.summary + " " + t.epic, ws); }));
    var eps = epsMatching(d, ws);
    var epFirst = /^\s*(ep[-\s]?)?\d*\s*$/i.test(input.value);
    if (epFirst && eps.length) { head("EPs"); epRows(eps.slice(0, 8), ""); }
    taskRows(tasks);
    if (!epFirst && eps.length) { head("EPs"); epRows(eps.slice(0, 8), ""); }
    // Not one of yours: look in an EP, or add it there, with the same words.
    var rest = d.eps.filter(function (e) { return eps.indexOf(e) < 0; });
    if (!epFirst && rest.length) {
      head(tasks.length ? "Not there? Look in an EP, or add it to one" : "Not in your tasks. Look in an EP, or add it to one");
      epRows(rest.slice(0, 6), input.value.trim());
    }
    if (!rows.length) note("Nothing matches.");
    return 0;
  }

  function draw() {
    list.textContent = "";
    rows = [];
    active = -1;
    var picking = box === epBox;
    var d = ep && !picking ? ep.data : all, first = 0;
    if (!d) note("Loading…");
    else if (d.error) note(d.error);
    else first = (picking ? drawEPs : ep ? drawEP : drawAll)(d, words());
    list.scrollTop = 0;
    mark(rows[first] ? first : rows.length ? 0 : -1);
    if (picking && rows[active]) rows[active].el.scrollIntoView({ block: "nearest" });
  }
  function show() {
    open = true;
    list.hidden = false;
    box.setAttribute("aria-expanded", "true");
    draw();
  }
  function hide() {
    open = false;
    list.hidden = true;
    box.setAttribute("aria-expanded", "false");
    box.removeAttribute("aria-activedescendant");
  }

  function use(b) {
    if (box !== b) { hide(); box = b; nameEP(); }
    loadAll();
    show();
  }
  input.addEventListener("focus", function () { use(input); });
  epBox.addEventListener("focus", function () { use(epBox); });
  input.addEventListener("input", function () { splitEP(); show(); });
  epBox.addEventListener("input", show);
  [input, epBox].forEach(function (b) {
    b.addEventListener("click", function () { if (!open) show(); });
    b.addEventListener("keydown", keys);
  });
  function keys(e) {
    if (e.isComposing) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!open) return show();
      if (!rows.length) return;
      mark((active + (e.key === "ArrowDown" ? 1 : rows.length - 1)) % rows.length);
      rows[active].el.scrollIntoView({ block: "nearest" });
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (open && rows[active]) rows[active].go();
    } else if (e.key === "Escape") {
      if (quick) return; // closes the window
      if (open) hide(); else box.blur();
    } else if (e.key === "Backspace" && ep && !box.value) {
      e.preventDefault();
      unpick();
    }
  }
  // Keep the typing in the box when the list is clicked or scrolled.
  list.addEventListener("mousedown", function (e) { e.preventDefault(); });
  epClear.addEventListener("click", unpick);
  // The calendar asks to start from the end of an entry.
  var since = document.getElementById("workfrom");
  document.addEventListener("clockwork:after", function (e) {
    after = e.detail;
    since.textContent = "From " + after.end + " ✕";
    since.hidden = false;
    input.focus();
  });
  since.addEventListener("click", function () { after = null; since.hidden = true; input.focus(); });
  if (!quick) {
    input.addEventListener("blur", hide);
    epBox.addEventListener("blur", function () { hide(); box = input; nameEP(); });
  }
  else {
    // The window is hidden between uses, so read the tasks again each time.
    window.addEventListener("focus", function () {
      input.focus();
      load("/work", function (d) { if (!d.error || !all || all.error) all = d; });
    });
    document.addEventListener("clockwork:reset", function () {
      box = input;
      noEP();
      input.value = "";
      show();
    });
    input.focus();
  }
})();

// Quick entry: close on Escape, on a click somewhere else, and shortly after
// a timer has started.
(function () {
  var page = document.getElementById("quick");
  if (!page) return;
  function close(why) {
    fetch("/quick/close", { method: "POST", body: new URLSearchParams({ why: why }) })
      .then(function (r) { return r.text(); })
      .then(function (t) {
        if (t !== "closed") return;
        // Make it ready for next time. Loading the page again would do, but
        // Edge doesn't give the keyboard to a page loaded out of sight.
        page.removeAttribute("data-done");
        page.querySelectorAll(".flash").forEach(function (f) { f.remove(); });
        document.dispatchEvent(new CustomEvent("clockwork:reset"));
      })
      .catch(function () {});
  }
  document.addEventListener("keydown", function (e) { if (e.key === "Escape") close("escape"); });
  window.addEventListener("blur", function () { close("blur"); });
  var open = document.getElementById("quickopen");
  if (open) open.addEventListener("click", function () { close("open"); });
  if (page.hasAttribute("data-done")) setTimeout(function () { close("done"); }, 2000);
})();

// Tasks: the Filter button's menu, and the assignees in it. They are read
// the first time the menu opens, since listing everyone's tasks is slow.
(function () {
  var tools = document.getElementById("tools");
  if (!tools) return;
  tools.hidden = false;
  var button = document.getElementById("filterbtn"), menu = document.getElementById("filtermenu");
  var note = document.getElementById("whonote"), nobody = document.getElementById("whonone");
  var asked = false;

  function say(text) { note.textContent = text; note.hidden = !text; }
  function chip(p) {
    var a = menu.querySelector('[data-person="' + CSS.escape(p.id) + '"]');
    if (!a) {
      a = document.createElement("a");
      a.className = "chip";
      a.href = "/tasks?who=" + encodeURIComponent(p.id);
      a.dataset.person = p.id;
    }
    a.textContent = p.name;
    count(a, p.open);
    nobody.parentNode.insertBefore(a, nobody);
  }
  function count(a, n) {
    var c = document.createElement("span");
    c.className = "n";
    c.textContent = " " + n;
    a.appendChild(c);
  }
  function people() {
    if (asked) return;
    asked = true;
    say("Loading your teammates from Jira…");
    fetch("/tasks/people").then(function (r) {
      if (!r.ok) throw new Error(r.status);
      return r.json();
    }).then(function (d) {
      if (d.error) throw new Error(d.error);
      d.people.forEach(chip);
      count(nobody, d.unassigned);
      say("");
    }).catch(function () {
      asked = false; // opening the menu again tries again
      say("Couldn\u2019t load your teammates from Jira.");
    });
  }
  function show(on) {
    menu.hidden = !on;
    button.setAttribute("aria-expanded", on ? "true" : "false");
    if (!on) return;
    // Keep it inside a short window; it scrolls when there is more.
    menu.style.maxHeight = Math.max(180, window.innerHeight - menu.getBoundingClientRect().top - 12) + "px";
    people();
  }
  button.addEventListener("click", function () { show(menu.hidden); });
  document.addEventListener("click", function (e) {
    if (!menu.hidden && !menu.contains(e.target) && !button.contains(e.target)) show(false);
  });
  document.addEventListener("keydown", function (e) {
    if (e.key !== "Escape" || menu.hidden) return;
    var inside = menu.contains(document.activeElement);
    show(false);
    if (inside) button.focus();
  });
  // Someone else's tasks take a moment the first time.
  menu.addEventListener("click", function (e) {
    var a = e.target.closest("a.chip");
    if (a && !e.ctrlKey && !e.metaKey && !e.shiftKey) say("Loading…");
  });
})();

// Tasks page: status and roadmap filters, search, grouping by roadmap
// column or Jira space, and the expand / collapse icons. Choices are remembered in this browser.
(function () {
  var bar = document.getElementById("filters");
  var box = document.getElementById("groups");
  if (!bar || !box) return;
  var GKEY = "clockwork.groupBy";
  function slugOf(c) { return c.dataset.status || c.dataset.roadmap; }
  // choice is which of a row of chips are showing: a list, or null for all.
  // While a list is chosen, a column that turns up later stays hidden.
  function choice(key, chips) {
    var all = Array.prototype.map.call(chips, slugOf);
    var shown = null;
    try { shown = JSON.parse(localStorage.getItem(key)); } catch (e) {}
    if (!Array.isArray(shown)) shown = null;
    function has(s) { return !shown || shown.indexOf(s) >= 0; }
    function show(list) {
      shown = list;
      try { if (list) localStorage.setItem(key, JSON.stringify(list)); else localStorage.removeItem(key); } catch (e) {}
    }
    return {
      has: has,
      show: show,
      // text says what is showing, or "" for everything.
      text: function () {
        if (!shown || all.every(has)) return "";
        return shown.map(function (s) {
          var c = Array.prototype.filter.call(chips, function (c) { return slugOf(c) === s; })[0];
          return c ? c.textContent : s.charAt(0).toUpperCase() + s.slice(1).replace(/-/g, " ");
        }).join(", ") || "None";
      },
      // pick shows only s, or everything again if it was already the only
      // one. With add, s is switched on or off and the rest stay as they are.
      pick: function (s, add) {
        var now = all.filter(has);
        if (!add) return show(now.length === 1 && now[0] === s ? null : [s]);
        now = has(s) ? now.filter(function (x) { return x !== s; }) : now.concat(s);
        show(now.length === all.length ? null : now);
      }
    };
  }
  var chips = bar.querySelectorAll(".chip");
  var rbar = document.getElementById("roadmapfilters");
  var rchips = rbar ? rbar.querySelectorAll(".chip") : [];
  var statuses = choice("clockwork.shownStatuses", chips), roads = choice("clockwork.shownRoadmaps", rchips);
  var search = document.getElementById("search");
  var nomatch = document.getElementById("nomatch");
  var viewbar = document.getElementById("viewbar");
  var groups = Array.prototype.slice.call(box.querySelectorAll(":scope > section.group"));
  var groupBy = "ep";
  try { groupBy = localStorage.getItem(GKEY) === "roadmap" && rbar ? "roadmap" : "ep"; } catch (e) {}
  // An EP can have tasks in several Jira spaces, so the server divides the
  // list for that grouping. A cookie asks it to, renewed on each visit.
  var bySpace = box.hasAttribute("data-by-space");
  if (bySpace) { groupBy = "space"; askBySpace(true); }
  function askBySpace(on) {
    document.cookie = "clockwork_group=space; path=/tasks; samesite=lax; max-age=" + (on ? 31536000 : 0);
  }

  function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }

  // The filters in use show as pills under the toolbar, so a short list is
  // never a surprise. Clicking one clears it.
  var pills = document.getElementById("activefilters"), badge = document.getElementById("filtercount");
  function drawPills() {
    pills.querySelectorAll("button.pill").forEach(function (p) { p.remove(); });
    [["Status", statuses], ["EP roadmap", roads]].forEach(function (f) {
      var text = f[1].text();
      if (!text) return;
      var b = document.createElement("button");
      b.type = "button";
      b.className = "pill";
      b.title = "Clear this filter";
      b.textContent = f[0] + ": " + text + " ✕";
      b.addEventListener("click", function (e) {
        e.stopPropagation();
        f[1].show(null);
        apply();
      });
      pills.appendChild(b);
    });
    var n = pills.querySelectorAll(".pill").length;
    pills.hidden = n === 0;
    badge.hidden = n === 0;
    badge.textContent = n;
  }

  function apply() {
    drawPills();
    var q = search.value.trim().toLowerCase();
    var any = false;
    document.body.classList.toggle("searching", q !== "");
    chips.forEach(function (c) {
      var on = statuses.has(c.dataset.status);
      c.classList.toggle("on", on);
      c.setAttribute("aria-pressed", on ? "true" : "false");
    });
    rchips.forEach(function (c) {
      var on = roads.has(c.dataset.roadmap);
      c.classList.toggle("on", on);
      c.setAttribute("aria-pressed", on ? "true" : "false");
    });
    groups.forEach(function (g) {
      var visible = 0;
      var roadOff = rbar && !roads.has(g.dataset.roadmap) && !g.querySelector("li.is-running");
      if (roadOff) { g.hidden = true; g.dataset.visible = 0; return; }
      var inTitle = q && (g.querySelector("h2").textContent + " " + (g.dataset.spaceName || "")).toLowerCase().indexOf(q) !== -1;
      g.querySelectorAll("li[data-status]").forEach(function (li) {
        var show = (li.classList.contains("is-running") || statuses.has(li.dataset.status)) &&
          (!q || inTitle || li.dataset.text.indexOf(q) !== -1);
        li.hidden = !show;
        if (show) visible++;
      });
      g.hidden = visible === 0;
      g.dataset.visible = visible;
      if (visible) any = true;
    });
    box.querySelectorAll("section.rmcol").forEach(function (col) {
      var eps = 0, tasks = 0;
      col.querySelectorAll("section.group").forEach(function (g) {
        if (!g.hidden) { eps++; tasks += Number(g.dataset.visible || 0); }
      });
      col.hidden = eps === 0;
      col.querySelector(".rmcount").textContent = plural(eps, "EP", "EPs") + " · " + plural(tasks, "task", "tasks");
    });
    nomatch.hidden = any;
    drawFolds();
  }

  // Expand and collapse work a level at a time when there are roadmap
  // columns or Jira spaces: collapse folds the EPs, then the columns; expand opens the
  // columns, then the EPs. The icons say what a click will do.
  var collapse = document.querySelector('#folds [data-fold="collapse"]'), expand = document.querySelector('#folds [data-fold="expand"]');
  var COLLAPSE = collapse.querySelector("path").getAttribute("d"), EXPAND = expand.querySelector("path").getAttribute("d");
  function columns() { return Array.prototype.slice.call(box.querySelectorAll("section.rmcol")); }
  function shown(g) { return !g.hidden; }
  function folded(g) { return g.classList.contains("folded"); }
  function unfolded(g) { return !folded(g); }
  function inside(col) { return Array.prototype.slice.call(col.querySelectorAll("section.group")); }
  function say(b, text) {
    b.disabled = !text;
    if (text) { b.title = text; b.setAttribute("aria-label", text); }
  }
  // A search shows every match, folded or not, so folding waits.
  function drawFolds() {
    var off = document.body.classList.contains("searching");
    var cols = columns().filter(shown), eps = groups.filter(shown);
    var many = groupBy === "space" ? "Jira spaces" : "roadmap columns";
    say(collapse, off ? "" : eps.some(unfolded) ? "Collapse all EPs" : cols.some(unfolded) ? "Collapse all " + many : "");
    say(expand, off ? "" : cols.some(folded) ? "Expand all " + many : eps.some(folded) ? "Expand all EPs" : "");
    cols.forEach(function (c) {
      var b = c.querySelector(".epfold"), close = closing(c), name = c.querySelector("h2").textContent;
      say(b, off ? "" : (close ? "Collapse" : "Expand") + " the EPs in " + name);
      b.querySelector("path").setAttribute("d", close ? COLLAPSE : EXPAND);
    });
  }
  function closing(col) { return !folded(col) && inside(col).filter(shown).some(unfolded); }
  document.addEventListener("clockwork:folded", drawFolds);
  collapse.addEventListener("click", function () {
    ClockworkFold.setAll(groups.filter(shown).some(unfolded) ? groups : columns(), true);
  });
  expand.addEventListener("click", function () {
    ClockworkFold.setAll(columns().filter(shown).some(folded) ? columns() : groups, false);
  });

  // Grouping by roadmap column or Jira space wraps the EP boxes in a foldable
  // section for each, in the roadmap's order or the order the server gave the
  // spaces. Grouping by EP puts them back.
  function regroup() {
    box.querySelectorAll("section.rmcol").forEach(function (c) { c.remove(); });
    if (groupBy === "ep") {
      groups.forEach(function (g) { box.appendChild(g); });
    } else {
      var cols = {};
      var order = [];
      if (!bySpace) rchips.forEach(function (c) { order.push({ slug: c.dataset.roadmap, label: c.dataset.label }); });
      function col(slug, label) {
        if (cols[slug]) return cols[slug];
        var sec = document.createElement("section");
        sec.className = "rmcol collapsible" + (bySpace ? " space" : "");
        sec.id = (bySpace ? "space-" : "rm-") + slug;
        var head = document.createElement("header");
        // The arrow folds the column; the icon beside it folds its EPs.
        function foldButton(cls) {
          var b = document.createElement("button");
          b.type = "button";
          b.className = cls;
          b.setAttribute("aria-expanded", "true");
          return b;
        }
        var arrow = foldButton("fold arrow"), fold = foldButton("fold");
        arrow.setAttribute("aria-label", "Fold " + label);
        var chev = document.createElement("span");
        chev.className = "chev";
        chev.setAttribute("aria-hidden", "true");
        arrow.appendChild(chev);
        var eps = document.createElement("button");
        eps.type = "button";
        eps.className = "iconbtn epfold";
        eps.appendChild(document.querySelector("#folds svg").cloneNode(true));
        var h = document.createElement("h2");
        if (bySpace) {
          h.textContent = label;
        } else {
          var badge = document.createElement("span");
          badge.className = "roadmap r-" + slug;
          badge.textContent = label;
          h.appendChild(badge);
        }
        var count = document.createElement("span");
        count.className = "rmcount";
        fold.appendChild(h);
        fold.appendChild(count);
        var body = document.createElement("div");
        body.className = "rmbody";
        head.appendChild(arrow);
        head.appendChild(eps);
        head.appendChild(fold);
        sec.appendChild(head);
        sec.appendChild(body);
        cols[slug] = sec;
        return sec;
      }
      order.forEach(function (o) { box.appendChild(col(o.slug, o.label)); });
      groups.forEach(function (g) {
        var c = bySpace ? col(g.dataset.space, g.dataset.spaceName) :
          cols[g.dataset.roadmap] || col(g.dataset.roadmap || "other", "Other");
        if (!c.parentNode) box.appendChild(c);
        c.querySelector(".rmbody").appendChild(g);
      });
      Object.keys(cols).forEach(function (k) { ClockworkFold.init(cols[k]); });
    }
    if (viewbar) {
      viewbar.querySelectorAll("[data-groupby]").forEach(function (b) {
        b.setAttribute("aria-pressed", b.dataset.groupby === groupBy ? "true" : "false");
      });
    }
    apply();
  }

  [[chips, statuses], [rchips, roads]].forEach(function (p) {
    p[0].forEach(function (c) {
      c.title = "Click to show only " + c.textContent + ". Ctrl+click to add or remove it.";
      c.addEventListener("click", function (e) {
        p[1].pick(slugOf(c), e.ctrlKey || e.metaKey || e.shiftKey);
        apply();
      });
    });
  });
  // All / None next to each set of chips.
  document.querySelectorAll("[data-all], [data-none]").forEach(function (b) {
    b.addEventListener("click", function () {
      var set = (b.dataset.all || b.dataset.none) === "status" ? statuses : roads;
      set.show(b.dataset.none ? [] : null);
      apply();
    });
  });
  search.addEventListener("input", apply);

  if (viewbar) {
    viewbar.querySelectorAll("[data-groupby]").forEach(function (b) {
      b.addEventListener("click", function () {
        var to = b.dataset.groupby;
        if (to === groupBy) return;
        if (to !== "space") try { localStorage.setItem(GKEY, to); } catch (e) {}
        if (to === "space" || bySpace) {
          askBySpace(to === "space");
          location.reload();
          return;
        }
        groupBy = to;
        regroup();
      });
    });
  }
  // Expand / collapse the EPs inside one roadmap column or Jira space.
  box.addEventListener("click", function (e) {
    var b = e.target.closest(".epfold");
    if (!b) return;
    var col = b.closest("section.rmcol"), close = closing(col);
    ClockworkFold.setAll([col], false);
    ClockworkFold.setAll(inside(col), close);
  });

  regroup();
})();

// Review page: show the new-task fields only when "+ New task…" is picked,
// and jump to a day when one is chosen in the date box.
(function () {
  document.querySelectorAll("select.taskpick").forEach(function (sel) {
    var fields = document.querySelector('.newfields[data-for="' + sel.name + '"]');
    if (!fields) return;
    function sync() { fields.hidden = sel.value !== "new"; }
    sel.addEventListener("change", sync);
    sync();
  });
  document.querySelectorAll(".autosubmit").forEach(function (inp) {
    inp.addEventListener("change", function () { if (inp.value) inp.form.submit(); });
  });
})();

// Calendar page: places the day's entries on the timeline, offers a "+" in
// the empty slot under the pointer, zooms, and moves the "now" line. The
// page's security policy forbids style attributes, so positions are set here.
(function () {
  var cal = document.getElementById("cal");
  if (!cal) return;
  var DAY = 86400, SLOT = 1800, STEP = 300, SHORTEST = 60;
  var scroll = document.getElementById("calscroll");
  var track = document.getElementById("caltrack");
  var slot = document.getElementById("calslot");
  var nowLine = document.getElementById("calnow");
  var work = document.getElementById("calwork");
  var dialog = document.getElementById("caldialog");
  var form = dialog.querySelector("form");
  var blocks = Array.prototype.slice.call(track.querySelectorAll(".calblock")).map(function (el) {
    return { el: el, from: Number(el.dataset.from), to: Number(el.dataset.to), lane: Number(el.dataset.lane), lanes: Number(el.dataset.lanes) };
  });

  // Zoom, in pixels per hour, is remembered in this browser.
  var KEY = "clockwork.calendarZoom", ZOOMS = [40, 60, 80, 120, 180, 260, 400];
  var zoom = 120;
  try { zoom = Number(localStorage.getItem(KEY)) || zoom; } catch (e) {}
  if (ZOOMS.indexOf(zoom) < 0) zoom = 120;
  // Or it is whatever fits the working hours in the window, also remembered.
  var FITKEY = "clockwork.calendarFit", EDGE = 10; // EDGE leaves room for the first and last hour's label
  var wrap = scroll.parentNode, fitButton = document.getElementById("calfit"), fit = null;
  var earlier = document.getElementById("calearlier"), later = document.getElementById("callater");
  var hours = fitButton && { from: Number(fitButton.dataset.from), to: Number(fitButton.dataset.to) };
  try { if (localStorage.getItem(FITKEY)) fit = hours; } catch (e) {}
  function px(sec) { return sec * zoom / 3600; }

  // now is seconds since midnight, or null when another day is shown.
  var loaded = Date.now(), nowAtLoad = cal.dataset.now ? Number(cal.dataset.now) : null;
  function now() { return nowAtLoad === null ? null : Math.min(DAY, nowAtLoad + (Date.now() - loaded) / 1000); }

  function layout() {
    cal.style.height = px(DAY) + "px";
    cal.classList.toggle("halves", zoom >= 80);
    cal.classList.toggle("tight", zoom < 20);
    cal.style.setProperty("--hour", zoom + "px");
    cal.querySelectorAll(".calhour").forEach(function (h) { h.style.top = px(Number(h.dataset.sec) * 3600) + "px"; });
    var n = now(), before = 0, after = 0;
    blocks.forEach(function (b) {
      if (n !== null && b.el.classList.contains("is-running")) b.to = Math.max(b.from, n);
      var h = Math.max(px(b.to - b.from) - 2, 8), seen = h;
      b.el.style.paddingTop = b.el.style.paddingBottom = "";
      if (fit) {
        var early = b.to <= fit.from, late = b.from >= fit.to;
        if (early) before++;
        if (late) after++;
        b.el.classList.toggle("outside", early || late);
        // Keep the text of an entry that runs over the edge in view.
        var over = Math.max(0, px(fit.from - b.from)), under = Math.max(0, px(b.to - fit.to));
        if (!early && !late) {
          seen = h - over - under;
          var pad = seen < 46 ? 0 : 4;
          if (over) b.el.style.paddingTop = over + pad + "px";
          if (under) b.el.style.paddingBottom = under + pad + "px";
        }
      }
      b.el.style.top = px(b.from) + 1 + "px";
      b.el.style.height = h + "px";
      b.el.style.left = 100 * b.lane / b.lanes + "%";
      b.el.style.width = "calc(" + 100 / b.lanes + "% - 2px)";
      b.el.classList.toggle("short", seen < 46);
      b.el.classList.toggle("tiny", seen < 18);
    });
    earlier.hidden = !before;
    later.hidden = !after;
    earlier.textContent = "↑ " + before + " earlier";
    later.textContent = "↓ " + after + " later";
    if (nowLine) nowLine.style.top = px(n) + "px";
    if (work) {
      work.style.top = px(Number(work.dataset.from)) + "px";
      work.style.height = px(work.dataset.to - work.dataset.from) + "px";
    }
  }
  var drag = null; // the entry being dragged
  // refit makes the working hours fill the timeline, which style.css makes
  // fill the window.
  function refit() {
    if (!fit) return;
    var height = scroll.offsetHeight;
    zoom = (height - 2 * EDGE) * 3600 / (fit.to - fit.from);
    layout();
    holdFit();
  }
  function holdFit() {
    var at = Math.max(0, px(fit.from) - EDGE);
    if (Math.abs(scroll.scrollTop - at) > 1) scroll.scrollTop = at;
  }
  // setZoom leaves the fitted view, if it is on, and keeps the middle in place.
  function setZoom(z) {
    var middle = (scroll.scrollTop + scroll.clientHeight / 2) / zoom;
    fit = null;
    zoom = z;
    try { localStorage.setItem(KEY, zoom); localStorage.removeItem(FITKEY); } catch (e) {}
    blocks.forEach(function (b) { b.el.classList.remove("outside"); });
    showFit();
    slot.hidden = true;
    layout();
    scroll.scrollTop = middle * zoom - scroll.clientHeight / 2;
  }
  function showFit() {
    wrap.classList.toggle("fit", !!fit);
    if (fitButton) fitButton.setAttribute("aria-pressed", String(!!fit));
  }
  layout();
  if (nowLine) setInterval(function () { if (!drag) layout(); }, 30000);

  // Start a little above the first entry, or around now, or when work starts.
  // After adding or dragging, stay where the user was.
  var first = blocks.length ? blocks[0].from : now() !== null ? now() - 3600 : work ? Number(work.dataset.from) : 8 * 3600;
  scroll.scrollTop = Math.max(0, px(first - 1800));
  var SKEY = "clockwork.calendarScroll";
  try {
    var kept = JSON.parse(sessionStorage.getItem(SKEY));
    sessionStorage.removeItem(SKEY);
    if (kept && kept.day === cal.dataset.day) scroll.scrollTop = kept.top;
  } catch (e) {}
  var unfitted = zoom; // what to go back to
  showFit();
  refit();
  function keepScroll() {
    try { sessionStorage.setItem(SKEY, JSON.stringify({ day: cal.dataset.day, top: scroll.scrollTop })); } catch (e) {}
  }
  document.addEventListener("submit", function (e) {
    if (/\/(calendar\/(add|edit|move)|work\/start|timer\/start|new|stop)$/.test(e.target.action)) keepScroll();
  });
  // Coming back with the Back button must not show times from before a change.
  window.addEventListener("pageshow", function (e) { if (e.persisted) location.reload(); });

  document.querySelectorAll("[data-zoom]").forEach(function (b) {
    b.addEventListener("click", function () {
      // From the fitted view this is the next step up or down from its size.
      var next = b.dataset.zoom === "1" ? ZOOMS.filter(function (z) { return z > zoom; })[0]
        : ZOOMS.filter(function (z) { return z < zoom; }).pop();
      if (next) setZoom(next);
    });
  });
  if (fitButton) fitButton.addEventListener("click", function () {
    if (fit) { setZoom(unfitted); return; }
    unfitted = zoom;
    fit = hours;
    try { localStorage.setItem(FITKEY, "1"); } catch (e) {}
    slot.hidden = true;
    showFit();
    refit();
  });
  // The counts of entries outside the working hours lead to the nearest one.
  earlier.addEventListener("click", function () {
    var to = Math.max.apply(null, blocks.map(function (b) { return b.to <= fit.from ? b.to : 0; }));
    setZoom(unfitted);
    scroll.scrollTop = px(to + 1800) - scroll.clientHeight;
  });
  later.addEventListener("click", function () {
    var from = Math.min.apply(null, blocks.map(function (b) { return b.from >= fit.to ? b.from : DAY; }));
    setZoom(unfitted);
    scroll.scrollTop = px(from - 1800);
  });
  function resized() { if (fit && !drag && !making) { slot.hidden = true; refit(); } }
  // The window, the timer bar and the heading all change the timeline's height.
  new ResizeObserver(resized).observe(scroll);
  // Focusing an entry that runs over the edge scrolls it even without bars.
  scroll.addEventListener("scroll", function () { if (fit) holdFit(); });

  // free is what the "+" offers at sec: the whole gap between two entries, or
  // from the last entry to now. Where there is no entry on one side to fill
  // up to, it is the half hour around sec. null if there is no room.
  function free(sec) {
    var room = gap(sec);
    if (!room) return null;
    var before = blocks.some(function (b) { return b.to <= sec; });
    var after = now() !== null || blocks.some(function (b) { return b.from > sec; });
    if (!before || !after) {
      var half = Math.floor(sec / SLOT) * SLOT;
      room = { from: Math.max(room.from, half), to: Math.min(room.to, half + SLOT) };
    }
    return room.to - room.from >= SHORTEST ? room : null;
  }
  var offered = null, making = null, made = false;
  function offer(e) {
    offered = free((e.clientY - track.getBoundingClientRect().top) * 3600 / zoom);
    slot.hidden = !offered;
    if (!offered) return;
    slot.style.top = px(offered.from) + 1 + "px";
    slot.style.height = Math.max(px(offered.to - offered.from) - 2, 8) + "px";
    slot.title = "Add time here: " + clock(offered.from) + "–" + clock(offered.to) + " (" + lengthText(offered.to - offered.from) + ")";
  }
  track.addEventListener("pointermove", function (e) { if (!drag && !making && !saving) offer(e); });
  track.addEventListener("pointerleave", function () { slot.hidden = true; });
  track.addEventListener("click", function (e) {
    if (made) { made = false; return; } // the end of a drag, not a click
    if (saving || e.target.closest(".calblock")) return;
    offer(e);
    if (offered) open(offered);
  });

  function clock(sec) { return ClockworkTime.text(Math.floor(sec / 60)); }

  // Dragging: the grips change when an entry started or ended, and the
  // middle moves it. Times snap to 5 minutes, or to a neighbour's edge.
  var saving = false, dragged = false;
  var move = document.getElementById("calmove");
  function snap(sec, b) {
    var best = Math.round(sec / STEP) * STEP, near = 6 * 3600 / zoom, edges = [];
    blocks.forEach(function (o) { if (o !== b) edges.push(o.from, Math.floor(o.to)); });
    if (now() !== null) edges.push(Math.floor(now()));
    edges.forEach(function (s) {
      if (Math.abs(s - sec) < near) { near = Math.abs(s - sec); best = s; }
    });
    return best;
  }
  function secAt(e) { return (e.clientY - track.getBoundingClientRect().top) * 3600 / zoom; }
  function scrollNear(e) { // dragging near the top or bottom scrolls
    if (fit) return;
    var box = scroll.getBoundingClientRect();
    if (e.clientY < box.top + 24) scroll.scrollTop -= 12;
    else if (e.clientY > box.bottom - 24) scroll.scrollTop += 12;
  }
  function lengthText(sec) {
    return ClockworkLength.text(Math.floor(sec / 60));
  }
  function show(b, from, to) {
    b.el.style.paddingTop = b.el.style.paddingBottom = "";
    b.el.style.top = px(from) + 1 + "px";
    b.el.style.height = Math.max(px(to - from) - 2, 8) + "px";
    b.el.querySelector(".caldur").textContent = clock(from) + "–" + (b.el.classList.contains("is-running") ? "now" : clock(to)) + " · " + lengthText(to - from);
  }
  blocks.forEach(function (b) {
    if (!("editable" in b.el.dataset)) return;
    var running = b.el.classList.contains("is-running");
    var past = b.to >= DAY; // runs past midnight: only its start is on this day
    var dur = b.el.querySelector(".caldur");
    if (past) { var g = b.el.querySelector(".calgrip.bottom"); if (g) g.remove(); }
    b.el.addEventListener("pointerdown", function (e) {
      if (e.button !== 0 || saving) return;
      dragged = false;
      var grip = e.target.closest(".calgrip");
      // Touching the middle scrolls the page, so only a mouse or pen moves it.
      if (!grip && (running || past || e.pointerType === "touch")) return;
      drag = { b: b, id: e.pointerId, y: e.clientY, at: secAt(e), from: b.from, to: b.to, on: false,
        what: !grip ? "move" : grip.classList.contains("top") ? "from" : "to", html: dur.innerHTML };
      b.el.setPointerCapture(e.pointerId); // a fast drag leaves the entry at once
    });
    b.el.addEventListener("pointermove", function (e) {
      if (!drag || drag.b !== b || e.pointerId !== drag.id) return;
      if (!drag.on) {
        if (Math.abs(e.clientY - drag.y) < 4) return;
        drag.on = dragged = true;
        b.el.classList.add("dragging");
        slot.hidden = true;
      }
      scrollNear(e);
      var by = secAt(e) - drag.at, last = now() === null ? DAY : Math.floor(now());
      drag.from = b.from;
      drag.to = b.to;
      if (drag.what === "from") {
        drag.from = Math.max(0, Math.min(snap(b.from + by, b), Math.floor(b.to) - SHORTEST));
      } else if (drag.what === "to") {
        drag.to = Math.min(last, Math.max(snap(b.to + by, b), b.from + SHORTEST));
      } else {
        var len = b.to - b.from;
        drag.from = Math.max(0, Math.min(snap(b.from + by, b), last - len));
        drag.to = drag.from + len;
      }
      show(b, drag.from, drag.to);
    });
    function cancel() {
      if (!drag || drag.b !== b) return;
      dur.innerHTML = drag.html;
      b.el.classList.remove("dragging");
      drag = null;
      layout();
    }
    b.el.addEventListener("pointerup", function (e) {
      if (!drag || drag.b !== b || e.pointerId !== drag.id) return;
      var d = drag;
      if (!d.on || (d.from === b.from && d.to === b.to)) { cancel(); return; }
      saving = true; // nothing else can be dragged until the page reloads
      move.elements.id.value = b.el.dataset.id;
      move.elements.from.value = d.from === b.from ? "" : d.from;
      move.elements.to.value = running || d.to === b.to ? "" : d.to;
      // Drop it here at once. If saving fails, the reload puts it back.
      drag = null;
      b.from = d.from;
      b.to = d.to;
      if (!running) dur.textContent = lengthText(b.to - b.from);
      b.el.classList.remove("dragging");
      cal.classList.add("saving");
      layout();
      keepScroll();
      move.submit();
    });
    b.el.addEventListener("pointercancel", cancel);
    document.addEventListener("keydown", function (e) { if (e.key === "Escape" && !saving) cancel(); });
    // A click opens the popup, but letting go after a drag must not.
    b.el.addEventListener("click", function (e) { 
      if (dragged || saving) { e.preventDefault(); dragged = false; return; }
      if (e.ctrlKey || e.shiftKey || e.metaKey) return;
      e.preventDefault();
      edit(b.el, false);
    });
  });

  // Clicking an entry edits it in a popup. keep leaves what was typed, after
  // the server found a problem with it.
  var editor = document.getElementById("caledit");
  var fields = editor.querySelector("form").elements;
  var del = document.getElementById("caldelete");
  var chosen = null; // the entry in the popup
  function fill(el) {
    fields.id.value = el.dataset.id;
    ClockworkPick.set(fields.task, el.dataset.key);
    ClockworkTime.set(fields.start, el.dataset.start);
    ClockworkTime.set(fields.end, el.dataset.end);
  }
  function edit(el, keep) {
    var running = el.classList.contains("is-running");
    chosen = el;
    document.getElementById("caleditcontinue").hidden = running;
    if (!keep) {
      fill(el);
      editor.querySelectorAll(".bad").forEach(function (p) { p.remove(); });
    }
    document.getElementById("caleditwhat").textContent = el.querySelector(".calwhat").textContent;
    document.getElementById("caleditreview").href = el.href;
    document.getElementById("caleditend").hidden = running;
    fields.end.disabled = running;
    del.hidden = running; // stop the timer first
    del.textContent = "Delete";
    delete del.dataset.sure;
    showLength();
    editor.showModal();
  }
  function showLength() {
    var from = ClockworkTime.parse(fields.start.value), to = ClockworkTime.parse(fields.end.value);
    var m = from === null || to === null ? 0 : to - from;
    document.getElementById("caleditlen").textContent = fields.end.disabled ? "running" : m > 0 ? lengthText(m * 60) : "";
  }
  fields.start.addEventListener("input", showLength);
  fields.end.addEventListener("input", showLength);
  document.getElementById("caleditcancel").addEventListener("click", function () { editor.close(); });
  // Deleting also removes the worklog in Jira, so it takes a second click.
  del.addEventListener("click", function (e) {
    if (del.dataset.sure) return;
    e.preventDefault();
    del.dataset.sure = "1";
    del.textContent = "Really delete?";
  });

  // Continue starts a timer now on the same task.
  var resume = document.getElementById("resumeform");
  function carryOn(key) { resume.elements.key.value = key; resume.requestSubmit(); }
  document.getElementById("caleditcontinue").addEventListener("click", function () { carryOn(chosen.dataset.key); });

  // Right-clicking an entry offers what else can be done with it.
  var menu = document.getElementById("calmenu"), items = menu.querySelectorAll("button"), menuFor = null;
  function item(what) { return menu.querySelector('[data-do="' + what + '"]'); }
  function closeMenu() { menu.hidden = true; menuFor = null; }
  blocks.forEach(function (b) {
    if (!("editable" in b.el.dataset)) return;
    b.el.addEventListener("contextmenu", function (e) {
      e.preventDefault();
      if (saving || drag) return;
      menuFor = b;
      var running = b.el.classList.contains("is-running");
      item("continue").hidden = item("delete").hidden = running;
      // Only from the day's last entry, or the timer would overlap others.
      item("after").hidden = now() === null || !document.getElementById("work") ||
        blocks.some(function (o) { return o.to > b.to || o.el.classList.contains("is-running"); });
      item("delete").textContent = "Delete this entry";
      delete item("delete").dataset.sure;
      menu.hidden = false;
      var r = b.el.getBoundingClientRect();
      var x = e.clientX || r.left + 20, y = e.clientY || r.top + 20; // 0 from the keyboard
      menu.style.left = Math.max(8, Math.min(x, innerWidth - menu.offsetWidth - 8)) + "px";
      menu.style.top = Math.max(8, Math.min(y, innerHeight - menu.offsetHeight - 8)) + "px";
      menu.querySelector("button:not([hidden])").focus();
    });
  });
  menu.addEventListener("click", function (e) {
    var it = e.target.closest("button"), b = menuFor;
    if (!it || !b) return;
    // As in the popup, deleting takes a second click.
    if (it.dataset.do === "delete" && !it.dataset.sure) {
      it.dataset.sure = "1";
      it.textContent = "Really delete?";
      return;
    }
    closeMenu();
    if (it.dataset.do === "continue") carryOn(b.el.dataset.key);
    else if (it.dataset.do === "edit") edit(b.el, false);
    else if (it.dataset.do === "after") {
      document.dispatchEvent(new CustomEvent("clockwork:after", { detail: { id: b.el.dataset.id, end: b.el.dataset.end } }));
    } else {
      saving = true;
      fill(b.el);
      editor.querySelector("form").requestSubmit(del);
    }
  });
  menu.addEventListener("keydown", function (e) {
    var list = Array.prototype.filter.call(items, function (i) { return !i.hidden; }), i = list.indexOf(document.activeElement);
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      list[(i + (e.key === "ArrowDown" ? 1 : list.length - 1)) % list.length].focus();
    } else if (e.key === "Escape" || e.key === "Tab") {
      e.preventDefault();
      var back = menuFor;
      closeMenu();
      if (back) back.el.focus();
    }
  });
  document.addEventListener("pointerdown", function (e) { if (!menu.contains(e.target)) closeMenu(); });
  scroll.addEventListener("scroll", closeMenu);
  window.addEventListener("blur", closeMenu);

  if (editor.dataset.open) {
    var was = track.querySelector('.calblock[data-id="' + Number(editor.dataset.open) + '"]');
    if (was) edit(was, true);
  }

  // Dragging across empty space draws a new block, between the entries either
  // side and no later than now, then asks which task it is for.
  var ghost = document.getElementById("calnew");
  function gap(sec) {
    var from = 0, to = now() === null ? DAY - 60 : Math.min(now(), DAY - 60);
    for (var i = 0; i < blocks.length; i++) {
      var b = blocks[i];
      if (b.from <= sec && sec < b.to) return null;
      if (b.to <= sec) from = Math.max(from, b.to);
      else to = Math.min(to, b.from);
    }
    from = Math.ceil(from / 60) * 60;
    to = Math.floor(to / 60) * 60;
    return sec <= to && to > from ? { from: from, to: to } : null;
  }
  function stopMaking() { making = null; ghost.hidden = true; }
  track.addEventListener("pointerdown", function (e) {
    made = false;
    // Touching empty space scrolls the page; a tap still offers the "+".
    if (e.button !== 0 || saving || e.pointerType === "touch" || e.target.closest(".calblock")) return;
    var at = secAt(e), room = gap(at);
    if (!room) return;
    making = { id: e.pointerId, y: e.clientY, at: at, room: room, on: false };
    track.setPointerCapture(e.pointerId);
  });
  track.addEventListener("pointermove", function (e) {
    if (!making || e.pointerId !== making.id) return;
    if (!making.on) {
      if (Math.abs(e.clientY - making.y) < 4) return;
      making.on = made = true;
      slot.hidden = true;
      ghost.hidden = false;
    }
    scrollNear(e);
    function within(sec) { return Math.max(making.room.from, Math.min(making.room.to, snap(sec, null))); }
    var a = within(making.at), b = within(secAt(e));
    making.from = Math.ceil(Math.min(a, b) / 60) * 60;
    making.to = Math.floor(Math.max(a, b) / 60) * 60;
    ghost.style.top = px(making.from) + 1 + "px";
    ghost.style.height = Math.max(px(making.to - making.from) - 2, 2) + "px";
    ghost.firstElementChild.textContent = clock(making.from) + "–" + clock(making.to) + " · " + lengthText(making.to - making.from);
  });
  track.addEventListener("pointerup", function (e) {
    if (!making || e.pointerId !== making.id) return;
    var m = making;
    making = null;
    if (m.on && m.to - m.from >= SHORTEST) open(m); // the block stays drawn behind the form
    else ghost.hidden = true;
  });
  track.addEventListener("pointercancel", stopMaking);
  document.addEventListener("keydown", function (e) { if (e.key === "Escape" && making) stopMaking(); });
  dialog.addEventListener("close", function () { ghost.hidden = true; });

  function open(s) {
    if (s) {
      ClockworkTime.set(form.elements.add_from, clock(s.from));
      ClockworkTime.set(form.elements.add_to, clock(s.to));
      ClockworkLength.sync(form);
    }
    dialog.showModal();
    form.elements.add_task.focus();
  }
  document.getElementById("caladd").addEventListener("click", function () { open(null); });
  document.getElementById("calcancel").addEventListener("click", function () { dialog.close(); });
  if (dialog.hasAttribute("data-open")) open(null);
})();

// Updating page: wait for the new version to answer, then go back to Today.
(function () {
  var el = document.getElementById("updating");
  if (!el) return;
  var from = el.dataset.from, tries = 0;
  function poll() {
    tries++;
    fetch("/version", { cache: "no-store" }).then(function (r) { return r.text(); }).then(function (v) {
      if (v && v !== from) { location.href = "/"; } else if (tries < 60) { setTimeout(poll, 1000); }
    }).catch(function () { if (tries < 60) setTimeout(poll, 1000); });
  }
  setTimeout(poll, 1500);
})();


// Light / dark theme: Auto follows Windows, or pick Light or Dark. The
// choice is remembered in this browser; theme.js applies it before paint.
(function () {
  var b = document.getElementById("theme");
  if (!b) return;
  var modes = ["auto", "light", "dark"];
  var names = { auto: "Auto", light: "Light", dark: "Dark" };
  var titles = { auto: "Theme: follows Windows. Click for Light.", light: "Theme: Light. Click for Dark.", dark: "Theme: Dark. Click to follow Windows." };
  var mode = "auto";
  try { mode = localStorage.getItem("clockwork.theme") || "auto"; } catch (e) {}
  if (modes.indexOf(mode) < 0) mode = "auto";
  function show() {
    if (mode === "auto") document.documentElement.removeAttribute("data-theme");
    else document.documentElement.setAttribute("data-theme", mode);
    b.dataset.mode = mode;
    b.querySelector(".tname").textContent = names[mode];
    b.title = titles[mode];
  }
  b.hidden = false;
  show();
  b.addEventListener("click", function () {
    mode = modes[(modes.indexOf(mode) + 1) % modes.length];
    try { if (mode === "auto") localStorage.removeItem("clockwork.theme"); else localStorage.setItem("clockwork.theme", mode); } catch (e) {}
    show();
  });
})();

// "?" help marks: hover or focus shows the tip; a click pins it open (for
// touch screens) and Escape or a click elsewhere closes it. The tip is centred
// under its mark, moved sideways to stay inside the window, and goes above the
// mark when there isn't room below.
(function () {
  var edge = 12, gap = 6;
  function place(h) {
    var tip = h && h.querySelector(".tip");
    if (!tip || !tip.offsetWidth) return; // not showing
    var r = h.getBoundingClientRect();
    var bar = document.querySelector(".topbar");
    var ceiling = bar ? Math.max(0, bar.getBoundingClientRect().bottom) : 0;
    var room = document.documentElement.clientWidth - edge - tip.offsetWidth;
    var left = Math.max(edge, Math.min(r.left + (r.width - tip.offsetWidth) / 2, room));
    tip.style.left = (left - r.left) + "px";
    var below = window.innerHeight - r.bottom, above = r.top - ceiling;
    tip.classList.toggle("above", below < tip.offsetHeight + gap + edge && above > below);
  }
  function placeFor(e) { place(e.target.closest && e.target.closest(".help")); }
  function placeAll() { document.querySelectorAll(".help").forEach(place); }
  document.addEventListener("mouseover", function (e) {
    // Not from inside the tip, so it can't jump away from the mouse.
    if (!(e.target.closest && e.target.closest(".tip"))) placeFor(e);
  });
  document.addEventListener("focusin", placeFor);
  window.addEventListener("resize", placeAll);
  document.addEventListener("click", function (e) {
    var h = e.target.closest && e.target.closest(".help");
    document.querySelectorAll(".help.open").forEach(function (o) { if (o !== h) o.classList.remove("open"); });
    if (h && !e.target.closest(".tip")) h.classList.toggle("open");
    if (h) place(h);
  });
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape") document.querySelectorAll(".help.open").forEach(function (o) { o.classList.remove("open"); });
    var h = document.activeElement;
    if ((e.key === "Enter" || e.key === " ") && h && h.classList && h.classList.contains("help")) {
      e.preventDefault();
      h.classList.toggle("open");
      place(h);
    }
  });
})();

// Tasks: the progress bars on the EP headings. The page shows the last known
// ones; this brings them up to date from Jira without holding the page up.
(function () {
  var slots = document.querySelectorAll("#groups [data-epbar]");
  if (!slots.length) return;
  var q = new URLSearchParams();
  // By Jira space, one EP can have a heading in each.
  new Set(Array.prototype.map.call(slots, function (s) { return s.dataset.epbar; })).forEach(function (ep) { q.append("ep", ep); });
  fetch("/tasks/progress?" + q, { cache: "no-store" }).then(function (r) {
    if (!r.ok) throw new Error(r.status);
    return r.text();
  }).then(function (html) {
    var fresh = new DOMParser().parseFromString(html, "text/html");
    slots.forEach(function (s) {
      var bar = fresh.querySelector('[data-epbar="' + s.dataset.epbar + '"]');
      if (bar) s.innerHTML = bar.innerHTML;
    });
  }).catch(function () {}); // keep the last known bars
})();

// EP hover card on Tasks: hovering (or focusing) an EP's "Jira" link shows
// the EP's description and its delivery epics' progress, read from Jira.
(function () {
  var links = document.querySelectorAll("a.jlink[data-ep]");
  if (!links.length) return;
  var card = document.createElement("div");
  card.className = "epcard";
  card.hidden = true;
  card.setAttribute("role", "tooltip");
  document.body.appendChild(card);
  var cache = {}, showT = null, hideT = null, current = null;

  function place(a) {
    var r = a.getBoundingClientRect();
    var w = Math.min(380, window.innerWidth - 24);
    var left = Math.min(Math.max(12, r.right - w), window.innerWidth - w - 12);
    card.style.width = w + "px";
    card.style.left = (left + window.scrollX) + "px";
    card.style.top = (r.bottom + window.scrollY + 6) + "px";
  }
  function open(a) {
    var ep = a.dataset.ep;
    current = a;
    place(a);
    card.hidden = false;
    if (cache[ep]) { card.innerHTML = cache[ep]; place(a); return; }
    card.innerHTML = '<div class="epcard-body"><span class="hint">Loading EP-' + Number(ep) + ' from Jira…</span></div>';
    fetch("/ep/" + encodeURIComponent(ep), { cache: "no-store" }).then(function (r) {
      if (!r.ok) throw new Error(r.status);
      return r.text();
    }).then(function (html) {
      cache[ep] = html;
      if (current === a && !card.hidden) { card.innerHTML = html; place(a); }
    }).catch(function () {
      if (current === a) card.innerHTML = '<div class="epcard-body"><span class="bad">Couldn\u2019t load this EP from Jira.</span></div>';
    });
  }
  function close() { card.hidden = true; current = null; }
  function later(fn, ms) { return setTimeout(fn, ms); }
  links.forEach(function (a) {
    a.addEventListener("mouseenter", function () { clearTimeout(hideT); clearTimeout(showT); showT = later(function () { open(a); }, 300); });
    a.addEventListener("mouseleave", function () { clearTimeout(showT); hideT = later(close, 250); });
    a.addEventListener("focus", function () { open(a); });
    a.addEventListener("blur", function () { hideT = later(close, 250); });
  });
  card.addEventListener("mouseenter", function () { clearTimeout(hideT); });
  card.addEventListener("mouseleave", function () { hideT = later(close, 250); });
  document.addEventListener("keydown", function (e) { if (e.key === "Escape") close(); });
})();

// Tasks › Gone quiet: tick tasks (one by one, a whole epic, or all), see how
// many are ticked, and confirm the bulk changes that are hard to undo.
(function () {
  var form = document.getElementById("quietform");
  if (!form) return;
  var ticks = Array.prototype.slice.call(form.querySelectorAll("input.tick"));
  var all = document.getElementById("tickall");
  var count = document.getElementById("bulkcount");
  var buttons = form.querySelectorAll(".bulkbar button");
  function n() { return ticks.filter(function (t) { return t.checked; }).length; }
  function tasks(k) { return k + (k === 1 ? " task" : " tasks"); }
  function sync() {
    var k = n();
    count.textContent = k ? tasks(k) + " ticked" : "Tick the tasks to tidy up";
    buttons.forEach(function (b) { b.disabled = k === 0; });
    all.checked = k === ticks.length;
    all.indeterminate = k > 0 && k < ticks.length;
    form.querySelectorAll("input.tickgroup").forEach(function (g) {
      var mine = ticks.filter(function (t) { return t.closest("ul").id === g.getAttribute("data-group"); });
      var on = mine.filter(function (t) { return t.checked; }).length;
      g.checked = on === mine.length;
      g.indeterminate = on > 0 && on < mine.length;
    });
  }
  ticks.forEach(function (t) { t.addEventListener("change", sync); });
  all.addEventListener("change", function () {
    ticks.forEach(function (t) { t.checked = all.checked; });
    sync();
  });
  form.querySelectorAll("input.tickgroup").forEach(function (g) {
    g.addEventListener("change", function () {
      ticks.forEach(function (t) { if (t.closest("ul").id === g.getAttribute("data-group")) t.checked = g.checked; });
      sync();
    });
  });
  form.addEventListener("submit", function (e) {
    var b = e.submitter;
    var ask = b && b.getAttribute("data-confirm");
    if (ask && !confirm(ask.replace("{n}", tasks(n())))) e.preventDefault();
  });
  sync();
})();

// My week: drag a task by its grip, or use the arrow keys on it, to change
// the order. The new order is saved in the background.
(function () {
  var list = document.getElementById("weeklist");
  if (!list) return;
  var problem = document.getElementById("weekproblem");
  var dragged = null, before = "", saving = Promise.resolve();

  function rows() { return Array.prototype.slice.call(list.querySelectorAll("li[data-key]")); }
  function order() { return rows().map(function (li) { return li.getAttribute("data-key"); }).join(" "); }
  function number() { rows().forEach(function (li, i) { li.querySelector(".num").textContent = i + 1; }); }
  function save() {
    number();
    var body = new URLSearchParams({ do: "order", week: list.getAttribute("data-week") });
    rows().forEach(function (li) { body.append("key", li.getAttribute("data-key")); });
    // One at a time, so the last order is the one that stays.
    saving = saving.then(function () { return fetch("/tasks/week", { method: "POST", body: body }); }).then(function (r) {
      if (!r.ok) throw new Error("status " + r.status);
      problem.hidden = true;
    }).catch(function () {
      problem.textContent = "The new order couldn't be saved in Jira. Move a task again to retry.";
      problem.hidden = false;
    });
  }

  // Only the grip starts a drag, so text in a row can still be selected.
  list.addEventListener("mousedown", function (e) {
    var grip = e.target.closest(".grip");
    if (grip) grip.closest("li").draggable = true;
  });
  document.addEventListener("mouseup", function () { rows().forEach(function (li) { li.draggable = false; }); });
  list.addEventListener("dragstart", function (e) {
    dragged = e.target.closest("li[data-key]");
    if (!dragged) return;
    before = order();
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("text/plain", dragged.getAttribute("data-key"));
    dragged.classList.add("dragging");
  });
  list.addEventListener("dragover", function (e) {
    if (!dragged) return;
    e.preventDefault();
    var over = e.target.closest("li[data-key]");
    if (!over || over === dragged) return;
    var box = over.getBoundingClientRect();
    list.insertBefore(dragged, e.clientY < box.top + box.height / 2 ? over : over.nextSibling);
  });
  list.addEventListener("drop", function (e) { if (dragged) e.preventDefault(); });
  list.addEventListener("dragend", function () {
    if (!dragged) return;
    dragged.classList.remove("dragging");
    dragged.draggable = false;
    dragged = null;
    if (order() !== before) save(); else number();
  });
  list.addEventListener("keydown", function (e) {
    var grip = e.target.closest(".grip");
    if (!grip || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
    e.preventDefault();
    var all = rows(), li = grip.closest("li"), i = all.indexOf(li);
    var other = all[e.key === "ArrowUp" ? i - 1 : i + 1];
    if (!other) return;
    list.insertBefore(li, e.key === "ArrowUp" ? other : other.nextSibling);
    grip.focus();
    save();
  });
})();

// My week: search the EPs and everyone's open tasks for one to add, or make a new one.
(function () {
  var input = document.getElementById("weekq");
  if (!input) return;
  var found = document.getElementById("weekfound"), suggest = document.getElementById("weeksuggest");
  var fresh = document.getElementById("weeknew"), timer = 0, asked = 0;

  function text(tag, cls, s) {
    var n = document.createElement(tag);
    n.className = cls;
    n.textContent = s;
    return n;
  }
  function epRow(e) {
    var key = "EP-" + e.n;
    return row({ key: key, summary: e.title, about: "The whole EP" });
  }
  function row(t) {
    var r = text("div", "wadd", ""), body = text("span", "wbody", ""), b = text("button", "add", "Add");
    var name = text("span", "wname", t.summary);
    name.title = t.summary;
    body.appendChild(name);
    body.appendChild(text("span", "wsub2", t.about || [t.key, t.who, t.standing ? "Team" : t.status].filter(Boolean).join(" · ")));
    b.setAttribute("form", "weekaddone");
    b.name = "key";
    b.value = t.key;
    b.setAttribute("aria-label", "Add " + t.key);
    r.appendChild(body);
    r.appendChild(b);
    return r;
  }
  function say(s) { found.textContent = ""; found.appendChild(text("p", "fnote", s)); }

  function look() {
    var q = input.value.trim(), mine = ++asked;
    clearTimeout(timer);
    found.hidden = !q;
    suggest.hidden = !!q;
    if (fresh) {
      fresh.hidden = !q;
      fresh.elements.summary.value = q;
    }
    if (!q) return;
    say("Searching…");
    timer = setTimeout(function () {
      fetch("/tasks/week/find?" + new URLSearchParams({ q: q, week: input.getAttribute("data-week") })).then(function (r) {
        if (!r.ok) throw new Error("status " + r.status);
        return r.json();
      }).catch(function () {
        return { error: "Couldn't search. Is Clockwork still running?" };
      }).then(function (d) {
        if (mine !== asked) return; // more was typed since
        if (d.error) return say(d.error);
        var eps = d.eps || [], tasks = d.tasks || [];
        if (!eps.length && !tasks.length) return say("No open tasks or EPs match.");
        found.textContent = "";
        eps.forEach(function (e) { found.appendChild(epRow(e)); });
        tasks.forEach(function (t) { found.appendChild(row(t)); });
      });
    }, 200);
  }
  input.addEventListener("input", look);
  look();
})();

// Notice when the user walks away from the PC, with the browser's Idle
// Detection API (Edge and Chrome), and tell Clockwork. The browser only says
// whether the PC is in use and whether the screen is locked. It asks the user
// first, and only after a click.
(function () {
  var AWAY_AFTER = 10 * 60 * 1000; // matches awayAfter in activity.go
  var KEY = "clockwork.awaycheck"; // "off" once turned off or declined
  var $ = function (id) { return document.getElementById(id); };
  var offer = $("awayoffer"), card = $("awaycheck"), on = $("awayon"), off = $("awayoff"), later = $("awaylater"), text = $("awaystate");
  if ($("quick")) return; // the Clockwork window does this
  var supported = "IdleDetector" in window && !!navigator.permissions;
  var watching = null, reported = "";

  function isOff() { try { return localStorage.getItem(KEY) === "off"; } catch (e) { return false; } }
  function setOff(v) { try { if (v) localStorage.setItem(KEY, "off"); else localStorage.removeItem(KEY); } catch (e) {} }

  // Whether Today is in front of the user, with nothing half typed, so it
  // can show the question itself.
  function looking() {
    return location.pathname === "/" && document.hasFocus() &&
      !document.querySelector("dialog[open], #startform:not([hidden])") && !($("workq") || {}).value;
  }
  function report(state) {
    if (state === reported) return;
    reported = state;
    fetch("/activity", { method: "POST", keepalive: true, body: new URLSearchParams({ state: state, looking: looking() ? "1" : "0" }) })
      .then(function (r) { return r.text(); })
      .then(function (t) { if (t === "ask") location.reload(); })
      .catch(function () { reported = ""; });
  }
  function watch() {
    if (watching) return Promise.resolve();
    var stop = new AbortController(), d = new IdleDetector();
    watching = stop;
    function tell() {
      if (stop.signal.aborted || !d.userState) return;
      if (d.screenState === "locked") report("locked");
      else report(d.userState === "idle" ? "idle" : "active");
    }
    d.addEventListener("change", tell);
    return d.start({ threshold: AWAY_AFTER, signal: stop.signal }).then(tell).catch(function (e) { watching = null; throw e; });
  }
  function show(state) {
    if (offer) offer.hidden = state !== "prompt" || isOff();
    if (!card) return;
    card.hidden = false;
    var running = state === "granted" && !isOff();
    on.hidden = running || state === "unsupported" || state === "denied";
    off.hidden = !running;
    text.textContent = running ? "On." :
      state === "unsupported" ? "This browser can't tell when you're away. Clockwork still notices the PC going to sleep." :
      state === "denied" ? "Your browser is blocking this. To use it, allow \"Your device use\" for " + location.host + " in the browser's site permissions, then reopen Clockwork." :
      "Off. Clockwork only notices the PC going to sleep.";
  }
  function refresh() {
    if (!supported) { show("unsupported"); return; }
    navigator.permissions.query({ name: "idle-detection" }).then(function (p) {
      if (p.state !== "granted" || isOff()) { show(p.state); return; }
      return watch().then(function () { show("granted"); });
    }).catch(function () { show("unsupported"); });
  }

  if (on) on.addEventListener("click", function () {
    IdleDetector.requestPermission().then(function (state) {
      if (state === "granted") setOff(false);
      refresh();
    }, refresh);
  });
  if (off) off.addEventListener("click", function () {
    setOff(true);
    if (watching) { watching.abort(); watching = null; reported = ""; }
    refresh();
  });
  if (later) later.addEventListener("click", function () { setOff(true); refresh(); });
  refresh();
})();

// "Start a new entry for idle time" was picked: ask for the task, and start
// it from when the user left.
(function () {
  var from = document.getElementById("startafter");
  if (!from) return;
  history.replaceState(null, "", "/");
  document.dispatchEvent(new CustomEvent("clockwork:after", { detail: { id: from.dataset.id, end: from.dataset.end } }));
})();

// Keep Clockwork's own window big enough to use. The browser lets it be
// dragged down to a sliver, so once the dragging pauses, a window that is too
// small goes back to the smallest size where every tab still fits. Quick
// entry has a size of its own, and a normal browser tab is left alone.
(function () {
  var WIDTH = 600, HEIGHT = 480, SETTLED = 200, TRIES = 5;
  if (document.getElementById("quick") || matchMedia("(display-mode: browser)").matches) return;
  var timer, tries;
  function check() {
    if (document.hidden) return; // minimised, which has a tiny size of its own
    var w = Math.max(outerWidth, Math.min(WIDTH, screen.availWidth));
    var h = Math.max(outerHeight, Math.min(HEIGHT, screen.availHeight));
    if (w === outerWidth && h === outerHeight) return;
    // Growing goes right and down: move back what would leave the screen.
    var right = screen.availLeft + screen.availWidth, bottom = screen.availTop + screen.availHeight;
    var x = screenX + outerWidth <= right ? Math.min(screenX, right - w) : screenX;
    var y = screenY + outerHeight <= bottom ? Math.min(screenY, bottom - h) : screenY;
    if (x !== screenX || y !== screenY) moveTo(x, y);
    resizeTo(w, h);
    // While the edge is still held, Windows may put the old size back.
    if (--tries > 0) timer = setTimeout(check, SETTLED);
  }
  function soon() {
    clearTimeout(timer);
    tries = TRIES;
    timer = setTimeout(check, SETTLED);
  }
  window.addEventListener("resize", soon);
  document.addEventListener("visibilitychange", soon);
  soon();
})();

// Reports: a filter applies as soon as it's changed, and removing the Toggl
// time asks first.
document.querySelectorAll("form[data-autosubmit]").forEach(function (f) {
  f.addEventListener("change", function () { if (f.reportValidity()) f.submit(); });
});
document.querySelectorAll("form[data-confirm]").forEach(function (f) {
  f.addEventListener("submit", function (e) { if (!window.confirm(f.dataset.confirm)) e.preventDefault(); });
});

// The task popup: click a task's title to see its details and comments. Edit
// swaps the details for a form to change them. The server sends both, with
// what Jira has now.
(function () {
  var dialog = null, opener = null, asked = 0, before = "", stale = false;

  function form() { return dialog.querySelector("form[data-key]"); }
  function values() {
    var f = form();
    return f ? new URLSearchParams(new FormData(f)).toString() : "";
  }
  function message(text) {
    dialog.textContent = "";
    var p = document.createElement("p"), b = document.createElement("button");
    p.className = "hint";
    p.textContent = text;
    b.type = "button";
    b.className = "link";
    b.textContent = "Close";
    b.setAttribute("data-close", "");
    dialog.appendChild(p);
    dialog.appendChild(b);
    before = "";
  }
  function saving() { var f = form(); return !!f && f.hasAttribute("data-saving"); }
  function editing() { var f = form(); return !!f && !f.hidden; }
  function edit(on, name) {
    var f = form();
    f.hidden = !on;
    dialog.querySelector("[data-details]").hidden = on;
    dialog.scrollTop = 0;
    if (on) (f.elements[name] || f.querySelector("select, textarea")).focus();
    else dialog.querySelector("[data-edit]").focus();
  }
  // leave goes back from the form to the details, or closes the popup.
  function leave(all) {
    if (saving() || ((values() !== before || newSubtask()) && !confirm("Leave without saving your changes?"))) return;
    // After saving only some of it, the details here are out of date.
    if (all || !editing() || form().querySelector("[name]:disabled")) { dialog.close(); return; }
    form().reset();
    form().querySelector("[data-problem]").textContent = "";
    edit(false);
  }
  // The checklist of subtasks. A change is saved straight away, and the server
  // answers with the checklist as it is in Jira now.
  function newSubtask() {
    var box = dialog.querySelector("[data-addsub] input");
    return box ? box.value.trim() : "";
  }
  function changeSubtasks(path, fields) {
    var list = dialog.querySelector("[data-subtasks]"), mine = asked, adding = "summary" in fields;
    if (list.hasAttribute("data-busy")) return;
    list.setAttribute("data-busy", "");
    fetch("/task/" + encodeURIComponent(list.dataset.subtasks) + "/subtasks" + path, { method: "POST", body: new URLSearchParams(fields) }).then(function (r) {
      if (!r.ok) throw new Error("status " + r.status);
      return r.text();
    }).then(function (html) {
      if (mine !== asked) return; // closed since
      var typed = newSubtask(), key = list.dataset.subtasks;
      list.insertAdjacentHTML("afterend", html);
      var fresh = list.nextElementSibling;
      list.remove();
      var done = fresh.dataset.done, total = fresh.dataset.total;
      document.querySelectorAll('[data-subcount][data-task="' + CSS.escape(key) + '"]').forEach(function (c) {
        c.hidden = total === "0";
        c.title = done + " of " + total + " subtasks done";
        c.querySelector(".n").textContent = done + "/" + total;
      });
      var box = fresh.querySelector("[data-addsub] input");
      // Keep what was typed, unless it's the subtask that was just added.
      if (box && (!adding || typed !== fields.summary || fresh.querySelector("[data-subproblem]").textContent)) box.value = typed;
      if (adding && box) box.focus();
      var tick = !adding && fresh.querySelector('[data-subtask="' + CSS.escape(path.slice(1)) + '"]');
      if (tick) tick.focus();
    }).catch(function () {
      if (mine !== asked) return;
      list.removeAttribute("data-busy");
      list.querySelector("[data-subproblem]").textContent = "That may not have been saved. Close this and open the task again to check.";
    });
  }
  function toast(text) {
    var old = document.querySelector(".toast");
    if (old) old.remove();
    var t = document.createElement("div");
    t.className = "toast";
    t.setAttribute("role", "status");
    t.textContent = text;
    document.body.appendChild(t);
    setTimeout(function () { t.remove(); }, 5000);
  }

  function make() {
    dialog = document.createElement("dialog");
    dialog.className = "caldialog taskdialog";
    dialog.id = "taskdialog";
    dialog.setAttribute("aria-label", "Task details");
    document.body.appendChild(dialog);
    dialog.addEventListener("cancel", function (e) { e.preventDefault(); leave(false); });
    dialog.addEventListener("close", function () {
      asked++;
      dialog.textContent = "";
      if (stale) { location.reload(); return; } // the lists have changed
      if (opener) opener.focus();
    });
    dialog.addEventListener("click", function (e) {
      var b = e.target.closest("[data-edit]"), tick = e.target.closest("[data-subtask]");
      if (tick) changeSubtasks("/" + tick.dataset.subtask, { done: tick.getAttribute("aria-checked") !== "true" });
      else if (saving()) return;
      else if (b) edit(true, b.dataset.edit);
      else if (e.target.closest("[data-finish]")) finish(e.target.closest("[data-finish]"));
      else if (e.target.closest("[data-close]")) leave(true);
      else if (e.target.closest("[data-cancel]")) leave(false);
    });
    // What is typed here is saved from here, so the page doesn't count it as
    // edits of its own.
    dialog.addEventListener("input", function (e) { e.stopPropagation(); });
    dialog.addEventListener("keydown", function (e) {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && editing()) { e.preventDefault(); form().requestSubmit(); }
    });
    dialog.addEventListener("submit", function (e) {
      e.preventDefault();
      e.stopPropagation();
      if (e.target.matches("[data-addsub]")) { if (newSubtask()) changeSubtasks("", { summary: newSubtask() }); }
      else if (!saving()) save(form());
    });
  }

  // finish moves the task to Done from its details, without the form.
  function finish(button) {
    if (newSubtask() && !confirm("Leave without adding the subtask you typed?")) return;
    var f = form(), problem = dialog.querySelector("[data-finishproblem]");
    f.setAttribute("data-saving", "");
    button.disabled = true;
    button.textContent = "Saving…";
    problem.textContent = "";
    send(f.dataset.key, new URLSearchParams({ status: "Done", was_status: button.dataset.finish })).then(function (d) {
      f.removeAttribute("data-saving");
      stale = stale || !!d.reload;
      if (!d.error) { dialog.close(); return; }
      button.disabled = false;
      button.textContent = "Mark as done";
      problem.textContent = d.error;
    });
  }

  // send saves changes to a task, and answers with what came of it.
  function send(key, body) {
    return fetch("/task/" + encodeURIComponent(key), { method: "POST", body: body }).then(function (r) {
      if (!r.ok) throw new Error("status " + r.status);
      return r.json();
    }).catch(function () {
      return { error: "Couldn't save. Is Clockwork still running?" };
    });
  }

  function save(f) {
    var button = f.querySelector("button.start"), problem = f.querySelector("[data-problem]");
    var body = new URLSearchParams(new FormData(f));
    f.setAttribute("data-saving", "");
    button.disabled = true;
    button.textContent = "Saving…";
    problem.textContent = "";
    send(f.dataset.key, body).then(function (d) {
      f.removeAttribute("data-saving");
      stale = stale || !!d.reload;
      if (!d.error) {
        dialog.close();
        if (!stale) toast(d.text);
        return;
      }
      button.disabled = false;
      button.textContent = "Save";
      problem.textContent = d.error;
      // What is saved already isn't sent again.
      (d.saved || []).forEach(function (n) { if (f.elements[n]) f.elements[n].disabled = true; });
    });
  }

  function open(key) {
    if (!dialog) make();
    var mine = ++asked;
    message("Reading " + key + " from Jira…");
    dialog.showModal();
    fetch("/task/" + encodeURIComponent(key), { cache: "no-store" }).then(function (r) {
      if (!r.ok) throw new Error("status " + r.status);
      return r.text();
    }).then(function (html) {
      if (mine !== asked) return; // closed since
      dialog.innerHTML = html;
      dialog.scrollTop = 0;
      before = values();
      var first = dialog.querySelector("[data-edit], [data-close]");
      if (first) first.focus();
    }).catch(function () {
      if (mine === asked) message("Couldn't open " + key + ". Is Clockwork still running?");
    });
  }

  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-task]");
    if (!b) return;
    opener = b;
    open(b.dataset.task);
  });
})();

// Reminders: Clockwork decides when, and each page keeps a stream open to
// hear about them. The browser shows them if it's allowed to; otherwise
// Clockwork's tray icon does. sw.js handles clicks on them.
(function () {
  var KEY = "clockwork.browserreminders"; // "off" to leave them to the tray icon
  var TAKES = 5000; // matches noticeTakes in notify.go
  var $ = function (id) { return document.getElementById(id); };
  if ($("quick") || !window.EventSource || document.title === "Closed · Clockwork") return;
  var supported = "Notification" in window && "serviceWorker" in navigator;
  var stream = null, worker = null;
  var how = $("remindhow"), on = $("remindon"), off = $("remindoff");
  var browser = /\bEdg\//.test(navigator.userAgent) ? "Edge" : "Your browser";

  function isOff() { try { return localStorage.getItem(KEY) === "off"; } catch (e) { return false; } }
  function setOff(v) { try { if (v) localStorage.setItem(KEY, "off"); else localStorage.removeItem(KEY); } catch (e) {} }
  function shows() { return supported && Notification.permission === "granted" && !isOff(); }

  function show(n) {
    if (Date.now() - n.at > TAKES - 500 || !shows()) return; // the tray icon has it
    worker.then(function () { return navigator.serviceWorker.ready; }).then(function (reg) {
      return reg.showNotification(n.title, { body: n.body, icon: "/static/icon-192.png", tag: n.kind, renotify: true, data: { kind: n.kind } });
    }).then(function () {
      return fetch("/reminders/shown", { method: "POST", keepalive: true, body: new URLSearchParams({ id: n.id }) });
    }).catch(function () {});
  }
  function listen() {
    if (stream) stream.close();
    if (shows() && !worker) worker = navigator.serviceWorker.register("/sw.js");
    stream = new EventSource("/reminders/stream?shows=" + (shows() ? "1" : "0") + "&at=" + encodeURIComponent(location.pathname));
    stream.onmessage = function (e) {
      var n = JSON.parse(e.data);
      if (!n.go) show(n);
      else if (location.pathname !== n.go && !(window.ClockworkBusy && window.ClockworkBusy())) location.href = n.go;
    };
  }
  function tell() {
    if (!how) return;
    var blocked = supported && Notification.permission === "denied";
    on.hidden = !supported || blocked || shows();
    off.hidden = !shows();
    on.textContent = "Let " + (browser === "Edge" ? "Edge" : "the browser") + " show them";
    how.textContent = shows() ? browser + " shows reminders while a Clockwork window is open, minimised or not. With no window open, Clockwork's tray icon does." :
      "Clockwork's tray icon shows reminders." + (blocked ? " " + browser + " is blocking them: to use it instead, allow notifications for " + location.host + " in the browser's site permissions." : "");
  }
  if (on) on.addEventListener("click", function () {
    Notification.requestPermission().then(function (p) {
      if (p === "granted") setOff(false);
      listen();
      tell();
    });
  });
  if (off) off.addEventListener("click", function () { setOff(true); listen(); tell(); });

  window.addEventListener("pagehide", function () { if (stream) stream.close(); });
  window.addEventListener("pageshow", function (e) { if (e.persisted) listen(); });
  listen();
  tell();
})();
