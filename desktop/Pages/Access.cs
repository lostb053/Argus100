using Argus.Desktop.Controls;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Input.Platform;
using Avalonia.Layout;
using Avalonia.Media;

namespace Argus.Desktop.Pages;

/// <summary>Who may read the agent, from where, and over which connections.</summary>
public sealed class Access : Page
{
    readonly StackPanel logins = Ui.Column(12),
        networks = Ui.Column(6),
        plain = Ui.Column(6);
    readonly TextBlock count = Ui.Label("", "muted small"),
        certificate = Ui.Label("", "muted small", wrap: true);
    readonly TextBlock fingerprint = Ui.Mono("");
    readonly Button chooseNetworks;
    AccessList? shown;
    List<Network> known = [];

    public Access(Session session)
        : base(session)
    {
        fingerprint.TextWrapping = TextWrapping.Wrap;
        chooseNetworks = Ui.Button("Choose networks", ChooseNetworks);
        Show(
            Ui.Column(
                14,
                Header(
                    "Access",
                    Ui.Button("Sign in a browser", () => Try(Browser), icon: Icons.Services),
                    Ui.Button("Token for another agent", Agent, icon: Icons.Key)
                ),
                Ui.Card(Ui.Column(16, Ui.Spread(Ui.Label("Who has access", "heading"), count), logins)),
                Ui.Fill(
                    new Tiles { MinTile = 400, Gap = 14 },
                    Ui.Card(
                        Ui.Column(12, Ui.Setting("Networks", "Where other devices can reach the agent. This computer always can.", chooseNetworks), networks)
                    ),
                    Ui.Card(
                        Ui.Column(
                            12,
                            Ui.Setting(
                                "Allowed without encryption",
                                "Everyone else needs HTTPS. The Argus app always uses it.",
                                Ui.Button("Change addresses", Plain)
                            ),
                            plain
                        )
                    ),
                    Ui.Card(
                        Ui.Column(
                            12,
                            Ui.Setting("Certificate", null, Ui.Button("Use your own", OwnCertificate)),
                            certificate,
                            Ui.Label("Fingerprint of the agent's own", "section"),
                            fingerprint
                        )
                    )
                )
            )
        );
    }

    public override void Opened() => Try(Load);

    public override void Refresh() => Quietly();

    async void Quietly()
    {
        try
        {
            Take(await Session.Client.Get("/v1/access", Json.Default.AccessList));
        }
        catch (Exception e) when (Sheet.Expected(e)) { } // the window says so already
    }

    async Task Load()
    {
        Take(await Session.Client.Get("/v1/access", Json.Default.AccessList));
        var setup = await Session.Client.Get("/v1/setup", Json.Default.Setup);
        known = setup.Networks ?? [];
        chooseNetworks.IsEnabled = setup.Writable && known.Count > 0;
        networks.Children.Clear();
        foreach (var n in known)
            networks.Children.Add(
                Ui.Row(
                    10,
                    Ui.Dot(n.On ? Palette.Green : Palette.InkSubtle),
                    Ui.Mono(n.Address, 13, Palette.InkMuted),
                    Ui.Label(n.On ? n.Label : n.Label + ", off", "muted small")
                )
            );
        if (known.Count == 0)
            networks.Children.Add(Ui.Label("This computer is in no network now.", "muted small"));
    }

