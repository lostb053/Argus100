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

**Settings > Updates** on the agent's page looks for a newer version on GitHub, installs it and restarts the agent. Nothing is looked up unless you click, or switch on the daily look there, and nothing is installed unless you say so. The download has to match the release's checksum and start on your computer before it replaces the old program, which stays beside it as `.old` until the next start.

**Changelog**, beside it in the window, shows the notes of the latest 50 releases without leaving the window. They come from GitHub each time you open it.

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

On Linux the agent has its own user, and sudo lets it run only the [`smartctl` command](#drive-health-smart) and the restarts you [allow](#starting-things-again). On Windows it runs as SYSTEM. `--remove` and `-Remove` uninstall it.

The Windows service keeps its config and data in `ProgramData\argus-agent`, which only administrators can open. The script doesn't use a folder there that somebody else made, and says so. `--docker` puts the agent's user in the `docker` group, which amounts to root on that machine.

Listen on home network and VPN addresses only. The agent is not meant to be reachable from the internet.

Don't put a reverse proxy or a tunnel to the outside on the agent's computer in front of it. To the agent, every visitor would then come from its own computer, where the token is enough to change everything. It refuses that where the proxy says that it is one, with a header such as `X-Forwarded-For`, but not every proxy does. An SSH tunnel for yourself is fine.

## What it reports

For each host:

- **Host**: hostname, OS and version, kernel, uptime, load average (Linux)
- **CPU**: overall and per-core usage over a 0.5 s sample
- **Memory**: total, used, available (used = total − available on every OS, so both routes agree), swap
- **Disks**: every local filesystem with size, used and free. Mapped network drives are left out, since the host that owns them reports them. Once an hour the agent notes how full each one is. After four days it can tell where that leads, and warns when a disk will be full within a week. One that has grown for hours and will be full within a day is reported sooner.
- **Drive health** (SMART, every 30 minutes): the drive's own verdict, temperature, hours, wear, and replaced, unreadable or uncorrectable sectors. A drive that lost more sectors within a month is a warning. Sleeping drives are not woken.
- **Containers and services** (every minute): Docker containers (where switched on), failed systemd units, and the services you name in `watch`.

If a collection fails, the last good data is kept and marked: `ok: false`, the `error`, and `lastOkAt` saying how old it is. One miss is no problem yet; a second in a row is.

The agent also notices what isn't there any more: a disk or drive that had been there for a day and is gone, a container that stopped with an error or ran out of memory, and containers or drives that it could read before and can't now. Where that is meant to be so, **Dismiss** takes it away for good, or `argus-agent dismiss`.

## API

| Endpoint | Auth | Purpose |
|---|---|---|
| `GET /v1/ping` | none | online check, returns the version |
| `GET /v1/status` | `Authorization: Bearer <token>` | latest snapshot of every host, everything that is watched, and a list of problems |
| `GET /v1/history?hours=24` | `Authorization: Bearer <token>` | CPU, memory and disks of every host during that time |
| `GET /v1/rewind?hours=24` | `Authorization: Bearer <token>` | how everything was during that time, at most 744 hours |
| `GET /v1/reliability` | `Authorization: Bearer <token>` | how often each route broke, over 24 h, 7 days and 30 days |
| `GET /v1/services` | `Authorization: Bearer <token>` | your services with state and uptime, and the user, address and port of each SSH host. No API keys, SSH keys or passwords. |
| `GET /v1/keys` | `Authorization: Bearer <token>` | shared API keys and SSH keys, encrypted; 403 while sharing is off |
| `POST /v1/fix` | `Authorization: Bearer <token>`, and [proof](#starting-things-again) of being paired | start something again, run [a fix of your own](#your-own-fixes), or `do` one of `start`, `restart`, `stop`, `auto-on` and `auto-off`, or `fix:ID` and `auto-fix:ID` for one of the service's own fixes; 403 while that is off |
| `GET /v1/controls/{id}` | `Authorization: Bearer <token>` | how a service runs, what can be done with it, and the names of its logs |
| `POST /v1/log` | `Authorization: Bearer <token>`, and proof of being paired | the end of one log, encrypted |
| `GET /` | the page asks for the token | the page |

Changing services and checks, switching fixes on, fetching keys and pairing only work from the agent's own computer; the routes are listed in [manage.go](../agent/internal/api/manage.go), [checks.go](../agent/internal/api/checks.go), [fixes.go](../agent/internal/api/fixes.go) and [controls.go](../agent/internal/api/controls.go).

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
  ],
  "eyes": [
    { "key": "service:blog", "kind": "service", "name": "Blog", "host": "server", "level": "crit", "note": "down: connection refused" }
  ],
  "problems": [
    { "key": "service:blog", "host": "server", "level": "crit", "text": "Blog is down: connection refused", "fix": "start" }
  ]
}
```

## The page

Open `http://<listen address>/` in a browser. The page asks for the token once, keeps it in that browser, and refreshes every 10 seconds: one card per host with CPU, RAM and every disk, amber from 80% and red from 90%. It loads nothing from the internet and has a strict Content-Security-Policy. Its other sections are **Services**, **Reliability** and **Settings**. Looking back, checks and fixes are in the [Windows app](#the-windows-app), in Argus and in the [commands](#command-line).

