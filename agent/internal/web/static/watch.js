"use strict";

// Checks, what is done about a service, its logs, and fixes. Uses the helpers of
// app.js and services.js.
/* global $, api, button, catalog, check, clock, count, duration, el, field, levelClass, loadServices, logKinds, newId, openDialog, select, serviceDialog, textInput */
/* exported loadChecks */

const capital = (s) => (s ? s[0].toUpperCase() + s.slice(1) : "");
const sentence = (s) => capital(s.trim()) + (/[.!?…]$/.test(s.trim()) ? "" : ".");

function ago(time) {
  const s = Math.max(0, Math.floor((Date.now() - new Date(time)) / 1000));
  return s < 5 ? "just now" : `${duration(s)} ago`;
}

function area(value, rows) {
  const t = el("textarea", { rows, spellcheck: "false", wrap: "off" });
  t.value = value || "";
  return t;
}

const linesOf = (t) =>
  t.value
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);

// ---- Checks ----

const often = [
  ["1", "Every hour"],
  ["24", "Every day"],
  ["168", "Every week"],
  ["744", "Every month"],
];
const everyText = (hours) => (often.find(([h]) => Number(h) === hours)?.[1] || `Every ${hours} hours`).toLowerCase();

async function loadChecks() {
  if (!catalog.canManage) return;
  try {
    renderChecks(await api("GET", "/v1/checks"));
  } catch (e) {
    $("#checks").replaceChildren(el("p", { class: "muted" }, `Not available: ${e.message}`));
  }
}

function renderChecks(known) {
  const box = $("#checks");
  $("#add-check").onclick = () => checkDialog(known, null);
  $("#check-count").textContent = known.checks.length || "";
  const now = JSON.stringify([known, Math.floor(Date.now() / 60000)]);
  if (box.dataset.shown === now) return; // keeps the focus
  box.dataset.shown = now;
  box.replaceChildren(
    ...(known.checks.length
      ? known.checks.map((c) => checkCard(known, c))
      : [
          el(
            "div",
            { class: "panel empty" },
            el("h3", {}, "A login that has to ask"),
            el(
              "p",
              { class: "muted" },
              "Argus knocks at an address every ten minutes, like a stranger would. You hear about it when nobody has to log in any more, when another login answers, and when a certificate runs out.",
            ),
          ),
          el(
            "div",
            { class: "panel empty" },
            el("h3", {}, "A backup that has to come"),
            el(
              "p",
              { class: "muted" },
              "Argus looks for the newest file in a folder, on this computer or on a machine it reads over SSH. You hear about it when no new one came in time.",
            ),
          ),
        ]),
  );
}

function checkCard(known, c) {
  const backup = c.kind === "backup";
  const look = button(
    "Look now",
    "ghost small",
    async () => {
      look.disabled = true;
      look.textContent = "Looking…";
      try {
        renderChecks(await api("POST", `/v1/checks/${c.id}/look`));
      } catch (e) {
        alert(e.message);
      }
      look.disabled = false;
      look.textContent = "Look now";
    },
    `Look at ${c.name} now`,
  );
  return el(
    "article",
    { class: `panel ${levelClass(c.level)}`, "aria-label": c.name },
    el(
      "div",
      { class: "host-head" },
      el("span", { class: "dot" }),
      el("span", { class: "host-name" }, c.name),
      el("span", { class: "spacer" }),
      look,
      button("Edit", "ghost small", () => checkDialog(known, c), `Edit ${c.name}`),
    ),
    el("p", { class: "note-line" }, sentence(c.note.replace(/^(is|has) /, "") || "not looked at yet")),
    el(
      "p",
      { class: "muted small mono" },
      backup ? `${c.host} · ${c.path}` : [c.url, c.by && !c.url.includes(`//${c.by}`) ? `login at ${c.by}` : null].filter(Boolean).join(" · "),
    ),
    el(
      "p",
      { class: "muted small", title: c.newest?.name },
      backup ? `${c.newest ? `Last one ${ago(c.newest.modified)}, ` : ""}${everyText(c.hours)}` : c.checkedAt ? `Checked ${ago(c.checkedAt)}` : "",
    ),
  );
}

