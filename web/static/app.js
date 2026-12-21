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
  // picks up timers started or stopped in Toggl Desktop.
  var loaded = Date.now();
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "visible" && Date.now() - loaded > 30000) {
      location.reload();
    }
  });

  // Stop double submits while a request is in flight.
  document.addEventListener("submit", function (e) {
    var b = e.target.querySelector("button");
    if (b) { setTimeout(function () { b.disabled = true; b.textContent = "…"; }, 0); }
  });
})();

// Status filter and search on the Today page. The choice of statuses is
// remembered in this browser.
(function () {
  var bar = document.getElementById("filters");
  if (!bar) return;
  bar.hidden = false;
  var KEY = "clockwork.hiddenStatuses", RKEY = "clockwork.hiddenRoadmaps";
  function load(k) {
    var h = {};
    try { (JSON.parse(localStorage.getItem(k)) || []).forEach(function (s) { h[s] = true; }); } catch (e) {}
    return h;
  }
  function save(k, h) { try { localStorage.setItem(k, JSON.stringify(Object.keys(h))); } catch (e) {} }
  var hidden = load(KEY), hiddenRoad = load(RKEY);
  var chips = bar.querySelectorAll(".chip");
  var rbar = document.getElementById("roadmapfilters");
  var rchips = rbar ? rbar.querySelectorAll(".chip") : [];
  if (rbar) rbar.hidden = false;
  var search = document.getElementById("search");
  var nomatch = document.getElementById("nomatch");

  function apply() {
    var q = search.value.trim().toLowerCase();
    var any = false;
    document.body.classList.toggle("searching", q !== "");
    chips.forEach(function (c) {
      var on = !hidden[c.dataset.status];
      c.classList.toggle("on", on);
      c.setAttribute("aria-pressed", on ? "true" : "false");
    });
    rchips.forEach(function (c) {
      var on = !hiddenRoad[c.dataset.roadmap];
      c.classList.toggle("on", on);
      c.setAttribute("aria-pressed", on ? "true" : "false");
    });
    document.querySelectorAll("section.group.has-tasks").forEach(function (g) {
      var visible = 0;
      var roadOff = rbar && hiddenRoad[g.dataset.roadmap] && !g.querySelector("li.is-running");
      if (roadOff) { g.hidden = true; return; }
      g.querySelectorAll("li[data-status]").forEach(function (li) {
        var show = (li.classList.contains("is-running") || !hidden[li.dataset.status]) &&
          (!q || li.dataset.text.indexOf(q) !== -1 || g.querySelector("h2").textContent.toLowerCase().indexOf(q) !== -1);
        li.hidden = !show;
        if (show) visible++;
      });
      g.hidden = visible === 0;
      if (visible) any = true;
    });
    nomatch.hidden = any;
  }

  chips.forEach(function (c) {
    c.addEventListener("click", function () {
      if (hidden[c.dataset.status]) delete hidden[c.dataset.status]; else hidden[c.dataset.status] = true;
      save(KEY, hidden);
      apply();
    });
  });
  rchips.forEach(function (c) {
    c.addEventListener("click", function () {
      if (hiddenRoad[c.dataset.roadmap]) delete hiddenRoad[c.dataset.roadmap]; else hiddenRoad[c.dataset.roadmap] = true;
      save(RKEY, hiddenRoad);
      apply();
    });
  });
  search.addEventListener("input", apply);
  apply();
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

// Collapsible groups on Today and Stale: click a group's title to fold it.
// Folded groups are remembered per page in this browser.
(function () {
  var groups = document.querySelectorAll("section.collapsible");
  if (!groups.length) return;
  var KEY = "clockwork.folded." + location.pathname;
  var folded = {};
  try { (JSON.parse(localStorage.getItem(KEY)) || []).forEach(function (id) { folded[id] = true; }); } catch (e) {}
  function set(g, on) {
    g.classList.toggle("folded", on);
    var b = g.querySelector("button.fold");
    if (b) b.setAttribute("aria-expanded", on ? "false" : "true");
  }
  groups.forEach(function (g) {
    // The group with the running timer always starts open.
    set(g, !!folded[g.id] && !g.querySelector("li.is-running"));
    var b = g.querySelector("button.fold");
    if (!b) return;
    b.addEventListener("click", function () {
      var on = !g.classList.contains("folded");
      set(g, on);
      if (on) folded[g.id] = true; else delete folded[g.id];
      try { localStorage.setItem(KEY, JSON.stringify(Object.keys(folded))); } catch (e) {}
    });
  });
})();
