"use strict";

// The machines that are watched, and Compose files. Uses the helpers of app.js,
// services.js and watch.js.
/* global $, api, button, count, el, field, load, newId, openDialog, select, sentence, textInput, waitForRestart */
/* exported renderMachineSetup */

const waysTo = [
  ["ssh", "SSH"],
  ["agent", "Its own agent"],
  ["both", "SSH and its own agent"],
  ["local", "It is the agent's own computer"],
  ["address", "Only its address"],
];

let setup = null;

function renderMachineSetup(now) {
  const first = !setup;
  setup = now;
  if (first) void load(); // the machines were drawn without their buttons
  $("#add-machine").hidden = false;
}

// The agent starts again with every change to its config.
async function restarting(change) {
  const { agent } = await api("GET", "/v1/status");
  await change();
  openDialog({ title: "Saved", content: el("p", {}, "The agent is restarting…") });
  await waitForRestart(agent.startedAt);
  return false;
}

// known is a machine that only has its address yet.
function machineDialog(which, known) {
  if (!setup.writable && (which || known)) {
    openDialog({ title: "The agent may not change its config", content: el("p", {}, `Edit ${setup.config} as an administrator, then restart the agent.`) });
    return;
  }
  const old = setup.machines.find((m) => m.name === which);
  const name = textInput(old?.name || known?.name, { placeholder: "server" });
  // Only one machine is this computer.
  const mode = select(
    waysTo.filter(([m]) => {
      if (m === "address") return !old && !known;
      return setup.writable && (m !== "local" || old?.mode === "local" || !setup.machines.some((x) => x.mode === "local"));
    }),
    old?.mode || (setup.writable ? "ssh" : "address"),
  );
  const address = textInput(old?.address || known?.addresses[0]?.address, { placeholder: "IP address or name" });
  const user = textInput(old?.user);
  const key = el("input", { type: "file" });
  const url = textInput(old?.agentUrl, { placeholder: "http://192.168.1.10:7780" });
  const secret = textInput("", {
    type: "password",
    autocomplete: "new-password",
    placeholder: old?.agentUrl ? "Saved. Leave empty to keep it" : "From Access on the other agent",
  });
  const watch = textInput((old?.watch || []).join(", "), { placeholder: "nginx, plex" });
  const login = el(
    "div",
    { class: "fields" },
    field("User", user),
    field(
      "Private key",
      key,
      `${old?.address ? `${old.keyFile || "Saved in the agent"}. Choose a file only to change it. ` : ""}Without a passphrase. The agent keeps an encrypted copy.`,
    ),
  );
  const ssh = el("div", { class: "fields" }, field("Address", address), login);
  const alone = el(
    "p",
    { class: "hint" },
    `For a machine whose services you want to see, and nothing else of it.${setup.writable ? "" : ` To watch more, edit ${setup.config} as an administrator and restart the agent.`}`,
  );
  const more = el(
    "div",
    { class: "fields" },
    field("Programs to watch (optional)", watch, "Containers and system services by name. You hear about it when one stops."),
    el("p", { class: "hint" }, "The agent restarts to change this."),
  );
  const agent = el("div", { class: "fields" }, field("The other agent's address", url), field("Its token", secret));
  const show = () => {
    ssh.hidden = !["ssh", "both", "address"].includes(mode.value);
    alone.hidden = mode.value !== "address";
    login.hidden = more.hidden = !alone.hidden;
    agent.hidden = mode.value !== "agent" && mode.value !== "both";
  };
  mode.addEventListener("change", show);
  show();
  const at = (m) => `/v1/machines/${encodeURIComponent(m)}`;
  openDialog({
    title: old?.name || "Add a machine",
    content: [field("Name", name), field("Reach it through", mode), alone, ssh, agent, more],
    onSave: async () => {
      const called = name.value.trim();
      if (!called) throw new Error("Give it a name");
      if (mode.value === "address") return api("PUT", `/v1/hosts/${newId()}`, { name: called, addresses: [{ address: address.value.trim(), priority: 1 }] });
      const m = {
        name: old?.name || called,
        mode: mode.value,
        address: address.value.trim(),
        user: user.value.trim(),
        agentUrl: url.value.trim(),
        agentToken: secret.value,
        watch: watch.value
          .split(",")
          .map((w) => w.trim())
          .filter(Boolean),
        key: key.files.length ? await key.files[0].text() : "",
        hostKey: "",
      };
      if (!m.key && old?.keyFile) m.keyFile = old.keyFile;
      if (old && old.name !== called) m.rename = called;
      const save = () => restarting(() => api("PUT", at(m.name), m));
      if (ssh.hidden || (old && old.address === m.address && old.user === m.user && !m.key)) return save();
      const probe = await api("POST", "/v1/machines/probe", m);
      if (!probe.loggedIn) throw new Error(`${m.address} answers, but doesn't let ${m.user} in with this key. ${sentence(probe.error || "")}`);
      // A person decides whether it is the right machine.
      openDialog({
        title: "Is this your machine?",
        save: "Yes, trust it",
        content: [
          el("p", {}, `The login works. ${m.address} shows this fingerprint:`),
          el("p", { class: "mono" }, probe.fingerprint),
          el("p", {}, "To be sure, compare it with what this prints on the machine:"),
          el("p", { class: "mono" }, "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"),
        ],
        onSave: () => {
          m.hostKey = probe.hostKey;
          return save();
        },
      });
      return false;
    },
    onDelete:
      old && setup.machines.length > 1
        ? { word: "Remove", name: `${old.name} from the agent`, action: () => restarting(() => api("DELETE", at(old.name))) }
        : null,
  });
}

