using System.Collections.Concurrent;
using System.Net;
using System.Net.Sockets;
using System.Text.Json;

namespace Argus.Desktop.Tests;

/// <summary>Answers like an agent, with made-up machines, and keeps what it was asked to change.</summary>
public sealed class FakeAgent : IDisposable
{
    static readonly JsonSerializerOptions Web = new(JsonSerializerDefaults.Web);

    readonly HttpListener listener = new();
    readonly int port;
    DateTimeOffset started = DateTimeOffset.Now.AddDays(-3);

    public ConcurrentQueue<(string Request, JsonElement Body)> Changes { get; } = new();

    /// <summary>The next change is refused with this.</summary>
    public string? Refuse { get; set; }
    public bool Trouble { get; init; }

    /// <summary>A disk is above 80%, which is no problem yet.</summary>
    public bool Filling { get; init; }

    /// <summary>Names and errors are as long as real ones can be.</summary>
    public bool Long { get; init; }

    /// <summary>There is also a machine that only has an address.</summary>
    public bool Router { get; init; }
    public bool Empty { get; init; }

    /// <summary>A disk that was always there isn't any more.</summary>
    public bool Gone { get; init; }

    /// <summary>An address stopped asking for a login, and a backup is late.</summary>
    public bool Ajar { get; init; }

    /// <summary>Nothing was set up to be checked yet.</summary>
    public bool Unchecked { get; init; }

    /// <summary>GitHub can't be asked for the changelog.</summary>
    public bool NoGitHub { get; init; }
    public bool Network { get; set; } = true;

    /// <summary>The agent may start again what stopped.</summary>
    public bool Mends { get; set; }

    /// <summary>What a fix waits for.</summary>
    public Task Mending { get; set; } = Task.CompletedTask;
    bool mended;

    /// <summary>What is left alone for now.</summary>
    readonly List<object> paused = [];
    bool dismissed,
        daily;
    public string Update { get; set; } = "";

    public FakeAgent()
    {
        using (var probe = new TcpListener(IPAddress.Loopback, 0))
        {
            probe.Start();
            port = ((IPEndPoint)probe.LocalEndpoint).Port;
        }
        listener.Prefixes.Add($"http://127.0.0.1:{port}/");
        listener.Start();
        _ = Serve();
    }

    public AgentClient Client() => new($"http://127.0.0.1:{port}/#token=not%20a%20secret");

    async Task Serve()
    {
        while (listener.IsListening)
        {
            HttpListenerContext c;
            try
            {
                c = await listener.GetContextAsync();
            }
            catch (Exception e) when (e is HttpListenerException or ObjectDisposedException)
            {
                return;
            }
            _ = Safely(c);
        }
    }

    async Task Safely(HttpListenerContext c)
    {
        try
        {
            await Answer(c);
        }
        catch (HttpListenerException) { } // the window went away
    }

    async Task Answer(HttpListenerContext c)
    {
        var request = $"{c.Request.HttpMethod} {c.Request.Url!.AbsolutePath}";
        var (code, body) = (200, (object?)null);
        if (c.Request.Headers["Authorization"] != "Bearer not a secret")
            code = 401;
        else if (c.Request.HttpMethod == "GET")
            body = Get(request, int.TryParse(c.Request.QueryString["hours"], out var hours) ? hours : 24);
        else
        {
            var text = await new StreamReader(c.Request.InputStream).ReadToEndAsync();
            Changes.Enqueue((request, text.StartsWith('{') ? JsonDocument.Parse(text).RootElement.Clone() : default));
            if (request == "POST /v1/fix")
                await Mending;
            if (Refuse is { } why)
                (code, body, Refuse) = (400, new { error = why }, null);
            else
                body = Change(request);
        }
        if (body is null && code == 200)
            code = 404;
        var bytes = JsonSerializer.SerializeToUtf8Bytes(body, Web);
        c.Response.StatusCode = code;
        await c.Response.OutputStream.WriteAsync(bytes);
        c.Response.Close();
    }

    readonly HashSet<string> removed = [];
    List<string> unencrypted = [];

    object Access(string request)
    {
        if (request.StartsWith("DELETE ", StringComparison.Ordinal))
            removed.Add(request.Split('/')[^1]);
        if (request == "PUT /v1/access/shared")
            removed.Add("shared");
        if (request == "PUT /v1/access/plain")
            unencrypted = [.. Changes.Last().Body.GetProperty("addresses").EnumerateArray().Select(a => a.GetString()!)];
        var now = DateTimeOffset.Now;
        return new
        {
            logins = new[]
            {
                new
                {
                    id = "l1",
                    name = "Pixel 8",
                    kind = "phone",
                    paired = now.AddDays(-12),
                    manage = false,
                    seen = now,
                    from = "192.168.1.31",
                    now = true,
                    twice = "",
                    keyed = new[] { "server" },
                },
                new
                {
                    id = "l2",
                    name = "Old phone",
                    kind = "phone",
                    paired = now.AddDays(-90),
                    manage = false,
                    seen = now.AddSeconds(-20),
                    from = "10.0.0.7",
                    now = true,
                    twice = "203.0.113.9",
                    keyed = Array.Empty<string>(),
                },
                new
                {
                    id = "l3",
                    name = Long ? "Firefox on the old Linux laptop in the living room beside the television set, second profile" : "Firefox on Linux",
                    kind = "browser",
                    paired = now.AddDays(-2),
                    manage = true,
                    seen = now.AddHours(-30),
                    from = "192.168.1.40",
                    now = false,
                    twice = "",
                    keyed = Array.Empty<string>(),
                },
            }.Where(l => !Empty && !removed.Contains(l.id)),
            shared = new
            {
                on = !Empty && !removed.Contains("shared"),
                now = false,
                seen = now.AddDays(-1),
                from = "192.168.1.32",
            },
            plain = unencrypted,
            fingerprint = "8EQVhhOEWh0MAtG59MJo6W__GrwAd3CNDmh_k1NZ_b4",
            certificate = new { },
        };
    }

