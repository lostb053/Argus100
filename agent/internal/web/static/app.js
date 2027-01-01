"use strict";

/* global api, button, catalog, field, loadPast, loadServices, machineDialog, openDialog, select, setup, signIn, signOut */

// Thresholds match the Argus app and the tray icon.
const WARN = 80;
const CRIT = 90;
const REFRESH_MS = 10000;
const RELIABILITY_MS = 60000;
const STORE_KEY = "argusAgentToken";

let token = null;
let timer = null;
let reliabilityTimer = null;

const $ = (sel) => document.querySelector(sel);

// el("div", {class: "x"}, child, "text") builds DOM without innerHTML, so
// nothing from the agent is ever parsed as HTML.
function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "style") node.style.cssText = v;
    else if (v === true) node.setAttribute(k, "");
    else node.setAttribute(k, v);
  }
  for (const c of children.flat(Infinity)) {
    if (c === null || c === undefined || c === false) continue;
    node.append(c instanceof Node ? c : String(c));
  }
  return node;
}

function bytes(b) {
  if (b < 1024) return `${b} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = b / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(1)} ${units[i]}`;
}

function uptime(sec) {
  const d = Math.floor(sec / 86400),
    h = Math.floor((sec % 86400) / 3600),
    m = Math.floor((sec % 3600) / 60);
  return d > 0 ? `${d}d ${h}h` : h > 0 ? `${h}h ${m}m` : `${m}m`;
}

function level(pct) {
  return pct >= CRIT ? "crit" : pct >= WARN ? "warn" : "";
}

// The agent judges each host; "crit" and "warn" look the same on a card.
function hostState(h) {
  return h.level === "down" || h.level === "ok" ? h.level : h.level === "unknown" ? "" : "warn";
}

function meter(label, value, pct) {
  const lv = level(pct);
  return el(
    "div",
    { class: "meter", role: "group", "aria-label": `${label} ${Math.round(pct)} percent, ${value}` },
    el(
      "div",
      { class: "meter-row" },
      el("span", { class: "meter-label" }, label),
      el("span", { class: "meter-value" }, value),
      el("span", { class: `meter-pct ${lv}` }, `${Math.round(pct)}%`),
    ),
    el("div", { class: "track" }, el("div", { class: `fill ${lv}`, style: `width:${Math.min(Math.max(pct, 0), 100)}%` })),
  );
}

const SOURCE_TEXT = { ssh: "via SSH", agent: "via agent", local: "local" };

function sourceBadge(source, cls) {
  return el("span", { class: `badge ${cls || (source === "ssh" ? "sky" : "")}` }, SOURCE_TEXT[source] || source);
}

// One badge per route: the one in use first, a broken one in red.
function routeBadges(h) {
  if (!h.routes) return sourceBadge(h.source);
  return [...h.routes]
    .sort((a, b) => (b.source === h.source) - (a.source === h.source))
    .map((r) => {
      const b = sourceBadge(r.source, r.ok ? "" : "bad");
      if (r.error) b.title = r.error;
      return b;
    });
}

function hostCard(h) {
  const state = hostState(h);
  const info = h.host || {};
  const sub = h.ok
    ? [info.platform, info.hostname]
        .filter(Boolean)
        .filter((v, i, a) => a.indexOf(v) === i)
        .join(" · ")
    : [h.error || "not reporting", h.lastOkAt ? `data from ${new Date(h.lastOkAt).toLocaleString()}` : null].filter(Boolean).join(" · ");

  const meters = [];
  if (h.cpu) meters.push(meter("CPU", h.cpu.cores ? `${h.cpu.cores} cores` : "", h.cpu.percent));
  if (h.memory) meters.push(meter("RAM", `${bytes(h.memory.used)} / ${bytes(h.memory.total)}`, h.memory.usedPercent));
  for (const d of h.disks || []) meters.push(meter(d.mount, `${bytes(d.used)} / ${bytes(d.total)}`, d.usedPercent));

  return el(
    "article",
    {
      class: `panel ${state}${h.ok ? "" : " stale"}`,
      "aria-label": `${h.name}, ${state === "down" ? "not reporting" : state === "warn" ? "needs attention" : "healthy"}`,
    },
    el(
      "div",
      { class: "host-head" },
      el("span", { class: "dot" }),
      el("span", { class: "host-name" }, h.name),
      routeBadges(h),
      el("span", { class: "spacer" }),
      info.uptimeSec ? el("span", { class: "uptime" }, `up ${uptime(info.uptimeSec)}`) : null,
      pauseButton(`machine:${h.name}`, h.name),
      catalog.canManage && setup ? button("Edit", "ghost small", () => machineDialog(h.name), `Edit ${h.name}`) : null,
    ),
    sub ? el("p", { class: "sub" }, sub) : null,
    meters.length ? el("div", { class: "meters" }, meters) : null,
    driveList(h),
    unitList(h),
  );
}

