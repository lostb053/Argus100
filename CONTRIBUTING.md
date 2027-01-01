# Contributing

Bugs and ideas are welcome as [issues](https://github.com/lostb053/Argus100/issues). For anything bigger than a fix, please open one before you write code.

## Where things are

| Folder | What | Written in |
|---|---|---|
| [`agent/`](agent) | The agent for Windows and Linux, its command line and its web page | Go, plain JavaScript |
| [`desktop/`](desktop) | The agent's window on Windows. It is a program of its own that talks to the agent like the web page does | C#, Avalonia |
| [`app/`](app) | The Android app | Kotlin, Compose |
| [`testdata/`](testdata) | Samples that the tests of all three read, so that they stay alike | JSON |
| [`docs/`](docs), [`legal/`](legal) | The guide, how to release, and the privacy policy that the app and the window show | Markdown |

**In the agent**, `cmd/argus-agent` only starts the program, and everything else is a package in `internal/`:

- `agent` puts the parts together and runs them, `cli` has the commands, `client` asks a running agent, `api` answers, and `web` is the page.
- `poller` asks the machines every 30 seconds through `collect`, which reads this computer and others over SSH. `services` keeps the services and their uptime.
- `health`, `checks`, `missing` and `forecast` decide what counts as a problem, and `alert` and `pause` whether somebody is told. `watched` remembers how everything was, for looking back.
- `fix` starts, stops and restarts things. `access`, `pairing`, `sshaccess` and `encryption` decide who gets in.

**In the window**, `Pages/` has a class for each page and `Dialogs/` one for each dialog, both made from the parts in `Look/` and `Controls/`. `Agent/` talks to the agent.

**In the app**, `ui/` has a folder for each screen, `net/` talks to the agent and the services, `alerts/` is what runs in the background, and `data/` is what the phone keeps.

## Tests and formatting

CI runs all of this on every pull request.

```sh
cd agent && go vet ./... && go test ./...            # and golangci-lint run
node --test agent/internal/web/tests/*.test.js       # the web page's log colours
dotnet run --project desktop/tests                   # the window, without a screen
cd app && ./gradlew testDebugUnitTest lintRelease    # the app
```

`.editorconfig` says how files are written, and these put them in that form:

```sh
gofmt -w agent
dotnet tool restore && dotnet csharpier format desktop
ktlint --format                                      # https://github.com/pinterest/ktlint
npx prettier@3.6.2 --write "agent/internal/web/**/*.js"
```

To look at the window without Windows, run its tests with `ARGUS_PICTURES=some/folder`. They then save a picture of every page.

## Rules that are easy to miss

- **Names that are stored or sent stay as they are**, such as the keys in JSON, the paths under `/v1` and the columns of the database, even where the code has a better name by now. Phones and agents are updated at different times, and going back to the release before has to keep working.
- **Argus assumes nothing about your setup.** What needs another program, or changes something on a machine, is off until somebody switches it on.
- **The privacy policy** changes together with what Argus stores or sends.
- **Log colours** have the same rules in all three parts. Add a line to `testdata/log-lines.json` when you change them.