function checkDialog(known, c) {
  const kind = select(
    [
      ["login", "A login that has to ask"],
      ["backup", "A backup that has to come"],
    ],
    c?.kind || "login",
  );
  const about = el("p", { class: "hint" });
  const name = textInput(c?.name, { placeholder: "Optional" });
  const url = textInput(c?.url, { placeholder: "https://photos.example.com" });
  const host = select(
    known.machines.map((m) => [m.name, m.local ? `${m.name}, the agent's own computer` : m.name]),
    c?.host || known.machines.find((m) => m.local)?.name || known.machines[0]?.name,
  );
  const hours = select(
    often.some(([h]) => Number(h) === (c?.hours || 24)) ? often : [...often, [String(c.hours), capital(everyText(c.hours))]],
    String(c?.hours || 24),
  );
  const path = textInput(c?.path, { placeholder: "The whole path" });
  const login = field("Address", url, "One that nobody should get to see without logging in.");
  const backup = el(
    "div",
    { class: "fields" },
    field("On", host),
    field("A new one comes", hours),
    field("Folder", path, "The newest file counts, in the folders inside it, too."),
  );
  const show = () => {
    login.hidden = kind.value !== "login";
    backup.hidden = kind.value !== "backup";
    about.textContent =
      kind.value === "login"
        ? "Argus knocks every ten minutes, like a stranger would. It never logs in."
        : "Argus only looks when a new one could be late, so a sleeping drive is left alone.";
  };
  kind.addEventListener("change", show);
  show();
  openDialog({
    title: c?.name || "Add a check",
    content: [c ? null : field("What", kind), about, login, backup, field("Name", name)],
    onSave: async () =>
      renderChecks(
        await api(
          "PUT",
          `/v1/checks/${c?.id || newId()}`,
          kind.value === "login"
            ? { kind: "login", name: name.value, url: url.value.trim() }
            : { kind: "backup", name: name.value, host: host.value, path: path.value.trim(), hours: Number(hours.value) },
        ),
      ),
    onDelete: c ? { name: c.name, action: async () => renderChecks(await api("DELETE", `/v1/checks/${c.id}`)) } : null,
  });
}

// ---- One service ----

// Where a browser gets to it: at the address that answered last, or else the first one.
function serviceURL(s) {
  const addresses = catalog.hosts.find((h) => h.id === s.host)?.addresses || [];
  const at = (addresses.find((a) => a.label && a.label === s.status?.via) || addresses[0])?.address;
  if (!at) return "";
  const host = at.includes(":") && !at.startsWith("[") ? `[${at}]` : at;
  return `${s.scheme}://${host}${s.port ? `:${s.port}` : ""}${s.path && !s.path.startsWith("/") ? "/" : ""}${s.path || ""}`;
}

function openLink(s) {
  const url = serviceURL(s);
  return url ? el("a", { class: "ghost small", href: url, target: "_blank", rel: "noreferrer", "aria-label": `Open ${s.name}` }, "Open") : null;
}

const runsAs = { docker: "Container", program: "Program", windows: "Windows service", systemd: "System service" };

