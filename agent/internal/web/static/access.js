"use strict";

// Who may read the agent, and how this browser signs in. Uses the helpers of
// app.js and services.js.
/* global $, api, badge, button, catalog, check, clock, el, field, openDialog, pairDialog, renderMachineSetup, textInput, waitForRestart */
/* exported signIn, signOut */

let me = { id: "", kind: "", manage: false };

function browserName() {
  const ua = navigator.userAgent;
  const name = [
    ["Edg/", "Edge"],
    ["OPR/", "Opera"],
    ["Firefox/", "Firefox"],
    ["Chrome/", "Chrome"],
    ["Safari/", "Safari"],
  ].find(([mark]) => ua.includes(mark));
  const on = [
    ["Android", "Android"],
    ["iPhone", "iPhone"],
    ["iPad", "iPad"],
    ["Windows", "Windows"],
    ["Mac OS", "Mac"],
    ["CrOS", "ChromeOS"],
    ["Linux", "Linux"],
  ].find(([mark]) => ua.includes(mark));
  return `${name ? name[1] : "Browser"}${on ? ` on ${on[1]}` : ""}`;
}

// signIn turns what somebody typed, or an older login, into one for this browser
// alone. On the agent's own computer its token does by itself.
async function signIn(typed) {
  const asked = await fetch("/v1/me", { headers: { Authorization: `Bearer ${typed}` }, cache: "no-store" });
  if (asked.ok) {
    me = await asked.json();
    if (me.kind !== "shared") return typed;
  }
  const r = await fetch("/v1/enter", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    cache: "no-store",
    body: JSON.stringify({ kind: "browser", name: browserName(), code: typed }),
  });
  const got = await r.json().catch(() => ({}));
  if (!r.ok) {
    if (me.kind === "shared") return typed; // without encryption the old login still does
    throw new Error(got.error || `HTTP ${r.status}`);
  }
  me = { id: got.id, kind: "browser", manage: got.manage };
  return got.token;
}

async function signOut() {
  if (me.kind === "browser") await api("DELETE", "/v1/me").catch(() => undefined);
  me = { id: "", kind: "", manage: false };
}

const kindText = { phone: "Phone", browser: "Browser", agent: "Agent or script" };

function when(at) {
  if (!at) return "never";
  const d = new Date(at);
  return d.toDateString() === new Date().toDateString() ? `today at ${clock(at)}` : d.toLocaleString([], { dateStyle: "medium", timeStyle: "short" });
}

function seenText(l) {
  if (!l.seen) return "Not used yet";
  return `${l.now ? "Connected now" : `Last here ${when(l.seen)}`}, from ${l.from}`;
}

function doorNote(d) {
  return el(
    "details",
    { class: "sub" },
    el("summary", {}, `${d.machine} doesn't let it in over SSH yet`),
    el("p", {}, `${d.error}. The agent keeps trying. To do it by hand, add this line to ~/.ssh/authorized_keys there:`),
    el("p", { class: "mono" }, d.line),
  );
}

function loginCard(l, mine, doors) {
  return el(
    "article",
    { class: `panel ${l.twice ? "warn" : l.now ? "ok" : ""}`, "aria-label": l.name },
    el(
      "div",
      { class: "host-head" },
      el("span", { class: "dot" }),
      el("span", { class: "host-name" }, l.name),
      el("span", { class: "spacer" }),
      button("Rename", "ghost small", () => renameDialog(l), `Rename ${l.name}`),
      button("Remove", "ghost small danger", () => removeDialog(l, mine), `Remove ${l.name}`),
    ),
    el(
      "div",
      { class: "badges sub" },
      badge(kindText[l.kind] || l.kind),
      l.manage ? badge("may change things", "sky") : null,
      mine ? badge("this browser") : null,
    ),
    el("p", { class: "sub" }, seenText(l)),
    l.twice ? el("p", { class: "sub" }, `Also used from ${l.twice} at the same time. If that isn't you, remove it and pair again.`) : null,
    el("p", { class: "sub" }, `Since ${new Date(l.paired).toLocaleDateString()}`, l.keyed?.length ? `, with its own SSH key on ${l.keyed.join(", ")}` : ""),
    ...doors.map(doorNote),
  );
}

