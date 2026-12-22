# Argus

[![CI](https://github.com/lostb053/Argus100/actions/workflows/ci.yml/badge.svg)](https://github.com/lostb053/Argus100/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/lostb053/Argus100)](https://github.com/lostb053/Argus100/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

An Android app that keeps an eye on your home server, and a small agent that does the watching.

**The app** shows which of your services are up, how your machines are doing, and what is downloading or streaming. It also has SSH terminals and browser tabs for your servers.

**The agent** runs on Windows or Linux. It checks your services every minute, keeps their uptime history, and reads CPU, memory, disks, drive health and containers. It can read other Linux machines over SSH, so one agent can cover several hosts.

You can use the app on its own. With the agent, you scan one QR code instead of adding every service by hand.

![The agent on Windows: two machines, their processor and memory over the day, and the services](docs/pictures/overview.png)

<p>
  <img src="docs/pictures/services.png" width="49%" alt="Services with their last 24 hours">
  <img src="docs/pictures/machines.png" width="49%" alt="One machine: disks, drive health and containers">
</p>

## Download

From the [latest release](https://github.com/lostb053/Argus100/releases/latest):

| File | For |
|---|---|
| `Argus.apk` | Android 8.0 or newer |
| `argus-agent-setup.exe` | The agent on your own Windows PC, with a window and a tray icon |
| `argus-agent-tray-windows-amd64.exe` | The same without an installer |
| `argus-agent-windows-amd64.exe` | The agent as a Windows service |
| `argus-agent-linux-amd64` | The agent on 64-bit Linux with systemd |

Both can update themselves from their settings.

## Getting started

1. Install the agent on a machine that is always on.

   **Windows PC:** run `argus-agent-setup.exe`. It needs no administrator. The program isn't signed, so Windows may warn about it: choose **More info > Run anyway**.

   **Linux:** download `install-linux.sh` as well and run it with the address your phone will use:

   ```sh
   sudo sh install-linux.sh --listen 192.168.1.10:7780
   ```

2. Add your other machines and services. On Windows, in the window: **Add a machine**, then **Services > More > Find services**. On Linux, with `argus-agent help` in a terminal, or on the agent's page at `http://127.0.0.1:7780`.
3. In the app, go to **Settings > Scan agent code** and scan the code under **Phone** in the window. On Linux, `argus-agent pair` shows it in the terminal.

The phone has to reach the agent over your home network or a VPN. Don't expose the agent to the internet.

Everything else about the agent is in [docs/agent.md](docs/agent.md).

## Works with

Sonarr, Radarr, Prowlarr, SABnzbd, Jellyfin, AdGuard Home, Navidrome, Vaultwarden, Statistarr, Trilium, Authelia, File Browser and Aria2 show extra details. Anything else with a web page gets an online check.

## Using the app

- **Rearrange:** hold a card and move it. Hold it and let go to edit it.
- **Addresses:** a host can have several, such as home Wi-Fi and VPN. Argus uses the first one that answers.
- **Alerts:** switch them on in Settings to hear when something goes down or comes back. The app then looks every 15 minutes. With only an agent set up and alerts off, it does nothing in the background.
- **Terminals:** log in with a password or a key file. Argus remembers each server's host key and refuses a changed one.

## Your data

- There is no account and no tracking. The app talks to your own servers, and to GitHub when you check for updates.
- Keys and passwords are stored encrypted on the phone. Backups are encrypted with a password you choose.
- The agent shares API and SSH keys with your phone only if you switch that on. They travel encrypted.
- The camera is used only to scan the agent's code. Location permission is only for reading the Wi-Fi name, and optional.

## Building

```sh
cd app && ./gradlew assembleRelease             # needs JDK 17 and the Android SDK
cd agent && go build ./cmd/argus-agent          # needs Go
cd desktop && dotnet publish -r win-x64         # the Windows app; needs .NET 10 and the C++ build tools
```

Pushing a tag such as `v1.2.0` builds and publishes a release.

## Licence

[MIT](LICENSE). The libraries used are listed with their licences in the app under **Settings > About** on the agent's page, and in the Windows app under **Settings > Licences**.