async function servicePanel(s) {
  const body = el("div", { class: "fields" }, el("p", { class: "muted" }, "Looking at how it runs…"));
  const said = el("p", { class: "said", role: "status" });
  let open = true;
  openDialog({
    title: s.name,
    content: [body, said],
    wide: true,
    onClose: () => {
      open = false;
    },
    extra: [button("Edit", "ghost", () => serviceDialog(s))],
  });

  const say = (text, well) => {
    said.textContent = text ? sentence(text) : "";
    said.className = `said ${well ? "ok" : "down"}`;
  };
  const show = (c) => {
    if (open) body.replaceChildren(...parts(c));
  };
  const load = async () => {
    try {
      show(await api("GET", `/v1/controls/${s.id}`));
    } catch (e) {
      body.replaceChildren();
      say(e.message, false);
    }
  };
  // While something is being done, nothing else can be.
  const act = async (wait, ask, again) => {
    for (const b of body.querySelectorAll("button, select, input")) b.disabled = true;
    say(wait, true);
    try {
      say((await ask())?.text || "", true);
    } catch (e) {
      say(e.message, false);
    }
    if (!open) return;
    if (again) {
      await load();
      void loadServices();
    } else for (const b of body.querySelectorAll("button, select, input")) b.disabled = false;
  };
  const fix = (c, what, wait) => act(wait, () => api("POST", "/v1/fix", { key: c.key, do: what }), true);

  function parts(c) {
    const out = [];
    out.push(
      el(
        "div",
        { class: "row" },
        button("Logs", "ghost", () => void logDialog(s, c)),
        openLink(s),
      ),
    );
    if (c.actions?.length) {
      out.push(
        el(
          "div",
          { class: "field" },
          el("span", { class: "label" }, "Actions"),
          el(
            "div",
            { class: "wrap" },
            c.actions.map((a) => {
              const b = button(a.label, "ghost", () => act("Asking…", () => api("POST", `/v1/services/${s.id}/do`, { action: a.id }), false));
              b.disabled = c.needsKey;
              return b;
            }),
          ),
          c.needsKey ? el("p", { class: "hint" }, "These need its key. Edit adds it.") : null,
        ),
      );
    }
    out.push(
      el(
        "div",
        { class: "row" },
        el(
          "div",
          { class: "grow" },
          el("span", { class: "label" }, "How it runs"),
          el("div", { title: c.does }, c.name || runsAs[c.kind] || "Not known yet"),
          el("div", { class: "muted small" }, [runsAs[c.kind], c.host, capital(c.state)].filter(Boolean).join(" · ")),
        ),
        button("Change", "ghost", () => void runsDialog(s, c), `Change how ${s.name} runs`),
      ),
    );
    if (c.note) out.push(el("p", { class: "warn-text" }, sentence(c.note)));
    if (c.allow)
      out.push(
        allowBox(c.allow, () =>
          act("Windows asks for an administrator, on the agent's own screen…", () => api("POST", "/v1/fixes/allow", { key: c.key }), true),
        ),
      );
    if (c.takeOver) {
      out.push(
        el(
          "div",
          { class: "ask" },
          el(
            "p",
            {},
            `Let it run as you: Windows asks for an administrator, on the agent's own screen. Argus then ends ${c.name} and starts it again with your rights, in the same folder and with the same options.`,
          ),
          button("Take over", "ghost", () => act("Windows asks for an administrator…", () => api("POST", "/v1/fixes/allow", { key: c.key }), true)),
        ),
      );
    }
    if (!c.on) {
      out.push(
        el(
          "div",
          { class: "ask" },
          el("p", {}, "Let Argus start and stop things, here and on phones that were paired with the code?"),
          button("Allow it", "ghost", () => act("", () => api("PUT", "/v1/fixes", { on: true }), true)),
        ),
      );
      return out;
    }
    if (c.do?.length) {
      out.push(
        el(
          "div",
          { class: "wrap" },
          c.do.map((what) => {
            const word = { start: "Start", stop: "Stop" }[what] || "Restart";
            return button(word, what === "start" ? "primary" : "ghost", () => {
              const program = c.kind === "program" ? `Argus asks ${c.name} to close, and ends it if it takes longer than 10 seconds. ` : "";
              const after = what === "stop" ? "It stays off until somebody starts it." : "Then it starts it again.";
              if ((what === "stop" || (program && what === "restart")) && !confirm(`${word} ${s.name}?\n\n${program}${after}`)) return;
              void fix(c, what, { start: "Starting…", stop: "Stopping…" }[what] || "Restarting…");
            });
          }),
        ),
      );
    }
    if (c.canWrite || c.fixes?.length) {
      out.push(
        el(
          "div",
          { class: "field" },
          el(
            "div",
            { class: "row" },
            el("span", { class: "label grow" }, "Custom fixes"),
            c.canWrite ? button("Add a fix", "ghost small", () => ownFixDialog(s, c, null)) : null,
          ),
          c.fixes?.length
            ? c.fixes.map((f) => {
                const run = button(
                  "Run",
                  "ghost small",
                  () => {
                    if (confirm(`Run ${f.name}?\n\nIts script runs on ${c.host}.`)) void fix(c, `fix:${f.id}`, "Running…");
                  },
                  `Run ${f.name}`,
                );
                run.disabled = !f.can;
                return [
                  el(
                    "div",
                    { class: "row" },
                    el("div", { class: "grow" }, f.name, el("div", { class: "muted small" }, howItWent(f.ran))),
                    run,
                    c.canWrite
                      ? button(
                          "Change",
                          "ghost small",
                          () =>
                            ownFixDialog(
                              s,
                              c,
                              (c.choice.fixes || []).find((o) => o.id === f.id),
                            ),
                          `Change ${f.name}`,
                        )
                      : null,
                  ),
                  printed(f.ran),
                ];
              })
            : el("p", { class: "hint" }, "Scripts that get this service going again."),
        ),
      );
    }
    if (c.canAuto || c.auto || c.fixes?.length) {
      const now = c.autoFix ? `auto-fix:${c.autoFix}` : c.auto ? "auto-on" : "auto-off";
      const way = select(
        [
          ["auto-off", "Nothing"],
          ...(c.canAuto || c.auto ? [["auto-on", "Restart it"]] : []),
          ...(c.fixes || []).map((f) => [`auto-fix:${f.id}`, `Run: ${f.name}`]),
        ],
        now,
      );
      way.addEventListener(
        "change",
        () =>
          void act(
            "",
            async () => {
              await api("POST", "/v1/fix", { key: c.key, do: way.value });
            },
            true,
          ),
      );
      out.push(
        field(
          "When it goes down",
          way,
          c.autoFix
            ? c.gaveUp
              ? "That fix didn't help, so Argus leaves it alone until it runs again."
              : "Once, as soon as it counts as down. Not if you stop it here."
            : c.auto
              ? c.gaveUp
                ? "Three tries didn't help, so Argus leaves it alone until it runs again."
                : "Ten seconds after it stops, three times at most. Not if you stop it here."
              : "Argus only tells you.",
        ),
      );
    }
    return out;
  }
  await load();
}

