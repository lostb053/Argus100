"use strict";

// The Services and Settings sections. Uses the helpers of app.js.
/* global $, clock, count, el, levelClass, loadAccess, loadChecks, loadFixes, machineDialog, openLink, pauseButton, servicePanel, setup, token */
/* exported pairDialog */

let catalog = { hosts: [], services: [], keysShared: false, canManage: false };
let types = [];
let switchingDocker = false;
let askingDrives = false; // while the Windows prompt is open

async function api(method, path, body) {
  const r = await fetch(path, {
    method,
    headers: { Authorization: `Bearer ${token}`, ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
  });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || `HTTP ${r.status}`);
  return data;
}

async function loadServices() {
  if (!token) return;
  try {
    catalog = await api("GET", "/v1/services");
    if (catalog.canManage && !types.length) types = (await api("GET", "/v1/manage")).types;
    if (catalog.canManage && !askingDrives) renderDriveReader(await api("GET", "/v1/drive-reader"));
    if (catalog.canManage && !switchingDocker) renderDocker((await api("GET", "/v1/docker")).hosts);
    if (catalog.canManage) void renderDaily();
    if (catalog.canManage) renderAlerts((await api("GET", "/v1/alerts")).channels);
    renderServices();
    renderSettings();
    void loadAccess();
    void loadChecks();
    void loadFixes();
  } catch (e) {
    $("#services").replaceChildren(el("p", { class: "muted" }, `Not available: ${e.message}`));
  }
}

function typeOf(id) {
  return types.find((t) => t.id === id) || { id, label: id };
}

function percent(v) {
  if (v === null || v === undefined) return "–";
  return v === 1 ? "100%" : `${(Math.floor(v * 1000) / 10).toFixed(1)}%`;
}

function serviceState(s) {
  if (!s.status) return "";
  return s.status.online ? "ok" : s.status.down ? "down" : "warn";
}

