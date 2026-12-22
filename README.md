# Argus

An Android app that keeps an eye on your home server, and a small agent that does the watching.

**The app** shows which of your services are up, how your machines are doing, and what is downloading or streaming. It also has SSH terminals and browser tabs for your servers.

**The agent** runs on Windows or Linux. It checks your services every minute, keeps their uptime history, and reads CPU, memory, disks, drive health and containers. It can read other Linux machines over SSH, so one agent can cover several hosts.

You can use the app on its own. With the agent, you scan one QR code instead of adding every service by hand.

## Getting started

1. Install the agent on a machine that is always on.
2. Open its page, add your hosts, and let it find your services.
3. Install the app, go to **Settings > Scan agent code**, and scan the code from the agent's **Settings** page.

The phone has to reach the agent over your home network or a VPN. Don't expose the agent to the internet.

## Works with

Sonarr, Radarr, Prowlarr, SABnzbd, Jellyfin, AdGuard Home, Navidrome, Vaultwarden, Statistarr, Trilium, Authelia, File Browser and Aria2 show extra details. Anything else with a web page gets an online check.

## Requirements

- App: Android 8.0 or newer
- Agent: Windows or 64-bit Linux with systemd

## Status

The code and the first release are on their way.
