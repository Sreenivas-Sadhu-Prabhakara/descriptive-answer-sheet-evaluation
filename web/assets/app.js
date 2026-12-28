/* Descriptive Answer-Sheet Evaluation — the local interface.
 *
 * Every rule lives in the Go package behind /api: states, tolerance, rounding,
 * analytics. This file draws the answers. Text the user typed goes into the page
 * through textContent, never innerHTML. Sizes are set by attribute or class,
 * never by an inline style attribute (the page's policy would block it). */
(function () {
  "use strict";

  var SVGNS = "http://www.w3.org/2000/svg";
  var state = null;
  var task = null; // the answer open for marking: {meta, annotations, ...}

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function svg(tag, attrs) {
    var n = document.createElementNS(SVGNS, tag);
    Object.keys(attrs || {}).forEach(function (k) { n.setAttribute(k, attrs[k]); });
    return n;
  }
  function byId(id) { return document.getElementById(id); }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); return n; }
  function opt(value, label, selected) {
    var o = el("option", null, label);
    o.value = value; // always explicit: a missing value would submit the label
    if (selected) o.selected = true;
    return o;
  }
  function fillSelect(sel, items, keep, blankLabel) {
    var was = keep !== undefined ? keep : sel.value;
    clear(sel);
    if (blankLabel) sel.appendChild(opt("", blankLabel));
    items.forEach(function (it) { sel.appendChild(opt(it[0], it[1])); });
    sel.value = was;
    if ((sel.selectedIndex < 0 || sel.value !== was) && sel.options.length) sel.selectedIndex = 0;
  }
  function flash(msg, level) {
    var b = byId("flash");
    b.textContent = msg || "";
    if (level) b.setAttribute("data-level", level); else b.removeAttribute("data-level");
    b.hidden = !msg;
    if (msg) b.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }
  function api(method, path, body, raw) {
    var o = { method: method, headers: {} };
    if (raw) o.body = raw;
    else if (body !== undefined) { o.headers["Content-Type"] = "application/json"; o.body = JSON.stringify(body); }
    return fetch(path, o).then(function (r) {
      return r.json().catch(function () { throw new Error("the tool returned " + r.status); }).then(function (p) {
        if (!r.ok) throw new Error((p && p.error) || "the tool returned " + r.status);
        return p;
      });
    });
  }

  // Marks travel as integer hundredths; "7.5" → 750 exactly, with no float in between.
  function parseMarks(s) {
    s = String(s).trim();
    var m = /^(\d{1,4})(?:\.(\d{1,2}))?$/.exec(s) || /^()\.(\d{1,2})$/.exec(s);
    if (!m) return null;
    return parseInt(m[1] || "0", 10) * 100 + parseInt(((m[2] || "") + "00").slice(0, 2), 10);
  }
  function fmt(h) {
    var neg = h < 0; h = Math.abs(h);
    var w = Math.floor(h / 100), f = h % 100;
    var s = f === 0 ? String(w) : f % 10 === 0 ? w + "." + f / 10 : w + "." + (f < 10 ? "0" : "") + f;
    return (neg ? "-" : "") + s;
  }
  function pct(p10) { return p10 < 0 ? "—" : Math.floor(p10 / 10) + "." + (p10 % 10) + "%"; }

  function evName(id) { var e = (state.evaluators || []).filter(function (x) { return x.id === id; })[0]; return e ? e.name : ""; }
  function test(id) { return state.tests.filter(function (t) { return t.id === id; })[0]; }
  function student(id) { return state.students.filter(function (s) { return s.id === id; })[0]; }
  function evalOptions() { return state.evaluators.map(function (e) { return [e.id, e.name]; }); }
  function testOptions() { return state.tests.map(function (t) { return [t.id, t.code + " · " + t.name]; }); }
  function studentOptions() { return state.students.map(function (s) { return [s.id, s.roll + (s.name ? " · " + s.name : "")]; }); }

  var STATE_LABEL = {
    "final": "final", "awaiting-first": "not marked", "awaiting-second": "awaiting second marking",
    "stale": "pages changed: re-mark", "needs-moderation": "needs moderation", "no-evaluator": "nobody assigned"
  };
  var STATE_TONE = { "final": "green", "awaiting-first": "grey", "awaiting-second": "amber", "stale": "red", "needs-moderation": "red", "no-evaluator": "red" };
  function chip(s) { return el("span", "chip " + (STATE_TONE[s] || "grey"), STATE_LABEL[s] || s); }

  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("d-file").textContent = s.dataFile;
      byId("d-scans").textContent = s.scansDir;
      fillSelect(byId("t-pick"), testOptions(), undefined, "— a new test —");
      fillSelect(byId("t-mod"), evalOptions(), undefined, "— nobody yet —");
      ["up-test", "rs-test"].forEach(function (id) { fillSelect(byId(id), testOptions(), undefined, state.tests.length ? null : "— no tests yet —"); });
      fillSelect(byId("up-student"), studentOptions(), undefined, state.students.length ? null : "— no students yet —");
      fillSelect(byId("an-student"), studentOptions(), undefined, state.students.length ? null : "— no students yet —");
      fillSelect(byId("ev-me"), evalOptions(), undefined, "— choose yourself —");
      renderPeople();
    });
  }

  // A render whose answer arrives after a newer one started draws nothing:
  // otherwise one evaluator's queue could land in another's view.
  var seq = {};
  function latest(name) { var n = (seq[name] || 0) + 1; seq[name] = n; return function () { return seq[name] === n; }; }

  /* ---------- tabs ---------- */
  var renders = {};
  function show(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.getAttribute("data-tab") === name)); });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
    flash("");
    if (renders[name]) renders[name]();
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { show(b.getAttribute("data-tab")); });
  });

  /* ---------- overview ---------- */
  renders.overview = function () {
    var still = latest("overview");
    api("GET", "api/overview").then(function (list) {
      if (!still()) return;
      var body = clear(byId("overview-body"));
      byId("overview-empty").hidden = list.length > 0;
      list.forEach(function (o) {
        var card = el("div", "ovcard");
        card.appendChild(el("h3", null, o.code + " · " + o.name));
        card.appendChild(el("p", null, o.booklets + " live booklets, " + o.complete + " with a final result."));
        var counts = el("div", "counts");
        Object.keys(STATE_LABEL).forEach(function (k) {
          var c = el("div", "c " + (STATE_TONE[k] || "grey"));
          c.appendChild(el("div", "n", o.states[k] || 0));
          c.appendChild(el("div", "l", STATE_LABEL[k]));
          counts.appendChild(c);
        });
        card.appendChild(counts);
        if (o.unassigned.length) card.appendChild(el("p", "warnline", "Questions with no first evaluator, which nobody will ever be asked to mark: " + o.unassigned.join(", ")));
        if (o.noModerator) card.appendChild(el("p", "warnline", "Some questions are double-marked but the test has no moderator: disagreements cannot be settled."));
        if (o.unattributed.length) card.appendChild(el("p", "warnline", "Booklets with pages that belong to no answer (rolls): " + o.unattributed.join(", ")));
        body.appendChild(card);
      });
    }).catch(fail);
  };

  /* ---------- tests ---------- */
  function criterionRow(c) {
    var row = el("div", "crit");
    row.dataset.id = c.id || "";
    var mk = function (cls, label, value, ph) {
      var f = el("div", "field " + cls), id = "c" + Math.random().toString(36).slice(2);
      var l = el("label", null, label); l.htmlFor = id; f.appendChild(l);
      var i = el("input"); i.type = "text"; i.id = id; i.value = value || ""; i.placeholder = ph; f.appendChild(i);
      row.appendChild(f); return i;
    };
    mk("c-name", "Criterion", c.name, "Introduction");
    mk("c-guide", "What earns the marks", c.guidance, "Defines the term, frames the question");
    mk("c-max", "Max marks", c.max ? fmt(c.max) : "", "2");
    var rm = el("button", "btn ghost small", "Remove"); rm.type = "button";
    rm.setAttribute("aria-label", "Remove this criterion");
    rm.addEventListener("click", function () { row.remove(); });
    row.appendChild(rm);
    return row;
  }
  function questionCard(q) {
    var card = el("fieldset", "qcard");
    card.dataset.id = q.id || "";
    card.appendChild(el("legend", null, "Question"));
    var uid = Math.random().toString(36).slice(2);
    var field = function (parent, key, label, value, kind, ph) {
      var f = el("div", "field"), id = key + uid;
      var l = el("label", null, label); l.htmlFor = id; f.appendChild(l);
      var i;
      if (kind === "textarea") { i = el("textarea"); i.rows = 3; }
      else if (kind === "select") { i = el("select"); }
      else { i = el("input"); i.type = kind || "text"; }
      i.id = id; i.dataset.k = key;
      if (kind !== "select") { i.value = value === undefined || value === null ? "" : value; if (ph) i.placeholder = ph; }
      f.appendChild(i); parent.appendChild(f); return i;
    };
    var r1 = el("div", "row3");
    field(r1, "no", "Number", q.no, "text", "1");
    field(r1, "topic", "Topic", q.topic, "text", "Polity: federalism");
    var pages = el("div", "row2 tight");
    field(pages, "firstPage", "From page", q.firstPage || "", "number", "1");
    field(pages, "lastPage", "To page", q.lastPage || "", "number", "3");
    r1.appendChild(pages);
    card.appendChild(r1);
    field(card, "prompt", "Question as set", q.prompt, "textarea");
    field(card, "modelAnswer", "Model answer and marking notes for evaluators", q.modelAnswer, "textarea");
    var r2 = el("div", "row2");
    var e1 = field(r2, "evaluator", "First evaluator", null, "select");
    var e2 = field(r2, "second", "Second evaluator (blind double marking)", null, "select");
    fillSelect(e1, evalOptions(), q.evaluator || "", "— nobody yet —");
    fillSelect(e2, evalOptions(), q.second || "", "— marked once —");
    card.appendChild(r2);
    var crits = el("div", "crits");
    (q.criteria && q.criteria.length ? q.criteria : [{}]).forEach(function (c) { crits.appendChild(criterionRow(c)); });
    card.appendChild(crits);
    var row = el("div", "btnrow");
    var add = el("button", "btn ghost small", "Add a criterion"); add.type = "button";
    add.addEventListener("click", function () { crits.appendChild(criterionRow({})); });
    var rm = el("button", "btn ghost small", "Remove question"); rm.type = "button";
    rm.addEventListener("click", function () { card.remove(); });
    row.appendChild(add); row.appendChild(rm);
    card.appendChild(row);
    return card;
  }
  renders.tests = function () {
    var t = test(byId("t-pick").value) || { questions: [] };
    byId("t-code").value = t.code || "";
    byId("t-name").value = t.name || "";
    byId("t-date").value = t.date || "";
    byId("t-step").value = String(t.step || 50);
    byId("t-tol").value = t.id ? String(t.tolerancePct) : "";
    byId("t-rec").value = t.reconcile || "first";
    fillSelect(byId("t-mod"), evalOptions(), t.moderator || "", "— nobody yet —");
    var qs = clear(byId("questions"));
    t.questions.forEach(function (q) { qs.appendChild(questionCard(q)); });
    if (!t.questions.length) qs.appendChild(questionCard({}));
  };
  byId("t-pick").addEventListener("change", renders.tests);
  byId("q-add").addEventListener("click", function () { byId("questions").appendChild(questionCard({})); });
  byId("test-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var tol = byId("t-tol").value.trim();
    if (!/^\d{1,3}$/.test(tol)) { fail("Set the tolerance: your centre's own policy, a whole percentage."); return; }
    var out = {
      id: byId("t-pick").value, code: byId("t-code").value, name: byId("t-name").value, date: byId("t-date").value,
      step: parseInt(byId("t-step").value, 10), tolerancePct: parseInt(tol, 10), reconcile: byId("t-rec").value,
      moderator: byId("t-mod").value, questions: []
    };
    var bad = null;
    byId("questions").querySelectorAll(".qcard").forEach(function (card, i) {
      var g = function (k) { return card.querySelector("[data-k=" + k + "]").value; };
      var q = { id: card.dataset.id, no: g("no"), topic: g("topic"), prompt: g("prompt"), modelAnswer: g("modelAnswer"),
        firstPage: parseInt(g("firstPage") || "0", 10), lastPage: parseInt(g("lastPage") || "0", 10),
        evaluator: g("evaluator"), second: g("second"), criteria: [] };
      card.querySelectorAll(".crit").forEach(function (row) {
        var max = parseMarks(row.querySelector(".c-max input").value);
        if (max === null) bad = bad || "Question " + (q.no || i + 1) + ": a criterion's maximum is not a number of marks.";
        q.criteria.push({ id: row.dataset.id, name: row.querySelector(".c-name input").value, guidance: row.querySelector(".c-guide input").value, max: max || 0 });
      });
      out.questions.push(q);
    });
    if (bad) { fail(bad); return; }
    api("PUT", "api/test", out).then(function (res) {
      return load().then(function () {
        byId("t-pick").value = res.test.id;
        renders.tests();
        flash(res.warnings.length ? "Saved. These answers were marked on other pages and must be marked again: " + res.warnings.join("; ") : "Saved " + res.test.code + ".", res.warnings.length ? "bad" : "ok");
      });
    }).catch(fail);
  });

  /* ---------- people ---------- */
  var editing = { ev: "", st: "" };
  function renderPeople() {
    var el1 = clear(byId("ev-list")), el2 = clear(byId("st-list"));
    state.evaluators.forEach(function (e) {
      var li = el("li"); li.appendChild(el("span", null, e.name));
      var b = el("button", "btn ghost small", "Rename"); b.type = "button"; b.setAttribute("aria-label", "Rename " + e.name);
      b.addEventListener("click", function () { editing.ev = e.id; byId("ev-name").value = e.name; byId("ev-name").focus(); });
      li.appendChild(b); el1.appendChild(li);
    });
    state.students.forEach(function (s) {
      var li = el("li"); li.appendChild(el("span", null, s.roll + (s.name ? " · " + s.name : "")));
      var b = el("button", "btn ghost small", "Correct"); b.type = "button"; b.setAttribute("aria-label", "Correct roll " + s.roll);
      b.addEventListener("click", function () { editing.st = s.id; byId("st-roll").value = s.roll; byId("st-name").value = s.name; byId("st-roll").focus(); });
      li.appendChild(b); el2.appendChild(li);
    });
    if (!state.evaluators.length) el1.appendChild(el("li", "empty", "No evaluators yet."));
    if (!state.students.length) el2.appendChild(el("li", "empty", "No students yet."));
  }
  byId("ev-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/evaluator", { id: editing.ev, name: byId("ev-name").value }).then(function (e) {
      editing.ev = ""; byId("ev-name").value = ""; flash("Saved " + e.name + ".", "ok"); return load();
    }).catch(fail);
  });
  byId("st-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/student", { id: editing.st, roll: byId("st-roll").value, name: byId("st-name").value }).then(function (s) {
      editing.st = ""; byId("st-roll").value = ""; byId("st-name").value = ""; flash("Saved roll " + s.roll + ".", "ok"); return load();
    }).catch(fail);
  });

  /* ---------- booklets ---------- */
  function sortedFiles(input) {
    return Array.prototype.slice.call(input.files).sort(function (a, b) { return a.name.localeCompare(b.name, undefined, { numeric: true }); });
  }
  byId("up-files").addEventListener("change", function () {
    var ol = clear(byId("up-order"));
    sortedFiles(byId("up-files")).forEach(function (f, i) { ol.appendChild(el("li", null, "page " + (i + 1) + ": " + f.name)); });
  });
  byId("up-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var files = sortedFiles(byId("up-files"));
    if (!files.length) { fail("Choose the page images first."); return; }
    var fd = new FormData();
    fd.append("test", byId("up-test").value);
    fd.append("student", byId("up-student").value);
    files.forEach(function (f) { fd.append("page", f, f.name); });
    flash("Uploading " + files.length + " pages…");
    api("POST", "api/booklet", undefined, fd).then(function (r) {
      byId("up-files").value = ""; clear(byId("up-order"));
      return load().then(function () { flash("Uploaded " + r.pages + " pages.", "ok"); renders.booklets(); openBooklet(r.bookletId); });
    }).catch(fail);
  });
  byId("up-test").addEventListener("change", function () { renders.booklets(); });
  renders.booklets = function () {
    var list = clear(byId("bk-list"));
    clear(byId("bk-detail"));
    var tid = byId("up-test").value;
    var bs = state.booklets.filter(function (b) { return b.testId === tid; });
    if (!bs.length) { list.appendChild(el("p", "empty", "No booklets uploaded for this test yet.")); return; }
    var ul = el("ul", "plain");
    var end = (test(tid).questions || []).reduce(function (n, q) { return Math.max(n, q.lastPage || 0); }, 0);
    bs.forEach(function (b) {
      var li = el("li");
      li.appendChild(el("span", null, "Roll " + b.roll + " · " + b.pages.length + " pages"));
      if (b.withdrawn) li.appendChild(el("span", "chip grey", "withdrawn"));
      else if (b.pages.length < end) li.appendChild(el("span", "chip red", "short: the template runs to page " + end + ", so a page may be missing"));
      else if (b.unattributed.length) li.appendChild(el("span", "chip red", "pages " + b.unattributed.join(", ") + " belong to no answer"));
      var o = el("button", "btn ghost small", "Open"); o.type = "button"; o.setAttribute("aria-label", "Open the booklet of roll " + b.roll);
      o.addEventListener("click", function () { openBooklet(b.id); });
      li.appendChild(o);
      ul.appendChild(li);
    });
    list.appendChild(ul);
  };
  function openBooklet(id) {
    var b = state.booklets.filter(function (x) { return x.id === id; })[0];
    if (!b) return;
    var t = test(b.testId);
    var box = clear(byId("bk-detail"));
    box.appendChild(el("h3", "sub", "Roll " + b.roll + " · " + t.code));
    if (b.withdrawn) { box.appendChild(el("p", "note", "Withdrawn: " + b.withdrawn + ". It counts nowhere.")); return; }
    var links = el("div", "btnrow");
    var copy = el("a", "btn ghost", "Annotated copy"); copy.href = "copy/" + b.id; links.appendChild(copy);
    box.appendChild(links);
    var grid = el("div", "pagegrid");
    b.pages.forEach(function (p, i) {
      var n = i + 1, cell = el("div", "pagecell" + (b.attribution[i] === "" ? " orphan" : ""));
      var img = el("img"); img.src = "scan/" + b.id + "/" + n; img.alt = "Booklet page " + n; img.loading = "lazy";
      img.width = 160; img.height = Math.round(160 * p.height / p.width);
      img.addEventListener("error", function () { cell.appendChild(el("p", "warnline", "Image file missing")); });
      cell.appendChild(img);
      var id = "pg-" + b.id + "-" + n, l = el("label", null, "Page " + n); l.htmlFor = id;
      var sel = el("select"); sel.id = id;
      var tpl = t.questions.filter(function (q) { return q.firstPage && n >= q.firstPage && n <= q.lastPage; })[0];
      sel.appendChild(opt("", tpl ? "Template: question " + tpl.no : "Template: no question (unread)"));
      t.questions.forEach(function (q) { sel.appendChild(opt(q.id, "Question " + q.no)); });
      sel.appendChild(opt("none", "Rough work / blank / cover"));
      sel.value = p.set || "";
      sel.addEventListener("change", function () {
        api("PUT", "api/page", { booklet: b.id, page: n, set: sel.value }).then(function (r) {
          return load().then(function () {
            openBooklet(b.id);
            flash(r.warnings.length ? r.warnings.join(" ") : "Page " + n + " attributed.", r.warnings.length ? "bad" : "ok");
          });
        }).catch(fail);
      });
      cell.appendChild(l); cell.appendChild(sel);
      grid.appendChild(cell);
    });
    box.appendChild(grid);
    var more = el("form", "inline");
    var fid = "more-" + b.id, fl = el("label", null, "Add pages found later (an extra sheet)"); fl.htmlFor = fid;
    var fi = el("input"); fi.type = "file"; fi.id = fid; fi.multiple = true; fi.accept = "image/jpeg,image/png";
    var fb = el("button", "btn ghost", "Add pages"); fb.type = "submit";
    more.appendChild(fl); more.appendChild(fi); more.appendChild(fb);
    more.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var files = sortedFiles(fi);
      if (!files.length) { fail("Choose the page images first."); return; }
      var fd = new FormData();
      files.forEach(function (f) { fd.append("page", f, f.name); });
      api("POST", "api/booklet/pages?booklet=" + encodeURIComponent(b.id), undefined, fd).then(function (r) {
        return load().then(function () { openBooklet(b.id); flash("Added " + r.added + " pages. Say which question they answer.", "ok"); });
      }).catch(fail);
    });
    box.appendChild(more);
    var wd = el("form", "inline");
    var wid = "wd-" + b.id, wl = el("label", null, "Withdraw this booklet (wrong student, wrong test) — kept, counted nowhere"); wl.htmlFor = wid;
    var wi = el("input"); wi.type = "text"; wi.id = wid; wi.placeholder = "Why";
    var wb = el("button", "btn ghost", "Withdraw"); wb.type = "submit";
    wd.appendChild(wl); wd.appendChild(wi); wd.appendChild(wb);
    wd.addEventListener("submit", function (ev) {
      ev.preventDefault();
      api("POST", "api/withdraw", { booklet: b.id, reason: wi.value }).then(function () {
        return load().then(function () { renders.booklets(); flash("Withdrawn.", "ok"); });
      }).catch(fail);
    });
    box.appendChild(wd);
  }

  /* ---------- evaluate ---------- */
  renders.evaluate = function () {
    var me = byId("ev-me").value, q = clear(byId("queue"));
    clear(byId("task"));
    var still = latest("evaluate");
    if (!me) { q.appendChild(el("p", "empty", "Choose yourself to see your queue.")); return; }
    api("GET", "api/queue?evaluator=" + encodeURIComponent(me)).then(function (tasks) {
      if (!still()) return;
      var todo = tasks.filter(function (t) { return !t.done; }), done = tasks.filter(function (t) { return t.done; });
      var list = function (items) {
        var ul = el("ul", "plain queue");
        items.forEach(function (t) {
          var li = el("li");
          li.appendChild(el("span", null, t.testCode + " · question " + t.no + " · roll " + t.roll + " · as " + t.role));
          li.appendChild(chip(t.state));
          var b = el("button", "btn ghost small", t.done ? "Open to correct" : "Open"); b.type = "button";
          b.setAttribute("aria-label", (t.done ? "Correct" : "Open") + " question " + t.no + " of roll " + t.roll + " as " + t.role);
          b.addEventListener("click", function () { openTask(t.bookletId, t.questionId, me, t.role); });
          li.appendChild(b);
          ul.appendChild(li);
        });
        return ul;
      };
      q.appendChild(el("h3", "sub", "Waiting for you"));
      if (todo.length) q.appendChild(list(todo));
      else q.appendChild(el("p", "empty", "Nothing waiting for you. That is your queue only: the Overview shows the whole test."));
      if (done.length) {
        q.appendChild(el("h3", "sub", "Already marked by you"));
        q.appendChild(el("p", "hint", "A correction does not overwrite: it is recorded as a new entry naming the one it replaces, with your reason."));
        q.appendChild(list(done));
      }
    }).catch(fail);
  };
  byId("ev-me").addEventListener("change", renders.evaluate);

  function draftKey() { return "omsme-708-draft:" + [task.bookletId, task.questionId, task.role, task.evaluatorId].join(":"); }
  function saveDraft() {
    try {
      var scores = {};
      task.form.querySelectorAll("[data-crit]").forEach(function (i) { scores[i.dataset.crit] = i.value; });
      localStorage.setItem(draftKey(), JSON.stringify({ annotations: task.annotations, scores: scores,
        feedback: task.form.querySelector("#tk-feedback").value, attempted: task.form.querySelector("#tk-attempted").checked }));
    } catch (e) { /* a full or blocked storage loses only the draft, never a submitted mark */ }
  }

  function openTask(bookletId, questionId, me, role) {
    var qs = "booklet=" + encodeURIComponent(bookletId) + "&question=" + encodeURIComponent(questionId) +
      "&evaluator=" + encodeURIComponent(me) + "&role=" + encodeURIComponent(role);
    var still = latest("task");
    api("GET", "api/task?" + qs).then(function (m) {
      if (!still()) return;
      task = { bookletId: bookletId, questionId: questionId, evaluatorId: me, role: role, meta: m, annotations: [], tool: "tick", others: [] };
      var own = m.own;
      var draft = null;
      try { draft = JSON.parse(localStorage.getItem(draftKey()) || "null"); } catch (e) { draft = null; }
      task.annotations = draft ? draft.annotations : own ? own.annotations.slice() : [];
      drawTask(draft, own);
    }).catch(fail);
  }

  function drawTask(draft, own) {
    var m = task.meta, q = m.question, box = clear(byId("task"));
    box.appendChild(el("h3", "sub", m.testCode + " · question " + q.no + " · roll " + m.roll + " · marking as " + task.role));
    if (m.why) box.appendChild(el("p", "warnline", m.why));
    var cols = el("div", "taskcols");
    var side = el("div", "taskside");
    side.appendChild(el("h4", null, "Question"));
    side.appendChild(el("p", "pre", q.prompt || "(not entered)"));
    side.appendChild(el("h4", null, "Model answer"));
    side.appendChild(el("p", "pre", q.modelAnswer || "(not entered)"));
    side.appendChild(el("h4", null, "Rubric"));
    var ul = el("ul", "rubric");
    q.criteria.forEach(function (c) { ul.appendChild(el("li", null, c.name + " — up to " + fmt(c.max) + (c.guidance ? ": " + c.guidance : ""))); });
    side.appendChild(ul);
    if (task.role === "moderator") side.appendChild(moderatorPanel(m));
    cols.appendChild(side);

    var main = el("div", "taskmain");
    var tools = el("fieldset", "tools");
    tools.appendChild(el("legend", null, "Click on the page to place"));
    [["tick", "✓ tick"], ["cross", "✗ cross"], ["query", "? query"], ["note", "numbered note"]].forEach(function (k, i) {
      var id = "tool-" + k[0], l = el("label", "toolopt"), r = el("input");
      r.type = "radio"; r.name = "tool"; r.id = id; r.value = k[0]; r.checked = i === 0;
      r.addEventListener("change", function () { task.tool = k[0]; });
      l.appendChild(r); l.appendChild(document.createTextNode(" " + k[1])); tools.appendChild(l);
    });
    var nl = el("label", null, "Note text"), ni = el("input"); ni.type = "text"; ni.id = "tk-note"; nl.htmlFor = "tk-note";
    ni.placeholder = "Cite the Article; link to the Sarkaria Commission";
    tools.appendChild(nl); tools.appendChild(ni);
    main.appendChild(tools);
    if (!m.pages.length) main.appendChild(el("p", "warnline", "No booklet pages belong to this question. If the student wrote it elsewhere, attribute those pages under Booklets first; otherwise mark it not attempted."));
    m.pages.forEach(function (p) { main.appendChild(pageFigure(p)); });
    var annList = el("ol", "annlist"); annList.id = "ann-list";
    main.appendChild(annList);
    cols.appendChild(main);
    box.appendChild(cols);

    var form = el("form", "markform");
    form.autocomplete = "off";
    task.form = form;
    var att = el("label", "check"), ai = el("input"); ai.type = "checkbox"; ai.id = "tk-attempted";
    ai.checked = draft ? draft.attempted : own ? own.attempted : m.pages.length > 0;
    att.appendChild(ai); att.appendChild(document.createTextNode(" The student attempted this question"));
    form.appendChild(att);
    var grid = el("div", "scoregrid");
    q.criteria.forEach(function (c) {
      var f = el("div", "field"), id = "sc-" + c.id, l = el("label", null, c.name + " (out of " + fmt(c.max) + ", steps of " + fmt(m.step) + ")");
      l.htmlFor = id;
      var i = el("input"); i.type = "text"; i.inputMode = "decimal"; i.id = id; i.dataset.crit = c.id; i.placeholder = "0 to " + fmt(c.max);
      var prev = own && own.scores.filter(function (s) { return s.criterionId === c.id; })[0];
      i.value = draft && draft.scores[c.id] !== undefined ? draft.scores[c.id] : prev ? fmt(prev.awarded) : "";
      i.addEventListener("input", function () { updateTotal(); saveDraft(); });
      f.appendChild(l); f.appendChild(i); grid.appendChild(f);
    });
    form.appendChild(grid);
    var total = el("p", "total"); total.id = "tk-total"; form.appendChild(total);
    var ff = el("div", "field"), fl = el("label", null, "Feedback for the student"), ft = el("textarea");
    ft.id = "tk-feedback"; ft.rows = 4; fl.htmlFor = "tk-feedback";
    ft.value = draft ? draft.feedback : own ? own.feedback : "";
    ft.addEventListener("input", saveDraft);
    ff.appendChild(fl); ff.appendChild(ft); form.appendChild(ff);
    if (own || task.role === "moderator") {
      var rf = el("div", "field"), rl = el("label", null, own ? "Why this replaces your earlier assessment (entry " + own.seq + ")" : "The moderator's decision, as the evaluators will read it"), ri = el("input");
      ri.type = "text"; ri.id = "tk-reason"; rl.htmlFor = "tk-reason"; ri.required = true;
      rf.appendChild(rl); rf.appendChild(ri); form.appendChild(rf);
    }
    var row = el("div", "btnrow"), sb = el("button", "btn primary", own ? "Record the correction" : "Record this assessment"); sb.type = "submit";
    row.appendChild(sb); form.appendChild(row);
    ai.addEventListener("change", function () { updateTotal(); saveDraft(); });
    form.addEventListener("submit", function (ev) { ev.preventDefault(); submitTask(own); });
    box.appendChild(form);
    drawAnnotations();
    updateTotal();
    box.scrollIntoView({ block: "start" });
  }

  function updateTotal() {
    var t = 0, bad = false, blank = false, attempted = byId("tk-attempted").checked;
    task.form.querySelectorAll("[data-crit]").forEach(function (i) {
      i.disabled = !attempted;
      if (!attempted) return;
      if (i.value.trim() === "") { blank = true; return; }
      var v = parseMarks(i.value);
      if (v === null) bad = true; else t += v;
    });
    byId("tk-total").textContent = !attempted ? "Not attempted: 0 of " + fmt(task.meta.max) + "." :
      bad ? "One of the marks is not a number." : (blank ? "So far " : "Total ") + fmt(t) + " of " + fmt(task.meta.max) + (blank ? " — every criterion needs a mark." : ".");
  }

  function pageFigure(p) {
    var fig = el("figure", "sheet");
    fig.appendChild(el("figcaption", null, "Booklet page " + p.no));
    var s = svg("svg", { viewBox: "0 0 " + p.width + " " + p.height, role: "img", "aria-label": "Booklet page " + p.no + ", click to annotate" });
    s.dataset.page = p.no;
    s.appendChild(svg("image", { href: p.url, x: 0, y: 0, width: p.width, height: p.height }));
    s.appendChild(svg("g", { "class": "anns" }));
    s.addEventListener("click", function (ev) {
      var pt = s.createSVGPoint(); pt.x = ev.clientX; pt.y = ev.clientY;
      var at = pt.matrixTransform(s.getScreenCTM().inverse());
      var text = byId("tk-note").value.trim();
      if (task.tool === "note" && !text) { fail("Type the note text first, then click where it belongs."); return; }
      task.annotations.push({ page: p.no, x: Math.max(0, Math.min(p.width, Math.round(at.x))), y: Math.max(0, Math.min(p.height, Math.round(at.y))),
        kind: task.tool, text: task.tool === "note" ? text : "" });
      if (task.tool === "note") byId("tk-note").value = "";
      drawAnnotations(); saveDraft();
    });
    fig.appendChild(s);
    return fig;
  }

  var GLYPH = { tick: "✓", cross: "✗", query: "?" };
  function drawMark(g, a, fs, cls, num) {
    if (a.kind === "note") {
      g.appendChild(svg("circle", { cx: a.x, cy: a.y, r: fs, "class": "pin " + cls }));
      var t = svg("text", { x: a.x, y: a.y, "font-size": fs, "text-anchor": "middle", "dominant-baseline": "central", "class": "pinnum" });
      t.textContent = String(num); g.appendChild(t);
    } else {
      var u = svg("text", { x: a.x, y: a.y, "font-size": fs, "text-anchor": "middle", "dominant-baseline": "central", "class": "glyph " + cls });
      u.textContent = GLYPH[a.kind]; g.appendChild(u);
    }
  }
  function drawAnnotations() {
    var list = clear(byId("ann-list")), n = 0;
    document.querySelectorAll("#task svg[data-page]").forEach(function (s) {
      var g = clear(s.querySelector("g.anns")), page = parseInt(s.dataset.page, 10);
      var p = task.meta.pages.filter(function (x) { return x.no === page; })[0], fs = Math.max(12, Math.round(p.width / 22));
      (task.others || []).forEach(function (o) {
        o.entry.annotations.filter(function (a) { return a.page === page; }).forEach(function (a) { drawMark(g, a, fs, "r-" + o.entry.role, "·"); });
      });
      task.annotations.forEach(function (a, i) {
        if (a.page !== page) return;
        if (a.kind === "note") n++;
        drawMark(g, a, fs, "r-" + task.role, n);
      });
    });
    n = 0;
    task.annotations.forEach(function (a, i) {
      var li = el("li", null, "page " + a.page + ": " + (a.kind === "note" ? "note " + (++n) + " — " + a.text : a.kind));
      var b = el("button", "btn ghost small", "Remove"); b.type = "button"; b.setAttribute("aria-label", "Remove this annotation");
      b.addEventListener("click", function () { task.annotations.splice(i, 1); drawAnnotations(); saveDraft(); });
      li.appendChild(b); list.appendChild(li);
    });
  }

  function moderatorPanel(m) {
    var box = el("div", "modpanel");
    box.appendChild(el("h4", null, "The two markings"));
    task.others = [];
    [["Evaluator 1", m.first], ["Evaluator 2", m.second]].forEach(function (pair) {
      var e = pair[1];
      if (!e) return;
      task.others.push({ entry: e });
      box.appendChild(el("p", "by", pair[0] + " (" + evName(e.evaluatorId) + "): " + (e.attempted ? fmt(e.scores.reduce(function (s, x) { return s + x.awarded; }, 0)) : "not attempted")));
      var ul = el("ul", "rubric");
      e.scores.forEach(function (s) { ul.appendChild(el("li", null, s.name + ": " + fmt(s.awarded) + " / " + fmt(s.max))); });
      box.appendChild(ul);
      if (e.feedback) box.appendChild(el("p", "pre", e.feedback));
    });
    if (m.second) box.appendChild(el("p", "warnline", "Difference " + fmt(m.gap) + "; moderation is needed when it is " + m.tolerance + "."));
    box.appendChild(el("p", "hint", "Their marks are drawn faintly on the page. Your decision replaces both and needs a reason."));
    return box;
  }

  function submitTask(own) {
    var attempted = byId("tk-attempted").checked, scores = {}, bad = null;
    if (attempted) {
      task.form.querySelectorAll("[data-crit]").forEach(function (i) {
        if (i.value.trim() === "") return; // the server names the criterion left blank
        var v = parseMarks(i.value);
        if (v === null) bad = "\"" + i.value + "\" is not a mark.";
        scores[i.dataset.crit] = v;
      });
    }
    if (bad) { fail(bad); return; }
    var reason = byId("tk-reason");
    api("POST", "api/assess", {
      bookletId: task.bookletId, questionId: task.questionId, evaluatorId: task.evaluatorId, role: task.role,
      attempted: attempted, scores: scores, feedback: byId("tk-feedback").value, annotations: task.annotations,
      supersedes: own ? own.seq : 0, reason: reason ? reason.value : ""
    }).then(function (e) {
      try { localStorage.removeItem(draftKey()); } catch (x) { /* nothing to clear */ }
      flash("Recorded as entry " + e.seq + ": " + (e.attempted ? fmt(e.scores.reduce(function (s, x) { return s + x.awarded; }, 0)) : "not attempted") + " of " + fmt(task.meta.max) + ".", "ok");
      renders.evaluate();
    }).catch(fail);
  }

  /* ---------- results ---------- */
  renders.results = function () {
    var tid = byId("rs-test").value, body = clear(byId("rs-body")), drift = clear(byId("rs-drift"));
    byId("rs-csv").href = "api/marks.csv?test=" + encodeURIComponent(tid);
    var still = latest("results");
    if (!tid) { body.appendChild(el("p", "empty", "No tests yet.")); return; }
    api("GET", "api/results?test=" + encodeURIComponent(tid)).then(function (r) {
      if (!still()) return;
      if (!r.results.length) body.appendChild(el("p", "empty", "No live booklets for this test yet."));
      var mods = [];
      r.results.forEach(function (res) {
        var card = el("div", "rescard");
        var head = el("div", "reshead");
        head.appendChild(el("strong", null, "Roll " + res.roll + (res.name ? " · " + res.name : "")));
        head.appendChild(el("span", "restotal " + (res.complete ? "ok" : "pending"),
          res.complete ? "Final " + fmt(res.finalTotal) + " / " + fmt(res.max) : "Not final · so far " + fmt(res.finalTotal) + " / " + fmt(res.max)));
        var a = el("a", null, "Annotated copy"); a.href = "copy/" + res.bookletId; head.appendChild(a);
        card.appendChild(head);
        var chips = el("ul", "answers");
        res.answers.forEach(function (ans) {
          var li = el("li");
          li.appendChild(el("span", "qno", "Q" + ans.no));
          li.appendChild(chip(ans.state));
          if (ans.outcome) li.appendChild(el("span", "mk", (ans.outcome.attempted ? fmt(ans.outcome.total) : "not attempted") + " · " + ans.outcome.basis));
          else if (ans.first && ans.second) li.appendChild(el("span", "mk", fmt(ans.first.scores.reduce(function (s, x) { return s + x.awarded; }, 0)) + " vs " + fmt(ans.second.scores.reduce(function (s, x) { return s + x.awarded; }, 0))));
          if (ans.state === "needs-moderation") mods.push("roll " + res.roll + " question " + ans.no);
          chips.appendChild(li);
        });
        card.appendChild(chips);
        if (!res.complete) {
          var ul = el("ul", "problems");
          res.problems.forEach(function (p) { ul.appendChild(el("li", null, p)); });
          card.appendChild(ul);
        }
        body.appendChild(card);
      });
      if (mods.length) {
        body.insertBefore(el("p", "warnline", mods.length + " answers wait for the moderator (" + (evName(r.test.moderator) || "nobody is named: set one under Tests") + "), who opens Evaluate and chooses themselves: " + mods.join("; ") + "."), body.firstChild);
      }
      if (!r.drift.length) { drift.appendChild(el("p", "empty", "No answers have been double-marked yet.")); return; }
      var wrap = el("div", "tablewrap"); wrap.tabIndex = 0;
      var tb = el("table", "breakdown stack"), th = el("thead"), tr = el("tr");
      ["Evaluator", "Shared answers", "Mean difference", "Beyond tolerance"].forEach(function (h, i) { tr.appendChild(el("th", i ? "num" : null, h)); });
      th.appendChild(tr); tb.appendChild(th);
      var tbody = el("tbody");
      r.drift.forEach(function (d) {
        var row = el("tr");
        [["Evaluator", d.name], ["Shared answers", d.pairs + (d.enough ? "" : " (too few)")], ["Mean difference", d.meanDiff + " marks"], ["Beyond tolerance", d.overTol]].forEach(function (c, i) {
          var td = el("td", i ? "num" : null, c[1]); td.setAttribute("data-l", c[0]); row.appendChild(td);
        });
        tbody.appendChild(row);
      });
      tb.appendChild(tbody); wrap.appendChild(tb); drift.appendChild(wrap);
    }).catch(fail);
  };
  byId("rs-test").addEventListener("change", renders.results);

  /* ---------- analytics ---------- */
  function lineTable(title, lines, kind) {
    var box = el("div");
    box.appendChild(el("h3", "sub", title));
    if (!lines.length) { box.appendChild(el("p", "empty", "Nothing yet.")); return box; }
    var wrap = el("div", "tablewrap"); wrap.tabIndex = 0;
    var tb = el("table", "breakdown stack"), th = el("thead"), tr = el("tr");
    [kind, "Marks", "Share", "Batch share", "Reading"].forEach(function (h, i) { tr.appendChild(el("th", i && i < 4 ? "num" : null, h)); });
    th.appendChild(tr); tb.appendChild(th);
    var tbody = el("tbody");
    lines.forEach(function (l) {
      var row = el("tr" , l.weakest ? "weak" : null);
      var reading = l.weakest ? "weakest area" : !l.judgeable ? "too few final answers to judge" : "—";
      if (l.pending) reading += " · " + l.pending + " not final yet, left out";
      if (l.notAttempted) reading += " · " + l.notAttempted + " not attempted";
      if (l.spellings.length > 1) reading += " · typed as: " + l.spellings.map(function (s) { return "\"" + s + "\""; }).join(", ");
      [[kind, l.label], ["Marks", fmt(l.scored) + " / " + fmt(l.max) + " in " + l.questions], ["Share", pct(l.percent10)],
        ["Batch share", pct(l.cohort10) + " in " + l.cohortN], ["Reading", reading]].forEach(function (c, i) {
        var td = el("td", i && i < 4 ? "num" : null, c[1]); td.setAttribute("data-l", c[0]); row.appendChild(td);
      });
      tbody.appendChild(row);
    });
    tb.appendChild(tbody); wrap.appendChild(tb); box.appendChild(wrap);
    return box;
  }
  renders.analytics = function () {
    var sid = byId("an-student").value, body = clear(byId("an-body"));
    var still = latest("analytics");
    if (!sid) { body.appendChild(el("p", "empty", "No students yet.")); return; }
    api("GET", "api/analytics?student=" + encodeURIComponent(sid)).then(function (a) {
      if (!still()) return;
      body.appendChild(el("p", "hint", a.booklets + " live booklets. " + a.note));
      body.appendChild(lineTable("By topic", a.topics, "Topic"));
      body.appendChild(lineTable("By rubric criterion, across questions", a.criteria, "Criterion"));
    }).catch(fail);
  };
  byId("an-student").addEventListener("change", renders.analytics);

  load().then(function () { show("overview"); }).catch(fail);
})();