    void Take(AccessList a)
    {
        var now = DateTimeOffset.Now;
        if (shown is not null && Same(shown, a))
            return; // keeps the focus
        shown = a;
        var (all, on) = (a.Logins.Count + (a.Shared.On ? 1 : 0), a.Logins.Count(l => l.Now) + (a.Shared is { On: true, Now: true } ? 1 : 0));
        count.Text = all == 0 ? "" : $"{on} of {all} connected";
        logins.Children.Clear();
        foreach (var l in a.Logins)
        {
            var about =
                Seen(l.Seen, l.Now, l.From, now)
                + $". Since {Text.Day(l.Paired.ToLocalTime(), now)}"
                + (l.Keyed is { Count: > 0 } keyed ? $", with its own SSH key on {string.Join(", ", keyed)}" : "");
            var facts = Ui.Column(
                2,
                Ui.Row(
                    8,
                    Ui.Dot(
                        l.Twice is { Length: > 0 } ? Palette.Amber
                        : l.Now ? Palette.Green
                        : Palette.InkSubtle
                    ),
                    Ui.Label(l.Name, "", Palette.Ink),
                    Ui.Badge(Kind(l.Kind)),
                    l.Manage ? Ui.Badge("may change things") : null
                ),
                Ui.Label(about, "muted small", wrap: true),
                l.Twice is { Length: > 0 } other
                    ? Ui.Label($"Also used from {other} at the same time. If that isn't you, remove it and pair again.", "small", Palette.Amber, wrap: true)
                    : null
            );
            foreach (var d in (a.Doors ?? []).Where(d => d.Phone == l.Id))
            {
                facts.Children.Add(
                    Ui.Label(
                        $"{d.Machine} doesn't let it in over SSH yet: {d.Error}. The agent keeps trying. To do it by hand, add this line to ~/.ssh/authorized_keys there:",
                        "small",
                        Palette.Amber,
                        wrap: true
                    )
                );
                facts.Children.Add(
                    new SelectableTextBlock
                    {
                        Text = d.Line,
                        FontFamily = Palette.Mono,
                        FontSize = 12,
                        Foreground = Palette.InkMuted,
                        TextWrapping = TextWrapping.Wrap,
                    }
                );
            }
            logins.Children.Add(Ui.Spread(facts, Named("Rename", l.Name, () => Rename(l)), Named("Remove", l.Name, () => Remove(l))));
        }
        if (a.Shared.On)
            logins.Children.Add(
                Ui.Spread(
                    Ui.Column(
                        2,
                        Ui.Row(8, Ui.Dot(Palette.Amber), Ui.Label("Paired before version 1.7", "", Palette.Ink)),
                        Ui.Label(
                            "They all share one token, so they can't be told apart or removed one by one. Pair each phone again, then switch this off. "
                                + Seen(a.Shared.Seen, a.Shared.Now, a.Shared.From, now)
                                + ".",
                            "muted small",
                            wrap: true
                        )
                    ),
                    Named("Switch off", "the shared login", () =>
                        Sheet.Ask(
                            this,
                            "Switch off the shared login?",
                            "Phones paired before version 1.7, and everything else that uses the token from the config on another device, can no longer read this agent. Pair those phones again first.",
                            "Switch off",
                            () => Change(HttpMethod.Put, "/shared", new Switch(false), Json.Default.Switch)
                        )
                    )
                )
            );
        if (all == 0)
            logins.Children.Add(Ui.Label("Nobody but this computer. Pair a phone under Phone.", "muted small"));
        plain.Children.Clear();
        foreach (var p in a.Plain)
            plain.Children.Add(Ui.Mono(p, 13, Palette.InkMuted));
        if (a.Plain.Count == 0)
            plain.Children.Add(Ui.Label("Nobody", "muted small"));
        var c = a.Certificate;
        certificate.Text =
            !string.IsNullOrEmpty(c.Error) ? "Can't read your certificate: " + c.Error
            : string.IsNullOrEmpty(c.Cert) ? "Browsers get the one that the agent made itself, and warn once that they don't know it."
            : $"Browsers get {c.Cert}" + (c.Until is { } until ? $", good until {until.ToLocalTime():d MMM yyyy}." : ".");
        fingerprint.Text = a.Fingerprint;
    }

    static bool Same(AccessList a, AccessList b) =>
        a.Shared == b.Shared
        && a.Certificate == b.Certificate
        && a.Plain.SequenceEqual(b.Plain)
        && a.Logins.Count == b.Logins.Count
        && (a.Doors ?? []).SequenceEqual(b.Doors ?? [])
        && a.Logins.Zip(b.Logins).All(p => (p.First.Keyed ?? []).SequenceEqual(p.Second.Keyed ?? []))
        && a.Logins.Zip(b.Logins)
            .All(p => p.First with { Keyed = null, Seen = Minute(p.First.Seen) } == p.Second with { Keyed = null, Seen = Minute(p.Second.Seen) });

