# Privacy policy

This covers the Argus app for Android, the Argus Agent for Windows and Linux, and the agent's window. It describes version 1.7.0, from 30 December 2026.

**In short**

- Argus has no account, no ads, no analytics and no crash reports.
- There is no Argus server. The people who make Argus receive nothing about you, your machines or your services.
- What Argus knows stays on your phone and on the computers you install the agent on, until you share it yourself.

## What the app keeps on your phone

- **Your setup:** the names and addresses of your machines and services, API keys, the phone's login for each agent with its secret, the phone's own SSH key, and your SSH terminals with their user names, keys and the passwords you chose to save. It is encrypted with a key from Android's Keystore. If your phone can't do that, keys and passwords are not saved at all.
- **What the agent last said,** encrypted as well, so the app has something to show when it opens.
- **Networks:** the names of the Wi-Fi networks you typed in, and the name or router address of networks where your services answered. This is how Argus tells being away from home from a failure. Also the networks in which you allowed that keys are sent to services without HTTPS.
- **Uptime:** when each service was up or down, for 7 days.
- **Browser tabs:** their addresses and titles, and the cookies and other data that the pages in them save, as in any browser.

Android's own backup and the move to a new phone leave all of this out. A backup that you make yourself is a file encrypted with a password you choose, saved where you choose. Copying from a terminal puts the text on Android's clipboard.

## What the agent keeps on its computer

- **Your setup:** the machines, services and checks you added, and its settings.
- **Who has access:** the name of each phone, browser and other agent with a login, when it was paired, when it was last here and from which address, and the public half of a phone's SSH key. It is deleted when you remove the login.
- **Keys:** API keys, saved SSH keys, the agent's certificate, the secrets of paired phones, where alerts go with the tokens for that, and how your programs are started, which can include passwords. They are encrypted. The file config.yaml holds the agent's token as plain text.
- **History:** checks of services for 30 days, how full disks are for 40 days, and processor and memory use, failures, restarts and updates for 90 days. The number of replaced sectors of a drive is kept without a limit.
- **Its own log,** argus-agent.log on Windows and the system's journal on Linux. The one on Windows holds up to 5 MB, and the one before it is kept as well. You can delete both while the agent is not running.

The window only keeps its size and position. The agent's web page keeps its login in the browser you use it with. In a backup of the agent, keys and config.yaml are encrypted with your password, but the services and the history are not.

Logs of your services are read when you open them, and Argus keeps no copy.

## What is sent, and where

- **To your own machines and services:** the app and the agent ask them how they are, with the keys and logins you gave for them. The app and the agent also talk to each other. The connection between a phone and an agent of version 1.7 or newer is encrypted, and so is that of a browser, except from addresses that you listed. Many services use plain HTTP, so use them in your home network or through a VPN. API keys are only shared with phones if you switch that on. The agent then also adds a line with the phone's name and the public half of its SSH key to your machines.
- **To addresses you have checked for a login:** the agent opens them every 10 minutes, without logging in.
- **To GitHub:** when you look for an update, install one or open the changelog. If you switch on the daily check in the app or in the agent, that one also asks once a day. GitHub then sees your internet address and that Argus is asking, but nothing about your setup. GitHub's own privacy policy applies.
- **To ntfy, Telegram or an address of yours, only if you set up alerts in the agent:** the names of your machines and services, and what is wrong with them, such as "Sonarr is down". The service you chose can read these messages, and its own privacy policy applies. On the public server of ntfy, so can anyone who knows your topic.
- **To websites you open in the app's browser:** they see what they would see in any browser. It is Android's own WebView, which is made by Google on most phones and may check addresses for dangerous sites with Google.

Nothing else is sent.

## What the app asks Android for

- **Location:** only to read the name of the Wi-Fi network, which Android counts as location. Argus never reads where you are.
- **Camera:** only while you scan an agent's pairing code. The picture is read on the phone and not kept.
- **Fingerprint, face or PIN:** Android asks for it before terminals, scripts and stopping something, and when Argus opens if you want that. Argus only learns whether it was right.
- **Notifications:** for alerts, updates and open terminals.
- **Installing apps:** for updates of Argus itself. Android asks you each time.
- **WireGuard:** to switch on your tunnel, if you use that button.

You can refuse any of them. Only the part that needs it stops working.

## Deleting it

- **Phone:** uninstall the app, or clear its storage in Android's settings. Backups and downloads you saved elsewhere stay.
- **Windows:** uninstall Argus Agent, then delete its folder, which keeps the config and the data.
- **Linux:** run install-linux.sh with --remove --purge.

Remove a phone from the agent's Access list as well. That takes its SSH key off your machines. Up to version 1.6 phones got a copy of the agent's own SSH key: to shut out one of those, give the agent another key and remove the old one from your machines.

## Changes and questions

A new version of Argus can change this policy. The one inside the app and the window always belongs to the version you have, and earlier ones stay in the project's history on GitHub. Ask questions at github.com/lostb053/Argus100/issues, where everybody can read them.