## Services and uptime

The agent checks your services once a minute and keeps 30 days of history, so the Argus app needs one entry (this agent) instead of one per service.

- An answer counts as online, even one that asks for a login, but not an error of the server such as 502: a proxy still answers for a service that has crashed. If a service is meant to answer like that, tick **Count server errors as up** where you edit it. Two failed checks in a row, at least 30 seconds apart, count as down, which is a problem like any other.
- To fill the list: import a backup from Argus (**Settings**), let the agent find services at their usual ports, or add them by hand.
- **Fetch API keys** reads Sonarr, Radarr, Prowlarr, SABnzbd and Jellyfin keys, from config files on the same machine where possible and otherwise from the service itself with the login you give. It also checks AdGuard Home and Navidrome logins. The login is tried on every service that has a key to read, so make sure that their addresses are right first. It never follows a service to another computer.
- A host can have several addresses. They are tried by priority, and the first that answers is used. Change the order under **Settings > Service hosts > Edit**, or with `argus-agent address move`.

## Looking back

The agent notes every change and keeps it for 90 days: what went down or came back and why, restarts of machines, services and containers, and updates, which it sees by their version. The window and Argus draw the last day, week or month as a waveform. Its colour is the worst that was wrong at that time, and its height is how busy the machines were. Drag it, play it, or use the arrow keys to step from one change to the next: feathers, machines and services then show how they were at that moment.

- The first start of version 1.2 learns the last month from the logs that were there already.
- Everything that counted as down is there, from its first failed check on. A single failed check is left out, so a blip of a minute or two may be missing. Trouble that comes back within ten minutes counts as one.
- While the agent wasn't running there is nothing to show, and it says so.

## Logins and backups

Some trouble makes no sound. Tell the agent what to look after under **Checks** in the window, or with a command:

```sh
sudo argus-agent check login Photos https://photos.example.com
sudo argus-agent check backup Nightly /srv/backups/nightly -host server -every day
sudo argus-agent checks
```

- **An address that has to ask for a login** is opened every 10 minutes, the way a stranger's browser would. The agent never logs in. It is a problem when the page opens without a login, when another login than before asks for one, and when the certificate is wrong or should have been renewed by now. An address where the agent can't recognise a login is refused when you add it.
- **A folder that has to get new files** is fine as long as the newest file in it, or in any folder below, is no older than the time between two backups and a quarter more. After that it is a warning, and it turns red when the next backup doesn't come either. Empty files don't count, since a failed backup often leaves one. The folder can be on the agent's computer or on a machine it reads over SSH. If its drive sleeps, looking wakes it about once per backup.

The addresses are opened from the agent's own network. Where a login is only asked for from outside, check that from a machine outside.

## Alerts

The Argus app looks after your services by itself and shows a notification when something breaks. The agent can also write to you, which works away from home and without the app. This is optional: everything is off until you set it up, in the window or on the page under Settings, or with `argus-agent alerts`.

