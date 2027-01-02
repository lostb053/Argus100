# Argus

[![CI](https://github.com/lostb053/Argus100/actions/workflows/ci.yml/badge.svg)](https://github.com/lostb053/Argus100/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/lostb053/Argus100)](https://github.com/lostb053/Argus100/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

An Android app that keeps an eye on your home server, and a small agent that does the watching.

**The app** shows which of your services are up, how your machines are doing, and what is downloading or streaming. It also has SSH terminals and browser tabs for your servers.

**The agent** runs on Windows or Linux. It checks your services every minute, keeps their uptime history, and reads CPU, memory, disks, drive health and containers. It can read other Linux machines over SSH, so one agent can cover several hosts.

You can use the app on its own. With the agent, you scan one QR code instead of adding every service by hand, and you get Rewind, the checks and the restarts described below.

![The app: everything is well, a look back at this morning, and a service being started again](docs/pictures/app.png)

- **A hundred eyes.** Every service, machine, disk and container is a feather that lights up. It turns amber or red when something is wrong, and free places stay grey.
- **Rewind.** Drag the waveform of the last day, week or month to see how everything was at that moment: what went down, came back, restarted or got an update. All of that is listed below it as well, and picking a line goes to that moment.
- **Going again with one tap.** Start, restart or stop a service, or start it right from the alert. The agent finds out how your programs, system services and containers run, or you choose it yourself. If you like, it starts a service again 10 seconds after it stopped, or runs a script that you wrote for that service instead. All of this is off until you switch it on.
- **Logs at hand.** Read the end of a container's log or of any log file from the service it belongs to, on the phone too.
- **Trouble that makes no sound.** Argus tells you when an address no longer asks for a login, when a backup no longer gets new files, and when a disk will be full within a week.
- **"Your VPN is off."** When you are out and can't reach home, the app says so instead of showing everything as down. With WireGuard, it can switch the tunnel on for you.

The agent has a window of its own on Windows:

![The agent's window: all is well, with two machines and their processor and memory over the day](docs/pictures/overview.png)

<p>
  <img src="docs/pictures/rewind.png" width="49%" alt="A look back at a moment when two services were down">
  <img src="docs/pictures/checks.png" width="49%" alt="Checks: addresses behind a login, and backups with the time until the next one is due">
</p>
<p>
  <img src="docs/pictures/machines.png" width="49%" alt="One machine: disks, drive health and containers">
  <img src="docs/pictures/services.png" width="49%" alt="Services with their last 24 hours">
</p>
<p>
  <img src="docs/pictures/service.png" width="49%" alt="One service: its last day, what it can be asked to do, and how it runs">
  <img src="docs/pictures/logs.png" width="49%" alt="The log of a service, with warnings and errors in colour">
</p>

## Download

From the [latest release](https://github.com/lostb053/Argus100/releases/latest):

| File | For |
|---|---|
| `Argus.apk` | Android 8.0 or newer |
| `argus-agent-setup.exe` | The agent on Windows, with a window and a tray icon |
| `argus-agent-linux-amd64` | The agent on 64-bit Linux with systemd |

Both can update themselves from their settings, and show there what changed in each version.

## Getting started

1. Install the agent on a machine that is always on.

   **Windows PC:** run `argus-agent-setup.exe`. It needs no administrator. The program isn't signed, so Windows may warn about it: choose **More info > Run anyway**.

   **Linux:** download `install-linux.sh` as well and run it with the address your phone will use:

   ```sh
   sudo sh install-linux.sh --listen 192.168.1.10:7780
   ```

2. Add your other machines and services. On Windows, in the window: **Add a machine**, then **Services > More > Find services**. On Linux, on the agent's page, which can do nearly all that the window can, or with `argus-agent help` in a terminal. `sudo argus-agent access browser` shows the code to sign in to the page at `https://192.168.1.10:7780` from another computer.
3. In the app, go to **Settings > Connect an Argus Agent** and scan the code under **Phone** in the window. On Linux it is under **Access** on the page, or `argus-agent pair` shows it in the terminal.

The phone has to reach the agent over your home network or a VPN. Don't expose the agent to the internet.

To let the agent start things again, switch on **Settings > Let Argus start and stop things** in its window or on its page, or run `argus-agent fixes on`. You can also add [custom fixes](docs/agent.md#custom-fixes) there: a name, and the script that is run for it. If your containers come from a Compose file, **Services > More > Fill in from a Compose file** tells the agent which one belongs to which service. Logins and backups to look after are added under **Checks**, or with `argus-agent check`.

Everything else about the agent is in [docs/agent.md](docs/agent.md).

## Works with

Sonarr, Radarr, Prowlarr, SABnzbd, Jellyfin, AdGuard Home, Navidrome, Vaultwarden, Statistarr, Trilium, Authelia, File Browser and Aria2 show extra details. Anything else with a web page gets an online check.

## Using the app

- **Services:** tap one to see how it is doing, what it can be asked to do, how it runs, and its logs.
- **Rearrange:** hold a card and move it. Hold it and let go to edit it.
- **The overview's parts:** tap a title to fold it. Hold it to change the order.
- **Addresses:** a machine can have several, such as home Wi-Fi and VPN. Argus uses the first one that answers.
- **Alerts:** switch them on in Settings to hear when something goes down or comes back. The app then looks every 15 minutes. With only an agent set up and alerts off, it does nothing in the background. Each problem has a notification of its own, and that it is over takes its place. You can pause a service or a whole machine for up to 24 hours. Where the agent may start things again, the alert has a button for it. The agent can also write to you by itself, through ntfy, Telegram or a webhook, if you set that up in its settings.
- **Feathers:** touch one to see what it is and how it is doing. Drag the waveform below them to look back, or press play.
- **What happened:** the latest events of the day, week or month chosen above. Tap one to look back at it, or show all of them.
- **WireGuard:** the button asks once for your tunnel's name, and needs **Allow remote control apps** switched on in WireGuard's settings. With any other VPN app it opens Android's VPN settings.
- **AdGuard Home:** its card can switch protection off, or pause it for 10 minutes.
- **Terminals:** log in with a password or a key file. After a login with a password, Argus offers to add a key that it made on the phone, so that you don't need the password again. With an agent, every phone gets its own key on your machines, and loses it when you remove the phone there. Argus remembers each server's host key and refuses a changed one.

## Your data

- There is no account and no tracking. The app talks to your own servers, and to GitHub when you check for updates or open the changelog. The [privacy policy](legal/PRIVACY.md) has the details, and is in the settings too.
- Everything between the phone and the agent is encrypted, and each phone and browser has its own login. The agent lists them all, and can shut out each one alone.
- Terminals, scripts and stopping something ask for your fingerprint or PIN. Argus can also ask each time it opens.
- For services without HTTPS, the app sends their keys only in networks that you said are yours, or through a VPN. In your own network they travel unencrypted, as the service has it.
- Keys and passwords are stored encrypted on the phone. Backups are encrypted with a password you choose.
- The agent shares API keys and SSH logins with your phone only if you switch that on.
- The agent starts, stops and restarts nothing until you allow that on its own computer. After that, only you and phones that scanned its code can ask it to. It starts something by itself only where you switched that on.
- Logs travel to the phone encrypted, and only to phones that scanned its code.
- The camera is used only to scan the agent's code. Location permission is only for reading the Wi-Fi name, and optional. Android 17 and newer also ask whether Argus may find devices nearby: without that it can't reach anything on your home network.

## Building

```sh
cd app && ./gradlew assembleRelease             # needs JDK 17 and the Android SDK
cd agent && go build ./cmd/argus-agent          # needs Go
cd desktop && dotnet publish -r win-x64         # the Windows app; needs .NET 10 and the C++ build tools
```

Pushing a tag such as `v1.3.0` builds and publishes a release. [CONTRIBUTING.md](CONTRIBUTING.md) says where everything is, and how to run the tests and the formatters.

## Licence

[MIT](LICENSE). The libraries used are listed with their licences in the app under **Settings > About** on the agent's page, and in the Windows app under **Settings > Licences**.