function serviceFacts(s) {
  if (!s.status) return "checking…";
  if (!s.status.online) return s.status.error || "not answering";
  return [
    `${s.status.latencyMs || 0} ms`,
    s.status.via,
    s.status.httpCode >= 500 ? `HTTP ${s.status.httpCode}, counted as up` : null,
    s.status.certificate ? `its certificate ${s.status.certificate}` : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

function uptimeBar(u) {
  const label = `Uptime over the last 24 hours: ${percent(u.day)}`;
  return el(
    "div",
    { class: "bar", role: "img", "aria-label": label, title: label },
    (u.levels || []).map((l) => el("span", { class: levelClass(l) })),
  );
}

function serviceCard(s) {
  const state = serviceState(s);
  const u = s.uptime;
  return el(
    "article",
    { class: `panel ${state}`, "aria-label": `${s.name}, ${state === "ok" ? "online" : state === "" ? "not checked yet" : "offline"}` },
    el(
      "div",
      { class: "host-head" },
      el("span", { class: "dot" }),
      el("span", { class: "host-name" }, s.name),
      s.hasKey ? el("span", { class: "badge" }, s.keepKey ? "key, not shared" : "key") : null,
      el("span", { class: "spacer" }),
      openLink(s),
      catalog.canManage ? button("Details", "ghost small", () => void servicePanel(s), `Details of ${s.name}`) : null,
    ),
    el("p", { class: "sub mono" }, serviceFacts(s)),
    u ? uptimeBar(u) : null,
    el(
      "div",
      { class: "card-foot" },
      u
        ? el(
            "dl",
            { class: "uptimes" },
            [
              ["24h", u.day],
              ["7d", u.week],
              ["30d", u.month],
            ].map(([k, v]) => el("div", {}, el("dt", {}, k), el("dd", {}, percent(v)))),
          )
        : null,
      el("span", { class: "spacer" }),
      el(
        "div",
        { class: "row" },
        catalog.canManage
          ? moveButtons(
              "services",
              catalog.services.filter((x) => x.host === s.host),
              s,
            )
          : null,
        pauseButton(`service:${s.id}`, s.name),
      ),
    ),
  );
}

function renderServices() {
  const list = catalog.services;
  const up = list.filter((s) => s.status?.online).length;
  $("#service-count").textContent = list.length ? `${up}/${list.length}` : "";
  document.body.classList.toggle("read-only", !catalog.canManage);
  const groups = catalog.hosts.map((h) => [h, list.filter((s) => s.host === h.id)]).filter(([, l]) => l.length);
  $("#services").replaceChildren(
    ...(list.length
      ? groups.map(([h, l]) => el("section", {}, el("h3", { class: "group" }, h.name), el("div", { class: "grid" }, l.map(serviceCard))))
      : [
          el(
            "div",
            { class: "panel empty" },
            el("h3", {}, "No services yet"),
            el(
              "p",
              { class: "muted" },
              catalog.canManage
                ? "Add one, let the agent find them, or import the ones you already have in the Argus app under Settings."
                : "Add them on the agent's own computer.",
            ),
          ),
        ]),
  );
  $("#fetch-keys").hidden = !list.some((s) => typeOf(s.type).fetch);
  $("#compose").hidden = !list.length;
}

function renderSettings() {
  $("#read-only").hidden = catalog.canManage;
  $("#share").checked = catalog.keysShared;
  $("#share-state").textContent = catalog.keysShared ? "On" : "Off";
  $("#service-host-count").textContent = catalog.hosts.length || "";
  $("#addresses").hidden = !catalog.hosts.length;
  $("#service-hosts").replaceChildren(
    ...catalog.hosts.map((h) =>
      el(
        "article",
        { class: "panel" },
        el(
          "div",
          { class: "host-head" },
          el("span", { class: "host-name" }, h.name),
          el("span", { class: "spacer" }),
          catalog.canManage ? moveButtons("hosts", catalog.hosts, h) : null,
          catalog.canManage ? button("Edit", "ghost small", () => hostDialog(h), `Edit ${h.name}`) : null,
        ),
        h.addresses.map((a, i) =>
          el("p", { class: "sub flush" }, el("span", { class: "priority" }, i + 1), el("span", { class: "mono" }, a.address), a.label ? ` ${a.label}` : ""),
        ),
        isWatched(h) ? null : el("p", { class: "hint" }, "Only its address is known. Its processor, disks and containers are not watched."),
      ),
    ),
  );
}

// isWatched says whether the agent reads the machine h, and not only its services.
// Who may not change things isn't told.
function isWatched(h) {
  return !catalog.machines || catalog.machines.some((m) => m.host === h.id);
}

// moveButtons swap item with the one before or after it in group, which is part
// of catalog[kind].
function moveButtons(kind, group, item) {
  if (group.length < 2) return null;
  const at = group.indexOf(item);
  return [
    [-1, "↑", "up"],
    [1, "↓", "down"],
  ].map(([step, arrow, word]) => {
    const other = group[at + step];
    const b = button(
      arrow,
      "ghost small move",
      async () => {
        const list = catalog[kind].map((x) => (x === item ? other : x === other ? item : x));
        try {
          await api("PUT", "/v1/order", { [kind]: list.map((x) => x.id) });
        } catch (e) {
          alert(e.message);
        }
        await loadServices();
        // The card was drawn again: keep the focus for the next press.
        const again = document.querySelector(`[aria-label="${CSS.escape(`Move ${item.name} ${word}`)}"]`);
        if (again && !again.disabled) again.focus();
      },
      `Move ${item.name} ${word}`,
    );
    b.disabled = !other;
    return b;
  });
}

function renderDriveReader(state) {
  $("#drive-reader-card").hidden = !state.useful;
  $("#drive-reader").checked = state.on;
  $("#drive-reader-state").textContent = state.on ? "On" : "Off";
}

function renderDocker(hosts) {
  $("#docker-card").hidden = !hosts.length;
  $("#docker-hosts").replaceChildren(
    ...hosts.map((h) => {
      const box = el("input", { type: "checkbox", role: "switch", checked: h.on, disabled: h.fixed });
      box.addEventListener("change", () => setDocker(h.name, box));
      return el(
        "div",
        { class: "switch-row" },
        el("label", { class: "switch" }, box, h.name, h.fixed ? el("span", { class: "muted" }, "set in config.yaml") : null),
        h.error ? el("p", { class: "switch-note" }, h.error) : null,
      );
    }),
  );
}

async function setDocker(host, box) {
  switchingDocker = true;
  box.disabled = true;
  try {
    await api("PUT", `/v1/docker/${encodeURIComponent(host)}`, { on: box.checked });
  } catch (e) {
    alert(e.message);
  }
  switchingDocker = false;
  void loadServices();
}

// Not every agent can update itself, and then this one has no switch either.
async function renderDaily() {
  try {
    $("#daily").checked = (await api("GET", "/v1/update/daily")).on;
    $("#daily-row").hidden = false;
  } catch {
    $("#daily-row").hidden = true;
  }
}

async function setDaily(ev) {
  try {
    await api("PUT", "/v1/update/daily", { on: ev.target.checked });
  } catch (e) {
    alert(e.message);
  }
  void renderDaily();
}

async function setDriveReader(ev) {
  askingDrives = true;
  ev.target.disabled = true;
  $("#drive-reader-state").textContent = "Answer the Windows prompt. It may be waiting in the taskbar.";
  try {
    await api("PUT", "/v1/drive-reader", { on: ev.target.checked });
  } catch (e) {
    alert(e.message);
  }
  askingDrives = false;
  ev.target.disabled = false;
  void loadServices();
}

const alertNames = { ntfy: "ntfy", telegram: "Telegram", webhook: "Webhook" };

function renderAlerts(channels) {
  // The buttons stay as they are unless something changed, to keep the focus.
  const box = $("#alerts");
  const now = JSON.stringify(channels.map((c) => [c.kind, c.on, c.error, c.server, c.on && c.topic, c.chat, c.url, c.hasToken]));
  if (box.dataset.shown === now) return;
  box.dataset.shown = now;
  box.replaceChildren(
    ...channels.map((c) => {
      const name = alertNames[c.kind];
      const word = c.on ? "Change" : "Set up";
      return el(
        "div",
        { class: "switch-row" },
        el(
          "div",
          { class: "row" },
          el("span", {}, name),
          el("span", { class: "muted" }, c.on ? "On" : "Off"),
          el("span", { class: "spacer" }),
          button(word, "ghost small", () => alertDialog(c), `${word} ${name}`),
        ),
        c.on && c.error ? el("p", { class: "switch-note" }, `The last message could not be sent: ${c.error}`) : null,
      );
    }),
  );
}

// alertDialog sets up one way to hear about problems without the app.
function alertDialog(c) {
  const topic = textInput(c.topic);
  const server = textInput(c.server);
  const chat = textInput(c.chat, { placeholder: "Found by itself" });
  const url = textInput(c.url, { placeholder: "https://" });
  const token = textInput("", { type: "password", autocomplete: "new-password", placeholder: c.hasToken ? "Saved. Leave empty to keep it" : "" });
  const clear = check("Remove the saved token", false);
  const on = check("Send alerts this way", true);
  const said = el("p", { class: "hint", role: "status" });
  const read = () => ({
    on: on.input.checked,
    topic: topic.value,
    server: server.value,
    chat: chat.value,
    url: url.value,
    token: token.value,
    noToken: clear.input.checked,
  });
  const test = button("Send a test", "ghost", async () => {
    test.disabled = true;
    said.textContent = "Sending…";
    try {
      const sent = await api("POST", `/v1/alerts/${c.kind}/test`, read());
      said.textContent = `Sent${sent.chat ? ` to ${sent.chat}` : ""}. It should arrive in a moment.`;
    } catch (e) {
      said.textContent = e.message;
    }
    test.disabled = false;
  });
  const fields = {
    ntfy: () => [
      field("Topic", topic, "Subscribe to it in the ntfy app. Whoever knows it can read your alerts, so keep one that is hard to guess."),
      field("Server", server, "Leave it as it is, unless you run ntfy yourself."),
      field("Access token, if your server needs one", token),
      c.hasToken ? clear.node : null,
    ],
    telegram: () => [
      el(
        "p",
        { class: "hint" },
        "Write to @BotFather in Telegram, send /newbot and copy the token here. Then send your new bot any message, so that it may write to you.",
      ),
      field("The bot's token", token),
      field("Chat", chat, "Leave it empty to use the chat that you wrote to the bot in."),
    ],
    webhook: () => [field("Address", url, "The alert is sent there as JSON, in a form that Discord, Slack and Mattermost show as a message.")],
  }[c.kind]();
  openDialog({
    title: `Alerts through ${c.kind === "webhook" ? "a webhook" : alertNames[c.kind]}`,
    content: [...fields, on.node, el("div", { class: "row" }, test), said],
    onSave: () => api("PUT", `/v1/alerts/${c.kind}`, read()),
  });
}

// checkUpdate looks for a new version, and the second click installs it.
async function checkUpdate() {
  const box = $("#update");
  const text = $("#update-text");
  box.disabled = true;
  try {
    if (box.dataset.version) {
      text.textContent = `Installing ${box.dataset.version}…`;
      const { version } = await api("POST", "/v1/update");
      text.textContent = `Installed ${version}. Restarting…`;
      await waitForVersion(version);
      return;
    }
    text.textContent = "Checking…";
    const r = await api("GET", "/v1/update");
    if (!r.newer) {
      text.textContent = `You have the latest version, ${r.current}.`;
    } else if (r.command) {
      text.replaceChildren(`Version ${r.latest} is out. To install it, run `, el("code", {}, r.command), " and restart the agent.");
    } else {
      text.replaceChildren(`Version ${r.latest} is out. `, el("a", { href: r.page, target: "_blank", rel: "noreferrer" }, "See what's new"));
      box.dataset.version = r.latest;
      box.textContent = "Install and restart";
    }
  } catch (e) {
    text.textContent = e.message;
    delete box.dataset.version;
    box.textContent = "Check for updates";
  }
  box.disabled = false;
}

// waitForVersion reloads the page once the new agent answers. As a Windows
// service that takes half a minute.
async function waitForVersion(version) {
  for (let i = 0; i < 60; i++) {
    await new Promise((done) => {
      setTimeout(done, 2000);
    });
    const answer = await fetch("/v1/ping", { cache: "no-store" })
      .then((r) => r.json())
      .catch(() => null);
    if (answer?.version === version) {
      location.reload();
      return;
    }
  }
  $("#update-text").textContent = "The agent has not come back yet. See its log.";
}

function button(text, cls, onClick, label) {
  const b = el("button", { type: "button", class: cls, "aria-label": label }, text);
  b.addEventListener("click", onClick);
  return b;
}

// openDialog shows a form. onSave may return false to keep it open, or throw
// to show an error. Without onSave there is only a Close button.
function openDialog({ title, content, save, onSave, onDelete, onClose, extra, wide }) {
  const dlg = $("#dialog");
  const error = el("p", { class: "error", role: "alert" });
  const submit = onSave ? el("button", { type: "submit", class: "primary" }, save || "Save") : null;
  const run = async (action) => {
    error.textContent = "";
    if (submit) submit.disabled = true;
    try {
      if ((await action()) !== false) dlg.close();
      void loadServices();
    } catch (e) {
      error.textContent = e.message;
    } finally {
      if (submit) submit.disabled = false;
    }
  };
  const form = el(
    "form",
    { novalidate: true },
    el("h2", { id: "dialog-title" }, title),
    el("div", { class: "fields" }, content),
    error,
    el(
      "div",
      { class: "actions" },
      onDelete
        ? button(onDelete.word || "Delete", "ghost danger", () => {
            if (confirm(`${onDelete.word || "Delete"} ${onDelete.name}?`)) void run(onDelete.action);
          })
        : null,
      extra,
      el("span", { class: "spacer" }),
      button(onSave ? "Cancel" : "Close", "ghost", () => dlg.close()),
      submit,
    ),
  );
  form.addEventListener("submit", (ev) => {
    ev.preventDefault();
    if (onSave) void run(onSave);
  });
  // One dialog after another uses the same window: what the first one kept up ends.
  if (dlg.open && dlg.ended) dlg.ended();
  dlg.ended = onClose;
  dlg.className = wide ? (wide === true ? "wide" : wide) : "";
  dlg.replaceChildren(form);
  // Whatever it showed, such as a pairing code, must not linger in the page.
  dlg.onclose = () => {
    dlg.replaceChildren();
    dlg.ended = null;
    if (onClose) onClose();
  };
  if (!dlg.open) dlg.showModal();
}

let fieldId = 0;
function field(label, input, hint) {
  input.id = `f${++fieldId}`;
  return el("div", { class: "field" }, el("label", { for: input.id }, label), input, hint ? el("p", { class: "hint" }, hint) : null);
}

function textInput(value, attrs) {
  const i = el("input", { type: "text", autocomplete: "off", spellcheck: "false", ...attrs });
  i.value = value === undefined ? "" : value;
  return i;
}

function select(options, value) {
  const s = el(
    "select",
    {},
    options.map(([v, text]) => el("option", { value: v }, text)),
  );
  s.value = value;
  return s;
}

function check(label, checked, attrs) {
  const i = el("input", { type: "checkbox", ...attrs });
  i.checked = checked;
  return { input: i, node: el("label", { class: "check" }, i, label) };
}

// crypto.randomUUID only exists on https and localhost pages.
function newId() {
  return [...crypto.getRandomValues(new Uint8Array(5))].map((b) => b.toString(16).padStart(2, "0")).join("");
}

function serviceDialog(s) {
  const isNew = !s;
  // The machines that the agent reads are offered too. It makes an entry with their
  // address once a service is on them.
  const places = [
    ...catalog.hosts.map((h) => [h.id, h.name]),
    ...(catalog.machines || []).filter((m) => !m.host).map((m) => [`machine:${m.name}`, m.name]),
    ["", "Another machine…"],
  ];
  s = s || { id: newId(), name: "", type: "generic", host: places[0][0], scheme: "http", port: "", path: "" };
  const name = textInput(s.name);
  const type = select(
    types.map((t) => [t.id, t.label]),
    s.type,
  );
  const host = select(places, s.host);
  const made = newId(); // the same one if saving has to be tried again
  const hostName = textInput("", { placeholder: "Home server" });
  const hostAddress = textInput("", { placeholder: "IP address or name" });
  const another = el("div", { class: "row" }, field("Its name", hostName), field("Its address", hostAddress));
  const where = () => {
    another.hidden = host.value !== "";
  };
  host.addEventListener("change", where);
  where();
  const scheme = select(
    [
      ["http", "http"],
      ["https", "https"],
    ],
    s.scheme,
  );
  const port = textInput(s.port, { inputmode: "numeric" });
  const path = textInput(s.path, { placeholder: "/sonarr" });
  const key = textInput("", { type: "password", autocomplete: "new-password", placeholder: s.hasKey ? "Saved. Leave empty to keep it" : "" });
  const clear = check("Remove the saved key", false);
  const keep = check("Don't share this key with phones", Boolean(s.keepKey));
  const anyAnswer = check("Count server errors, such as 502, as up", Boolean(s.anyAnswer));
  const keyField = field("API key", key);
  const keyBox = el("div", { class: "fields" }, keyField, s.hasKey ? clear.node : null, keep.node);
  const update = (fill) => {
    const t = typeOf(type.value);
    keyBox.hidden = !t.keyHint;
    keyField.querySelector("label").textContent = `${t.keyHint || "API key"} (optional)`;
    if (fill && isNew) {
      if (t.port) port.value = t.port;
      path.value = t.path || "";
      if (!name.value || types.some((x) => x.label === name.value)) name.value = t.id === "generic" ? "" : t.label;
    }
  };
  type.addEventListener("change", () => update(true));
  update(false);
  openDialog({
    title: isNew ? "Add a service" : s.name,
    content: [
      field("Kind", type, "Choose Other for anything that isn't listed. Argus then only checks that it answers."),
      field("Name", name),
      field("Runs on", host),
      another,
      el("div", { class: "row" }, field("Scheme", scheme), field("Port", port)),
      field("Path (optional)", path),
      anyAnswer.node,
      keyBox,
    ],
    onSave: async () => {
      if (!host.value) await api("PUT", `/v1/hosts/${made}`, { name: hostName.value, addresses: [{ address: hostAddress.value, priority: 1 }] });
      const body = {
        name: name.value,
        type: type.value,
        host: host.value || made,
        scheme: scheme.value,
        port: Number(port.value) || 0,
        path: path.value,
        keepKey: keep.input.checked,
        anyAnswer: anyAnswer.input.checked,
      };
      if (key.value) body.apiKey = key.value;
      else if (clear.input.checked) body.apiKey = "";
      await api("PUT", `/v1/services/${s.id}`, body);
    },
    onDelete: isNew ? null : { name: s.name, action: () => api("DELETE", `/v1/services/${s.id}`) },
  });
}

function hostDialog(h) {
  const name = textInput(h.name);
  const rows = el("ol", { class: "addresses" });
  // The order is the priority, so number the rows again after every change.
  const renumber = () =>
    [...rows.children].forEach((row, i, all) => {
      row.querySelector(".priority").textContent = i + 1;
      const [up, down] = row.querySelectorAll(".move");
      up.disabled = i === 0;
      down.disabled = i === all.length - 1;
    });
  const move = (row, step) => {
    if (step < 0) row.previousElementSibling.before(row);
    else row.nextElementSibling.after(row);
    renumber();
  };
  const addRow = (a) => {
    const address = textInput(a.address, { placeholder: "192.168.1.10", "aria-label": "IP address or name" });
    const label = textInput(a.label, { placeholder: "Label, e.g. LAN", "aria-label": "Label" });
    const row = el(
      "li",
      { class: "row" },
      el("span", { class: "priority" }),
      address,
      label,
      button("↑", "ghost small move", () => move(row, -1), "Try this address earlier"),
      button("↓", "ghost small move", () => move(row, 1), "Try this address later"),
      button(
        "✕",
        "ghost small",
        () => {
          row.remove();
          renumber();
        },
        "Remove address",
      ),
    );
    row.read = () => ({ ...a, address: address.value, label: label.value });
    rows.append(row);
    renumber();
  };
  h.addresses.forEach(addRow);
  openDialog({
    title: h.name,
    content: [
      field("Name", name),
      el(
        "div",
        { class: "field" },
        el("span", { class: "label" }, "Addresses by priority"),
        rows,
        el("p", { class: "hint" }, "The agent and your phone try them in this order and use the first that answers."),
      ),
      button("Add an address", "ghost small", () => addRow({ label: "", address: "" })),
    ],
    extra: isWatched(h) || !setup ? null : button("Watch it too", "ghost", () => machineDialog(null, h)),
    onSave: () => api("PUT", `/v1/hosts/${h.id}`, { name: name.value, addresses: [...rows.children].map((r, i) => ({ ...r.read(), priority: i + 1 })) }),
    onDelete: { name: `the addresses of ${h.name}`, action: () => api("DELETE", `/v1/hosts/${h.id}`) },
  });
}

function backupDialog() {
  const pass = textInput("", { type: "password", autocomplete: "new-password" });
  const again = textInput("", { type: "password", autocomplete: "new-password" });
  openDialog({
    title: "Back up the agent",
    content: [
      el(
        "p",
        { class: "muted" },
        "Services, history, settings, keys and config.yaml in one zip file. The keys and the config are encrypted with this password. Without it they are lost.",
      ),
      field("Password, at least 8 characters", pass),
      field("Once more", again),
    ],
    save: "Save backup",
    onSave: async () => {
      if (pass.value !== again.value) throw new Error("The passwords differ");
      const answer = await fetch("/v1/backup", {
        method: "POST",
        headers: { Authorization: `Bearer ${token}` },
        body: JSON.stringify({ password: pass.value }),
        cache: "no-store",
      });
      if (!answer.ok) throw new Error((await answer.json().catch(() => ({}))).error || `HTTP ${answer.status}`);
      const link = el("a", { href: URL.createObjectURL(await answer.blob()), download: `argus-agent-${new Date().toISOString().slice(0, 10)}.zip` });
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    },
  });
}

function restoreDialog() {
  const file = el("input", { type: "file", accept: ".zip" });
  const pass = textInput("", { type: "password", autocomplete: "off" });
  openDialog({
    title: "Restore a backup",
    content: [
      el(
        "p",
        { class: "muted" },
        "This replaces the services, history, settings, keys and config of this agent, and restarts it. What is here now is kept in the folder before-restore.",
      ),
      field("Backup file", file),
      field("Its password", pass),
    ],
    save: "Restore and restart",
    onSave: async () => {
      if (!file.files.length) throw new Error("Choose the backup file");
      const { agent } = await api("GET", "/v1/status");
      const form = new FormData();
      form.append("password", pass.value);
      form.append("file", file.files[0]);
      const answer = await fetch("/v1/restore", { method: "POST", headers: { Authorization: `Bearer ${token}` }, body: form });
      if (!answer.ok) throw new Error((await answer.json().catch(() => ({}))).error || `HTTP ${answer.status}`);
      openDialog({ title: "Restoring", content: el("p", {}, "The backup is fine. The agent is restarting with it…") });
      await waitForRestart(agent.startedAt);
      return false;
    },
  });
}

// waitForRestart reloads the page once the agent runs again. A 401 means so
// too: the restored config can have another token.
async function waitForRestart(before) {
  for (let i = 0; i < 60; i++) {
    await new Promise((done) => {
      setTimeout(done, 1000);
    });
    const answer = await fetch("/v1/status", { headers: { Authorization: `Bearer ${token}` }, cache: "no-store" }).catch(() => null);
    if (answer?.status === 401 || (answer?.ok && (await answer.json()).agent.startedAt !== before)) {
      location.reload();
      return;
    }
  }
  throw new Error("The agent has not come back yet. See its log.");
}

async function discoverDialog() {
  openDialog({ title: "Find services", content: el("p", { class: "muted" }, "Looking at the usual ports of every machine…") });
  let found;
  try {
    found = (await api("POST", "/v1/services/discover")).services;
  } catch (e) {
    found = e;
  }
  if (!$("#dialog").open) return; // closed meanwhile
  if (found instanceof Error || !found.length) {
    openDialog({ title: "Find services", content: el("p", {}, found instanceof Error ? found.message : "Nothing new was found.") });
    return;
  }
  const hostName = (id) => catalog.hosts.find((h) => h.id === id)?.name || id.replace("machine:", "");
  const boxes = found.map((s) => ({ s, ...check(`${s.name} · ${hostName(s.host)}:${s.port}${s.path}`, true) }));
  openDialog({
    title: "Find services",
    content: [el("p", { class: "muted" }, "Something answers here. The names are guesses from the port, so untick what is wrong."), boxes.map((b) => b.node)],
    save: "Add",
    onSave: async () => {
      for (const b of boxes) if (b.input.checked) await api("PUT", `/v1/services/${b.s.id}`, b.s);
    },
  });
}

function fetchKeysDialog() {
  const user = textInput("", { autocomplete: "off" });
  const pass = textInput("", { type: "password", autocomplete: "off" });
  const boxes = catalog.services
    .filter((s) => typeOf(s.type).fetch)
    .map((s) => {
      const host = catalog.hosts.find((h) => h.id === s.host);
      const where = (host?.addresses || []).map((a) => a.address).join(" or ");
      return { s, ...check(`${s.name} · ${s.scheme}://${where}:${s.port}${s.hasKey ? ", has a key" : ""}`, !s.hasKey) };
    });
  openDialog({
    title: "Fetch API keys",
    content: [
      el(
        "p",
        { class: "muted" },
        "The login you use for these services' own web pages. It is sent to those you tick, so check that their addresses are right. Leave it empty for services that ask for none on your network. It is kept only for AdGuard Home and Navidrome, where it is the key.",
      ),
      field("Username", user),
      field("Password", pass),
      boxes.map((b) => b.node),
    ],
    save: "Fetch",
    onSave: async () => {
      const { results } = await api("POST", "/v1/keys/fetch", {
        user: user.value.trim(),
        password: pass.value,
        services: boxes.filter((b) => b.input.checked).map((b) => b.s.id),
      });
      openDialog({
        title: "Fetch API keys",
        content: results?.length
          ? results.map((r) =>
              el(
                "div",
                { class: `result ${r.found ? "ok" : "down"}` },
                el("span", { class: "dot" }),
                el("span", {}, r.name),
                el("span", { class: "spacer" }),
                el("span", { class: "muted" }, r.message),
              ),
            )
          : el("p", {}, "You ticked no service."),
      });
      return false;
    },
  });
}

function importDialog() {
  const file = el("input", { type: "file" });
  const pass = textInput("", { type: "password", autocomplete: "off" });
  openDialog({
    title: "Import from Argus",
    content: [field("Backup file", file), field("Its password", pass)],
    save: "Import",
    onSave: async () => {
      if (!file.files.length) throw new Error("Choose the backup file");
      let backup;
      try {
        backup = JSON.parse(await file.files[0].text());
      } catch {
        throw new Error("That is not an Argus backup");
      }
      const n = await api("POST", "/v1/services/import", { backup, password: pass.value });
      openDialog({ title: "Imported", content: el("p", {}, `${count(n.services, "service")} on ${count(n.hosts, "machine")}.`) });
      return false;
    },
  });
}

async function pairDialog() {
  let addresses;
  try {
    ({ addresses } = await api("GET", "/v1/pairing"));
  } catch (e) {
    addresses = e;
  }
  if (addresses instanceof Error || !addresses.length) {
    openDialog({
      title: "Pair a phone",
      content: el("p", {}, addresses instanceof Error ? addresses.message : "The agent only listens on this computer. Choose its networks under Access first."),
    });
    return;
  }
  const boxes = addresses.map((a) => ({ a, ...check([el("span", { class: "mono" }, a.address), a.label ? ` ${a.label}` : ""], true) }));
  openDialog({
    title: "Pair a phone",
    content: [el("p", { class: "muted" }, "Addresses your phone can reach this computer at, at home or over the VPN:"), boxes.map((b) => b.node)],
    save: "Show code",
    onSave: async () => {
      const code = await api("POST", "/v1/pairing", { addresses: boxes.filter((b) => b.input.checked).map((b) => b.a.address) });
      const copied = el("span", { class: "muted", role: "status" });
      openDialog({
        title: "Scan with Argus",
        content: [
          el("img", { class: "qr", src: code.image, alt: "Pairing code" }),
          el(
            "p",
            { class: "muted" },
            `In Argus: Settings, Connect an Argus Agent. It lets one phone in, once, until ${clock(code.until)}. That phone can read the agent, and start things again where you allow that.`,
          ),
          el(
            "div",
            { class: "row" },
            button("Copy as text", "ghost small", async () => {
              try {
                await navigator.clipboard.writeText(code.link);
                copied.textContent = "Copied";
              } catch {
                copied.textContent = "Copying is blocked here";
              }
            }),
            copied,
          ),
        ],
      });
      return false;
    },
  });
}

document.addEventListener("DOMContentLoaded", () => {
  $("#add-service").addEventListener("click", () => serviceDialog(null));
  $("#discover").addEventListener("click", () => void discoverDialog());
  $("#fetch-keys").addEventListener("click", fetchKeysDialog);
  $("#import").addEventListener("click", importDialog);
  $("#backup").addEventListener("click", backupDialog);
  $("#restore").addEventListener("click", restoreDialog);
  $("#drive-reader").addEventListener("change", setDriveReader);
  $("#daily").addEventListener("change", setDaily);
  $("#update").addEventListener("click", () => void checkUpdate());
  $("#share").addEventListener("change", async (ev) => {
    try {
      await api("PUT", "/v1/keys/sharing", { on: ev.target.checked });
    } catch (e) {
      alert(e.message);
    }
    void loadServices();
  });
});