    static object Alerts(bool on) =>
        new
        {
            channels = new object[]
            {
                new
                {
                    kind = "ntfy",
                    on,
                    server = "https://ntfy.sh",
                    topic = "argus-k3v9qx7m2p4w8r6t",
                    hasToken = false,
                },
                new
                {
                    kind = "telegram",
                    on = false,
                    hasToken = false,
                },
                new
                {
                    kind = "webhook",
                    on = true,
                    url = "https://hooks.example/1",
                    hasToken = false,
                    error = "it answered 404 Not Found",
                },
            },
        };

    object Done(string what)
    {
        if (what.StartsWith("auto-", StringComparison.Ordinal))
            (Auto, AutoFix) = (what == "auto-on", what.StartsWith("auto-fix:", StringComparison.Ordinal) ? what[9..] : "");
        else if (what.StartsWith("fix:", StringComparison.Ordinal))
            Healed = what[4..];
        else
            Stopped = what == "stop";
        return new { text = Stopped ? "Paperless is stopped" : "Sonarr answers again after 7 seconds" };
    }

    object Change(string request)
    {
        if (request.StartsWith("PUT /v1/machines/", StringComparison.Ordinal) || request is "PUT /v1/setup/network" or "POST /v1/update")
            started = DateTimeOffset.Now;
        if (request == "PUT /v1/setup/network")
            Network = true;
        if (request == "PUT /v1/fixes")
            Mends = Changes.Last().Body.GetProperty("on").GetBoolean();
        if (request == "POST /v1/fix")
            mended = true;
        if (request == "POST /v1/dismiss")
            dismissed = true;
        if (request == "PUT /v1/update/daily")
            daily = Changes.Last().Body.GetProperty("on").GetBoolean();
        if (request == "POST /v1/pauses")
        {
            paused.Clear();
            var (key, minutes) = (Changes.Last().Body.GetProperty("key").GetString()!, Changes.Last().Body.GetProperty("minutes").GetInt32());
            if (minutes > 0)
                paused.Add(
                    new
                    {
                        key,
                        name = key == "machine:server" ? "server" : "Sonarr",
                        until = DateTimeOffset.Now.AddMinutes(minutes),
                    }
                );
        }
        return request switch
        {
            "POST /v1/machines/probe" => new
            {
                hostKey = "nas ssh-ed25519 AAAA",
                fingerprint = "SHA256:uNiVztksCsDhcc0u9e8BrQNXdTgfyLAVFcXyXjPDmB4",
                loggedIn = true,
            },
            "POST /v1/pairing" => new
            {
                image = "data:image/png;base64," + Code,
                link = "argus://pair?v=2",
                until = DateTimeOffset.Now.AddMinutes(10),
            },
            "POST /v1/access/code" => new
            {
                code = "K3V9-QX7M",
                until = DateTimeOffset.Now.AddMinutes(10),
                pages = new[] { "https://192.168.1.20:7780" },
            },
            "POST /v1/access/agent" => new { id = "a9", token = "made.for-the-agent" },
            _ when request.StartsWith("PUT /v1/access/", StringComparison.Ordinal) || request.StartsWith("DELETE /v1/access/", StringComparison.Ordinal) =>
                Access(request),
            "PUT /v1/fixes" or "POST /v1/fixes/find" => Fixes(),
            _ when request.StartsWith("PUT /v1/fixes/custom/", StringComparison.Ordinal) => Fixes(Changes.Last().Body, request.Split('/')[^1]),
            _ when request.StartsWith("DELETE /v1/fixes/custom/", StringComparison.Ordinal) => Fixes(null, ""),
            "POST /v1/alerts/ntfy/test" => new { chat = "" },
            "PUT /v1/alerts/ntfy" => Alerts(true),
            "POST /v1/fixes/allow" => Allowed(Changes.Last().Body.GetProperty("key").GetString()!),
            "POST /v1/fix" when Changes.Last().Body.TryGetProperty("do", out var what) => Done(what.GetString()!),
            "POST /v1/fix" when Changes.Last().Body.GetProperty("key").GetString()!.StartsWith("custom:", StringComparison.Ordinal) => Ran(),
            "POST /v1/fix" => new { text = "Navidrome answers again after 12 seconds" },
            "POST /v1/compose" => Composed(),
            _ when request.StartsWith("PUT /v1/controls/", StringComparison.Ordinal) && request.Contains("/fixes/", StringComparison.Ordinal) => Written(
                request,
                Changes.Last().Body
            ),
            _ when request.StartsWith("DELETE /v1/controls/", StringComparison.Ordinal) => Written(request, null),
            _ when request.StartsWith("PUT /v1/controls/", StringComparison.Ordinal) => Controlled(request.Split('/')[^1]),
            _ when request.EndsWith("/do", StringComparison.Ordinal) => new { text = "RSS sync has started" },
            _ when request.Contains("/v1/checks/", StringComparison.Ordinal) => Checks(),
            _ => new { ok = true },
        };
    }

