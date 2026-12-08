// Kleine Helfer ohne Abhängigkeiten (CSP: nur Skripte von der eigenen Domain).
(function () {
  "use strict";

  // Smartphone: Hauptnavigation hinter dem Menü-Knopf (ohne JavaScript bleibt sie sichtbar, siehe app.css)
  document.documentElement.classList.add("js");
  var navToggle = document.querySelector(".nav-toggle");
  if (navToggle) {
    var setNav = function (open) {
      document.body.classList.toggle("nav-open", open);
      navToggle.setAttribute("aria-expanded", open ? "true" : "false");
      navToggle.setAttribute("aria-label", open ? "Menü schließen" : "Menü öffnen");
    };
    navToggle.addEventListener("click", function () { setNav(!document.body.classList.contains("nav-open")); });
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && document.body.classList.contains("nav-open")) { setNav(false); navToggle.focus(); }
    });
    document.querySelectorAll("#main-nav a").forEach(function (a) { a.addEventListener("click", function () { setNav(false); }); });
  }

  // Bestätigungsdialoge
  document.addEventListener("click", function (e) {
    var el = e.target.closest("[data-confirm]");
    if (el && !window.confirm(el.getAttribute("data-confirm"))) {
      e.preventDefault();
      e.stopPropagation();
    }
  }, true);

  // Ganze Tabellenzeile klickbar
  document.addEventListener("click", function (e) {
    var row = e.target.closest("tr[data-href]");
    if (!row || e.target.closest("a,button,input,select,textarea,form")) return;
    window.location = row.getAttribute("data-href");
  });

  // Beleg: Netto und Steuer aus Brutto und Steuersatz
  var gross = document.getElementById("r-gross");
  if (gross) {
    var rate = document.getElementById("r-rate"), tax = document.getElementById("r-tax"), net = document.getElementById("r-net");
    var cat = document.getElementById("r-category");
    var num = function (v) {
      v = (v || "").replace(/[\s€]/g, "");
      if (v.indexOf(",") >= 0) v = v.replace(/\./g, "").replace(",", ".");
      var n = parseFloat(v);
      return isNaN(n) ? null : Math.round(n * 100);
    };
    var fmt = function (c) { return (c / 100).toFixed(2).replace(".", ","); };
    var manual = tax && tax.value.trim() !== "";
    var calc = function () {
      if (!rate || !net) return;
      var g = num(gross.value), r = num(rate.value) || 0;
      var opt = cat && cat.options[cat.selectedIndex];
      if (opt && opt.getAttribute("data-notax") === "true") r = 0;
      if (g === null) { net.value = ""; return; }
      var t;
      if (manual && num(tax.value) !== null) {
        t = num(tax.value);
      } else {
        var n = Math.round(g * 10000 / (10000 + r));
        t = g - n;
        tax.placeholder = fmt(t);
      }
      net.value = fmt(g - t);
    };
    if (tax) tax.addEventListener("input", function () { manual = tax.value.trim() !== ""; calc(); });
    [gross, rate, cat].forEach(function (el) { if (el) el.addEventListener("input", calc); });
    calc();
    // Angaben zur Abschreibung nur bei Anlagegütern
    var asset = document.getElementById("r-asset");
    if (asset && cat) {
      var toggle = function () {
        var opt = cat.options[cat.selectedIndex];
        asset.hidden = !(opt && opt.getAttribute("data-asset") === "true");
      };
      cat.addEventListener("change", toggle);
      toggle();
    }
  }

  // Diagramme: Tooltip aus data-tip (JSON), per Maus und Tastatur
  var tipEl = null;
  function showTip(hit, x, y) {
    var data;
    try { data = JSON.parse(hit.getAttribute("data-tip")); } catch (err) { return; }
    if (!tipEl) {
      tipEl = document.createElement("div");
      tipEl.className = "viz-tip";
      tipEl.setAttribute("role", "status");
      document.body.appendChild(tipEl);
    }
    tipEl.textContent = "";
    var t = document.createElement("div");
    t.className = "t";
    t.textContent = data.t;
    tipEl.appendChild(t);
    (data.r || []).forEach(function (r) {
      var row = document.createElement("div");
      row.className = "r";
      var k = document.createElement("i");
      k.className = "key line " + (r.c || "none");
      var v = document.createElement("strong");
      v.textContent = r.v;
      var l = document.createElement("span");
      l.textContent = r.l;
      row.appendChild(k); row.appendChild(v); row.appendChild(l);
      tipEl.appendChild(row);
    });
    tipEl.classList.add("on");
    var w = tipEl.offsetWidth, h = tipEl.offsetHeight;
    var left = x + 14, top = y - h - 12;
    if (left + w > window.innerWidth - 8) left = x - w - 14;
    if (top < 8) top = y + 16;
    tipEl.style.left = Math.max(8, left) + "px";
    tipEl.style.top = top + "px";
  }
  function hideTip() { if (tipEl) tipEl.classList.remove("on"); }
  document.addEventListener("pointermove", function (e) {
    var hit = e.target.closest && e.target.closest("[data-tip]");
    if (hit) showTip(hit, e.clientX, e.clientY); else hideTip();
  });
  document.addEventListener("focusin", function (e) {
    if (!e.target.hasAttribute || !e.target.hasAttribute("data-tip")) return;
    var r = e.target.getBoundingClientRect();
    showTip(e.target, r.left + r.width / 2, r.top);
  });
  document.addEventListener("focusout", hideTip);
  window.addEventListener("scroll", hideTip, { passive: true });

  // Zeitraum: freie Auswahl ein-/ausblenden, Voreinstellungen sofort anwenden
  document.querySelectorAll("select[data-period]").forEach(function (sel) {
    var custom = sel.form.querySelector(".custom-range");
    sel.addEventListener("change", function () {
      if (sel.value === "frei") { custom.classList.remove("hidden"); return; }
      sel.form.querySelectorAll(".custom-range input").forEach(function (i) { i.disabled = true; });
      sel.form.submit();
    });
  });

  // Steuerbefreiung: Auswahl setzt den Hinweistext, solange er leer ist oder noch dem vorigen Vorschlag entspricht
  document.querySelectorAll("[data-exempt-select]").forEach(function (sel) {
    var note = sel.form && sel.form.querySelector("[data-exempt-note]");
    if (!note) return;
    var textOf = function (o) { return (o && o.getAttribute("data-text")) || ""; };
    var prev = textOf(sel.selectedOptions[0]);
    sel.addEventListener("change", function () {
      var next = textOf(sel.selectedOptions[0]);
      if (note.value === "" || note.value === prev) note.value = next;
      if (!sel.value) note.value = "";
      prev = next;
    });
  });

  // Schnellsuche: Taste "/" springt ins Suchfeld (nicht, während in ein Feld getippt wird)
  var quick = document.querySelector(".quicksearch input");
  if (quick) document.addEventListener("keydown", function (e) {
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
    var t = e.target, tag = t && t.tagName;
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (t && t.isContentEditable)) return;
    e.preventDefault();
    quick.focus();
    quick.select();
  });

  // Rechnungsformular: beim Kundenwechsel dessen Zahlungsbedingungen (Skonto, Zahlungsziel) übernehmen
  var custSel = document.querySelector('#invoice-form select[name="customer_id"]');
  if (custSel) custSel.addEventListener("change", function () {
    var o = custSel.selectedOptions[0];
    if (!o || !o.value) return;
    var sk = document.querySelector('#invoice-form input[name="skonto"]');
    var sd = document.querySelector('#invoice-form input[name="skonto_days"]');
    var pd = document.querySelector("[data-payment-days]");
    if (sk) sk.value = o.getAttribute("data-skonto") || "";
    if (sd) sd.value = o.getAttribute("data-skonto-days") || "";
    if (pd) pd.textContent = "+" + o.getAttribute("data-payment-days");
  });

  // Rechnungspositionen
  var table = document.getElementById("items");
  if (!table) return;
  var body = table.querySelector("tbody");
  var tpl = document.getElementById("item-template");
  var small = table.getAttribute("data-small-business") === "true";
  var grossBox = document.getElementById("prices-gross");

  function parse(v, dec) {
    v = (v || "").replace(/[\s€]/g, "");
    if (v.indexOf(",") >= 0) v = v.replace(/\./g, "").replace(",", ".");
    var n = parseFloat(v);
    return isNaN(n) ? 0 : Math.round(n * Math.pow(10, dec));
  }
  function roundDiv(a, b) { return a >= 0 ? Math.floor((a + b / 2) / b) : -Math.floor((-a + b / 2) / b); }
  function eur(c) {
    return (c / 100).toLocaleString("de-DE", { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " €";
  }
  var discEl = document.getElementById("discount");
  function recalc() {
    var groups = {}, subtotal = 0;
    body.querySelectorAll("tr").forEach(function (tr) {
      var q = parse(tr.querySelector(".qty").value || "1", 3);
      var p = parse(tr.querySelector(".price").value, 2);
      var rEl = tr.querySelector(".rate"), dEl = tr.querySelector(".disc");
      var r = small || !rEl ? 0 : parse(rEl.value, 2);
      var d = dEl ? parse(dEl.value, 2) : 0;
      // wie money.Line.Amount: Menge × Preis gerundet, davon der Positionsrabatt gerundet abgezogen
      var line = roundDiv(q * p, 1000);
      line -= roundDiv(line * d, 10000);
      var hasContent = tr.querySelector(".desc").value.trim() || tr.querySelector(".price").value.trim();
      tr.querySelector(".line-total").textContent = hasContent ? eur(line) : "";
      if (!hasContent) return;
      subtotal += line;
      groups[r] = (groups[r] || 0) + line;
    });
    var dd = discEl ? parse(discEl.value, 2) : 0;
    var net = 0, tax = 0, gross = 0;
    var grossMode = grossBox && grossBox.checked;
    Object.keys(groups).forEach(function (k) {
      // wie money.Totals bzw. money.TotalsGross: Gesamtrabatt und Steuer je Satz, jeweils gerundet
      var r = Number(k), g = groups[k];
      g -= roundDiv(g * dd, 10000);
      if (grossMode) {
        var t = roundDiv(g * r, 10000 + r);
        tax += t; net += g - t; gross += g;
      } else {
        var t2 = roundDiv(g * r, 10000);
        tax += t2; net += g; gross += g + t2;
      }
    });
    var label = document.querySelector("[data-price-label]");
    if (label) label.textContent = "Einzelpreis " + (grossMode ? "brutto" : "netto");
    var set = function (k, v) { var el = document.querySelector('[data-total="' + k + '"]'); if (el) el.textContent = eur(v); };
    set("net", net); set("tax", tax); set("gross", gross);
    var row = document.querySelector("[data-discount-row]");
    if (row) {
      row.hidden = !dd;
      var dEl2 = document.querySelector('[data-total="discount"]');
      if (dEl2) dEl2.textContent = eur(subtotal - (grossMode ? gross : net));
    }
  }
  function addRow() {
    body.appendChild(tpl.content.cloneNode(true));
    var rows = body.querySelectorAll("tr");
    rows[rows.length - 1].querySelector(".desc").focus();
  }
  document.querySelector("[data-add-row]").addEventListener("click", addRow);
  body.addEventListener("click", function (e) {
    if (!e.target.closest("[data-remove-row]")) return;
    var tr = e.target.closest("tr");
    if (body.querySelectorAll("tr").length > 1) tr.remove();
    else tr.querySelectorAll("input,textarea").forEach(function (i) { if (!i.classList.contains("rate")) i.value = ""; });
    recalc();
  });
  body.addEventListener("input", function (e) {
    if (e.target.classList.contains("desc")) {
      e.target.style.height = "auto";
      e.target.style.height = e.target.scrollHeight + "px";
    }
    recalc();
  });
  body.querySelectorAll(".desc").forEach(function (t) { t.style.height = t.scrollHeight + "px"; });
  if (grossBox) grossBox.addEventListener("change", recalc);
  if (discEl) discEl.addEventListener("input", recalc);

  // Artikel einfügen: Werte in die erste leere Zeile (oder eine neue) kopieren. Der Preis wird wie
  // store.Article.PriceFor in die Preisart des Dokuments umgerechnet (ganze Cent, kaufmännisch gerundet).
  function centsInput(c) {
    var a = Math.abs(c), s = Math.floor(a / 100) + "," + String(a % 100).padStart(2, "0");
    return c < 0 ? "-" + s : s;
  }
  function rateInput(bp) {
    return bp % 100 === 0 ? String(bp / 100) : (Math.floor(bp / 100) + "," + String(bp % 100).padStart(2, "0")).replace(/0$/, "");
  }
  var picker = document.querySelector("[data-article-picker]");
  if (picker) picker.addEventListener("change", function () {
    var o = picker.selectedOptions[0];
    if (!o || !o.value) return;
    var rate = Number(o.getAttribute("data-rate")), price = Number(o.getAttribute("data-price"));
    var docGross = !!(grossBox && grossBox.checked);
    if (!small && (o.getAttribute("data-gross") === "true") !== docGross) {
      price = docGross ? roundDiv(price * (10000 + rate), 10000) : roundDiv(price * 10000, 10000 + rate);
    }
    var tr = null;
    body.querySelectorAll("tr").forEach(function (r) {
      if (!tr && !r.querySelector(".desc").value.trim() && !r.querySelector(".price").value.trim()) tr = r;
    });
    if (!tr) {
      body.appendChild(tpl.content.cloneNode(true));
      var rows = body.querySelectorAll("tr");
      tr = rows[rows.length - 1];
    }
    var d = tr.querySelector(".desc");
    d.value = o.getAttribute("data-text");
    tr.querySelector(".unit").value = o.getAttribute("data-unit");
    tr.querySelector(".price").value = centsInput(price);
    if (!tr.querySelector(".qty").value.trim()) tr.querySelector(".qty").value = "1";
    var rEl = tr.querySelector(".rate");
    if (rEl) rEl.value = rateInput(rate);
    d.style.height = "auto";
    d.style.height = d.scrollHeight + "px";
    picker.value = "";
    recalc();
    tr.querySelector(".qty").focus();
  });
  recalc();
})();

