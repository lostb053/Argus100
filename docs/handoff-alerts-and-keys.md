# Handoff: the branch `alerts-and-keys`

As of 29 December 2026. This branch carries out an audit of Argus 1.6.0. It isn't merged or released, and there is no pull request yet. Merging, tagging and releasing wait for the owner's word. Delete this file before or with the merge if it is no longer needed.

- [Decisions](#decisions)
- [The audit and what was done](#the-audit-and-what-was-done)
- [What was tested](#what-was-tested)
- [What still has to be tested](#what-still-has-to-be-tested)
- [Before a release](#before-a-release)

## Decisions

These are the owner's. Please don't undo them without asking.

1. **The phone works on its own.** The agent is an optional addition, and nothing on the phone may need one. That is why API keys stay on the phone.
2. **Alerts from the agent are optional.** ntfy, Telegram or a webhook, set up in the settings and off until then. The phone's own check stays.
3. **Server errors count as down.** 500 to 599, after two checks, with a switch per service.
4. **Every phone, browser and other agent has a login of its own.** The Access list shows who has one and when it was last used, and each can be removed by itself.
5. **HTTPS, also on the home network.** The agent makes its own certificate, and the pairing code carries its fingerprint. A certificate of your own, for example from mkcert, can be used instead. Plain HTTP is only for the agent's own computer and for addresses that are listed by hand. That list starts empty.
6. **SSH keys are made on the phone,** one for each phone. The agent puts the public half on the machines and takes it out again. Without an agent, the phone does that after one login with a password.
7. **Service keys may still go over HTTP,** but only on the home network or VPN. The app says that they travel unencrypted, and asks when an address has changed.
8. **Releases are signed in GitHub Actions,** not by hand, together with GitHub's own attestation. See [releasing.md](releasing.md).
9. **The web page can do what the window can.** A browser that was confirmed with a code may also make changes from another computer.
10. **Colours follow the system,** light or dark. The agent decides what is well, partly so or bad, and all interfaces show that.
11. **One word for one thing:** "machine", "Restart", "Custom fixes".

## The audit and what was done

L is logic, S is security, U is the interface. All are done on this branch.

### Logic

| No. | Problem in 1.6.0 | Now |
| --- | --- | --- |
| L1 | A service that answered with a server error was up | It is down after two checks |
| L2 | A disk that disappeared was no problem | It is reported until dismissed |
| L3 | Docker or drive health that can't be read was no problem | It is a problem after a few tries |
| L4 | With a damaged database, parts of the status just disappeared | It is a problem of the highest level |
| L5 | The phone said nothing when everything was down | It alerts when it is on its home network |
| L6 | Any backup file that wasn't empty was fine | Dates in the future and a much smaller backup are noticed |
| L7 | Error 403 counted as "behind a login" | It is "refuses, can't tell" |
| L8 | A container that crashed was only noticed on the watch list | It is reported if it ran before and ended with an error |
| L9 | One unreadable agent held back the alerts of the others | Each is judged by itself |
| L10 | "Back to normal" only came once nothing was wrong | Each recovery is reported |
| L11 | A new notification replaced the last one | One for each problem, grouped |
| L12 | A certificate that isn't trusted made a service look down | It is up, with a note |
| L13 | One bad look at a machine was a problem | Two in a row are needed |
| L14 | A machine that was down raised an alarm for each service | One alarm for the machine |
| L15 | Services that didn't come back after a power cut weren't started | The agent remembers what ran before |
| L16 | Something stopped on purpose was started again | Machines and services can be paused, alerts included |
| L17 | The config was overwritten in place | It is replaced in one step |
| L18 | Saved choices that couldn't be read were overwritten | They are kept |
| L19 | Two changes at once could lose one | The lock is held until the change is saved |
| L20 | The log on Windows grew without a limit | A new one starts at 5 MB, the last two are kept |
| L21 | The agent never said that an update is out | An optional daily check |
| L22 | A machine couldn't be renamed without losing its history | It can |

### Security

| No. | About | Now |
| --- | --- | --- |
| S1 | The app had no lock | An optional lock with fingerprint or PIN, also before terminals, Stop and scripts |
| S2, S3 | Phones shared a token and the agent's SSH keys | A login and an SSH key for each phone, which can be removed |
| S4 | The agent only spoke HTTP | HTTPS with a pinned certificate |
| S5 | Service keys followed a changed address | The phone asks first, and says when a key travels unencrypted |
| S6 | Updates were only checked against a list in the same release | The list is signed, and the agent checks the signature |
| S7 | "Let phones connect" listened on every network | You choose the networks, and a list that is there is kept |
| S8 | "Fetch API keys" tried one login on every service | You tick the services first |
| S9 | "Erase everything" left some things behind | Browser data and the uptime history go too |
| S10 | Containers under Docker Desktop counted as the agent's own computer | On Windows the agent looks up which program opened the connection, and containers need a login like any other device |

The check of S10 turned up one more: wrong tokens under a made-up address could lock out a phone. A good login now always gets in.

### Interface

| No. | Problem in 1.6.0 | Now |
| --- | --- | --- |
| U1 | The window couldn't import a phone's `.argus` backup | It can |
| U2 | "Open in tab" could show the wrong service | The path is compared too |
| U3 | "Worth a look" didn't say why | It names the reason |
| U4 | Services came last on the phone's dashboard | Parts can be arranged and folded |
| U5 | Deleting on the phone didn't ask | It asks |
| U6 | Some actions ran at one tap | They ask first |
| U7 | "Save" for passwords was ticked, against the text | Text and tick agree |
| U8 | Unseen services were red in one place and grey in another | Grey in both |
| U9 | The spinner showed for every automatic check | Only when you refresh |
| U10 | The phone named only one place for pairing | It names both |
| U11 | The interfaces used different limits for colours | The agent decides |
| U12 | One thing had several names | One word list |
| U13 | The address bar promised a search | It says "Address or service name" |
| U14 | The terminal forgot its text size, and only all output could be copied | It remembers, and text can be selected |
| U15 | The Wi-Fi permission was under Backup | It moved |
| U16 | The palest grey was hard to read | It has more contrast |
| U17 | There was only a dark look | A light one follows the system |

## What was tested

- **Agent:** all Go tests and golangci-lint on Linux. On Windows all passed as well; after the change for S10, the ones it touches.
- **Window:** all 86 tests, dark and light, on Linux and on Windows.
- **Phone:** all unit tests that need no running agent, lint, and the release build. `PinTest` passed against a running agent: pairing, the pinned certificate, and removal.
- **Page:** tried in Chrome, dark, light and narrow. Looking back, checks, fixes, logs, adding a machine over SSH, access, codes, and a login that may only read.
- **SSH:** a phone's key was put into a real server's `authorized_keys` and taken out again.

To run them again:

```sh
cd agent && go test ./...
cd desktop && dotnet run --project tests       # with ARGUS_LIGHT=1 for the light look
cd app && ./gradlew testDebugUnitTest lintRelease assembleRelease
```

## What still has to be tested

**Windows**

- [ ] S10 from a WSL distribution. With Docker Desktop it is tested: a container gets no more than its login allows, and Windows itself still counts as local.
- [ ] The real window in the light look. In the dark one, every page was tried against a running agent, and the web page in both looks.
- [ ] As a Windows service and from the tray: start, stop, "Let phones connect" with chosen networks.

**Phone** (nothing on this branch has run on a real one)

- [ ] Update from 1.6.0 and see that hosts, services, keys and terminals are still there. Export a backup first.
- [ ] Pair with a code, remove the phone on the Access list, pair again.
- [ ] An old pairing keeps working until it is switched off.
- [ ] The app lock with fingerprint and with PIN, also before a terminal, Stop and a script.
- [ ] A terminal with the phone's own key, with and without an agent.
- [ ] Alerts: one for each problem, each recovery, and everything down at home.
- [ ] The app without any agent.
- [ ] Light and dark, folding and arranging the dashboard, selecting text in the terminal.
- [ ] "Erase everything".

**Agent**

- [ ] Update an installed 1.6.0 agent on Windows and on Linux: config, history and pairings stay.
- [ ] Alerts through a real ntfy, Telegram and webhook.
- [ ] A pause, and a restart of the computer with a service that doesn't come back.

**Release**

- [ ] The release workflow with the signing secret, up to a signed `SHA256SUMS.txt`.
- [ ] An update from one signed version to the next, and that a wrong signature is refused.

## Before a release

- [x] Set the secret `RELEASE_SIGNING_KEY`. The public half is in `agent/internal/update/release.pub`.
- [ ] Keep the private half in a password manager as well. The owner also keeps the file on their computer.
- [ ] Set the version and date at the top of `legal/PRIVACY.md`.
- [ ] Take new pictures for `docs/pictures`.
- [ ] In the release notes: phones should be paired again to get their own login.