    // What they are in the list, and among the eyes.
    IEnumerable<(string Id, string Kind, string Name, string Host, string Level, string Note)> Looked() =>
        Empty || Unchecked
            ? []
            :
            [
                ("c1", "login", "Photos", "", Ajar ? "crit" : "ok", Ajar ? "is open to everyone, without a login" : "behind a login"),
                ("c2", "login", "Notes", "", "ok", "behind a login"),
                ("c3", "backup", "Nightly", "server", Ajar ? "warn" : "ok", Ajar ? "has not changed for 2 days" : "up to date"),
                ("c4", "backup", "Phone pictures", "desktop", "ok", "up to date"),
            ];

    object Checks()
    {
        var now = DateTimeOffset.Now;
        object? File(string name, double hoursAgo) => new { name, modified = now.AddHours(-hoursAgo) };
        return new
        {
            checks = Looked()
                .Select(c => new
                {
                    id = c.Id,
                    kind = c.Kind,
                    name = c.Name,
                    host = c.Host,
                    level = c.Level,
                    note = c.Note,
                    checkedAt = now.AddMinutes(-4),
                    url = c.Id switch
                    {
                        "c1" => "https://photos.example.com",
                        "c2" => "https://notes.example.com",
                        _ => null,
                    },
                    by = c.Id switch
                    {
                        "c1" => "login.example.com",
                        "c2" => "notes.example.com",
                        _ => null,
                    },
                    path = c.Id switch
                    {
                        "c3" => "/srv/backups/nightly",
                        "c4" => @"D:\Backups\Phone",
                        _ => null,
                    },
                    hours = c.Id switch
                    {
                        "c3" => 24,
                        "c4" => 168,
                        _ => 0,
                    },
                    newest = c.Id switch
                    {
                        "c3" => File("nightly-2026-12-23.tar.zst", Ajar ? 53 : 9.5),
                        "c4" => File("IMG_0412.jpg", 100),
                        _ => null,
                    },
                }),
            machines = new object[] { new { name = "desktop", local = true }, new { name = "server" } },
        };
    }

    // The agent on the server runs as somebody who may restart its containers, but not its services.
    object Fixes(JsonElement? custom, string id)
    {
        (own, ownId, ran) = (custom, id, false);
        return Fixes();
    }

    JsonElement? own;
    string ownId = "";
    bool ran;

    object Ran()
    {
        ran = true;
        return new { text = "Clear the cache is done after 2 seconds: 1.4 GB freed" };
    }

    object[] Own() =>
        own is not { } o
            ? []
            :
            [
                new
                {
                    id = ownId,
                    name = o.GetProperty("name").GetString(),
                    host = o.GetProperty("host").GetString(),
                    script = o.GetProperty("script").GetString(),
                    key = "custom:" + ownId,
                    last = ran
                        ? new
                        {
                            at = DateTimeOffset.Now,
                            well = true,
                            output = "Looking\n1.4 GB freed",
                        }
                        : null,
                },
            ];

    object Fixes()
    {
        object Fix(string id, string name, string host, string kind, string does, bool denied = false, string note = "") =>
            new
            {
                key = "service:" + id,
                name,
                host,
                kind,
                does,
                denied,
                note,
            };
        return !Mends
            ? new
            {
                on = false,
                fixes = Array.Empty<object>(),
                allow = Array.Empty<object>(),
                custom = Own(),
                machines = new[] { "desktop", "server" },
            }
            : new
            {
                on = true,
                custom = Own(),
                machines = new[] { "desktop", "server" },
                fixes = new[]
                {
                    Fix("s1", "Jellyfin", "server", "docker", "docker restart jellyfin"),
                    Fix("s2", "Sonarr", "server", "docker", "docker restart sonarr"),
                    Fix("s4", "Vaultwarden", "server", "docker", "docker restart vaultwarden"),
                    Fix("s5", "Navidrome", "server", "docker", "docker restart navidrome"),
                    Fix("s6", "Home Assistant", "server", "systemd", "systemctl restart home-assistant.service", true),
                    Fix("s7", "Paperless", "desktop", "program", @"C:\Tools\Paperless\paperless.exe"),
                    Fix("s8", "Website", "Server", "", "", note: "Nothing was found that Argus could start"),
                },
                allow = new object[]
                {
                    new
                    {
                        host = "server",
                        command = @"printf '%s\n' 'argus ALL=(root) NOPASSWD: /usr/bin/systemctl restart home-assistant.service' | sudo sh -c 'f=/etc/sudoers.d/argus-agent-fixes; cat >$f.new && chmod 440 $f.new && visudo -cf $f.new && mv $f.new $f'",
                    },
                },
            };
    }

    /// <summary>What Paperless still needs: "service", "program", or nothing.</summary>
    public string Guarded { get; set; } = "";

    object Allowed(string key)
    {
        var program = key.Length > 0 && Guarded == "program";
        Guarded = "";
        return new { text = program ? "Paperless answers again after 4 seconds" : "Argus may start and stop Paperless-svc now" };
    }