// Bankliste: Aktionen einer Zeile (übernehmen, zuordnen, ignorieren, lösen) im
// Hintergrund abschicken und nur die Tabelle austauschen – die Seite springt nicht
// nach oben. Der Server antwortet wie beim normalen Absenden mit der Liste (gleicher
// Filter); ohne JavaScript oder bei unerwarteter Antwort gilt der normale Seitenwechsel.
(function () {
  "use strict";
  var table = document.querySelector("table.list.bank");
  if (!table || !window.fetch || !window.DOMParser) return;

  table.addEventListener("submit", function (e) {
    var form = e.target, row = form.closest("tr[data-tx]");
    if (!row || e.defaultPrevented) return;
    e.preventDefault();
    var next = row.nextElementSibling;
    while (next && !next.hasAttribute("data-tx")) next = next.nextElementSibling;
    var id = row.getAttribute("data-tx"), nextID = next ? next.getAttribute("data-tx") : "";
    var buttons = row.querySelectorAll("button");
    buttons.forEach(function (b) { b.disabled = true; });
    row.classList.add("busy");

    fetch(form.action, { method: "POST", body: new FormData(form), credentials: "same-origin" })
      .then(function (resp) {
        return resp.text().then(function (html) { return { resp: resp, html: html }; });
      })
      .then(function (r) {
        var doc = new DOMParser().parseFromString(r.html, "text/html");
        var fresh = doc.querySelector("table.list.bank");
        if (!fresh) {
          // z. B. Sitzung abgelaufen (Weiterleitung zur Anmeldung) oder Fehlerseite: normal anzeigen
          if (r.resp.ok && r.resp.redirected) window.location = r.resp.url;
          else form.submit();
          return;
        }
        var msg = doc.querySelector(".flash");
        table.replaceChild(document.importNode(fresh.tBodies[0], true), table.tBodies[0]);
        var oldFoot = table.tFoot, newFoot = fresh.tFoot;
        if (oldFoot) table.removeChild(oldFoot);
        if (newFoot) table.appendChild(document.importNode(newFoot, true));
        if (!msg) return;
        // Meldung an der Stelle der bearbeiteten Zeile zeigen
        var body = table.tBodies[0];
        var same = body.querySelector('tr[data-tx="' + id + '"]');
        var before = same ? same.nextElementSibling : (nextID ? body.querySelector('tr[data-tx="' + nextID + '"]') : null);
        var tr = document.createElement("tr"), td = document.createElement("td");
        tr.className = "tx-done";
        td.colSpan = row.cells.length || 5;
        var box = document.importNode(msg, true);
        box.setAttribute("role", "status");
        td.appendChild(box);
        tr.appendChild(td);
        body.insertBefore(tr, before);
      })
      .catch(function () {
        buttons.forEach(function (b) { b.disabled = false; });
        row.classList.remove("busy");
        form.submit();
      });
  });
})();