| Through | What you need |
| --- | --- |
| [ntfy](https://ntfy.sh) | The ntfy app, subscribed to the topic that the agent suggests. Whoever knows a topic on the public server can read it, so keep one that is hard to guess, or use your own server and an access token. |
| Telegram | A bot of your own from @BotFather. Give the agent its token and send the bot a message, and the agent finds the chat. If several people wrote to the bot, type the chat's number. |
| A webhook | An address. It gets JSON with `state` (`problem`, `ok` or `test`), `level`, `title`, `lines`, `agent` and `at`, and the whole message again as `text` and `content`, which is what Slack, Mattermost and Discord show. |

You get one message when something becomes a problem and one when it is well again, with everything that happened at the same time in it. A service or a check counts as soon as the agent lists it as a problem. A machine, a disk or a container has to be in trouble for over a minute, so that a restart is no news. What can't be seen, such as the disks of a machine that is down, is not reported as well again. Restarting the agent repeats nothing. If a message can't be sent, the agent tries again after a minute and then less and less often, up to every 15 minutes, and Settings shows why.

Tokens and addresses are encrypted in the agent's database and are part of its backup. The agent can't tell you that its own computer is off or offline.

### Quiet for a while

**Pause** on a machine or a service says nothing about it for up to 24 hours and starts nothing on it again. What is still wrong after that is said then. In a terminal it is `argus-agent pause NAME 2h`, and `resume` ends it. Argus on the phone has a pause of its own, in the sheet of a service, for the alerts of that phone.

When a machine is down, that is one problem, which names the services on it, and not one for each of them.

## Starting things again

Switch on **Settings > Fixes** in the window, or run `sudo argus-agent fixes on`. While everything is well, the agent then finds out which program, container, systemd unit or Windows service is behind each of your services. When one is down, there is a button for it in the window, in Argus and in its alerts. `argus-agent fix NAME` does the same, and `argus-agent fixes` lists what it would do.

Click a service in the window, or tap it in Argus, to start, restart or stop it at any time.

- **Nothing starts by itself** unless you [switch that on](#starting-by-itself) for a service.
- **Programs that hang.** One that still runs but doesn't answer is left alone until you press **Restart** or **Stop**. It is then asked to close, and ended if it can't be asked or takes longer than 10 seconds.
- **Afterwards** the agent waits up to a minute for an answer and says how it went. Both good and bad ends show up when you look back.
- **Programs on Windows** are started in the same folder with the same options, if they ran as the agent's own user. One that runs as administrator or as Windows itself can be [taken over](#asking-windows-for-an-administrator).
- **Services on Windows** need an administrator, unless the agent runs as a service itself. [Allow it once](#asking-windows-for-an-administrator).
- **Containers** need [Docker switched on](#containers-and-services) for their host.
- **Services on Linux** are restarted by root. The agent shows a command that allows it to restart and stop exactly these services. Run it once on that machine; it puts the rule in `/etc/sudoers.d/argus-agent-fixes`, and deleting that file takes it back. Services of the agent's own user need no rule. A program that neither systemd nor Docker looks after can't be started again.
- **How things run** can include passwords, since some programs take them as options. It is kept encrypted, is left out of backups, and is forgotten when you switch this off.

A phone has to prove that it was paired. The agent gives it a word that is good for one minute and one use, and the phone signs it, together with what it wants started, with a key made from the pairing secret. The token alone starts nothing.

### Asking Windows for an administrator

The agent itself doesn't run as administrator, and shouldn't: it listens on your network, and everything it starts would have these rights as well. Where it takes an administrator, it has Windows ask you, each time and for one thing only:

- **Allow** a Windows service: your user may see its state, start it and stop it from then on. The other rights stay as they are, and nothing else is allowed.
- **Take over** a program that runs as administrator, or as Windows itself because another tool started it that way. The agent has it ended and starts it again as you, in the same folder with the same options. It then has your rights only, so check that it still reaches its files. If the other tool starts it again later, it has to be taken over again.

Both buttons are in the window, where you click a service. In a terminal, that is `argus-agent fixes allow NAME`, and without a name it is about all services. A phone can't do this, as somebody has to answer Windows. If you gave the rights yourself, the agent notices the next time you open the service.

### Choosing how a service runs

The agent finds most of this out. Where it doesn't, or is wrong, click the service and then **Change**:

- **Program:** its file. The agent suggests what runs now and what it finds in the usual places. If it takes options and the agent never saw it run, add them.
- **Service:** a systemd unit or a Windows service from the list, the closest names first.
- **Container:** one from the list, again with the closest names first.

What you choose stays until you change it, and is part of backups. In a terminal, that is `argus-agent runs NAME program FILE`, `service NAME`, `container NAME`, or `auto` to have it found out again.

### A service's own fixes

Some services need more than a restart, such as one that leaves a lock behind when it crashes. Click the service in the window and then **Add a fix**, or use a terminal:

```
argus-agent runs Blog -fix unlock.sh -fix-name "Remove the lock and start it"
argus-agent runs Blog -fix cache.sh -fix-name "Clear the cache"
argus-agent fix Blog fix "Clear the cache"
argus-agent runs Blog -by-itself fix -fix-name "Clear the cache"
argus-agent runs Blog -no-fix -fix-name "Clear the cache"
```

A service can have up to 20 fixes. You can run any of them, and pick one to be run [when the service goes down](#when-a-service-goes-down). With a single fix, its name can be left out of all but the first command.

A fix runs on the service's machine, if that is the agent's own computer or a host it reaches over SSH. Afterwards the agent waits up to a minute for the service to be well, and says so if it isn't. If you move the service to another machine, save its fixes again before they run there. All else is as with the fixes below: who sees the script, its rights and how long it may take.

### Your own fixes

These belong to no service. Such a fix is a name and the script that is run for it, such as "Clear the cache". Add one under **Settings > Fixes** in the window, or in a terminal:

```
argus-agent fixes add "Clear the cache" clear-cache.sh -host server
argus-agent fix "Clear the cache"
argus-agent fixes remove "Clear the cache"
```

`-` in place of the file reads the script from the terminal. Adding one with a name that exists changes it.

- **It runs only when somebody asks**, in the window, in a terminal, or in Argus on a phone that was paired. The phone asks once more before it does.
- **Where:** on the agent's own computer, or on a host it reaches over SSH. That is PowerShell on Windows and `sh` elsewhere, with the rights that the agent or the SSH user has there. A script can't ask anything, and is ended after 3 minutes.
- **How it went:** exit code 0 is good, everything else is not. The window shows what the script printed the last time, for as long as the agent runs.
- **What phones see** is the name, the host and whether it worked. The script and what it prints stay on the agent's computer, where alone it can be changed. The script is kept encrypted, and is part of backups.

### When a service goes down

For each service you choose one of three, in the window, in a terminal, or on a paired phone:

- **Nothing:** Argus only tells you.
- **Start it again:** 10 seconds after the agent noticed that it stopped. It tries three times at most.
- **Run one of its fixes:** as soon as the service counts as down, which is after two failed checks and at least 30 seconds. That fix is run once, no other one is tried, and the service isn't restarted besides.

Services are checked once a minute, so it can take that much longer until the agent notices.

- If the service still isn't well after that, Argus says so and leaves it alone. After it ran well for 10 minutes, the count begins anew.
- What you stop in Argus stays off. So does what wasn't running when the agent was last seen to watch it. After a restart of the computer, everything that ran before gets two minutes to come up by itself.
- A container or service that runs but doesn't answer is restarted once it counts as down. A program is never ended by itself, unless a fix does that.

### Logs

A container brings its own log, and a systemd unit its journal. Reading that takes a login in the group `systemd-journal`, and the agent shows the command for that if it is missing. For everything else, link log files under **Change**. A folder stands for the newest log in it, and so does a name with a `*`. The agent suggests what it finds beside the program and in the usual places.

It shows the last 500 lines of a container or unit and the last 128 KB of a file. It reads only the files that you linked, and changes nothing about them.

Every entry has its own shade, so a long one is still one when it is wrapped, and indented lines, such as the trace of an error, belong to the entry before them. Errors are red and warnings amber. Times, addresses, levels and quoted text have their colours in any log, whichever program wrote it. The search shows only the lines that have your words. With `.*` it takes a regular expression, such as `5\d\d|timeout`, and capitals don't matter in either.

A phone gets a log encrypted, with a key made from the pairing secret.

### From a Compose file

**Services > More > Fill in from a Compose file** reads a `docker-compose.yml` and matches its entries to your services by port and name. You see the matches first and can change each one. Saving them links every service to its container, and to the log files it finds in the folders that the container shares with the host. What you had chosen by hand stays, unless you pick it in the list. The Compose file itself isn't changed.

`argus-agent compose FILE` lists the matches in a terminal, and `-use` takes them over.

## Command line

On a machine without a screen, everything on the page can be done with commands. They talk to the running agent, so changes apply at once. On Linux use `sudo`, since the config holds the token.

```sh
sudo argus-agent status
sudo argus-agent host add Server 192.168.1.10=LAN 10.8.0.2=VPN
sudo argus-agent find -add                       # services at their usual ports
sudo argus-agent service add Blog -host Server -port 8080
sudo argus-agent service edit Sonarr -key        # asks for the key
sudo argus-agent address move Server 10.8.0.2 1  # try this one first
sudo argus-agent runs Blog container blog        # how it runs, if the agent can't tell
sudo argus-agent runs Blog -by-itself restart    # start it again when it stops
sudo argus-agent log Blog                        # the end of its log
sudo argus-agent pair                            # the QR code, in the terminal
```

`argus-agent help` lists them all. On Windows, run the program with a command in a terminal: `& "$env:LOCALAPPDATA\Programs\Argus Agent\Argus Agent.exe" status | Out-Default`. Without the `| Out-Default`, PowerShell does not wait for it.

## Data and backups

Everything is in one SQLite database, `argus.db`, in the config's folder or in `data_dir` if that is set. API keys, saved SSH keys and the pairing secret are encrypted in it (AES-256-GCM). On Windows only the user who runs the agent can open them. On Linux the key for them is in `argus.key` beside the database, readable by the agent's user only, so a copy of the database alone gives no keys away.

**Settings > Back up**, or `argus-agent backup FILE.zip`, saves everything in one zip file: the database, and, encrypted with a password you choose, the keys and `config.yaml`. SSH keys the config names are included, so a restored agent can log in from a new computer. The services and history in the zip are not encrypted.

**Restore** checks the whole file first, then restarts the agent with it. What was there before is kept in `before-restore`. Where the agent listens stays as it is on that computer. On Linux the agent may not change its own config, so `argus-agent restore` prints the command that puts it in place.

Version 1.0 kept its data in three files. They are taken over at the first start and stay in `before-1.1`. Version 1.2 adds to the database of 1.1 without changing what is there, so you can go back to 1.1 by putting its program in place again.

## Pairing Argus and sharing keys

**Settings > Show pairing code** shows a QR code with the agent's addresses, its token and a pairing secret. Scan it in Argus under **Settings > Scan agent code**.

Argus also gets a terminal for each SSH host in `config.yaml`. Keys are not shared until you switch **Share keys** on. That covers the API keys and the SSH private keys the agent logs in with, so a paired phone can open those terminals without a password. It keeps its copy of an SSH key even after you revoke key access: to shut it out, remove that key from the host. Traffic to the agent is plain HTTP, so the keys are encrypted (AES-256-GCM, with a key derived from the pairing secret) and the secret is never sent over the network. Someone who picks up the token can read status and services, but not the keys, and cannot start or change anything. [Starting something again](#starting-things-again) takes the pairing secret as well, and everything else only works from the agent's own computer. To manage an agent on a machine without a screen, use a tunnel: `ssh -L 7781:127.0.0.1:7780 host`, then open `http://127.0.0.1:7781`. For that the agent has to listen on `127.0.0.1` too.

## Its own log

On Windows the agent writes to `argus-agent.log`, next to its data. At 5 MB it begins a new one and keeps the last as `argus-agent.log.old`. On Linux the journal has it.

## Reliability log

Every poll is logged and kept for 90 days. `GET /v1/reliability` and the page sum it up per host and route:

- **Success, failed polls, outages, time down.** An outage is a run of failed polls in a row.
- **Recovered drops.** The SSH connection broke between two polls and was set up again without losing data. Without the log these would go unnoticed.
- **Only this route.** With `mode: both`: this route failed while the other one worked.
- **Causes.** `unreachable` means no TCP connection at all: the host or the network is down. `refused`, `hostkey`, `auth`, `handshake` and `dropped` mean the host was there and SSH itself failed. `timeout` and `command` mean the connection worked but the answer did not come.

Time when the agent was not running (or its PC was asleep) is not counted as downtime.

## The Windows app

`argus-agent-setup.exe` installs the agent for you alone, in `%LOCALAPPDATA%\Programs\Argus Agent`. `argus-agent-tray-windows-amd64.exe` is the same program without the installer, which the updater downloads and which can run as a service. The first start makes a config that watches this computer and answers only this computer.

- **The window** shows and changes everything: machines, services, checks, fixes, phones, backups and updates. It is a separate program that runs only while it is open; closing it leaves the agent running. Drag cards to rearrange them, or use Alt and the arrow keys. Ctrl and a number opens a page.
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