    /// <summary>Paperless is a program, and all others are containers.</summary>
    object Controlled(string id)
    {
        var program = id == "s7";
        var name =
            program ? "paperless.exe"
            : id != "s5" ? "sonarr"
            : Long ? "media-stack-navidrome-music-server-with-a-very-long-compose-name-1"
            : "navidrome";
        if (program && Guarded.Length > 0)
            return new
            {
                key = "service:" + id,
                on = Mends,
                kind = Guarded == "service" ? "windows" : "program",
                name = Guarded == "service" ? "Paperless-svc" : name,
                host = "desktop",
                @do = Array.Empty<string>(),
                note = Guarded == "service"
                    ? "Argus may not do that yet"
                    : "It runs as administrator or as Windows itself, so Argus has to take it over first, on that computer",
                allow = Guarded == "service"
                    ? new
                    {
                        host = "desktop",
                        command = "sc.exe sdset \"Paperless-svc\" \"D:\"",
                        windows = true,
                        ask = true,
                    }
                    : null,
                takeOver = Guarded == "program",
                logs = Array.Empty<object>(),
                choice = new
                {
                    kind = "",
                    auto = false,
                    logs = Array.Empty<string>(),
                },
                actions = Array.Empty<object>(),
                needsKey = false,
            };
        var stopped = Trouble && id == "s5" && !mended || Stopped;
        return new
        {
            key = "service:" + id,
            on = Mends,
            kind = program ? "program" : "docker",
            name,
            host = program ? "desktop" : "server",
            state = stopped ? "stopped" : "running",
            @do = !Mends ? []
            : stopped ? new[] { "start" }
            : ["restart", "stop"],
            auto = Auto,
            canAuto = true,
            note = "",
            logs = program
                ? new[] { new { id = "0", name = "paperless.log" } }
                : [new { id = "own", name = "Container" }, new { id = "0", name = "sonarr.txt" }],
            choice = program
                ? new
                {
                    kind = "program",
                    path = (string?)@"C:\Tools\Paperless\paperless.exe",
                    name = (string?)null,
                    auto = Auto,
                    fixes = Scripts(),
                    logs = new[] { @"C:\Tools\Paperless\logs\paperless.log" },
                }
                : new
                {
                    kind = "",
                    path = (string?)null,
                    name = (string?)null,
                    auto = Auto,
                    fixes = Scripts(),
                    logs = new[] { "/srv/sonarr/logs/sonarr.txt" },
                },
            does = program ? @"C:\Tools\Paperless\paperless.exe" : "docker restart " + name,
            fixes = OwnFixes.Select(f => new
            {
                id = f.Key,
                name = f.Value.GetProperty("name").GetString(),
                can = true,
                ran = Healed == f.Key
                    ? new
                    {
                        at = DateTimeOffset.Now,
                        well = true,
                        output = "Removed 3 stale locks",
                    }
                    : null,
            }),
            autoFix = AutoFix,
            canWrite = true,
            actions = id == "s2"
                ? new[]
                {
                    new { id = "missing", label = "Search missing episodes" },
                    new { id = "refresh", label = "Refresh all series" },
                    new { id = "rss", label = "RSS sync" },
                }
                : [],
            needsKey = false,
        };
    }

    public bool Stopped { get; set; }
    public bool Auto { get; set; }
    public string AutoFix { get; set; } = "";
    public string Healed { get; set; } = "";
    public Dictionary<string, JsonElement> OwnFixes { get; } = [];

    List<object> Scripts() =>
        [
            .. OwnFixes.Select(f => new
            {
                id = f.Key,
                name = f.Value.GetProperty("name").GetString(),
                script = f.Value.GetProperty("script").GetString(),
            }),
        ];

    object Written(string request, JsonElement? own)
    {
        var (service, fix) = (request.Split('/')[^3], request.Split('/')[^1]);
        if (own is { } body)
            OwnFixes[fix] = body;
        else
            OwnFixes.Remove(fix);
        if (own is null && AutoFix == fix)
            AutoFix = "";
        return Controlled(service);
    }

    static object Candidates(string id)
    {
        object One(string name, bool fits, bool runs = true, string? title = null, string? path = null) =>
            new
            {
                name,
                title,
                path,
                runs,
                fits,
            };
        return id == "s7"
            ? new
            {
                kinds = new[] { "program", "windows", "docker" },
                programs = new[]
                {
                    One("paperless.exe", true, path: @"C:\Tools\Paperless\paperless.exe"),
                    One("caddy.exe", false, path: @"C:\Tools\caddy.exe"),
                },
                services = new[] { One("Paperless-svc", true, false, "Paperless document service"), One("Spooler", false, title: "Print Spooler") },
                containers = Array.Empty<object>(),
                logs = new[] { @"C:\Tools\Paperless\logs\paperless.log", @"C:\Tools\Paperless\logs\mail.log" },
            }
            : new
            {
                kinds = new[] { "systemd", "docker" },
                programs = Array.Empty<object>(),
                services = new[] { One("cron.service", false) },
                containers = new[] { One("sonarr", true, title: "linuxserver/sonarr"), One("radarr", false, title: "linuxserver/radarr") },
                logs = new[] { "/srv/sonarr/logs/sonarr.debug.txt" },
            };
    }

    static object Composed() =>
        new
        {
            machine = "server",
            path = "/srv/media/compose.yaml",
            rows = new object[]
            {
                new
                {
                    entry = "caddy",
                    container = "caddy",
                    ports = new[] { 443 },
                    logs = Array.Empty<string>(),
                },
                new
                {
                    entry = "sonarr",
                    container = "sonarr",
                    ports = new[] { 8989 },
                    logs = new[] { "/srv/sonarr/logs/sonarr.txt" },
                    service = "s2",
                },
                new
                {
                    entry = "navidrome",
                    container = "navidrome",
                    ports = new[] { 4533 },
                    logs = Array.Empty<string>(),
                    service = "s5",
                    set = true,
                },
            },
            services = new object[] { new { id = "s1", name = "Jellyfin" }, new { id = "s2", name = "Sonarr" }, new { id = "s5", name = "Navidrome" } },
        };

