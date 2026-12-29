/* NAPS Apprentice Stipend Manager — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out itself, so there is no second copy of
 * the stipend arithmetic to drift. Everything typed by the operator goes into
 * the page with textContent, never as markup. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function val(id) { return byId(id).value.trim(); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* Rupees as the server writes them ("8200.50") shown with Indian grouping. */
  function inr(text) {
    var s = String(text || "0.00"), neg = s.charAt(0) === "-";
    if (neg) s = s.slice(1);
    var parts = s.split("."), whole = parts[0], frac = parts[1] || "00";
    var grouped = whole;
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), groups = [];
      while (head.length > 2) { groups.unshift(head.slice(-2)); head = head.slice(0, -2); }
      if (head) groups.unshift(head);
      grouped = groups.join(",") + "," + tail;
    }
    return (neg ? "-" : "") + "₹" + grouped + "." + frac;
  }

  /* A percentage typed as text, to basis points, without floating point. */
  function percentToBP(text) {
    var s = String(text).trim();
    if (!/^\d{1,3}(\.\d{1,2})?$/.test(s)) throw new Error("\"" + text + "\" is not a percentage like 10 or 12.5");
    var parts = s.split("."), frac = (parts[1] || "") + "00";
    return parseInt(parts[0], 10) * 100 + parseInt(frac.slice(0, 2), 10);
  }
  function bpToPercent(bp) {
    var whole = Math.floor(bp / 100), frac = bp % 100;
    return frac ? whole + "." + (frac < 10 ? "0" : "") + frac : String(whole);
  }

  var state = null;

  /* ---------- tabs ---------- */
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + button.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    // "Today" is taken fresh each time a section opens, never kept from page load.
    load().then(function () {
      if (name === "claim") runClaim();
      if (name === "history") drawLog();
      if (name === "record") preview();
    }).catch(fail);
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- state ---------- */
  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("broken").hidden = !s.broken;
      byId("broken").textContent = s.broken ? "The history does not verify: " + s.broken + ". Nothing can be added until you restore your backup of " + s.dataFile + "." : "";
      byId("draft-banner").hidden = s.confirmed;
      byId("data-file").textContent = s.dataFile + "\n" + s.entries + " entries";
      byId("packet-notice").textContent = s.packetNotice;
      if (!byId("claim-month").value) byId("claim-month").value = s.lastMonth;
      if (!byId("m-month").value) byId("m-month").value = s.lastMonth;
      fillCategories();
      fillApprenticeSelect();
      drawApprentices();
      drawParams();
      drawConfirm();
    });
  }

  function fillCategories() {
    var select = byId("c-cat"), keep = select.value;
    clear(select);
    var none = el("option", null, "Choose the category");
    none.value = "";
    select.appendChild(none);
    state.categories.forEach(function (c) {
      var o = el("option", null, c.label);
      o.value = c.code;
      select.appendChild(o);
    });
    select.value = keep;
  }

  function fillApprenticeSelect() {
    var select = byId("m-contract"), keep = select.value;
    clear(select);
    var none = el("option", null, state.contracts.length ? "Choose an apprentice" : "Add an apprentice first");
    none.value = "";
    select.appendChild(none);
    state.contracts.forEach(function (c) {
      var o = el("option", null, c.contract.name + " · " + c.contract.apprenticeId + " · " + c.contract.trade);
      o.value = String(c.root);
      select.appendChild(o);
    });
    select.value = keep;
  }

  /* ---------- claim month ---------- */
  function runClaim() {
    var month = val("claim-month");
    byId("claim-csv").href = "api/claim.csv?month=" + encodeURIComponent(month);
    if (!month) return;
    api("GET", "api/claim?month=" + encodeURIComponent(month)).then(drawClaim).catch(fail);
  }

  function stat(label, value, tone) {
    var c = el("div", "c" + (tone ? " " + tone : ""));
    c.appendChild(el("div", "n", value));
    c.appendChild(el("div", "l", label));
    return c;
  }

  function drawClaim(c) {
    var host = byId("claim-body");
    clear(host);
    var tone = c.rows.length === 0 ? "unknown" : (c.heldBack ? "no" : "yes");
    var box = el("div", "verdict " + tone);
    box.appendChild(el("p", "k", "Claim month " + c.month + (c.draft ? " · DRAFT" : "")));
    var head;
    if (c.rows.length === 0) head = "No apprentice's contract covers " + c.month + ".";
    else if (c.heldBack) head = c.heldBack + " of " + c.rows.length + " apprentices held back: evidence incomplete";
    else head = "All " + c.rows.length + " apprentices have every piece of evidence this tool checks";
    box.appendChild(el("p", "v", head));
    var sub = [];
    if (!c.monthOver) sub.push("This month has not ended yet.");
    if (c.windowSet) {
      sub.push(c.windowDaysOut >= 0 ? "Your claim window closes on " + c.windowCloses + ", in " + c.windowDaysOut + " days." : "Your claim window closed on " + c.windowCloses + ", " + (-c.windowDaysOut) + " days ago.");
    } else {
      sub.push("No claim window is set: enter the deadline the portal shows under Rates & rules. This tool cannot tell you whether you are in time.");
    }
    if (c.draft) sub.push("DRAFT: the figures are not confirmed.");
    box.appendChild(el("p", "sub", sub.join(" ")));
    host.appendChild(box);

    var counts = el("div", "counts");
    counts.appendChild(stat("Ready", c.ready, "green"));
    counts.appendChild(stat("Held back", c.heldBack, c.heldBack ? "red" : ""));
    counts.appendChild(stat("Govt share expected by DBT", inr(c.govExpected), "green"));
    counts.appendChild(stat("Govt share held back", inr(c.govHeld), c.govHeld !== "0.00" ? "red" : ""));
    counts.appendChild(stat("Past confirmed scheme end", inr(c.govUnconfirmed), c.govUnconfirmed !== "0.00" ? "amber" : ""));
    counts.appendChild(stat("Establishment share unpaid", inr(c.shortfallTotal), c.shortfallTotal !== "0.00" ? "red" : ""));
    host.appendChild(counts);

    c.rows.forEach(function (a) { host.appendChild(drawRow(a, c.lookAlikes[a.contract])); });
  }

  function drawRow(a, alike) {
    var card = el("article", "row-card " + (a.complete ? "ok" : "held"));
    var top = el("div", "row-top");
    top.appendChild(el("span", "chip " + (a.complete ? "green" : "red"), a.complete ? "ready" : "held back"));
    top.appendChild(el("strong", "who", a.name));
    top.appendChild(el("span", "mono", a.apprenticeId + (a.contractNo ? " · contract " + a.contractNo : "")));
    card.appendChild(top);
    if (alike && alike.length) card.appendChild(el("p", "alike", "Look-alike name: " + alike.join(", ") + ". Check these are different people before claiming for both."));

    var dl = el("dl", "figs");
    function fig(k, v) { dl.appendChild(el("dt", null, k)); dl.appendChild(el("dd", null, v)); }
    fig("Days", a.minimumError ? "—" : a.payableDays + " payable of " + a.contractDays + " contract days (" + a.daysInMonth + " in month)");
    fig("Training year", (a.trainingYears || []).join(" and ") || "—");
    fig("Prescribed minimum", a.minimumError ? "not worked out" : inr(a.minimum));
    fig("Government share", govText(a));
    fig("Establishment share due", inr(a.establishmentDue));
    fig("Paid", a.recorded ? inr(a.paid) + (a.paidOn ? " on " + a.paidOn : "") : "nothing recorded");
    card.appendChild(dl);
    if (a.working) card.appendChild(el("p", "working", a.working));

    var ul = el("ul", "checklist");
    a.checks.forEach(function (ch) {
      var li = el("li", ch.ok ? "ok" : (ch.block ? "bad" : "warn"));
      li.appendChild(el("span", "mark", ch.ok ? "✓" : (ch.block ? "✗" : "!")));
      var body = el("span", "body");
      body.appendChild(el("span", "what", ch.label + (ch.ok ? "" : ch.block ? " — holds this apprentice back" : " — check")));
      if (ch.detail) body.appendChild(el("span", "detail", ch.detail));
      body.appendChild(el("span", "rule", ch.rule));
      li.appendChild(body);
      ul.appendChild(li);
    });
    card.appendChild(ul);
    if (a.govReasons && a.govReasons.length) card.appendChild(el("p", "alike", a.govReasons.join(" ")));
    if (a.corrected) card.appendChild(el("p", "working", "This month has been corrected; the history keeps every version (entry " + a.recordSeq + " is current)."));

    var acts = el("div", "btnrow");
    var go = el("button", "btn ghost", a.recorded ? "Correct this month" : "Record this month");
    go.type = "button";
    go.addEventListener("click", function () {
      byId("m-contract").value = String(a.contract);
      byId("m-month").value = a.month;
      clearMonthFields();
      show("record");
    });
    acts.appendChild(go);
    card.appendChild(acts);
    return card;
  }

  function govText(a) {
    switch (a.govStatus) {
      case "expected": return inr(a.govShare) + " by DBT to the apprentice" + (a.complete ? "" : ", once the evidence is complete");
      case "not-confirmed": return inr(a.govShare) + " NOT confirmed: past the last confirmed scheme date";
      case "not-eligible": return "none: " + a.govReasons.join(" ");
      default: return "not worked out";
    }
  }

  byId("claim-run").addEventListener("click", runClaim);
  byId("claim-month").addEventListener("change", runClaim);
  byId("claim-print").addEventListener("click", function () { window.print(); });

  /* ---------- apprentices ---------- */
  function drawApprentices() {
    var host = byId("apprentice-list");
    clear(host);
    byId("apprentice-empty").hidden = state.contracts.length > 0;
    state.contracts.forEach(function (cs) {
      var c = cs.contract;
      var card = el("article", "row-card");
      var top = el("div", "row-top");
      top.appendChild(el("strong", "who", c.name));
      top.appendChild(el("span", "mono", c.apprenticeId));
      if (!c.contractNo) top.appendChild(el("span", "chip red", "contract not registered"));
      if (c.scheme !== "naps") top.appendChild(el("span", "chip", "no scheme"));
      if (!c.firstTraining) top.appendChild(el("span", "chip amber", "not first training"));
      if (!c.dbtReady && c.scheme === "naps") top.appendChild(el("span", "chip amber", "DBT account not checked"));
      card.appendChild(top);
      card.appendChild(el("p", "working", c.trade + (c.tradeCode ? " (" + c.tradeCode + ")" : "") + " · " + cs.categoryLabel + " · " + c.start + " to " + c.end + " · " + c.sanctionedMonths + " months sanctioned" + (c.contractNo ? " · contract " + c.contractNo + " registered " + c.registeredOn : "")));
      if (cs.lookAlikes.length) card.appendChild(el("p", "alike", "Look-alike name: " + cs.lookAlikes.join(", ") + "."));
      var tl = el("ol", "timeline");
      var bad = 0;
      cs.timeline.forEach(function (m) {
        var li = el("li", "m " + m.status);
        li.appendChild(el("span", "mm", m.month));
        li.appendChild(el("span", "ms", { complete: "ready", incomplete: m.problems + " missing", missing: "nothing recorded", "in-progress": "in progress" }[m.status]));
        if (m.status === "incomplete" || m.status === "missing") bad++;
        tl.appendChild(li);
      });
      card.appendChild(el("p", "tl-sum " + (bad ? "bad" : ""), bad ? bad + " ended month" + (bad > 1 ? "s" : "") + " not ready to claim" : "Every ended month is ready"));
      card.appendChild(tl);
      if (cs.versions.length > 1) card.appendChild(el("p", "working", "Corrected " + (cs.versions.length - 1) + " time(s); entries " + cs.versions.join(", ") + "."));
      var acts = el("div", "btnrow");
      var fix = el("button", "btn ghost", "Correct the contract");
      fix.type = "button";
      fix.addEventListener("click", function () { startCorrectContract(cs); });
      acts.appendChild(fix);
      card.appendChild(acts);
      host.appendChild(card);
    });
  }

  function startCorrectContract(cs) {
    var c = cs.contract;
    byId("c-supersedes").value = String(cs.currentSeq);
    byId("c-id").value = c.apprenticeId; byId("c-name").value = c.name; byId("c-no").value = c.contractNo;
    byId("c-reg").value = c.registeredOn; byId("c-trade").value = c.trade; byId("c-tradecode").value = c.tradeCode;
    byId("c-cat").value = c.category; byId("c-start").value = c.start; byId("c-end").value = c.end;
    byId("c-months").value = String(c.sanctionedMonths); byId("c-scheme").value = c.scheme;
    byId("c-first").checked = c.firstTraining; byId("c-dbt").checked = c.dbtReady; byId("c-note").value = c.note;
    byId("c-reason").value = "";
    byId("c-reason-field").hidden = false; byId("c-cancel").hidden = false;
    byId("c-save").textContent = "Save the correction";
    byId("contract-heading").textContent = "Correct the contract of " + c.name;
    byId("contract-heading").scrollIntoView({ block: "start" });
  }

  function resetContractForm() {
    byId("contract-form").reset();
    byId("c-supersedes").value = "0";
    byId("c-reason-field").hidden = true; byId("c-cancel").hidden = true;
    byId("c-save").textContent = "Add the contract";
    byId("contract-heading").textContent = "Add a contract";
  }
  byId("c-cancel").addEventListener("click", resetContractForm);

  byId("contract-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var months = parseInt(val("c-months"), 10);
    var body = {
      supersedes: parseInt(byId("c-supersedes").value, 10) || 0,
      reason: val("c-reason"),
      contract: {
        apprenticeId: val("c-id"), name: val("c-name"), contractNo: val("c-no"), registeredOn: val("c-reg"),
        trade: val("c-trade"), tradeCode: val("c-tradecode"), category: byId("c-cat").value,
        start: val("c-start"), end: val("c-end"), sanctionedMonths: isNaN(months) ? 0 : months,
        scheme: byId("c-scheme").value, firstTraining: byId("c-first").checked, dbtReady: byId("c-dbt").checked, note: val("c-note")
      }
    };
    api("POST", "api/contract", body).then(function (e) {
      resetContractForm();
      return load().then(function () { flash("Saved as entry " + e.seq + ".", "ok"); });
    }).catch(fail);
  });

  /* ---------- record a month ---------- */
  var monthFields = ["m-leave", "m-att", "m-paid", "m-paidon", "m-mode", "m-ref", "m-proof", "m-reason"];
  function clearMonthFields() {
    monthFields.forEach(function (id) { byId(id).value = ""; }); // leave empty, so the next preview reads the saved record, not a typed guess
    byId("m-supersedes").value = "0";
    byId("m-reason-field").hidden = true;
    byId("m-save").textContent = "Save the month";
  }

  // When the apprentice or the month changes, every field that belonged to the
  // old choice is cleared, then filled again only from that month's own record.
  function preview() {
    var root = byId("m-contract").value, month = val("m-month");
    var host = byId("m-preview"), existing = byId("m-existing");
    clear(host); clear(existing);
    if (!root || !month) return;
    var q = "api/assess?contract=" + encodeURIComponent(root) + "&month=" + encodeURIComponent(month);
    if (/^\d+$/.test(val("m-leave"))) q += "&leave=" + val("m-leave");
    api("GET", q).then(function (a) {
      clear(host); clear(existing);
      if (a.recorded) {
        var leave = byId("m-leave");
        if (byId("m-supersedes").value !== String(a.recordSeq)) {
          // Pre-fill from the record, in the same form the server reads back.
          leave.value = String(a.unauthorised); byId("m-att").value = a.attendanceRef; byId("m-paid").value = a.paid;
          byId("m-paidon").value = a.paidOn; byId("m-mode").value = a.mode; byId("m-ref").value = a.paymentRef; byId("m-proof").value = a.proofRef;
          byId("m-supersedes").value = String(a.recordSeq);
          preview(); // once more, so the figures shown are for the saved leave just filled in
          return;
        }
        byId("m-reason-field").hidden = false;
        byId("m-save").textContent = "Save the correction";
        existing.appendChild(el("p", "banner warn", a.month + " is already recorded for " + a.name + " (entry " + a.recordSeq + "). Saving records a correction beside it; the original stays in the history."));
      } else if (byId("m-supersedes").value !== "0") {
        clearMonthFields();
      }
      var box = el("div", "result-primary");
      if (a.minimumError) {
        box.appendChild(el("p", "k", "Minimum stipend"));
        box.appendChild(el("p", "bad-text", a.minimumError));
      } else {
        box.appendChild(el("p", "k", "Prescribed minimum for " + a.month + " · training year " + a.trainingYears.join(" and ")));
        box.appendChild(el("p", "v", inr(a.minimum)));
        box.appendChild(el("p", "working", a.working + "."));
        box.appendChild(el("p", "working", "Establishment pays at least " + inr(a.establishmentDue) + ". Government share: " + govText(a) + ". Pay by " + a.payBy + "."));
        if (a.govStatus === "not-confirmed") box.appendChild(el("p", "bad-text", "If NAPS support has lapsed, the establishment owes the full " + inr(a.fullDue) + " itself (G.S.R. 610(E), Format-1 stipend note). Check the apprenticeship portal before paying less."));
      }
      host.appendChild(box);
    }).catch(fail);
  }
  byId("m-contract").addEventListener("change", function () { clearMonthFields(); preview(); });
  byId("m-month").addEventListener("change", function () { clearMonthFields(); preview(); });
  byId("m-leave").addEventListener("change", preview);

  byId("month-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var leave = parseInt(val("m-leave") || "0", 10); // empty means none
    var body = {
      supersedes: parseInt(byId("m-supersedes").value, 10) || 0,
      reason: val("m-reason"),
      record: {
        contract: parseInt(byId("m-contract").value, 10) || 0, month: val("m-month"),
        unauthorisedLeave: isNaN(leave) ? -1 : leave, attendanceRef: val("m-att"),
        paid: val("m-paid"), paidOn: val("m-paidon"), mode: byId("m-mode").value,
        paymentRef: val("m-ref"), proofRef: val("m-proof")
      }
    };
    if (!body.record.contract) { flash("Choose an apprentice first.", "bad"); return; }
    api("POST", "api/month", body).then(function (e) {
      byId("m-supersedes").value = "0";
      return load().then(function () {
        preview();
        flash("Saved as entry " + e.seq + (e.supersedes ? ", correcting entry " + e.supersedes : "") + ".", "ok");
      });
    }).catch(fail);
  });

  /* ---------- rates & rules ---------- */
  var editingTables = null;
  function drawParams() {
    var p = state.params;
    editingTables = p.rateSets.map(function (t) { return { from: t.from, amounts: Object.assign({}, t.amounts), source: t.source }; });
    drawTables();
    byId("p-y2").value = bpToPercent(p.year2Bp);
    byId("p-y3").value = bpToPercent(p.year3Bp);
    byId("p-y3mode").value = p.year3OnYear2 ? "compound" : "table";
    byId("p-share").value = bpToPercent(p.govShareBp);
    byId("p-cap").value = p.govShareCap;
    byId("p-end").value = p.schemeEnd;
    byId("p-payby").value = String(p.payByDay);
    byId("p-window").value = String(p.claimWindowDays);
    var s = state.sources;
    byId("src-rates").textContent = "Source: " + s.Rates;
    byId("src-increase").textContent = "Source: " + s.Increase;
    byId("src-share").textContent = "Source: " + s.GovShare;
    byId("src-end").textContent = "Scheme end: " + s.SchemeEnd;
    byId("src-payby").textContent = "Pay-by day: " + s.PayBy;
    byId("src-window").textContent = "Claim window: " + s.Window;
  }

  function drawTables() {
    var host = byId("rate-tables");
    clear(host);
    editingTables.forEach(function (t, ti) {
      var box = el("fieldset", "ratebox");
      box.appendChild(el("legend", null, "Table in force from"));
      var f = el("div", "field");
      var lab = el("label", null, "In force from");
      lab.htmlFor = "t" + ti + "-from";
      var inp = el("input"); inp.type = "date"; inp.id = "t" + ti + "-from"; inp.value = t.from;
      inp.addEventListener("change", function () { t.from = inp.value; });
      var wrap = el("div", "inp"); wrap.appendChild(inp);
      f.appendChild(lab); f.appendChild(wrap); box.appendChild(f);
      state.categories.forEach(function (c, ci) {
        var row = el("div", "field");
        var l = el("label", null, c.label);
        l.htmlFor = "t" + ti + "-c" + ci;
        var i = el("input"); i.type = "text"; i.inputMode = "decimal"; i.id = "t" + ti + "-c" + ci;
        i.value = t.amounts[c.code] || "";
        i.addEventListener("change", function () { t.amounts[c.code] = i.value.trim(); });
        var w = el("div", "inp"); w.appendChild(i);
        row.appendChild(l); row.appendChild(w); box.appendChild(row);
      });
      host.appendChild(box);
    });
  }

  byId("p-add-table").addEventListener("click", function () {
    editingTables.push({ from: "", amounts: {}, source: "added by the operator" });
    drawTables();
  });

  byId("params-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var params;
    try {
      params = {
        rateSets: editingTables.map(function (t) { return { from: t.from, amounts: t.amounts, source: t.source }; }),
        year2Bp: percentToBP(val("p-y2")), year3Bp: percentToBP(val("p-y3")),
        year3OnYear2: byId("p-y3mode").value === "compound",
        govShareBp: percentToBP(val("p-share")), govShareCap: val("p-cap"),
        schemeEnd: val("p-end"), payByDay: parseInt(val("p-payby"), 10) || 0,
        claimWindowDays: parseInt(val("p-window") || "0", 10)
      };
    } catch (e) { fail(e); return; }
    api("POST", "api/params", { reason: val("p-reason"), params: params }).then(function (out) {
      byId("p-reason").value = "";
      return load().then(function () {
        var msg = "Figures saved as entry " + out.entry.seq + ". The confirmation has lapsed: check and confirm them again.";
        if (out.affected.length) msg += " Months recorded under the old figures whose minimum changes: " + out.affected.join("; ") + ".";
        flash(msg, "ok");
      });
    }).catch(fail);
  });

  function drawConfirm() {
    var host = byId("confirm-state");
    clear(host);
    host.appendChild(el("p", state.confirmed ? "banner ok" : "banner warn",
      state.confirmed ? "Confirmed by " + state.confirmedBy + " (entry " + state.confirmSeq + "). Figures " + state.fingerprint + "."
        : "Not confirmed. Figures " + state.fingerprint + (state.confirmedBy ? "; an earlier confirmation by " + state.confirmedBy + " lapsed when a figure changed." : ".")));
    var checks = byId("confirm-checks");
    clear(checks);
    byId("confirm-form").hidden = state.confirmed;
    var p = state.params;
    var items = p.rateSets.map(function (t) { return "The minimum-stipend table in force from " + t.from; });
    items.push("Increases: " + bpToPercent(p.year2Bp) + "% in year 2, " + bpToPercent(p.year3Bp) + "% in year 3 on the " + (p.year3OnYear2 ? "second-year amount" : "table amount"));
    items.push("Government share " + bpToPercent(p.govShareBp) + "% up to " + inr(p.govShareCap) + " a month, paid by DBT");
    items.push("NAPS support confirmed until " + p.schemeEnd);
    items.push("Stipend paid by day " + p.payByDay + " of the next month");
    items.push(p.claimWindowDays ? "Claim window " + p.claimWindowDays + " days after the month ends" : "No claim window set (I accept that no deadline is shown)");
    items.forEach(function (text, i) {
      var l = el("label");
      var c = el("input"); c.type = "checkbox"; c.id = "cf-" + i; c.className = "cf";
      l.appendChild(c); l.appendChild(document.createTextNode(" " + text));
      checks.appendChild(l);
    });
  }

  byId("confirm-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var boxes = Array.prototype.slice.call(document.querySelectorAll(".cf"));
    if (boxes.some(function (b) { return !b.checked; })) { flash("Tick every figure once you have checked it.", "bad"); return; }
    api("POST", "api/confirm", { by: val("confirm-by"), fingerprint: state.fingerprint }).then(function () {
      return load().then(function () { flash("Figures confirmed. Claim months are no longer marked DRAFT.", "ok"); });
    }).catch(fail);
  });

  /* ---------- history ---------- */
  var kindLabel = { contract: "Contract", month: "Month", params: "Figures changed", confirm: "Figures confirmed" };
  function drawLog() {
    api("GET", "api/log").then(function (out) {
      var v = byId("verify");
      clear(v);
      v.appendChild(el("p", out.breaksAt < 0 ? "banner ok" : "banner bad",
        out.breaksAt < 0 ? "All " + out.entries.length + " entries verify: none has been changed, and none is missing before the last. Entries cut off the end would not show here: compare the count with your backup." : "The chain breaks at entry " + (out.breaksAt + 1) + ": " + out.why + "."));
      var host = byId("log-list");
      clear(host);
      if (!out.entries.length) { host.appendChild(el("p", "empty", "Nothing recorded yet.")); return; }
      out.entries.slice().reverse().forEach(function (e) {
        var item = el("article", "log-item" + (out.breaksAt >= 0 && e.seq - 1 >= out.breaksAt ? " broken" : ""));
        var top = el("div", "row-top");
        top.appendChild(el("span", "chip", "#" + e.seq));
        top.appendChild(el("strong", null, (kindLabel[e.kind] || e.kind) + (e.supersedes ? " (corrects #" + e.supersedes + ")" : "")));
        top.appendChild(el("span", "mono", "recorded " + e.recordedAt.replace("T", " ").slice(0, 19) + " UTC"));
        item.appendChild(top);
        if (e.reason) item.appendChild(el("p", "working", "Reason: " + e.reason));
        item.appendChild(el("p", "working", summary(e)));
        item.appendChild(el("p", "hash", "hash " + e.hash.slice(0, 16) + "…"));
        host.appendChild(item);
      });
    }).catch(fail);
  }

  function summary(e) {
    var b;
    try { b = JSON.parse(e.body); } catch (x) { return "this entry cannot be read"; }
    if (e.kind === "contract") return b.name + " · " + b.apprenticeId + " · " + b.trade + " · " + b.start + " to " + b.end;
    if (e.kind === "month") {
      var who = "";
      state.contracts.forEach(function (c) { if (c.root === b.contract) who = c.contract.name + " · "; });
      return who + b.month + " · leave " + b.unauthorisedLeave + " · paid " + inr(b.paid) + (b.paidOn ? " on " + b.paidOn : "") + " · minimum when recorded " + inr(b.minimumAtRecording);
    }
    if (e.kind === "confirm") return "by " + b.by + " · figures " + b.fingerprint;
    return "figures changed";
  }

  load().then(runClaim).catch(fail);
})();