function sharedCard(s) {
  return el(
    "article",
    { class: "panel warn", "aria-label": "Paired before version 1.7" },
    el(
      "div",
      { class: "host-head" },
      el("span", { class: "dot" }),
      el("span", { class: "host-name" }, "Paired before version 1.7"),
      el("span", { class: "spacer" }),
      button("Switch off", "ghost small", () =>
        openDialog({
          title: "Switch off the shared login?",
          content: el(
            "p",
            {},
            "Phones paired before version 1.7, and everything else that uses the token from config.yaml on another device, can no longer read this agent. Pair those phones again first.",
          ),
          save: "Switch off",
          onSave: () => changeAccess("PUT", "/shared", { on: false }),
        }),
      ),
    ),
    el("p", { class: "sub" }, "They all share one token, so they can't be told apart or removed one by one. Pair each phone again, then switch this off."),
    el("p", { class: "sub" }, seenText(s)),
  );
}

async function changeAccess(method, path, body) {
  renderAccess(await api(method, `/v1/access${path}`, body));
}

function renderAccess(a) {
  const box = $("#logins");
  const now = JSON.stringify(a);
  if (box.dataset.shown === now) return; // keeps the focus
  box.dataset.shown = now;
  const all = a.logins.length + (a.shared.on ? 1 : 0);
  const on = a.logins.filter((l) => l.now).length + (a.shared.on && a.shared.now ? 1 : 0);
  $("#login-count").textContent = all ? `${on} of ${all} connected` : "";
  box.replaceChildren(
    ...a.logins.map((l) =>
      loginCard(
        l,
        l.id === a.me,
        a.doors.filter((d) => d.phone === l.id),
      ),
    ),
    ...(a.shared.on ? [sharedCard(a.shared)] : []),
    ...(all ? [] : [el("p", { class: "muted" }, "Nobody but this computer.")]),
  );
  $("#plain").replaceChildren(...(a.plain.length ? a.plain.map((p) => el("p", { class: "mono" }, p)) : [el("p", {}, "None.")]));
  $("#plain-edit").onclick = () => plainDialog(a.plain);
  const c = a.certificate;
  $("#certificate").textContent = c.error
    ? `Can't read your certificate: ${c.error}`
    : c.cert
      ? `Browsers get ${c.cert}, good until ${new Date(c.until).toLocaleDateString()}.`
      : "Browsers get the one the agent made.";
  $("#fingerprint").textContent = a.fingerprint;
  $("#certificate-edit").onclick = () => certificateDialog(c);
}

function renderNetworks(setup) {
  $("#networks-card").hidden = !setup.networks.length;
  $("#networks").replaceChildren(
    ...setup.networks.map((n) => el("p", {}, n.on ? "On: " : "Off: ", el("span", { class: "mono" }, n.address), n.label ? ` ${n.label}` : "")),
  );
  $("#networks-edit").disabled = !setup.writable;
  $("#networks-edit").onclick = () => networksDialog(setup.networks);
}

async function loadAccess() {
  if (!catalog.canManage) return;
  try {
    renderAccess(await api("GET", "/v1/access"));
    const now = await api("GET", "/v1/setup");
    renderNetworks(now);
    renderMachineSetup(now);
  } catch (e) {
    $("#logins").replaceChildren(el("p", { class: "muted" }, `Not available: ${e.message}`));
    delete $("#logins").dataset.shown;
  }
}

function renameDialog(l) {
  const name = textInput(l.name);
  openDialog({ title: `Rename ${l.name}`, content: field("Name", name), onSave: () => changeAccess("PUT", `/${l.id}`, { name: name.value }) });
}

function removeDialog(l, mine) {
  openDialog({
    title: `Remove ${l.name}?`,
    content: el(
      "p",
      {},
      l.kind === "phone"
        ? "It can no longer read this agent, from now on, and its SSH key is taken off your machines. What it saved before, such as API keys, stays on it."
        : mine
          ? "This browser is signed out."
          : "It can no longer read this agent, from now on.",
    ),
    save: "Remove",
    onSave: async () => {
      if (!mine) {
        await changeAccess("DELETE", `/${l.id}`);
        return;
      }
      await api("DELETE", "/v1/me");
      location.reload();
    },
  });
}