    static string LogText() =>
        string.Join(
            '\n',
            Enumerable
                .Range(0, 60)
                .Select(i =>
                    $"2026-12-24 02:{i:00}:07.4|"
                    + i switch
                    {
                        41 => "Warn|HttpClient|Request to http://192.168.1.10:9696/api/v1/search timed out after 100 s, trying again",
                        43 =>
                            "Error|DownloadService|Couldn't reach the download client\n   at DownloadService.Connect(String host)\n   at DownloadService.Check()",
                        45 =>
                            "Info|ReleaseService|Release \"The.Long.Way.Home.S01E04.1080p.WEB.H264\" was looked at and left alone, since the one that is there already has the same quality and a better score, and nothing in the profile asks for another",
                        _ when i % 3 == 0 => $"Debug|Api|GET /api/v3/queue from 192.168.1.{i + 20}:51{i:000} took {i} ms",
                        _ => "Info|RssSyncService|Starting RSS sync",
                    }
                )
        );

    object? Get(string request, int hours) =>
        request switch
        {
            "GET /v1/compose" => new
            {
                machines = new object[] { new { name = "desktop", local = true }, new { name = "server", local = false } },
                files = new[] { new { machine = "server", path = "/srv/media/compose.yaml" }, new { machine = "server", path = "/srv/tools/compose.yaml" } },
            },
            _ when request.StartsWith("GET /v1/controls/", StringComparison.Ordinal) => request.Split('/') switch
            {
                [_, _, _, var id] => Controlled(id),
                [_, _, _, var id, "options"] => Candidates(id),
                _ => new { text = LogText() },
            },
            "GET /v1/fixes" => Fixes(),
            "GET /v1/status" => Status(),
            "GET /v1/services" => Services(),
            "GET /v1/manage" => new
            {
                types = new object[]
                {
                    new { id = "generic", label = "Website" },
                    new
                    {
                        id = "jellyfin",
                        label = "Jellyfin",
                        keyHint = "API key",
                        port = 8096,
                        fetch = true,
                    },
                    new
                    {
                        id = "sonarr",
                        label = "Sonarr",
                        keyHint = "API key",
                        port = 8989,
                        fetch = true,
                    },
                },
            },
            "GET /v1/checks" => Checks(),
            "GET /v1/history" => History(hours),
            "GET /v1/rewind" => Rewind(hours),
            "GET /v1/reliability" => Reliability(),
            "GET /v1/setup" => new
            {
                machines = new object[]
                {
                    new { name = "desktop", mode = "local" },
                    new
                    {
                        name = "server",
                        mode = "ssh",
                        address = "192.168.1.10:22",
                        user = "argus",
                    },
                },
                listen = new[] { Network ? "0.0.0.0:7780" : "127.0.0.1:7780" },
                network = Network,
                writable = true,
                config = @"C:\Users\you\AppData\Local\Argus Agent\config.yaml",
                data = "",
                autostart = true,
                networks = new object[]
                {
                    new
                    {
                        label = "Ethernet",
                        address = "192.168.1.20",
                        on = Network,
                    },
                    new
                    {
                        label = "WireGuard",
                        address = "10.0.0.2",
                        on = false,
                    },
                },
            },
            "GET /v1/access" => Access(""),
            "GET /v1/pairing" => new
            {
                addresses = Network ? new object[] { new { label = "LAN", address = "192.168.1.20" }, new { label = "WireGuard", address = "10.0.0.2" } } : [],
            },
            "GET /v1/docker" => new { hosts = new object[] { new { name = "desktop", on = false }, new { name = "server", on = true } } },
            "GET /v1/alerts" => Alerts(false),
            "GET /v1/drive-reader" => new { useful = true, on = true },
            "GET /v1/changelog" => NoGitHub
                ? null
                : new
                {
                    current = "1.3.0",
                    releases = new object[]
                    {
                        new
                        {
                            version = "1.3.6",
                            published = "2026-12-24T10:39:03Z",
                            newer = true,
                            notes = "**Logs you can read**\n\n- **Every entry has its own shade**, so a long line that wraps is still easy to tell from the next.\n- Press `.*`, then type something like `5\\d\\d|timeout`.\n\nUpdate the agent first, then the app.\n",
                        },
                        new
                        {
                            version = "1.3.0",
                            published = "2026-12-24T04:35:07Z",
                            newer = false,
                            notes = "**A service, with everything about it in one place**\n\n- **Click or tap a service** to see how it is doing.\n- **Logs** of containers, system services and the files you link.",
                        },
                        new
                        {
                            version = "1.1.0",
                            published = "2026-12-22T22:01:13Z",
                            newer = false,
                            notes = "## What's Changed\r\n* Make one program for Windows by @someone in https://github.com/example/example/pull/4\r\n\r\n**Full Changelog**: https://github.com/example/example/compare/v1.0.0...v1.1.0",
                        },
                    },
                },
            "GET /v1/update/daily" => new { on = daily },
            "GET /v1/update" => new
            {
                current = "1.1.0",
                latest = "1.2.0",
                newer = true,
                page = "https://example.com",
            },
            _ => null,
        };

