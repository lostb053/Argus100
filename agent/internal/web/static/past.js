"use strict";

// Looking back over a day, a week or a month. Uses the helpers of app.js and
// services.js.
/* global $, el, api, token, button, clock, count, levelClass */

const PAST_MS = 60000;

let past = null; // the answer of /v1/rewind
let lookingAt = null; // seconds, or null for now
let playing = null;
let allHappenings = false;
let pastReadAt = 0;

const secondsOf = (time) => Math.floor(new Date(time).getTime() / 1000);

const clockOf = (at) => `${dayOf(at)} at ${clock(at * 1000)}`;

function dayOf(at) {
  const d = new Date(at * 1000);
  const ago = Math.round((new Date().setHours(0, 0, 0, 0) - new Date(d).setHours(0, 0, 0, 0)) / 86400000);
  return ago === 0 ? "Today" : ago === 1 ? "Yesterday" : d.toLocaleDateString([], ago < 7 ? { weekday: "long" } : { day: "numeric", month: "long" });
}

const titleOf = (e) => (!e.host || e.host === e.name ? e.name : `${e.name} on ${e.host}`);

const wasAwake = (at) => !past.blind.some((b) => b.from <= at && at < b.to);

// Everything that was watched then, as it was.
function eyesAt(at) {
  const awake = wasAwake(at);
  return past.eyes.flatMap((e) => {
    const was = e.was.findLast((w) => w.at <= at);
    return !was || was.gone ? [] : [{ ...e, level: awake ? was.level : "unknown", note: awake ? was.note || "" : "nobody was looking" }];
  });
}

// Trouble as the agent sees it, not only worth a look: a disk above 80% isn't yet.
function wasTrouble(e) {
  if (e.level === "crit" || e.level === "down") return true;
  return e.level === "warn" && (["container", "unit", "drive", "login", "backup"].includes(e.kind) || e.note.startsWith("will "));
}

function loadAt(machine, at) {
  const step = past.history?.stepSec || 0;
  const points = past.history?.hosts.find((h) => h.name === machine)?.points || [];
  const near = points.reduce((a, p) => (!a || Math.abs(p.at + step / 2 - at) < Math.abs(a.at + step / 2 - at) ? p : a), null);
  return near && wasAwake(at) && Math.abs(near.at + step / 2 - at) <= 2 * step ? near : null;
}

async function loadPast(force) {
  if (!token || (!force && (lookingAt !== null || Date.now() - pastReadAt < PAST_MS))) return;
  pastReadAt = Date.now();
  const hours = $("#past-range").value;
  try {
    const now = await api("GET", `/v1/rewind?hours=${hours}`);
    if (hours !== $("#past-range").value) return; // another one was chosen meanwhile
    past = now;
    $("#past-section").classList.remove("empty-past");
    renderPast();
  } catch (e) {
    pastReadAt = 0;
    console.warn("looking back:", e);
    $("#past-section").classList.add("empty-past");
  }
}

function renderPast() {
  const from = secondsOf(past.from);
  const to = secondsOf(past.to);
  $("#wave").replaceChildren(
    ...past.steps.map((s) => {
      const bar = el("span", { class: s.level === "unknown" ? "blind" : levelClass(s.level) });
      bar.style.height = `${s.level === "unknown" ? 8 : 22 + 0.78 * Math.min(100, s.load || 0)}%`;
      return bar;
    }),
  );
  const share = (at) => `${(100 * (at - from)) / Math.max(1, to - from)}%`;
  $("#marks").replaceChildren(
    ...past.events.map((e) => {
      const mark = el("span", { class: happeningClass(e) });
      mark.style.left = share(e.at);
      return mark;
    }),
  );
  const knob = $("#knob");
  knob.min = from;
  knob.max = to;
  knob.step = Math.max(60, Math.round((to - from) / 1440));
  if (lookingAt === null) knob.value = to;
  $("#past-from").textContent = clockOf(from);
  renderHappenings();
  renderWas();
}

function happeningClass(e) {
  if (e.kind === "worse" || e.kind === "better") return levelClass(e.level);
  return { restart: "news", update: "news", fix: "ok", unfixed: "down" }[e.kind] || "";
}