    static DateTimeOffset? Minute(DateTimeOffset? t) => t is { } at ? at.AddTicks(-(at.Ticks % TimeSpan.TicksPerMinute)) : null;

    static string Kind(string kind) =>
        kind switch
        {
            "phone" => "Phone",
            "browser" => "Browser",
            _ => "Agent or script",
        };

    static string Seen(DateTimeOffset? at, bool now, string? from, DateTimeOffset clock) =>
        at is not { } t ? "Not used yet" : (now ? "Connected now" : "Last here " + Text.When(t.ToLocalTime(), clock)) + ", from " + from;

    static Button Named(string text, string what, Action action)
    {
        var b = Ui.Button(text, action, text == "Remove" ? "danger" : "");
        AutomationProperties.SetName(b, $"{text} {what}");
        return b;
    }

    async Task Change<T>(HttpMethod method, string path, T body, System.Text.Json.Serialization.Metadata.JsonTypeInfo<T> type) =>
        Take(await Session.Client.Do(method, "/v1/access" + path, body, type, Json.Default.AccessList));

    void Rename(Login l)
    {
        var name = Ui.Input(l.Name);
        Sheet.Open(this, "Rename " + l.Name, Ui.Field("Name", name), "Save", async () =>
        {
            await Change(HttpMethod.Put, "/" + l.Id, new NewName(name.Text ?? ""), Json.Default.NewName);
            return true;
        });
    }

    void Remove(Login l) =>
        Sheet.Ask(
            this,
            $"Remove {l.Name}?",
            l.Kind == "phone"
                ? "It can no longer read this agent, from now on, and its SSH key is taken off your machines. What it saved before, such as API keys, stays on it."
                : "It can no longer read this agent, from now on.",
            "Remove",
            async () => Take(await Session.Client.Do(HttpMethod.Delete, "/v1/access/" + l.Id, Json.Default.AccessList))
        );

    async Task Browser()
    {
        var made = await Session.Client.Do(HttpMethod.Post, "/v1/access/code", Json.Default.BrowserCode);
        var code = new TextBlock
        {
            Text = made.Code,
            FontFamily = Palette.Mono,
            FontSize = 28,
            FontWeight = FontWeight.SemiBold,
            Foreground = Palette.Ink,
            HorizontalAlignment = HorizontalAlignment.Center,
            Margin = new Thickness(0, 8),
        };
        Sheet.Open(
            this,
            "Sign in a browser",
            Ui.Column(
                12,
                Ui.Label(
                    made.Pages.Count > 0
                        ? "Open one of these there and type the code:"
                        : "The agent only listens on this computer. Choose its networks first. The code is:",
                    "muted",
                    wrap: true
                ),
                Ui.Column(
                    4,
                    [
                        .. made.Pages.Select(p => new SelectableTextBlock
                        {
                            Text = p,
                            FontFamily = Palette.Mono,
                            FontSize = 13,
                            Foreground = Palette.InkMuted,
                        }),
                    ]
                ),
                code,
                Ui.Label(
                    $"It lets one browser in, until {made.Until.ToLocalTime():HH:mm}, and that one may change things as you can here. The browser warns once that it doesn't know the certificate, because the agent made that itself. Choose to go on.",
                    "muted small",
                    wrap: true
                )
            )
        );
    }