const howItWent = (ran) => (ran ? `${ran.well ? "Worked" : "Didn't work"} at ${clock(ran.at)}` : "Has not been run yet");
const printed = (ran) => (ran?.output?.trim() ? el("pre", { class: "printed", tabindex: "0" }, ran.output.trim()) : null);

// Nothing is set up behind anyone's back: Windows asks itself, and elsewhere the
// command is there to be read, and run by hand.
function allowBox(a, permit) {
  if (a.ask) {
    return el(
      "div",
      { class: "ask" },
      el(
        "p",
        {},
        "Windows has to allow it once. It asks for an administrator, on the agent's own screen. Argus may then start and stop this, and nothing else.",
      ),
      button("Allow", "ghost", permit),
    );
  }
  return el(
    "div",
    { class: "ask" },
    el(
      "p",
      {},
      `${a.host} has to allow it once. ${a.windows ? "Run this there, in a terminal as administrator. It allows only this." : "Run this there. It allows exactly these restarts and nothing else."}`,
    ),
    el("pre", { class: "printed", tabindex: "0" }, a.command),
  );
}

function scriptField(script) {
  return field(
    "What it runs",
    script,
    "PowerShell on Windows, the shell elsewhere. It runs with the rights that the agent has there, so only add what you trust.",
  );
}

function ownFixDialog(s, c, old) {
  const id = old?.id || newId();
  const path = `/v1/controls/${s.id}/fixes/${id}`;
  const name = textInput(old?.name, { placeholder: "Clear its cache and start it" });
  const script = area(old?.script, 10);
  const back = () => {
    void servicePanel(s);
    return false;
  };
  openDialog({
    title: old ? old.name : `A fix for ${s.name}`,
    wide: true,
    content: [
      el("p", { class: "hint" }, `It runs on ${c.host}, when you ask for it, or by itself once ${s.name} is down if you pick it for that.`),
      field("Name", name),
      scriptField(script),
    ],
    onSave: async () => {
      await api("PUT", path, { id, name: name.value, script: script.value });
      return back();
    },
    onDelete: old
      ? {
          name: old.name,
          action: async () => {
            await api("DELETE", path);
            return back();
          },
        }
      : null,
  });
}