    object Status()
    {
        var now = DateTimeOffset.Now.AddSeconds(-2);
        object Disk(string mount, string fs, double total, double percent) =>
            new
            {
                mount,
                fs,
                total = (long)(total * 1e9),
                used = (long)(total * 1e7 * percent),
                free = (long)(total * 1e7 * (100 - percent)),
                usedPercent = percent,
            };
        object Container(string name, string ports, double cpu, long memory, bool up = true) =>
            new
            {
                kind = "docker",
                name,
                state = up ? "running" : "exited",
                detail = up ? "Up 12 days" : "Exited (1) 5 minutes ago",
                up,
                trouble = !up,
                watched = false,
                image = name,
                project = "media",
                ports = new[] { ports },
                cpuPercent = cpu,
                memory = memory << 20,
            };
        var hosts = new List<object>
        {
            new
            {
                name = "desktop",
                source = "local",
                ok = true,
                level = "ok",
                collectedAt = now,
                durationMs = 40,
                host = new
                {
                    hostname = "DESKTOP",
                    os = "windows",
                    platform = "Windows 11 Pro",
                    kernel = "26100",
                    uptimeSec = 51000,
                },
                cpu = new { cores = 12, percent = 23.0 },
                memory = new
                {
                    total = 32L << 30,
                    used = 17L << 30,
                    usedPercent = 53.0,
                    swapTotal = 0,
                    swapUsed = 0,
                },
                disks = new[] { Disk("C:", "NTFS", 512, 61), Disk("D:", "NTFS", 2000, 38) },
                drives = new object[]
                {
                    new
                    {
                        device = "nvme0",
                        model = "Samsung SSD 990 PRO",
                        type = "NVMe",
                        size = 2000L << 30,
                        passed = true,
                        tempC = 41,
                        powerOnHours = 6100,
                        wearPercent = 3,
                        level = "ok",
                    },
                },
            },
        };
        if (!Empty)
            hosts.Add(
                new
                {
                    name = "server",
                    source = "ssh",
                    ok = !Long,
                    error = Long
                        ? "ssh: handshake failed: dial tcp 10.0.0.4:22: connectex: A connection attempt failed because the connected party did not properly respond after a period of time"
                        : null,
                    level = Trouble ? "crit"
                    : Filling ? "warn"
                    : "ok",
                    collectedAt = now,
                    durationMs = 210,
                    routes = new[]
                    {
                        new
                        {
                            source = "ssh",
                            ok = true,
                            durationMs = 210,
                        },
                    },
                    host = new
                    {
                        hostname = "server",
                        os = "linux",
                        platform = "Debian GNU/Linux 13 (trixie)",
                        kernel = "6.12",
                        uptimeSec = 3500000,
                        load = new[] { 0.31, 0.42, 0.38 },
                    },
                    cpu = new { cores = 8, percent = 7.0 },
                    memory = new
                    {
                        total = 16L << 30,
                        used = 6L << 30,
                        usedPercent = 38.0,
                        swapTotal = 1L << 30,
                        swapUsed = 90L << 20,
                    },
                    disks = new[]
                    {
                        Disk("/", "ext4", 250, 34),
                        Disk(
                            "/media",
                            "ext4",
                            4000,
                            Trouble ? 94
                                : Filling ? 83
                                : 71
                        ),
                    },
                    drives = new object[]
                    {
                        new
                        {
                            device = "sda",
                            model = "WDC WD40EFPX",
                            type = "HDD",
                            size = 4000L << 30,
                            passed = true,
                            tempC = 36,
                            powerOnHours = 14300,
                            level = "ok",
                        },
                        new
                        {
                            device = "nvme0n1",
                            model = "Crucial P3",
                            type = "NVMe",
                            size = 250L << 30,
                            passed = true,
                            tempC = 39,
                            powerOnHours = 14300,
                            wearPercent = 8,
                            level = "ok",
                        },
                    },
                    units = new[]
                    {
                        Container("jellyfin", "8096", 1.4, 412),
                        Container("sonarr", "8989", 0.2, 188),
                        Container("radarr", "7878", 0.1, 176),
                        Container("vaultwarden", "8222", 0, 48),
                        Container("navidrome", "4533", 0, 71, !Trouble),
                        Container("caddy", "443", 0.1, 33),
                    },
                }
            );
        var disk = new
        {
            key = "server:disk:/media",
            host = "server",
            level = "crit",
            text = "/media is 94% full",
        };
        var problems =
            Gone && !dismissed
                ?
                [
                    new
                    {
                        key = "server:disk:/backup",
                        host = "server",
                        level = "crit",
                        text = "server /backup is gone",
                        dismiss = true,
                    },
                ]
            : Trouble
                ? mended ? [disk]
                    : new object[]
                    {
                        disk,
                        new
                        {
                            key = "service:s5",
                            host = "",
                            level = "down",
                            text = "Navidrome is down: " + Refused,
                            fix = Mends ? "start" : null,
                        },
                    }
            :
            [
                .. Looked()
                    .Where(c => c.Level != "ok")
                    .Select(c => new
                    {
                        key = "check:" + c.Id,
                        host = c.Host,
                        level = c.Level,
                        text = $"{c.Name} {c.Note}",
                    }),
            ];
        return new
        {
            agent = new { version = "1.3.0", startedAt = started },
            hosts,
            problems,
            eyes = Eyes(),
            paused,
            update = Update,
            worth = Filling ? new[] { "server disk /media: 83% full" } : [],
        };
    }

    sealed record Eye(string Key, string Kind, string Name, string Host, string Note, string Level = "ok");

