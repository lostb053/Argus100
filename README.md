# Argus

[![CI](https://github.com/lostb053/Argus100/actions/workflows/ci.yml/badge.svg)](https://github.com/lostb053/Argus100/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/lostb053/Argus100)](https://github.com/lostb053/Argus100/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

An Android app that keeps an eye on your home server, and a small agent that does the watching.

**The app** shows which of your services are up, how your machines are doing, and what is downloading or streaming. It also has SSH terminals and browser tabs for your servers.

**The agent** runs on Windows or Linux. It checks your services every minute, keeps their uptime history, and reads CPU, memory, disks, drive health and containers. It can read other Linux machines over SSH, so one agent can cover several hosts.

You can use the app on its own. With the agent, you scan one QR code instead of adding every service by hand.

## Download

From the [latest release](https://github.com/lostb053/Argus100/releases/latest):

| File | For |
|---|---|
| `Argus.apk` | Android 8.0 or newer |
| `argus-agent-tray-windows-amd64.exe` | The agent on your own Windows PC, with a tray icon |
| `argus-agent-windows-amd64.exe` | The agent as a Windows service |
| `argus-agent-linux-amd64` | The agent on 64-bit Linux with systemd |

Both can update themselves from their settings.

## Getting started

1. Install the agent on a machine that is always on.

   **Windows PC:** put the tray program in a folder of its own, with [`config.example.yaml`](agent/config.example.yaml) saved there as `config.yaml`. Set your addresses, a token and your hosts, then start the program.

   **Linux:** download `install-linux.sh` as well and run it with the address your phone will use:

   ```sh
   sudo sh install-linux.sh --listen 192.168.1.10:7780
   ```

2. Open the agent's page on that machine, from the tray icon or at `http://127.0.0.1:7780`. Add your hosts under **Settings** and click **Find services** under **Services**.
3. In the app, go to **Settings > Scan agent code** and scan the code from the agent's **Settings** page.

The phone has to reach the agent over your home network or a VPN. Don't expose the agent to the internet.

Everything else about the agent is in [docs/agent.md](docs/agent.md).

## Works with

Sonarr, Radarr, Prowlarr, SABnzbd, Jellyfin, AdGuard Home, Navidrome, Vaultwarden, Statistarr, Trilium, Authelia, File Browser and Aria2 show extra details. Anything else with a web page gets an online check.

## Using the app

- **Rearrange:** hold a card and move it. Hold it and let go to edit it.
- **Addresses:** a host can have several, such as home Wi-Fi and VPN. Argus uses the first one that answers.
- **Alerts:** switch them on in Settings to hear when something goes down or comes back.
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
```

Pushing a tag such as `v1.2.0` builds and publishes a release.

## Licence

[MIT](LICENSE). The libraries used are listed with their licences in the app under **Settings > About** and on the agent's page.