// How a service runs: as which program, service or container, and where its logs are.
async function runsDialog(s, c) {
  const body = el("div", { class: "fields" }, el("p", { class: "muted" }, `Looking around on ${c.host}…`));
  let read = null;
  openDialog({
    title: `How ${s.name} runs`,
    content: body,
    wide: true,
    onSave: async () => {
      if (!read) return false;
      await api("PUT", `/v1/controls/${s.id}`, read());
      void servicePanel(s);
      return false;
    },
  });
  let there;
  try {
    there = await api("GET", `/v1/controls/${s.id}/options`);
  } catch (e) {
    body.replaceChildren(el("p", { class: "error" }, e.message));
    return;
  }
  const was = c.choice;
  const names = { program: "Program", windows: "Service", systemd: "Service", docker: "Container" };
  const kind = select([["", "Find out"], ...there.kinds.map((k) => [k, names[k] || k])], there.kinds.includes(was.kind) ? was.kind : "");
  const path = textInput(was.path || (there.programs || []).find((p) => p.fits)?.path, { placeholder: "C:\\ProgramData\\Sonarr\\bin\\Sonarr.exe" });
  const options = textInput(was.options, { placeholder: "As it was started before" });
  const pick = (list, mine) => {
    list = [...(list || [])];
    if (mine && !list.some((x) => x.name === was.name && Boolean(x.own) === Boolean(was.own)))
      list.unshift({ name: was.name, title: "not there right now", own: was.own });
    const box = select(
      [
        ["", list.length ? "Choose one" : "There are none"],
        ...list.map((x, i) => [String(i), [x.name, x.title, x.runs ? "runs" : null].filter(Boolean).join(" · ")]),
      ],
      mine ? String(list.findIndex((x) => x.name === was.name && Boolean(x.own) === Boolean(was.own))) : list[0]?.fits ? "0" : "",
    );
    return { box, chosen: () => list[box.value] };
  };
  const services = pick(there.services, was.kind === "windows" || was.kind === "systemd");
  const containers = pick(there.containers, was.kind === "docker");
  const logs = area((was.logs || []).join("\n"), 3);
  const ideas = el("div", { class: "wrap" });
  const suggest = () =>
    ideas.replaceChildren(
      ...(there.logs || [])
        .filter((l) => !linesOf(logs).includes(l))
        .map((l) =>
          button(`Add ${l}`, "ghost small mono", () => {
            logs.value = [...linesOf(logs), l].join("\n");
            suggest();
          }),
        ),
    );
  logs.addEventListener("input", suggest);
  suggest();
  const by = {
    "": el(
      "p",
      { class: "hint" },
      !was.kind && c.kind ? `Argus found out by itself: ${c.does || c.name}` : "Argus finds out by itself while it runs, and looks again now and then.",
    ),
    program: el(
      "div",
      { class: "fields" },
      field("The program's file", path),
      field("Started with", options, "Only needed if it takes options and Argus never saw it run."),
    ),
    service: field("The service, closest first", services.box),
    docker: field("The container, closest first", containers.box),
  };
  const part = () => (kind.value === "windows" || kind.value === "systemd" ? "service" : kind.value);
  const show = () => {
    for (const [k, node] of Object.entries(by)) node.hidden = k !== part();
  };
  kind.addEventListener("change", show);
  show();
  body.replaceChildren(
    field("It is a", kind),
    ...Object.values(by),
    field("Log files, one per line", logs, "A container brings its own log. A folder stands for the newest log in it."),
    ideas,
  );
  read = () => {
    const choice = { kind: kind.value, auto: was.auto, logs: linesOf(logs) };
    if (part() === "program") return { ...choice, path: path.value.trim(), options: options.value.trim() };
    if (!part()) return choice;
    const one = (part() === "docker" ? containers : services).chosen();
    if (!one) throw new Error("Choose one from the list");
    return { ...choice, name: one.name, own: Boolean(one.own) };
  };
}

// ---- Logs ----

function logLine(line, wanted) {
  const kinds = logKinds(line);
  if (wanted) for (const m of line.matchAll(wanted)) for (let i = m.index; i < m.index + m[0].length; i++) kinds[i] += " found";
  const spans = [];
  for (let from = 0, i = 1; i <= line.length; i++) {
    if (i < line.length && kinds[i] === kinds[from]) continue;
    spans.push(kinds[from] ? el("span", { class: kinds[from] }, line.slice(from, i)) : line.slice(from, i));
    from = i;
  }
  const weight = kinds.some((k) => k.startsWith("bad")) ? "is-bad" : kinds.some((k) => k.startsWith("warning")) ? "is-warning" : "";
  return el("div", { class: `log-line ${weight}` }, spans.length ? spans : " ");
}