(function () {
  "use strict";
  // Einstellungen: Abschnitte als Reiter (ohne JS stehen alle untereinander), Hinweis auf ungespeicherte Änderungen
  var settingsForm = document.getElementById("settings-form");
  if (settingsForm) {
    var panels = Array.prototype.slice.call(settingsForm.querySelectorAll("[data-panel]"));
    var tabLinks = Array.prototype.slice.call(document.querySelectorAll(".settings-tabs a"));
    var show = function (id) {
      var found = panels.some(function (p) { return p.id === id; });
      if (!found) id = panels[0].id;
      panels.forEach(function (p) { p.hidden = p.id !== id; });
      tabLinks.forEach(function (a) {
        var on = a.getAttribute("href") === "#" + id;
        a.classList.toggle("active", on);
        if (on) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
      });
      // nach dem Speichern wieder im selben Reiter landen
      settingsForm.setAttribute("action", "/settings#" + id);
      return id;
    };
    // Ziel aus dem Anker: ein Reiter selbst oder ein Element darin (z. B. #logo)
    var fromHash = function () {
      var h = decodeURIComponent(location.hash.slice(1));
      var el = h && document.getElementById(h);
      var panel = el && el.closest("[data-panel]");
      show(panel ? panel.id : "");
      if (el && el !== panel) el.scrollIntoView(); else window.scrollTo(0, 0); // Reiter: Meldung oben sichtbar lassen
    };
    tabLinks.forEach(function (a) {
      a.addEventListener("click", function (e) {
        e.preventDefault();
        var id = show(a.getAttribute("href").slice(1));
        history.replaceState(null, "", "#" + id);
      });
    });
    window.addEventListener("hashchange", fromHash);
    fromHash();
    // der Browser springt beim Laden selbst zum Anker – danach nochmals ausrichten
    window.addEventListener("load", function () { setTimeout(fromHash, 0); });
    // Pflichtfeld in einem verborgenen Reiter: dorthin wechseln, damit der Browser es zeigen kann
    settingsForm.addEventListener("invalid", function (e) {
      var panel = e.target.closest("[data-panel]");
      if (panel && panel.hidden) show(panel.id);
    }, true);
    var dirty = false, bar = settingsForm.querySelector(".savebar"), state = settingsForm.querySelector("[data-save-state]");
    var markDirty = function (e) {
      if (dirty || !e.target.form || e.target.form !== settingsForm) return;
      dirty = true;
      bar.classList.add("dirty");
      state.textContent = "Ungespeicherte Änderungen";
    };
    settingsForm.addEventListener("input", markDirty);
    settingsForm.addEventListener("change", markDirty);
    settingsForm.addEventListener("submit", function () { dirty = false; });
    window.addEventListener("beforeunload", function (e) {
      if (dirty) { e.preventDefault(); e.returnValue = ""; }
    });
  }
})();