async function browserDialog() {
  let got;
  try {
    got = await api("POST", "/v1/access/code");
  } catch (e) {
    got = e;
  }
  openDialog({
    title: "Sign in a browser",
    content:
      got instanceof Error
        ? el("p", {}, got.message)
        : [
            el(
              "p",
              {},
              got.pages.length
                ? "Open one of these there and type the code:"
                : "The agent only listens on this computer. Choose its networks under Access first. The code is:",
            ),
            got.pages.map((p) => el("p", { class: "mono" }, p)),
            el("p", { class: "code" }, got.code),
            el("p", { class: "hint" }, `It lets one browser in, until ${clock(got.until)}, and that one may change things as you can here.`),
            el("p", { class: "hint" }, "The browser warns once that it doesn't know the certificate, because the agent made that itself. Choose to go on."),
          ],
  });
}

function agentDialog() {
  const name = textInput("", { placeholder: "server" });
  openDialog({
    title: "Token for another agent",
    content: [
      el("p", { class: "hint" }, "For an Argus Agent on another computer that shows this one, or a script of yours. It can only read."),
      field("Its name", name),
    ],
    save: "Make it",
    onSave: async () => {
      const got = await api("POST", "/v1/access/agent", { name: name.value });
      const text = textInput(got.token, { readonly: true });
      openDialog({
        title: `Token for ${name.value}`,
        content: [field("Token", text, "Copy it now. It is not shown again.")],
        onClose: () => void loadAccess(),
      });
      text.select();
      return false;
    },
  });
}

function plainDialog(addresses) {
  const list = el("textarea", { rows: 5, spellcheck: "false", placeholder: "192.168.1.20\n192.168.1.20-29" });
  list.value = addresses.join("\n");
  openDialog({
    title: "Allowed without encryption",
    content: [
      field(
        "One address or range per line",
        list,
        "For something that can't do HTTPS. Give it a fixed address in your router first, or somebody else may get the same one.",
      ),
      el("p", { class: "hint" }, "The list decides who may connect. It hides nothing: others in the same Wi-Fi can read what is sent, and the login with it."),
    ],
    onSave: () => changeAccess("PUT", "/plain", { addresses: list.value.split(/[\n,]/) }),
  });
}

function certificateDialog(c) {
  const cert = textInput(c.cert, { placeholder: "C:\\certificates\\server.pem" });
  const key = textInput(c.key, { placeholder: "C:\\certificates\\server-key.pem" });
  openDialog({
    title: "Your own certificate",
    content: [
      el(
        "p",
        { class: "hint" },
        "Files on the agent's computer, such as from mkcert. A browser that trusts them no longer warns. Leave both empty for the agent's own. Phones always use the agent's own.",
      ),
      field("Certificate", cert),
      field("Its key", key),
    ],
    onSave: () => changeAccess("PUT", "/certificate", { cert: cert.value.trim(), key: key.value.trim() }),
  });
}

function networksDialog(networks) {
  const boxes = networks.map((n) => ({ n, ...check([el("span", { class: "mono" }, n.address), n.label ? ` ${n.label}` : ""], n.on) }));
  openDialog({
    title: "Networks",
    content: [
      el("p", { class: "hint" }, "Where other devices can reach the agent. The agent restarts to change it. This computer itself always can."),
      boxes.map((b) => b.node),
    ],
    save: "Save and restart",
    onSave: async () => {
      const on = boxes.filter((b) => b.input.checked).map((b) => b.n.address);
      if (!on.length && !confirm("Without a network only the agent's own computer reaches it, and this page stops working elsewhere. Go on?")) return false;
      const { agent } = await api("GET", "/v1/status");
      await api("PUT", "/v1/setup/network", { on: on.length > 0, addresses: on });
      await waitForRestart(agent.startedAt);
      return true;
    },
  });
}

document.addEventListener("DOMContentLoaded", () => {
  $("#access-pair").addEventListener("click", () => void pairDialog());
  $("#access-browser").addEventListener("click", () => void browserDialog());
  $("#access-agent").addEventListener("click", agentDialog);
});