async function logDialog(s, c) {
  if (!c.logs?.length) {
    openDialog({
      title: `No log of ${s.name} yet`,
      content: el("p", {}, "Say which files it writes its log to. Argus suggests those that it finds."),
      extra: [button("Choose logs", "ghost", () => void runsDialog(s, c))],
    });
    return;
  }
  const which = select(
    c.logs.map((l) => [l.id, l.name]),
    c.logs[0].id,
  );
  const search = textInput("", { type: "search", placeholder: "Only lines with", "aria-label": "Only lines with" });
  const regex = check("Regular expression", false);
  const paper = el("div", { class: "log", tabindex: "0", role: "log", "aria-label": `Log of ${s.name}` });
  const found = el("p", { class: "hint", role: "status" });
  let text = null;
  const show = (toEnd) => {
    const end = toEnd || paper.scrollTop >= paper.scrollHeight - paper.clientHeight - 30;
    const want = search.value.trim();
    found.textContent = "";
    let wanted = null;
    try {
      wanted = want ? new RegExp(regex.input.checked ? want : want.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "gi") : null;
    } catch {
      paper.textContent = "That isn't a complete regular expression yet.";
      return;
    }
    const all = (text || "").trimEnd().split("\n");
    const lines = wanted ? all.filter((l) => l.search(wanted) >= 0) : all;
    if (!text) paper.textContent = "There is nothing in it yet.";
    else if (!lines.length) paper.textContent = "No line has that.";
    else paper.replaceChildren(...lines.map((l) => logLine(l, wanted)));
    if (wanted && text) found.textContent = `${lines.length} of ${count(all.length, "line")}`;
    if (end) paper.scrollTop = paper.scrollHeight;
  };
  const read = async (first) => {
    const id = which.value;
    try {
      const got = (await api("GET", `/v1/controls/${s.id}/logs/${encodeURIComponent(id)}`)).text;
      if (id !== which.value || (!first && got === text)) return;
      text = got;
      // Somebody who marks something to copy it keeps it.
      if (first || !paper.contains(getSelection().anchorNode) || getSelection().isCollapsed) show(first);
    } catch (e) {
      if (id === which.value) {
        text = null;
        paper.textContent = sentence(e.message);
      }
    }
  };
  which.addEventListener("change", () => {
    paper.textContent = "Reading…";
    void read(true);
  });
  search.addEventListener("input", () => show(true));
  regex.input.addEventListener("change", () => show(true));
  const timer = setInterval(() => {
    if (!document.hidden) void read(false);
  }, 5000);
  openDialog({
    title: `Logs of ${s.name}`,
    wide: "logs",
    content: [c.logs.length > 1 ? field("Log", which) : null, el("div", { class: "row" }, search, regex.node), found, paper],
    onClose: () => clearInterval(timer),
  });
  paper.textContent = "Reading…";
  await read(true);
}

// ---- Fixes ----

async function loadFixes() {
  if (!catalog.canManage) return;
  let list;
  try {
    list = await api("GET", "/v1/fixes");
  } catch {
    $("#fixes-card").hidden = true;
    return;
  }
  $("#fixes-card").hidden = false;
  if (!$("#fixes-on").disabled) $("#fixes-on").checked = list.on;
  $("#fixes-state").textContent = list.on ? "On" : "Off";
  const ready = list.fixes.filter((f) => f.kind && !f.denied).length;
  $("#fixes-can").disabled = !list.on;
  $("#fixes-text").textContent = list.on ? `It can start ${ready} of ${count(list.fixes.length, "thing")}.` : "";
  $("#fixes-can").onclick = () => fixesDialog(list);
  $("#fixes-custom").onclick = () => customDialog(list);
}

async function setFixes(ev) {
  ev.target.disabled = true;
  $("#fixes-state").textContent = "Finding out how everything runs…";
  try {
    await api("PUT", "/v1/fixes", { on: ev.target.checked });
  } catch (e) {
    alert(e.message);
  }
  ev.target.disabled = false;
  void loadFixes();
}