function renderHappenings() {
  const box = $("#happenings");
  const events = allHappenings ? past.events : past.events.slice(-6);
  const now = JSON.stringify([events, new Date().toDateString()]);
  $("#happening-count").textContent = past.events.length || "";
  $("#happenings-more").hidden = past.events.length <= 6;
  $("#happenings-more").textContent = allHappenings ? "Show the latest" : `Show all ${past.events.length}`;
  if (box.dataset.shown !== now) {
    // keeps the focus
    box.dataset.shown = now;
    const rows = [];
    let day = "";
    for (const e of [...events].reverse()) {
      if (dayOf(e.at) !== day) rows.push(el("h3", {}, (day = dayOf(e.at))));
      const again = e.kind === "better" && !/^\d/.test(e.text) ? " again" : "";
      const row = button("", `happening ${happeningClass(e)}`, () => lookAt(e.at), null);
      row.append(
        el("span", { class: "dot" }),
        el("span", { class: "mono" }, clock(e.at * 1000)),
        el("span", {}, titleOf(e), el("span", { class: "muted" }, ` ${e.text}${again}`)),
      );
      row.dataset.at = e.at;
      rows.push(row);
    }
    box.replaceChildren(...(rows.length ? rows : [el("p", { class: "muted" }, "Nothing happened in this time.")]));
  }
  for (const row of box.querySelectorAll(".happening")) row.classList.toggle("later", lookingAt !== null && Number(row.dataset.at) > lookingAt);
}

// Shows everything as it was at that time, or as it is now.
function lookAt(at) {
  lookingAt = at !== null && at < Number($("#knob").max) ? at : null;
  $("#knob").value = lookingAt ?? $("#knob").max;
  renderHappenings();
  renderWas();
  if (lookingAt === null) void loadPast();
}

function renderWas() {
  const back = lookingAt !== null;
  document.body.classList.toggle("looking-back", back);
  $("#was").hidden = !back;
  $("#past-now").hidden = !back;
  $("#knob").setAttribute("aria-valuetext", back ? clockOf(lookingAt) : "now");
  $("#past-at").textContent = back ? "" : "Now";
  if (!back) return;
  const awake = wasAwake(lookingAt);
  const eyes = eyesAt(lookingAt);
  const bad = eyes.filter(wasTrouble);
  const worth = eyes.filter((e) => e.level === "warn" && !wasTrouble(e));
  $("#past-at").textContent = clockOf(lookingAt);
  const head = !awake
    ? "The agent wasn't running"
    : bad.length
      ? `${count(bad.length, "thing")} needed attention`
      : worth.length
        ? "Worth a look"
        : "All was well";
  const machines = eyes.filter((e) => e.kind === "machine").map((e) => [e, loadAt(e.name, lookingAt)]);
  $("#was").className = `panel ${!awake ? "" : bad.length ? "down" : worth.length ? "warn" : "ok"}`;
  $("#was").replaceChildren(
    el("h3", {}, head),
    ...(awake
      ? [...bad, ...worth].map((e) =>
          el("p", { class: levelClass(e.level) }, el("span", { class: "dot" }), `${titleOf(e)} `, el("span", { class: "muted" }, e.note)),
        )
      : []),
    ...(awake
      ? machines.map(([e, p]) =>
          el(
            "p",
            { class: levelClass(e.level) },
            el("span", { class: "dot" }),
            `${e.name} `,
            el("span", { class: "muted" }, p ? `CPU ${Math.round(p.cpu)}%, RAM ${Math.round(p.memory)}%` : e.note),
          ),
        )
      : []),
  );
}

function stopPlaying() {
  clearTimeout(playing);
  playing = null;
  $("#past-play").textContent = "Play";
}

// Rests at everything that happened, from where it is or else from the start.
function play() {
  if (playing !== null) {
    stopPlaying();
    return;
  }
  if (!past) return;
  const apart = (secondsOf(past.to) - secondsOf(past.from)) / 144;
  const next = () => {
    const at = lookingAt ?? secondsOf(past.from);
    const e = past.events.find((x) => x.at > at + (lookingAt === null ? -1 : apart));
    lookAt(e ? e.at : null);
    if (!e) {
      stopPlaying();
      return;
    }
    playing = setTimeout(next, 1500);
  };
  $("#past-play").textContent = "Pause";
  next();
}

document.addEventListener("DOMContentLoaded", () => {
  $("#knob").addEventListener("input", (ev) => {
    stopPlaying();
    lookAt(Number(ev.target.value));
  });
  $("#past-range").addEventListener("change", () => {
    stopPlaying();
    lookingAt = null;
    void loadPast(true);
  });
  $("#past-now").addEventListener("click", () => {
    stopPlaying();
    lookAt(null);
  });
  $("#past-play").addEventListener("click", play);
  $("#happenings-more").addEventListener("click", () => {
    allHappenings = !allHappenings;
    renderHappenings();
  });
});