    IEnumerable<Eye> Eyes()
    {
        if (!Empty)
            foreach (
                var (id, name) in new[]
                {
                    ("s1", "Jellyfin"),
                    ("s2", "Sonarr"),
                    ("s3", "Radarr"),
                    ("s4", "Vaultwarden"),
                    ("s5", "Navidrome"),
                    ("s6", "Home Assistant"),
                    ("s7", "Paperless"),
                    ("s8", "Website"),
                }
            )
                yield return Trouble && id == "s5" && !mended
                    ? new("service:" + id, "service", name, "Server", "down: connection refused", "crit")
                    : new("service:" + id, "service", name, "Server", "up");
        foreach (var c in Looked())
            yield return new("check:" + c.Id, c.Kind, c.Name, c.Host, c.Note, c.Level);
        yield return new("desktop:machine", "machine", "desktop", "desktop", "reporting");
        yield return new("desktop:disk:C:", "disk", "C:", "desktop", "61% full");
        yield return new("desktop:disk:D:", "disk", "D:", "desktop", "38% full");
        yield return new("desktop:drive:nvme0", "drive", "Samsung SSD 990 PRO", "desktop", "healthy");
        if (Empty)
            yield break;
        yield return new("server:machine", "machine", "server", "server", "reporting");
        yield return new("server:disk:/", "disk", "/", "server", "34% full");
        yield return new(
            "server:disk:/media",
            "disk",
            "/media",
            "server",
            Trouble ? "94% full"
                : Filling ? "83% full"
                : "71% full",
            Trouble ? "crit"
                : Filling ? "warn"
                : "ok"
        );
        yield return new("server:drive:sda", "drive", "WDC WD40EFPX", "server", "healthy");
        yield return new("server:drive:nvme0n1", "drive", "Crucial P3", "server", "healthy");
        foreach (var name in new[] { "caddy", "jellyfin", "navidrome", "radarr", "sonarr", "vaultwarden" })
            yield return Trouble && name == "navidrome"
                ? new("server:unit:" + name, "container", name, "server", "not running (exited)", "unknown")
                : new("server:unit:" + name, "container", name, "server", "running");
    }

    // A night with an update that went wrong. Paperless was added after it.
    object Rewind(int hours)
    {
        var to = DateTimeOffset.Now;
        var from = to.AddHours(-hours);
        long At(double share) => from.ToUnixTimeSeconds() + (long)(share * hours * 3600);
        object Was(double share, string level, string note) =>
            new
            {
                at = At(share),
                level,
                note,
            };
        object Event(double share, string kind, string key, string name, string host, string text, string level = "unknown") =>
            new
            {
                at = At(share),
                key,
                kind,
                level,
                name,
                host,
                text,
            };
        var eyes = Eyes()
            .Select(e => new
            {
                e.Key,
                e.Kind,
                e.Name,
                e.Host,
                was = e.Key switch
                {
                    "service:s5" => new[]
                    {
                        Was(0, "ok", "up"),
                        Was(0.52, "crit", "down: connection refused"),
                        Was(0.6, "ok", "up"),
                        Was(0.99, e.Level, e.Note),
                    },
                    "service:s2" => [Was(0, "ok", "up"), Was(0.52, "crit", "down: no route to host"), Was(0.55, e.Level, e.Note)],
                    "service:s7" => [Was(0.75, e.Level, e.Note)],
                    "server:unit:navidrome" => [Was(0, "ok", "running"), Was(0.52, "warn", "is restarting"), Was(0.6, e.Level, e.Note)],
                    "server:disk:/media" => [Was(0, "ok", "64% full"), Was(0.3, "ok", "68% full"), Was(0.97, e.Level, e.Note)],
                    "server:unit:vaultwarden" => [Was(0, "ok", "running"), Was(0.3, "warn", "is unhealthy"), Was(0.36, e.Level, e.Note)],
                    _ => [Was(0, e.Level, e.Note)],
                },
            });
        object[] events = Empty
            ? [Event(0.1, "awake", "agent", "Argus Agent", "", "is back")]
            :
            [
                Event(0.1, "awake", "agent", "Argus Agent", "", "is back"),
                Event(0.3, "worse", "server:unit:vaultwarden", "vaultwarden", "server", "is unhealthy", "warn"),
                Event(0.36, "better", "server:unit:vaultwarden", "vaultwarden", "server", "running", "ok"),
                Event(0.5, "update", "server:unit:navidrome", "navidrome", "server", "updated to 0.54.3"),
                Event(0.52, "worse", "server:unit:navidrome", "navidrome", "server", "is restarting", "warn"),
                Event(0.52, "worse", "service:s2", "Sonarr", "Server", "down: no route to host", "crit"),
                Event(0.52, "worse", "service:s5", "Navidrome", "Server", "down: connection refused", "crit"),
                Event(0.55, "better", "service:s2", "Sonarr", "Server", "up", "ok"),
                Event(0.6, "better", "service:s5", "Navidrome", "Server", "up", "ok"),
                Event(0.8, "restart", "desktop:machine", "desktop", "", "restarted"),
                Event(0.93, "update", "server:unit:jellyfin", "jellyfin", "server", "updated to 10.11.1"),
            ];
        var noise = new Random(7);
        var steps = Enumerable
            .Range(0, 144)
            .Select(i => (i + 0.5) / 144)
            .Select(at => new
            {
                level = at < 0.1 ? "unknown"
                : Empty ? "ok"
                : at is > 0.52 and < 0.6 ? "crit"
                : at is > 0.3 and < 0.36 ? "warn"
                : "ok",
                load = at < 0.1 ? null : (double?)(14 + 9 * Math.Sin(at * 19) + noise.NextDouble() * 14 + (noise.NextDouble() < 0.08 ? 45 : 0)),
            });
        return new
        {
            from,
            to,
            eyes,
            events,
            blind = new[] { new { from = At(0), to = At(0.1) } },
            steps,
            history = History(hours),
        };
    }

    string Refused =>
        Long ? "dial tcp 10.0.0.4:9091: connectex: No connection could be made because the target machine actively refused it." : "connection refused";