function fixesDialog(list) {
  const look = button("Look again", "ghost", async () => {
    look.disabled = true;
    look.textContent = "Looking…";
    try {
      fixesDialog(await api("POST", "/v1/fixes/find"));
    } catch (e) {
      look.textContent = e.message;
    }
  });
  const rank = (f) => (f.kind && !f.denied ? 0 : f.denied ? 1 : 2);
  const permit = async () => {
    try {
      await api("POST", "/v1/fixes/allow", { key: "" });
      fixesDialog(await api("GET", "/v1/fixes"));
    } catch (e) {
      alert(e.message);
    }
  };
  openDialog({
    title: "What Argus can start",
    wide: true,
    extra: [look],
    content: [
      el(
        "p",
        { class: "hint" },
        "Argus finds out by itself how things run while they are well, and does nothing until somebody asks for it, or switches on for a service that it starts again by itself. Open a service to say how it runs yourself.",
      ),
      (list.allow || []).map((a) => allowBox(a, permit)),
      list.fixes.length
        ? [...list.fixes]
            .sort((a, b) => rank(a) - rank(b))
            .map((f) =>
              el(
                "div",
                { class: `drive ${["ok", "warn", ""][rank(f)]}` },
                el("span", { class: "dot" }),
                el(
                  "div",
                  {},
                  el("div", { class: "drive-name" }, f.name, el("span", { class: "muted" }, ` ${f.host}`)),
                  f.does ? el("div", { class: "drive-facts" }, f.does) : null,
                  f.note ? el("div", { class: "muted small" }, f.note) : null,
                ),
              ),
            )
        : el("p", { class: "muted" }, "There is nothing to start yet. Add a service, or switch on a machine's containers."),
    ],
  });
}

function customDialog(list) {
  const said = el("p", { class: "said down", role: "status" });
  const row = (f) => {
    const run = button(
      f.busy ? "Running…" : "Run",
      "ghost small",
      async () => {
        if (!confirm(`Run ${f.name}?\n\nIts script runs on ${f.host}.`)) return;
        run.disabled = true;
        run.textContent = "Running…";
        let wrong = "";
        try {
          await api("POST", "/v1/fix", { key: f.key });
        } catch (e) {
          wrong = e.message;
        }
        if (!run.isConnected) return; // closed meanwhile
        try {
          customDialog(await api("GET", "/v1/fixes"));
        } catch (e) {
          wrong = wrong || e.message;
        }
        if (wrong) document.querySelector("#dialog .said").textContent = sentence(wrong);
      },
      `Run ${f.name}`,
    );
    run.disabled = f.busy;
    return [
      el(
        "div",
        { class: "row" },
        el("div", { class: "grow" }, f.name, el("div", { class: "muted small" }, `${f.host} · ${f.busy ? "is running" : howItWent(f.last)}`)),
        run,
        button("Change", "ghost small", () => customFixDialog(list, f), `Change ${f.name}`),
      ),
      printed(f.last),
    ];
  };
  openDialog({
    title: "Custom fixes",
    wide: true,
    extra: [button("Add a fix", "ghost", () => customFixDialog(list, null))],
    content: [
      el(
        "p",
        { class: "hint" },
        "Argus runs one only when somebody asks for it: here, in a terminal, or on a phone that was paired with the code. A phone sees the name, and not what is run or printed.",
      ),
      said,
      list.custom?.length ? list.custom.map(row) : el("p", { class: "muted" }, "There is none yet."),
    ],
  });
}

function customFixDialog(list, f) {
  const name = textInput(f?.name, { placeholder: "Clear the cache" });
  const hosts = [...new Set([...(list.machines || []), ...(f ? [f.host] : [])])];
  const host = select(
    hosts.map((h) => [h, h]),
    f?.host || hosts[0],
  );
  const script = area(f?.script, 10);
  const path = `/v1/fixes/custom/${f?.id || newId()}`;
  openDialog({
    title: f?.name || "Add a fix",
    wide: true,
    content: [field("Name", name), field("On", host), scriptField(script)],
    onSave: async () => {
      customDialog(await api("PUT", path, { name: name.value, host: host.value, script: script.value }));
      return false;
    },
    onDelete: f
      ? {
          name: f.name,
          action: async () => {
            customDialog(await api("DELETE", path));
            return false;
          },
        }
      : null,
  });
}

document.addEventListener("DOMContentLoaded", () => $("#fixes-on").addEventListener("change", (ev) => void setFixes(ev)));