    void Agent()
    {
        var name = Ui.Input("", "server");
        Sheet.Open(
            this,
            "Token for another agent",
            Ui.Column(
                12,
                Ui.Label("For an Argus Agent on another computer that shows this one, or a script of yours. It can only read.", "muted", wrap: true),
                Ui.Field("Its name", name)
            ),
            "Make it",
            async () =>
            {
                var made = await Session.Client.Do(
                    HttpMethod.Post,
                    "/v1/access/agent",
                    new NewName(name.Text ?? ""),
                    Json.Default.NewName,
                    Json.Default.AgentToken
                );
                var token = Ui.Input(made.Token);
                token.IsReadOnly = true;
                Sheet.Open(this, "Token for " + name.Text, Ui.Field("Token", token, "Copy it now. It is not shown again."), "Copy", async () =>
                {
                    if (TopLevel.GetTopLevel(this)?.Clipboard is { } clipboard)
                        await clipboard.SetTextAsync(made.Token);
                    return true;
                });
                await Load();
                return true;
            }
        );
    }

    void Plain()
    {
        var list = Ui.Input(string.Join('\n', shown?.Plain ?? []), "192.168.1.20\n192.168.1.20-29");
        (list.AcceptsReturn, list.FontFamily, list.Height) = (true, Palette.Mono, 120);
        Sheet.Open(
            this,
            "Allowed without encryption",
            Ui.Column(
                12,
                Ui.Field(
                    "One address or range per line",
                    list,
                    "For something that can't do HTTPS. Give it a fixed address in your router first, or somebody else may get the same one."
                ),
                Ui.Label(
                    "The list decides who may connect. It hides nothing: others in the same Wi-Fi can read what is sent, and the login with it.",
                    "small",
                    Palette.Amber,
                    wrap: true
                )
            ),
            "Save",
            async () =>
            {
                await Change(
                    HttpMethod.Put,
                    "/plain",
                    new PairWith([.. (list.Text ?? "").Split(['\n', '\r', ','], StringSplitOptions.RemoveEmptyEntries)]),
                    Json.Default.PairWith
                );
                return true;
            }
        );
    }

    void OwnCertificate()
    {
        var (cert, key) = (Ui.Input(shown?.Certificate.Cert), Ui.Input(shown?.Certificate.Key));
        Control File(string label, TextBox into) =>
            Ui.Column(
                5,
                Ui.Field(label, into),
                Named("Choose a file", "for " + label, () =>
                    Try(async () =>
                    {
                        if (await Files.Pick(this, label, false, "*.pem", "*.crt", "*.key") is [var path, ..])
                            into.Text = path;
                    })
                )
            );
        Sheet.Open(
            this,
            "Your own certificate",
            Ui.Column(
                12,
                Ui.Label(
                    "Such as from mkcert. A browser that trusts it no longer warns. Leave both empty for the agent's own. Phones always use the agent's own.",
                    "muted",
                    wrap: true
                ),
                File("Certificate", cert),
                File("Its key", key)
            ),
            "Save",
            async () =>
            {
                await Change(
                    HttpMethod.Put,
                    "/certificate",
                    new CertificateFiles((cert.Text ?? "").Trim(), (key.Text ?? "").Trim()),
                    Json.Default.CertificateFiles
                );
                return true;
            }
        );
    }

    void ChooseNetworks()
    {
        var boxes = known
            .Select(n => new CheckBox
            {
                IsChecked = n.On,
                Tag = n.Address,
                Content = Ui.Row(10, Ui.Mono(n.Address, 13, Palette.InkMuted), Ui.Label(n.Label, "muted small")),
            })
            .ToList();
        foreach (var b in boxes)
            AutomationProperties.SetName(b, "Listen on " + b.Tag);
        Sheet.Open(
            this,
            "Networks",
            Ui.Column(
                12,
                Ui.Label("The agent restarts to change it. Without a network only this computer can reach it.", "muted", wrap: true),
                Ui.Column(2, [.. boxes])
            ),
            "Save",
            async () =>
            {
                var on = boxes.Where(b => b.IsChecked == true).Select(b => (string)b.Tag!).ToList();
                await Restarting(() => Session.Client.Do(HttpMethod.Put, "/v1/setup/network", new NetworkChange(on.Count > 0, on), Json.Default.NetworkChange));
                await Load();
                return true;
            }
        );
    }
}