    object Services()
    {
        if (Empty)
            return new
            {
                hosts = Array.Empty<object>(),
                services = Array.Empty<object>(),
                machines = new[]
                {
                    new
                    {
                        name = "desktop",
                        local = true,
                        addresses = new[]
                        {
                            new
                            {
                                label = "Ethernet",
                                address = "192.168.1.20",
                                priority = 1,
                            },
                        },
                    },
                },
                keysShared = false,
            };
        object Service(string id, string name, string type, int servicePort, int ms, double lost = 0) =>
            new
            {
                id,
                name,
                type,
                host = "h1",
                scheme = "http",
                port = servicePort,
                path = "",
                hasKey = type != "generic",
                status = Trouble && id == "s5" && !mended
                    ? (object)
                        new
                        {
                            online = false,
                            down = true,
                            checkedAt = DateTimeOffset.Now,
                            error = Refused,
                        }
                    : new
                    {
                        online = true,
                        down = false,
                        checkedAt = DateTimeOffset.Now,
                        httpCode = 200,
                        latencyMs = ms,
                        via = "LAN",
                    },
                uptime = new
                {
                    day = 1 - lost / 24,
                    week = 1 - lost / 168,
                    month = 1 - lost / 720,
                    buckets = Enumerable.Range(0, 24).Select(i => i == 9 && lost > 0 ? 1 - lost : 1.0),
                    levels = Enumerable
                        .Range(0, 24)
                        .Select(i =>
                            i < 9 || i > 9 || lost == 0 ? "ok"
                            : lost > 0.1 ? "crit"
                            : "warn"
                        ),
                },
            };
        object Host(string id, string name, params object[] addresses) =>
            new
            {
                id,
                name,
                addresses,
            };
        object At(string address, string label = "", int priority = 1, string? ssid = null) =>
            new
            {
                label,
                address,
                priority,
                ssid,
            };
        var server = Host("h1", "Server", At("192.168.1.10", "LAN", 1, "Home"), At("10.0.0.1", "WireGuard", 2));
        return new
        {
            hosts = Router ? new[] { server, Host("h2", "Router", At("192.168.1.1")) } : [server],
            machines = new object[]
            {
                new
                {
                    name = "desktop",
                    local = true,
                    addresses = new[] { At("192.168.1.20", "Ethernet") },
                },
                new
                {
                    name = "server",
                    addresses = new[] { At("192.168.1.10") },
                    host = "h1",
                },
            },
            services = new[]
            {
                Service("s1", Long ? "Jellyfin for the living room and the kitchen" : "Jellyfin", "jellyfin", 8096, 18),
                Service("s2", "Sonarr", "sonarr", 8989, 9),
                Service("s3", "Radarr", "generic", 7878, 11, 0.06),
                Service("s4", "Vaultwarden", "generic", 8222, 6),
                Service("s5", "Navidrome", "generic", 4533, 7, 0.4),
                Service("s6", "Home Assistant", "generic", 8123, 24),
                Service("s7", "Paperless", "generic", 8000, 31),
                Service("s8", "Website", "generic", 443, 88),
            },
            keysShared = true,
        };
    }

    static object History(int hours)
    {
        var to = DateTimeOffset.Now;
        var from = to.AddHours(-hours);
        object Host(string name, double cpu, double memory, int seed)
        {
            var r = new Random(seed);
            return new
            {
                name,
                points = Enumerable
                    .Range(0, 144)
                    .Select(i => new
                    {
                        at = from.ToUnixTimeSeconds() + i * 25L * hours,
                        cpu = cpu + 6 * Math.Sin(i / 14.0 + seed) + r.NextDouble() * 6 + (r.NextDouble() < 0.05 ? 35 : 0),
                        memory = memory + 5 * Math.Sin(i / 30.0 + seed),
                    }),
            };
        }
        return new
        {
            from,
            to,
            stepSec = 25 * hours,
            hosts = new[] { Host("desktop", 18, 52, 1), Host("server", 8, 38, 2) },
        };
    }

    static object Reliability()
    {
        object Window(string name, int polls, int failures, int outages) =>
            new
            {
                name,
                polls,
                failures,
                successPercent = 100.0 * (polls - failures) / polls,
                level = failures * 200 > polls ? "warn" : "ok",
                failuresByKind = failures > 0 ? new Dictionary<string, int> { ["timeout"] = failures } : null,
                onlyThisRoute = 0,
                outages,
                downtimeSec = failures * 30,
                recoveredDrops = 1,
                medianMs = 210,
                p95Ms = 340,
            };
        object Route(string name, string source, int failures) =>
            new
            {
                name,
                source,
                since = DateTimeOffset.Now.AddDays(-30),
                windows = new[]
                {
                    Window("24h", 2880, failures, failures > 0 ? 1 : 0),
                    Window("7d", 20160, failures * 2, failures > 0 ? 2 : 0),
                    Window("30d", 86400, failures * 4, failures > 0 ? 3 : 0),
                },
                outages = failures > 0
                    ? new[]
                    {
                        new
                        {
                            start = DateTimeOffset.Now.AddHours(-9),
                            end = DateTimeOffset.Now.AddHours(-8.8),
                            ongoing = false,
                            durationSec = 660,
                            kind = "timeout",
                            error = "i/o timeout",
                        },
                    }
                    : [],
            };
        return new { generatedAt = DateTimeOffset.Now, hosts = new[] { Route("desktop", "local", 0), Route("server", "ssh", 22) } };
    }

    // One white pixel: what it says does not matter here.
    const string Code = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII=";

    public void Dispose() => listener.Close();
}
