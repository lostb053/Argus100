# The agent

One program for Windows and 64-bit Linux. It reports the health of the machine it runs on and of other Linux hosts it reaches over SSH, and it watches your services. It needs [about 1% of one core and 110 MB of memory](resources.md).

## Running it

Download the build for your system from [Releases](https://github.com/lostb053/Argus100/releases/latest).

**On Windows**, `argus-agent-setup.exe` is all you need; see [The Windows app](#the-windows-app).

**On Linux**, the install script below sets it up as a service. To try it first:

```sh
cp config.example.yaml config.yaml                          # then edit it
./argus-agent-linux-amd64 -config config.yaml -once         # collect once and print the JSON
./argus-agent-linux-amd64 -config config.yaml               # serve the API
```
The token can come from the `ARGUS_AGENT_TOKEN` environment variable instead of the file.

### Updating

**Settings > Updates** on the agent's page looks for a newer version on GitHub, installs it and restarts the agent. Nothing is looked up unless you click. The download has to match the release's checksum and start on your computer before it replaces the old program, which stays beside it as `.old` until the next start.

On Linux only root can replace the program, so the page shows this command instead:

```sh
sudo /usr/local/bin/argus-agent -update && sudo systemctl restart argus-agent
```

### As a service

Download the install script from the same release, next to the program. It creates a config with a new token, starts the service and has it start with the machine. Running it again updates the program and keeps the config.

```sh
# Debian and other systemd systems. --docker is optional; see the script.
sudo sh install-linux.sh --listen 192.168.1.10:7780 --docker
```

```powershell
# Windows, for a machine nobody signs in to. Needs argus-agent-tray-windows-amd64.exe beside it.
.\install-windows.ps1 -Listen 192.168.1.20:7780
```

On Linux the agent has its own user, and sudo lets it run only the `smartctl` command above. On Windows it runs as SYSTEM. `--remove` and `-Remove` uninstall it.

Listen on home network and VPN addresses only. The agent is not meant to be reachable from the internet.

## What it reports

For each host:

- **Host**: hostname, OS and version, kernel, uptime, load average (Linux)
- **CPU**: overall and per-core usage over a 0.5 s sample
- **Memory**: total, used, available (used = total − available on every OS, so both routes agree), swap
- **Disks**: every local filesystem with size, used and free. Mapped network drives are left out, since the host that owns them reports them.
- **Drive health** (SMART, every 30 minutes): the drive's own verdict, temperature, hours, wear, and replaced, unreadable or uncorrectable sectors. Sleeping drives are not woken.
- **Containers and services** (every minute): Docker containers (where switched on), failed systemd units, and the services you name in `watch`.

If a collection fails, the last good data is kept and marked: `ok: false`, the `error`, and `lastOkAt` saying how old it is.

## API

| Endpoint | Auth | Purpose |
|---|---|---|
| `GET /v1/ping` | none | online check, returns the version |
| `GET /v1/status` | `Authorization: Bearer <token>` | latest snapshot of every host, and a list of problems |
| `GET /v1/reliability` | `Authorization: Bearer <token>` | how often each route broke, over 24 h, 7 days and 30 days |
| `GET /v1/services` | `Authorization: Bearer <token>` | your services with state and uptime, and the user, address and port of each SSH host. No API keys, SSH keys or passwords. |
| `GET /v1/keys` | `Authorization: Bearer <token>` | shared API keys and SSH keys, encrypted; 403 while sharing is off |
| `GET /` | the page asks for the token | the page |

Changing services, fetching keys and pairing only work from the agent's own computer; the routes are listed in [manage.go](../agent/internal/api/manage.go).

Hosts are polled in the background on a fixed interval, so a request never waits on a slow host.

```json
{
  "agent": { "version": "a1b2c3d", "startedAt": "..." },
  "hosts": [
    { "name": "server", "source": "ssh", "ok": true, "durationMs": 937,
      "host": { "hostname": "debian", "os": "linux", "load": [0.02, 0.02, 0] },
      "cpu": { "cores": 4, "percent": 10.1, "perCore": [23.9, 3.9, 6, 5.9] },
      "memory": { "total": 12427821056, "used": 3418226688, "usedPercent": 27.5 },
      "disks": [ { "mount": "/", "fs": "ext4", "usedPercent": 21.2 } ] }
  ]
}
```

## The page

Open `http://<listen address>/` in a browser. The page asks for the token once, keeps it in that browser, and refreshes every 10 seconds: one card per host with CPU, RAM and every disk, amber from 80% and red from 90%. It loads nothing from the internet and has a strict Content-Security-Policy. Its other sections are **Services**, **Reliability** and **Settings**.

## Services and uptime

The agent checks your services once a minute and keeps 30 days of history, so the Argus app needs one entry (this agent) instead of one per service.

- Any HTTP answer counts as online, as in Argus. Two failed checks in a row, at least 30 seconds apart, count as down, which is a problem like any other.
- To fill the list: import a backup from Argus (**Settings**), let the agent find services at their usual ports, or add them by hand.
- **Fetch API keys** reads Sonarr, Radarr, Prowlarr, SABnzbd and Jellyfin keys, from config files on the same machine where possible and otherwise from the service itself with the login you give. It also checks AdGuard Home and Navidrome logins.
- A host can have several addresses. They are tried by priority, and the first that answers is used. Change the order under **Settings > Service hosts > Edit**, or with `argus-agent address move`.

## Command line

On a machine without a screen, everything on the page can be done with commands. They talk to the running agent, so changes apply at once. On Linux use `sudo`, since the config holds the token.

```sh
sudo argus-agent status
sudo argus-agent host add Server 192.168.1.10=LAN 10.8.0.2=VPN
sudo argus-agent find -add                       # services at their usual ports
sudo argus-agent service add Blog -host Server -port 8080
sudo argus-agent service edit Sonarr -key        # asks for the key
sudo argus-agent address move Server 10.8.0.2 1  # try this one first
sudo argus-agent pair                            # the QR code, in the terminal
```

`argus-agent help` lists them all. On Windows, run the program with a command in a terminal: `& "$env:LOCALAPPDATA\Programs\Argus Agent\Argus Agent.exe" status | Out-Default`. Without the `| Out-Default`, PowerShell does not wait for it.

## Data and backups

Everything is in one SQLite database, `argus.db`, in the config's folder or in `data_dir` if that is set. API keys, saved SSH keys and the pairing secret are encrypted in it (AES-256-GCM). On Windows only the user who runs the agent can open them. On Linux the key for them is in `argus.key` beside the database, readable by the agent's user only, so a copy of the database alone gives no keys away.

**Settings > Back up**, or `argus-agent backup FILE.zip`, saves everything in one zip file: the database, and, encrypted with a password you choose, the keys and `config.yaml`. SSH keys the config names are included, so a restored agent can log in from a new computer. The services and history in the zip are not encrypted.

**Restore** checks the whole file first, then restarts the agent with it. What was there before is kept in `before-restore`. Where the agent listens stays as it is on that computer. On Linux the agent may not change its own config, so `argus-agent restore` prints the command that puts it in place.

Version 1.0 kept its data in three files. They are taken over at the first start and stay in `before-1.1`.

## Pairing Argus and sharing keys

**Settings > Show pairing code** shows a QR code with the agent's addresses, its token and a pairing secret. Scan it in Argus under **Settings > Scan agent code**.

Argus also gets a terminal for each SSH host in `config.yaml`. Keys are not shared until you switch **Share keys** on. That covers the API keys and the SSH private keys the agent logs in with, so a paired phone can open those terminals without a password. It keeps its copy of an SSH key even after you revoke key access: to shut it out, remove that key from the host. Traffic to the agent is plain HTTP, so the keys are encrypted (AES-256-GCM, with a key derived from the pairing secret) and the secret is never sent over the network. Someone who picks up the token can read status and services, but not the keys, and cannot change anything: that only works from the agent's own computer. To manage an agent on a machine without a screen, use a tunnel: `ssh -L 7781:127.0.0.1:7780 host`, then open `http://127.0.0.1:7781`. For that the agent has to listen on `127.0.0.1` too.

## Reliability log

Every poll is logged and kept for 90 days. `GET /v1/reliability` and the page sum it up per host and route:

- **Success, failed polls, outages, time down.** An outage is a run of failed polls in a row.
- **Recovered drops.** The SSH connection broke between two polls and was set up again without losing data. Without the log these would go unnoticed.
- **Only this route.** With `mode: both`: this route failed while the other one worked.
- **Causes.** `unreachable` means no TCP connection at all: the host or the network is down. `refused`, `hostkey`, `auth`, `handshake` and `dropped` mean the host was there and SSH itself failed. `timeout` and `command` mean the connection worked but the answer did not come.

Time when the agent was not running (or its PC was asleep) is not counted as downtime.

## The Windows app

`argus-agent-setup.exe` installs the agent for you alone, in `%LOCALAPPDATA%\Programs\Argus Agent`. `argus-agent-tray-windows-amd64.exe` is the same program without the installer, which the updater downloads and which can run as a service. The first start makes a config that watches this computer and answers only this computer.

- **The window** shows and changes everything: machines, services, phones, backups and updates. It is a separate program that runs only while it is open; closing it leaves the agent running. Drag cards to rearrange them, or use Alt and the arrow keys. Ctrl and a number opens a page.
- **The icon** beside the clock is green when everything is fine, amber at 80%, red at 90% or when a machine stops reporting, grey while starting. Click it to open the window.
- **Its menu** has a line per machine, plus **Open in browser**, **Open config folder**, **Open log**, **Restart (reload config)** and **Quit**. After editing `config.yaml` by hand, choose **Restart**. A config with a mistake is not used: a message says what is wrong.
- **Adding a machine over SSH** shows the fingerprint of its host key and asks whether it is the right one. The agent then keeps the key encrypted in its database.
- **Uninstalling** leaves the config and the data in the folder.

A build from source has no window and opens the page in the browser. To include it, publish `desktop/`, zip the result to `agent/internal/window/window.zip` and build the agent with `-tags window`.

With `-tray=false` it runs without the icon. On Linux `-tray` is refused: run it as a service instead.

## How the SSH route works

- One long-lived connection per host, redialled when it drops (for example after the host reboots).
- Key authentication only. The host key **must already be in known_hosts**, and a changed key is refused before any command runs.
- Each poll runs one small shell script that reads `/proc/stat`, `/proc/meminfo`, `/proc/uptime`, `/proc/loadavg` and `df --output`: machine-readable sources, not output meant for people. An end marker tells a complete answer from one cut off mid-way.
- Nothing needs root, except drive health (below).

## Comparing routes

A host can also be read from an argus-agent running on it (`mode: agent`), or over both routes at once (`mode: both`). With `both`, each poll asks SSH and the agent at the same moment. SSH's answer is shown, and the agent's takes over when SSH fails. The reliability log then counts failures **only this route** had, which is how often SSH was the problem rather than the host.

```yaml
  - name: server
    mode: both
    ssh: { address: 192.168.1.10, user: you, key: C:/Users/you/.ssh/argus_agent }
    agent: { url: "http://192.168.1.10:7780", token: "..." }   # the token in the server's own config
```

## Containers and services

Docker is left alone until you ask for it. Switch it on for a host under Settings, **Docker containers**, on the agent's page, or put `docker: true` under the host in `config.yaml`. Its containers are then listed with their image, Compose project, published ports, CPU and memory. On Windows, CPU and memory are read every five minutes, the rest every minute. The user the agent runs or logs in as must be allowed to use Docker. A container that is unhealthy or keeps restarting is a warning.

Name the ones that should always be running in `watch`: containers, systemd units or Windows services. If one is not up, that is a problem and the icon turns red. Containers also need Docker switched on, or they count as not found.

```yaml
  - name: server
    mode: ssh
    watch: [nginx, cloudflared]
```

## Drive health (SMART)

It needs [smartmontools](https://www.smartmontools.org/) on each host. Without it, or without permission, only this part is missing.

- **Windows:** internal drives work as a normal user. Windows lets only administrators read most USB drives. Switch on **External drives** under Settings on the agent's page and confirm the Windows prompt. That puts a copy of the program in `Program Files\argus-agent-drives`, and a scheduled task runs it every half hour to read the drives, nothing else. The agent itself stays a normal user. Switching it off removes both. As a Windows service the agent already has the rights. From an administrator's terminal, `-install-drive-reader` and `-remove-drive-reader` do the same.
- **Linux:** reading drives needs root. Allow exactly the one read-only command the agent uses, for the user it runs or logs in as (here `you`), with `sudo visudo -f /etc/sudoers.d/argus-agent`:

  ```
  you ALL=(root) NOPASSWD: /usr/sbin/smartctl ^-n standby -j -i -H -A /dev/(sd[a-z]+|nvme[0-9]+n[0-9]+)$
  ```

  The pattern needs sudo 1.9.10 or newer (Debian 12 and up). Ubuntu 26.04's `sudo-rs` has no patterns: there, write one line per drive with the exact command, as the install script does.