function unitState(u) {
  if (u.watched && !u.up) return "down";
  if (u.trouble) return "warn";
  return u.up ? "ok" : "";
}

function unitFacts(u) {
  if (u.kind !== "docker") return u.state;
  return [
    u.detail || u.state,
    u.cpuPercent === undefined ? null : `CPU ${u.cpuPercent.toFixed(1)}%`,
    u.memory ? `RAM ${bytes(u.memory)}` : null,
    (u.ports || []).join(", "),
  ]
    .filter(Boolean)
    .join(" · ");
}

// Which cards have their list of containers open, so a refresh keeps it open.
const openUnits = new Set();

function unitList(h) {
  const units = h.units || [];
  if (!units.length && !h.unitsError) return null;
  const rank = { down: 0, warn: 1, ok: 2, "": 3 };
  const sorted = [...units].sort((a, b) => rank[unitState(a)] - rank[unitState(b)] || a.name.localeCompare(b.name));
  const up = units.filter((u) => u.up).length;
  const box = el(
    "details",
    { class: "drives", open: openUnits.has(h.name) },
    el("summary", {}, `Containers and system services · ${up}/${units.length} up`),
    sorted.map((u) =>
      el(
        "div",
        { class: `drive ${unitState(u)}` },
        el("span", { class: "dot" }),
        el(
          "div",
          {},
          el("div", { class: "drive-name" }, u.name, el("span", { class: "muted" }, ` ${u.project || u.kind}`)),
          el("div", { class: "drive-facts" }, unitFacts(u)),
          u.image ? el("div", { class: "drive-facts" }, u.image) : null,
        ),
      ),
    ),
    h.unitsError ? el("p", { class: "drive-facts" }, h.unitsError) : null,
  );
  box.addEventListener("toggle", () => {
    if (box.open) openUnits.add(h.name);
    else openUnits.delete(h.name);
  });
  return box;
}

// The agent's word for how something is, as the class that colours it.
const levelClass = (l) => ({ ok: "ok", warn: "warn", crit: "down", down: "down" })[l] || "";