// Reads from a Compose file which container each service runs in, and where its logs are.
async function composeDialog() {
  let known;
  try {
    known = await api("GET", "/v1/compose");
  } catch (e) {
    alert(e.message);
    return;
  }
  if (!known.machines?.length) {
    openDialog({ title: "Fill in from a Compose file", content: el("p", {}, "The agent can't read files on any machine right now.") });
    return;
  }
  const files = known.files || [];
  const machine = select(
    known.machines.map((m) => [m.name, m.name]),
    files[0]?.machine || (known.machines.find((m) => m.local) || known.machines[0]).name,
  );
  const path = textInput(files[0]?.path, { placeholder: "The whole path of the file" });
  openDialog({
    title: "Fill in from a Compose file",
    save: "Read it",
    wide: true,
    content: [
      el(
        "p",
        { class: "hint" },
        "Argus finds the container of each service in it, and its logs in the folders that the container uses. You see all of that before anything is saved.",
      ),
      files.length > 1
        ? el(
            "div",
            { class: "wrap" },
            files.map((f) =>
              button(f.path, "ghost small mono", () => {
                machine.value = f.machine;
                path.value = f.path;
              }),
            ),
          )
        : null,
      known.machines.length > 1 ? field("On", machine) : null,
      field("File", path),
    ],
    onSave: async () => {
      matchDialog(await api("POST", "/v1/compose", { machine: machine.value, path: path.value.trim() }));
      return false;
    },
  });
}

function matchDialog(read) {
  const rows = [...read.rows]
    .sort((a, b) => Boolean(b.service) - Boolean(a.service))
    .map((r) => ({ r, box: select([["", "Not a service of mine"], ...read.services.map((s) => [s.id, s.name])], r.service || "") }));
  openDialog({
    title: "Which container is which service?",
    wide: true,
    content: [
      el("p", { class: "hint" }, "What Argus wasn't sure about is left open. What you set by hand before stays, unless you choose it here."),
      rows.map(({ r, box }) =>
        field(
          r.entry,
          box,
          [
            r.container,
            r.ports?.length ? `port ${r.ports.slice(0, 3).join(", ")}` : null,
            r.logs?.length ? count(r.logs.length, "log") : null,
            r.set ? "set already" : null,
          ]
            .filter(Boolean)
            .join(" · "),
        ),
      ),
    ],
    onSave: async () => {
      const matches = rows.filter(({ box }) => box.value).map(({ r, box }) => ({ entry: r.entry, service: box.value }));
      const twice = matches.find((m, i) => matches.findIndex((x) => x.service === m.service) !== i);
      if (twice) throw new Error(`${read.services.find((s) => s.id === twice.service).name} is chosen twice. A service runs in one container.`);
      await api("PUT", "/v1/compose", { machine: read.machine, path: read.path, matches });
      openDialog({ title: "Saved", content: el("p", {}, `${count(matches.length, "service")} can now be started, stopped and read here.`) });
      return false;
    },
  });
}

document.addEventListener("DOMContentLoaded", () => {
  $("#add-machine").addEventListener("click", () => machineDialog(null));
  $("#compose").addEventListener("click", () => void composeDialog());
});