// Lesezugang: Eingabefelder von Formularen, die etwas ändern, nur anzeigen (gesperrt ist es serverseitig).
(function () {
  if (!document.body || !document.body.classList.contains('readonly')) return;
  document.querySelectorAll('form[method="post"]:not(.ro-ok)').forEach(function (f) {
    Array.prototype.forEach.call(f.elements, function (el) { el.disabled = true; });
  });
})();

// Textvorlage im Entwurf: Betreff, Einleitung und Schlusstext übernehmen
(function () {
  document.querySelectorAll("select[data-doc-template]").forEach(function (sel) {
    sel.addEventListener("change", function () {
      var opt = sel.options[sel.selectedIndex];
      if (!opt || !opt.value) return;
      var form = sel.form;
      [["subject", "subject"], ["intro", "intro"], ["closing", "closing"]].forEach(function (f) {
        var el = form && form.elements[f[0]];
        if (el) {
          el.value = opt.dataset[f[1]] || "";
          el.dispatchEvent(new Event("input", { bubbles: true }));
        }
      });
    });
  });
})();

// Zeiterfassung: laufende Stoppuhr anzeigen, Aufgaben passend zum gewählten Projekt
(function () {
  document.querySelectorAll(".timer[data-started]").forEach(function (el) {
    var start = Date.parse(el.dataset.started);
    if (isNaN(start)) return;
    var tick = function () {
      var s = Math.max(0, Math.floor((Date.now() - start) / 1000));
      var h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, sec = s % 60;
      el.textContent = h + ":" + String(m).padStart(2, "0") + ":" + String(sec).padStart(2, "0");
    };
    tick();
    setInterval(tick, 1000);
  });
  document.querySelectorAll("select[data-project-select]").forEach(function (sel) {
    var task = sel.form && sel.form.querySelector("select[data-task-select]");
    if (!task) return;
    var sync = function () {
      Array.prototype.forEach.call(task.querySelectorAll("optgroup"), function (g) {
        var show = g.dataset.project === sel.value;
        g.hidden = !show;
        g.disabled = !show;
      });
      var opt = task.options[task.selectedIndex];
      if (opt && opt.parentNode.tagName === "OPTGROUP" && opt.parentNode.disabled) task.value = "0";
    };
    sel.addEventListener("change", sync);
    sync();
  });
})();

// Versandformular: Ansprechpartner per Klick zu Cc hinzufügen
(function () {
  document.querySelectorAll("button[data-add-cc]").forEach(function (b) {
    b.addEventListener("click", function () {
      var cc = b.form && b.form.elements["cc"];
      if (!cc) return;
      var mail = b.dataset.addCc;
      var list = cc.value.split(",").map(function (s) { return s.trim(); }).filter(Boolean);
      if (list.indexOf(mail) < 0) list.push(mail);
      cc.value = list.join(", ");
    });
  });
})();

// Rechnungsformular: Auswahl der Abschläge nur bei der Schlussrechnung zeigen
(function () {
  var sel = document.querySelector("select[data-doc-type]");
  var box = document.querySelector("[data-deposits]");
  if (!sel || !box) return;
  sel.addEventListener("change", function () { box.hidden = sel.value !== "final"; });
})();