function driveFacts(d) {
  if (d.error) return d.error;
  const some = (n, text) => (n ? `${n} ${text}` : null);
  return [
    d.passed === undefined ? null : d.passed ? "passed" : "FAILING",
    d.tempC ? `${d.tempC} °C` : null,
    d.wearPercent === undefined ? null : `${d.wearPercent}% worn`,
    d.powerOnHours ? `${uptime(d.powerOnHours * 3600)} on` : null,
    some(d.pending, "unreadable sectors"),
    some(d.uncorrectable, "uncorrectable errors"),
    some(d.reallocated, "replaced sectors"),
    d.asleep ? "asleep" : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

function driveList(h) {
  const drives = h.drives || [];
  if (!drives.length && !h.drivesError) return null;
  return el(
    "div",
    { class: "drives" },
    el("h3", {}, "Drive health"),
    drives.map((d) =>
      el(
        "div",
        { class: `drive ${levelClass(d.level)}` },
        el("span", { class: "dot" }),
        el(
          "div",
          {},
          el("div", { class: "drive-name" }, d.model || d.device, d.type ? el("span", { class: "muted" }, ` ${d.type}`) : null),
          el("div", { class: "drive-facts" }, driveFacts(d)),
        ),
      ),
    ),
    h.drivesError ? el("p", { class: "drive-facts" }, h.drivesError) : null,
  );
}

const KIND_TEXT = {
  unreachable: "machine or network unreachable",
  refused: "port refused",
  hostkey: "SSH host key changed",
  auth: "key or token not accepted",
  handshake: "SSH setup failed",
  dropped: "connection dropped",
  timeout: "timed out",
  command: "remote script failed",
  other: "other error",
};

function duration(sec) {
  return sec < 60 ? `${sec}s` : uptime(sec);
}

// Rows of [label, value of each window]; rows that are zero everywhere are left out.
function reliabilityTable(windows, ssh) {
  const rows = [
    ["Failed polls", (w) => w.failures, (w) => `${w.failures} / ${w.polls}`],
    ["Only this route", (w) => w.onlyThisRoute, (w) => w.onlyThisRoute],
    ["Outages", (w) => w.outages, (w) => w.outages],
    ["Time down", (w) => w.downtimeSec, (w) => duration(w.downtimeSec)],
    ssh ? ["Recovered drops", (w) => w.recoveredDrops, (w) => w.recoveredDrops] : null,
    ["Usual time", (w) => w.medianMs, (w) => `${w.medianMs} ms`],
    ["95% within", (w) => w.p95Ms, (w) => `${w.p95Ms} ms`],
  ].filter((r) => r && windows.some((w) => r[1](w) > 0));
  return el(
    "table",
    { class: "rel" },
    el(
      "thead",
      {},
      el(
        "tr",
        {},
        el("td", {}),
        windows.map((w) => el("th", { scope: "col" }, w.name)),
      ),
    ),
    el(
      "tbody",
      {},
      el(
        "tr",
        {},
        el("th", { scope: "row" }, "Success"),
        windows.map((w) => el("td", { class: `big ${levelClass(w.level)}` }, w.polls ? `${w.successPercent}%` : "–")),
      ),
      rows.map(([label, , show]) =>
        el(
          "tr",
          {},
          el("th", { scope: "row" }, label),
          windows.map((w) => el("td", {}, String(show(w)))),
        ),
      ),
    ),
  );
}

function reliabilityCard(h) {
  const longest = h.windows[h.windows.length - 1];
  const kinds = Object.entries(longest.failuresByKind).sort((a, b) => b[1] - a[1]);
  const ongoing = h.outages.some((o) => o.ongoing);
  const ssh = h.source === "ssh";
  return el(
    "article",
    { class: `panel ${ongoing ? "down" : longest.failures ? "" : "ok"}`, "aria-label": `${h.name}, reliability` },
    el(
      "div",
      { class: "host-head" },
      el("span", { class: "host-name" }, h.name),
      sourceBadge(h.source),
      el("span", { class: "spacer" }),
      el("span", { class: "uptime" }, `since ${new Date(h.since).toLocaleDateString()}`),
    ),
    reliabilityTable(h.windows, ssh),
    kinds.length ? el("p", { class: "rel-note" }, "Causes, 30d: ", kinds.map(([k, n]) => `${KIND_TEXT[k] || k} ×${n}`).join(", ")) : null,
    h.outages.length
      ? el(
          "details",
          { class: "rel-note" },
          el("summary", {}, `Latest outages (${h.outages.length})`),
          el(
            "ul",
            {},
            h.outages.map((o) =>
              el(
                "li",
                { title: o.error },
                `${new Date(o.start).toLocaleString()} · ${o.ongoing ? "ongoing, " : ""}${o.durationSec ? duration(o.durationSec) : `${o.polls} poll${o.polls === 1 ? "" : "s"}`} · ${KIND_TEXT[o.kind] || o.kind}`,
              ),
            ),
          ),
        )
      : null,
  );
}

// Fetched less often than the status: it changes slowly. A failure here only
// leaves a note, since the status request already reports a dead agent.
async function loadReliability() {
  if (!token) return;
  const section = $("#reliability-section");
  try {
    const r = await fetch("/v1/reliability", { headers: { Authorization: `Bearer ${token}` }, cache: "no-store" });
    if (!r.ok) throw new Error(`HTTP ${r.status}`);
    const hosts = (await r.json()).hosts;
    // Redrawing would close a list of outages someone is reading.
    if (section.querySelector("details[open]")) return;
    $("#reliability").replaceChildren(...hosts.map(reliabilityCard));
    reliabilityNote(hosts.length ? "" : "Nothing logged yet.");
  } catch (e) {
    console.warn("reliability:", e);
    reliabilityNote(`Not available: ${e.message}`);
  }
}

function reliabilityNote(text) {
  $("#reliability-note").textContent = text;
  $("#reliability-note").hidden = !text;
}

// The section in the address bar's fragment, so back and reload keep it.
function showView() {
  if ($("#tabs").hidden) return;
  const views = [...document.querySelectorAll("[data-view]")];
  const wanted = location.hash.slice(1);
  const view = views.some((s) => s.dataset.view === wanted) ? wanted : "overview";
  for (const s of views) s.hidden = s.dataset.view !== view;
  for (const a of document.querySelectorAll("#tabs a")) {
    if (a.hash === `#${view}`) a.setAttribute("aria-current", "page");
    else a.removeAttribute("aria-current");
  }
}

// What is left alone for now, as in the status.
let paused = [];

function renderProblems(problems) {
  const list = $("#problems");
  // The buttons stay as they are unless something changed, to keep the focus.
  const now = JSON.stringify([problems, paused, catalog.canManage, [...restarts]]);
  if (list.dataset.shown === now) return;
  list.dataset.shown = now;
  list.replaceChildren(
    ...problems.map((p) =>
      el(
        "li",
        { class: p.level },
        el("span", {}, p.text),
        restartButton(p),
        p.dismiss && catalog.canManage ? button("Dismiss", "ghost small", () => change("/v1/dismiss", { key: p.key }), `Dismiss: ${p.text}`) : null,
      ),
    ),
    ...paused.map((p) =>
      el(
        "li",
        { class: "muted" },
        el("span", {}, `${p.name} is paused until ${clock(p.until)}`),
        catalog.canManage ? button("Resume", "ghost small", () => change("/v1/pauses", { key: p.key, minutes: 0 }), `Resume ${p.name}`) : null,
      ),
    ),
  );
}

// What the agent was asked to restart, and how that went.
const restarts = new Map();

function restartButton(p) {
  const said = restarts.get(p.key);
  if (p.fix === "busy" || said === "") return el("span", { class: "muted" }, "Restarting…");
  return [
    said ? el("span", { class: "muted" }, said) : null,
    p.fix && catalog.canManage ? button(said ? "Try again" : "Restart", "ghost small", () => void restart(p), `Restart: ${p.text}`) : null,
  ];
}

async function restart(p) {
  restarts.set(p.key, "");
  void load();
  try {
    await api("POST", "/v1/fix", { key: p.key });
    restarts.delete(p.key);
  } catch (e) {
    restarts.set(p.key, e.message);
  }
  await load();
}

function clock(time) {
  return new Date(time).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

async function change(path, body) {
  try {
    await api("POST", path, body);
  } catch (e) {
    alert(e.message);
  }
  await load();
}

function pauseButton(key, name) {
  if (!catalog.canManage || paused.some((p) => p.key === key)) return null;
  return button("Pause", "ghost small", () => pauseDialog(key, name), `Pause ${name}`);
}

function pauseDialog(key, name) {
  const minutes = select(
    [
      ["60", "One hour"],
      ["240", "4 hours"],
      ["480", "8 hours"],
      ["1440", "24 hours"],
    ],
    "60",
  );
  openDialog({
    title: `Pause ${name}`,
    content: [el("p", { class: "hint" }, "For when you work on it. Argus says nothing about it and starts nothing again until then."), field("For", minutes)],
    save: "Pause",
    onSave: async () => {
      await api("POST", "/v1/pauses", { key, minutes: Number(minutes.value) });
      void load();
    },
  });
}

function count(n, one, many) {
  return n === 1 ? `1 ${one}` : `${n} ${many || `${one}s`}`;
}

function badge(text, cls) {
  return el("span", { class: `badge ${cls || ""}` }, text);
}

function render(status) {
  const hosts = status.hosts || [];
  const problems = status.problems.length;
  const healthy = hosts.filter((h) => hostState(h) === "ok").length;
  const worth = status.worth || [];
  $("#badges").replaceChildren(
    ...[
      hosts.length === 0
        ? badge("Collecting…")
        : problems
          ? badge(`${count(problems, "thing needs", "things need")} attention`, "bad")
          : worth.length
            ? worth.map((w) => badge(w, "warn"))
            : badge(`All is well on ${count(hosts.length, "machine")}`, healthy === hosts.length ? "ok" : ""),
      badge(`v${status.agent.version}`),
      status.update ? badge(`${status.update} is out`, "sky") : "",
      badge(`updated ${new Date().toLocaleTimeString()}`),
    ].flat(),
  );
  paused = status.paused || [];
  renderProblems(status.problems);
  $("#host-count").textContent = `${healthy}/${hosts.length}`;
  $("#hosts").replaceChildren(...hosts.map(hostCard));
  $("#login").hidden = true;
  $("#tabs").hidden = false;
  showView();
  $("#forget").hidden = false;
  document.title = problems ? `(${problems}) Argus Agent` : "Argus Agent";
}

function showLogin(message) {
  $("#login").hidden = false;
  $("#tabs").hidden = true;
  for (const s of document.querySelectorAll("[data-view]")) s.hidden = true;
  if ($("#dialog").open) $("#dialog").close();
  $("#forget").hidden = true;
  $("#badges").replaceChildren();
  $("#problems").replaceChildren();
  delete $("#problems").dataset.shown;
  $("#login-error").textContent = message || "";
  $("#token").focus();
}

// A token in the URL fragment (the tray's "Open status page" link) is saved
// and then removed from the address bar. Fragments never reach the server.
function initialToken() {
  const m = location.hash.match(/(?:^#|&)token=([^&]+)/);
  if (m) {
    localStorage.setItem(STORE_KEY, decodeURIComponent(m[1]));
    history.replaceState(null, "", location.pathname);
  }
  return localStorage.getItem(STORE_KEY);
}

// enter signs in and starts. Without a connection it starts too, and says so.
async function enter(typed) {
  try {
    token = await signIn(typed);
    localStorage.setItem(STORE_KEY, token);
  } catch (e) {
    if (!(e instanceof TypeError)) {
      // the agent answered, and said no
      localStorage.removeItem(STORE_KEY);
      token = null;
      showLogin(e.message);
      return;
    }
    token = typed;
  }
  start();
}

async function load() {
  if (!token) {
    showLogin();
    return;
  }
  try {
    const r = await fetch("/v1/status", { headers: { Authorization: `Bearer ${token}` }, cache: "no-store" });
    if (r.status === 401) {
      localStorage.removeItem(STORE_KEY);
      token = null;
      showLogin("This browser was signed out. Its access was removed, or the token changed.");
      return;
    }
    if (!r.ok) throw new Error(`HTTP ${r.status}`);
    render(await r.json());
  } catch (e) {
    $("#badges").replaceChildren(badge(`Agent unreachable: ${e.message}`, "bad"));
  }
}

function stopRefreshing() {
  clearInterval(timer);
  clearInterval(reliabilityTimer);
}

function start() {
  stopRefreshing();
  // load() reports its own errors, so its promise is deliberately not awaited.
  const refresh = () => {
    void load();
    void loadServices();
    void loadPast();
  };
  refresh();
  timer = setInterval(() => {
    if (!document.hidden) refresh();
  }, REFRESH_MS);
  void loadReliability();
  reliabilityTimer = setInterval(() => {
    if (!document.hidden) void loadReliability();
  }, RELIABILITY_MS);
}

document.addEventListener("DOMContentLoaded", () => {
  $("#login-form").addEventListener("submit", (ev) => {
    ev.preventDefault();
    const typed = $("#token").value.trim();
    $("#token").value = "";
    void enter(typed);
  });
  $("#forget").addEventListener("click", async () => {
    stopRefreshing();
    await signOut();
    localStorage.removeItem(STORE_KEY);
    token = null;
    showLogin();
  });
  window.addEventListener("hashchange", showView);
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && token) void load();
  });
  const saved = initialToken();
  if (saved) void enter(saved);
  else showLogin();
});
