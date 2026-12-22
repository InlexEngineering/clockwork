// Collapsible groups on Today and Stale: click a group's title to fold it.
// Folded groups are remembered per page in this browser. Other code uses
// ClockworkFold to fold groups it creates or to fold many at once.
var ClockworkFold = (function () {
  var KEY = "clockwork.folded." + location.pathname;
  var folded = {};
  try { (JSON.parse(localStorage.getItem(KEY)) || []).forEach(function (id) { folded[id] = true; }); } catch (e) {}
  function save() { try { localStorage.setItem(KEY, JSON.stringify(Object.keys(folded))); } catch (e) {} }
  function show(g, on) {
    g.classList.toggle("folded", on);
    var b = g.querySelector(":scope > header button.fold");
    if (b) b.setAttribute("aria-expanded", on ? "false" : "true");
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

  // Reload when the tab comes back into view after a while, so the page
  // picks up a "you were away" question or a timer stopped elsewhere.
  var loaded = Date.now();
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "visible" && Date.now() - loaded > 30000 &&
        !document.querySelector("dialog[open]") && !(document.getElementById("workq") || {}).value) {
      location.reload();
    }
  });

  // Stop double submits while a request is in flight.
  document.addEventListener("submit", function (e) {
    var b = e.target.querySelector("button");
    if (b) { setTimeout(function () { b.disabled = true; b.textContent = "…"; }, 0); }
  });
})();

// Starting or stopping the timer reloads the page, so ask first if that
// would lose edits in Review.
(function () {
  var forms = document.querySelectorAll("#stoptimer, #workform, #resumeform");
  var edits = document.getElementById("reviewform"), changed = !!document.querySelector('form[action="/review/apply"]');
  if (edits) edits.addEventListener("input", function () { changed = true; });
  forms.forEach(function (form) {
    form.addEventListener("submit", function (e) {
      if (changed && !confirm((form.id === "stoptimer" ? "Stop" : "Start") + " the timer? Your changes on this page haven't been applied and will be lost.")) {
        e.preventDefault();
        e.stopPropagation();
      }
    });
  });
})();

// "What are you working on?": search your tasks, or pick an EP and search
// everyone's in it, and start a timer on the one you choose. The server
// sends the suggestions already in order; this only matches what is typed.
(function () {
  var bar = document.getElementById("work");
  if (!bar) return;
  bar.hidden = false;
  var input = document.getElementById("workq"), list = document.getElementById("worklist");
  var chip = document.getElementById("workep"), form = document.getElementById("workform");
  var all = null;  // your tasks and the EPs: {tasks, eps}
  var after = null; // the entry the timer carries on from: {id, end}
  var ep = null;   // the EP picked, and once loaded its {tasks, epics}
  var rows = [], active = -1, open = false;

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
    chip.textContent = "EP-" + e.n + " ✕";
    chip.title = e.title + ". Click to search everything again.";
    chip.hidden = false;
    input.value = keep;
    input.placeholder = "Search tasks in EP-" + e.n + ", or type a new one";
    show();
    var mine = ep;
    load("/work/ep/" + e.n, function (d) { mine.data = d; });
  }
  function unpick() {
    ep = null;
    chip.hidden = true;
    input.placeholder = "What are you working on?";
    input.focus();
    show();
  }
  // Typing "EP-17 uat" picks EP-17 and searches it for "uat".
  function splitEP() {
    var m = !ep && all && /^\s*ep[-\s]?(\d+)\s+(.*)$/i.exec(input.value);
    if (!m) return;
    all.eps.forEach(function (e) { if (e.n === Number(m[1])) pick(e, m[2]); });
  }

  function words() { return input.value.toLowerCase().split(/\s+/).filter(Boolean); }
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
    if (!rows[i]) { input.removeAttribute("aria-activedescendant"); return; }
    rows[i].el.classList.add("on");
    rows[i].el.setAttribute("aria-selected", "true");
    input.setAttribute("aria-activedescendant", rows[i].el.id);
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
    input.disabled = true;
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
  function epRows(eps, keep) {
    eps.forEach(function (e) {
      var title = e.title.replace(/^\s*EP[-\s]?\d+\s*[-:–]?\s*/i, "") || e.title;
      row([el("span", "wkey", "EP-" + e.n), el("span", "wtitle", title),
        e.roadmap && el("span", "roadmap r-" + e.roadmap.toLowerCase().replace(/ /g, "-"), e.roadmap)],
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
  function drawAll(d, ws) {
    if (!ws.length) {
      var likely = function (t) { return t.section === "My week" || t.section === "Recent"; };
      taskRows(d.tasks.filter(likely));
      if (d.eps.length) { head("Pick an EP"); epRows(d.eps.slice(0, 6), ""); }
      taskRows(d.tasks.filter(function (t) { return !likely(t); }));
      return 0;
    }
    var tasks = exactFirst(d.tasks.filter(function (t) { return matches(t.key + " " + t.summary + " " + t.epic, ws); }));
    var eps = d.eps.filter(function (e) { return matches("EP-" + e.n + " EP" + e.n + " " + e.title, ws); });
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
    var d = ep ? ep.data : all, first = 0;
    if (!d) note("Loading…");
    else if (d.error) note(d.error);
    else first = ep ? drawEP(d, words()) : drawAll(d, words());
    list.scrollTop = 0;
    mark(rows.length ? first : -1);
  }
  function show() {
    open = true;
    list.hidden = false;
    input.setAttribute("aria-expanded", "true");
    draw();
  }
  function hide() {
    open = false;
    list.hidden = true;
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
  }

  input.addEventListener("focus", function () { loadAll(); show(); });
  input.addEventListener("click", function () { if (!open) show(); });
  input.addEventListener("input", function () { splitEP(); show(); });
  input.addEventListener("keydown", function (e) {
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
      if (open) hide(); else input.blur();
    } else if (e.key === "Backspace" && ep && !input.value) {
      e.preventDefault();
      unpick();
    }
  });
  // Keep the typing in the box when the list is clicked or scrolled.
  list.addEventListener("mousedown", function (e) { e.preventDefault(); });
  chip.addEventListener("click", unpick);
  // The calendar asks to start from the end of an entry.
  var since = document.getElementById("workfrom");
  document.addEventListener("clockwork:after", function (e) {
    after = e.detail;
    since.textContent = "From " + after.end + " ✕";
    since.hidden = false;
    input.focus();
  });
  since.addEventListener("click", function () { after = null; since.hidden = true; input.focus(); });
  input.addEventListener("blur", hide);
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
// column, and expand / collapse all. Choices are remembered in this browser.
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
      var inTitle = q && g.querySelector("h2").textContent.toLowerCase().indexOf(q) !== -1;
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
  }

  // Grouping by roadmap column wraps the EP boxes in a foldable section per
  // column, in the roadmap's order. Grouping by EP puts them back.
  function regroup() {
    box.querySelectorAll("section.rmcol").forEach(function (c) { c.remove(); });
    if (groupBy !== "roadmap") {
      groups.forEach(function (g) { box.appendChild(g); });
    } else {
      var cols = {};
      var order = [];
      rchips.forEach(function (c) { order.push({ slug: c.dataset.roadmap, label: c.dataset.label }); });
      function col(slug, label) {
        if (cols[slug]) return cols[slug];
        var sec = document.createElement("section");
        sec.className = "rmcol collapsible";
        sec.id = "rm-" + slug;
        var head = document.createElement("header");
        var fold = document.createElement("button");
        fold.type = "button";
        fold.className = "fold";
        fold.setAttribute("aria-expanded", "true");
        var chev = document.createElement("span");
        chev.className = "chev";
        chev.setAttribute("aria-hidden", "true");
        var h = document.createElement("h2");
        var badge = document.createElement("span");
        badge.className = "roadmap r-" + slug;
        badge.textContent = label;
        h.appendChild(badge);
        var count = document.createElement("span");
        count.className = "rmcount";
        fold.appendChild(chev);
        fold.appendChild(h);
        fold.appendChild(count);
        var links = document.createElement("span");
        links.className = "rmlinks";
        [["expand", "Expand EPs"], ["collapse", "Collapse EPs"]].forEach(function (p, i) {
          var b = document.createElement("button");
          b.type = "button";
          b.className = "link";
          b.dataset.colfold = p[0];
          b.textContent = p[1];
          if (i) links.appendChild(document.createTextNode(" · "));
          links.appendChild(b);
        });
        var body = document.createElement("div");
        body.className = "rmbody";
        head.appendChild(fold);
        head.appendChild(links);
        sec.appendChild(head);
        sec.appendChild(body);
        cols[slug] = sec;
        return sec;
      }
      order.forEach(function (o) { box.appendChild(col(o.slug, o.label)); });
      groups.forEach(function (g) {
        var c = cols[g.dataset.roadmap] || col(g.dataset.roadmap || "other", "Other");
        if (!c.parentNode) box.appendChild(c);
        c.querySelector(".rmbody").appendChild(g);
      });
      Object.keys(cols).forEach(function (k) { ClockworkFold.init(cols[k]); });
    }
    if (viewbar) {
      viewbar.querySelectorAll("[data-groupby]").forEach(function (b) {
        b.setAttribute("aria-pressed", b.dataset.groupby === groupBy ? "true" : "false");
      });
      var rm = viewbar.querySelector(".rmonly");
      if (rm) rm.hidden = groupBy !== "roadmap";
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
        groupBy = b.dataset.groupby;
        try { localStorage.setItem(GKEY, groupBy); } catch (e) {}
        regroup();
      });
    });
    viewbar.querySelectorAll("[data-fold]").forEach(function (b) {
      b.addEventListener("click", function () {
        var cols = Array.prototype.slice.call(box.querySelectorAll("section.rmcol"));
        if (b.dataset.fold === "expand") { ClockworkFold.setAll(cols.concat(groups), false); }
        else if (b.dataset.fold === "collapse") { ClockworkFold.setAll(groups, true); ClockworkFold.setAll(cols, true); }
        else { ClockworkFold.setAll(cols, false); ClockworkFold.setAll(groups, true); }
      });
    });
  }
  // Expand / collapse the EPs inside one roadmap column.
  box.addEventListener("click", function (e) {
    var b = e.target.closest("[data-colfold]");
    if (!b) return;
    var col = b.closest("section.rmcol");
    var inner = Array.prototype.slice.call(col.querySelectorAll("section.group"));
    ClockworkFold.setAll([col], false);
    ClockworkFold.setAll(inner, b.dataset.colfold === "collapse");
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
  function px(sec) { return sec * zoom / 3600; }

  // now is seconds since midnight, or null when another day is shown.
  var loaded = Date.now(), nowAtLoad = cal.dataset.now ? Number(cal.dataset.now) : null;
  function now() { return nowAtLoad === null ? null : Math.min(DAY, nowAtLoad + (Date.now() - loaded) / 1000); }

  function layout() {
    cal.style.height = px(DAY) + "px";
    cal.classList.toggle("halves", zoom >= 80);
    cal.style.setProperty("--hour", zoom + "px");
    cal.querySelectorAll(".calhour").forEach(function (h) { h.style.top = px(Number(h.dataset.sec) * 3600) + "px"; });
    var n = now();
    blocks.forEach(function (b) {
      if (n !== null && b.el.classList.contains("is-running")) b.to = Math.max(b.from, n);
      var h = Math.max(px(b.to - b.from) - 2, 8);
      b.el.style.top = px(b.from) + 1 + "px";
      b.el.style.height = h + "px";
      b.el.style.left = 100 * b.lane / b.lanes + "%";
      b.el.style.width = "calc(" + 100 / b.lanes + "% - 2px)";
      b.el.classList.toggle("short", h < 46);
      b.el.classList.toggle("tiny", h < 18);
    });
    if (nowLine) nowLine.style.top = px(n) + "px";
    if (work) {
      work.style.top = px(Number(work.dataset.from)) + "px";
      work.style.height = px(work.dataset.to - work.dataset.from) + "px";
    }
  }
  var drag = null; // the entry being dragged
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
  function keepScroll() {
    try { sessionStorage.setItem(SKEY, JSON.stringify({ day: cal.dataset.day, top: scroll.scrollTop })); } catch (e) {}
  }
  document.addEventListener("submit", function (e) {
    if (/\/(calendar\/(add|edit|move)|work\/start|new|stop)$/.test(e.target.action)) keepScroll();
  });
  // Coming back with the Back button must not show times from before a change.
  window.addEventListener("pageshow", function (e) { if (e.persisted) location.reload(); });

  document.querySelectorAll("[data-zoom]").forEach(function (b) {
    b.addEventListener("click", function () {
      var i = ZOOMS.indexOf(zoom) + Number(b.dataset.zoom);
      if (i < 0 || i >= ZOOMS.length) return;
      var middle = (scroll.scrollTop + scroll.clientHeight / 2) / zoom;
      zoom = ZOOMS[i];
      try { localStorage.setItem(KEY, zoom); } catch (e) {}
      slot.hidden = true;
      layout();
      scroll.scrollTop = middle * zoom - scroll.clientHeight / 2;
    });
  });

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
  track.addEventListener("pointermove", function (e) { if (!drag && !making) offer(e); });
  track.addEventListener("pointerleave", function () { slot.hidden = true; });
  track.addEventListener("click", function (e) {
    if (made) { made = false; return; } // the end of a drag, not a click
    if (e.target.closest(".calblock")) return;
    offer(e);
    if (offered) open(offered);
  });

  function clock(sec) {
    var h = Math.floor(sec / 3600), m = Math.floor(sec / 60) % 60;
    return (h < 10 ? "0" : "") + h + ":" + (m < 10 ? "0" : "") + m;
  }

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
    var box = scroll.getBoundingClientRect();
    if (e.clientY < box.top + 24) scroll.scrollTop -= 12;
    else if (e.clientY > box.bottom - 24) scroll.scrollTop += 12;
  }
  function lengthText(sec) {
    var m = Math.floor(sec / 60), h = Math.floor(m / 60);
    return (h ? h + "h " : "") + (m % 60 || !h ? m % 60 + "m" : "");
  }
  function show(b, from, to) {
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
      saving = true; // drag stays set, so nothing moves until the page reloads
      b.el.classList.add("saving");
      move.elements.id.value = b.el.dataset.id;
      move.elements.from.value = d.from === b.from ? "" : d.from;
      move.elements.to.value = running || d.to === b.to ? "" : d.to;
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
    fields.task.value = el.dataset.key;
    fields.start.value = el.dataset.start;
    fields.end.value = el.dataset.end;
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
    function minutes(v) { var p = v.split(":"); return p.length < 2 ? NaN : p[0] * 60 + Number(p[1]); }
    var m = fields.end.disabled ? NaN : minutes(fields.end.value) - minutes(fields.start.value);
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
    function fit(sec) { return Math.max(making.room.from, Math.min(making.room.to, snap(sec, null))); }
    var a = fit(making.at), b = fit(secAt(e));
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
      form.elements.add_from.value = clock(s.from);
      form.elements.add_to.value = clock(s.to);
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
// touch screens) and Escape or a click elsewhere closes it.
(function () {
  document.addEventListener("click", function (e) {
    var h = e.target.closest && e.target.closest(".help");
    document.querySelectorAll(".help.open").forEach(function (o) { if (o !== h) o.classList.remove("open"); });
    if (h && !e.target.closest(".tip")) h.classList.toggle("open");
  });
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape") document.querySelectorAll(".help.open").forEach(function (o) { o.classList.remove("open"); });
    var h = document.activeElement;
    if ((e.key === "Enter" || e.key === " ") && h && h.classList && h.classList.contains("help")) {
      e.preventDefault();
      h.classList.toggle("open");
    }
  });
})();

// EP hover card on Today: hovering (or focusing) an EP's "Jira" link shows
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

// My week: search everyone's open tasks for one to add, or make a new one.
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
  function row(t) {
    var r = text("div", "wadd", ""), body = text("span", "wbody", ""), b = text("button", "add", "Add");
    var name = text("span", "wname", t.summary);
    name.title = t.summary;
    body.appendChild(name);
    body.appendChild(text("span", "wsub2", [t.key, t.who, t.standing ? "Team" : t.status].filter(Boolean).join(" · ")));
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
        if (!d.tasks || !d.tasks.length) return say("No open tasks match.");
        found.textContent = "";
        d.tasks.forEach(function (t) { found.appendChild(row(t)); });
      });
    }, 200);
  }
  input.addEventListener("input", look);
  look();
})();
