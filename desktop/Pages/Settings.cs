using Argus.Desktop.Controls;
using Argus.Desktop.Dialogs;
using Avalonia.Controls;
using Avalonia.Platform.Storage;

namespace Argus.Desktop.Pages;

public sealed class Settings : Page
{
    readonly StackPanel general = Ui.Column(18),
        docker = Ui.Column(16),
        fixes = Ui.Column(18),
        alerts = Ui.Column(18);
    readonly Pulse looking = new() { IsVisible = false };
    readonly TextBlock update = Ui.Label("", "muted small", wrap: true);
    readonly Button check;
    readonly StackPanel daily = Ui.Column(0);
    readonly Border dockerCard;
    string? newVersion;

    public Settings(Session session)
        : base(session)
    {
        looking.Show("ok", Beat.Waking);
        check = Ui.Button("Check for updates", () => Try(Update));
        dockerCard = Ui.Card(Ui.Column(18, Ui.Label("Containers", "heading"), docker));
        Show(
            Ui.Column(
                14,
                Header("Settings"),
                Ui.Fill(
                    new Tiles { MinTile = 400, Gap = 14 },
                    Ui.Card(general),
                    dockerCard,
                    Ui.Card(Ui.Column(18, Ui.Spread(Ui.Label("Fixes", "heading"), looking), fixes)),
                    Ui.Card(alerts),
                    Ui.Card(
                        Ui.Column(
                            18,
                            Ui.Label("Backup", "heading"),
                            Ui.Setting(
                                "Save everything to one file",
                                "Machines, services, keys and history. The keys in it are locked with a password you choose.",
                                Ui.Button("Back up", () => Try(BackUp))
                            ),
                            Ui.Setting(
                                "Restore from a backup",
                                "Replaces what is here now. The old data is kept beside it.",
                                Ui.Button("Restore", () => Try(RestoreFrom))
                            )
                        )
                    ),
                    Ui.Card(
                        Ui.Column(
                            18,
                            Ui.Label("About", "heading"),
                            Spread(
                                Ui.Column(2, Ui.Label("Updates", "", Palette.Ink), update),
                                Ui.Button("Changelog", () => ChangelogDialog.Open(this, Session)),
                                check
                            ),
                            daily,
                            Ui.Setting("Privacy", "What Argus keeps, and what it sends to whom.", Ui.Button("Privacy policy", () => PrivacyDialog.Open(this))),
                            Ui.Setting(
                                "Argus Agent is open source",
                                "Free under the MIT licence.",
                                Ui.Button("Licences", Licences),
                                Ui.Button("GitHub", () => Ui.Browse(this, "https://github.com/lostb053/Argus100"), icon: Icons.Out)
                            )
                        )
                    )
                )
            )
        );
    }

    static Grid Spread(Control a, params Control?[] rest) => Ui.Spread(a, rest);

    public override void Opened() => Try(Load);

    async Task Load()
    {
        var c = Session.Client;
        var (setup, reader, hosts, mended, told) = (
            c.Get("/v1/setup", Json.Default.Setup),
            c.Get("/v1/drive-reader", Json.Default.DriveReader),
            c.Get("/v1/docker", Json.Default.DockerHosts),
            c.Get("/v1/fixes", Json.Default.FixList),
            c.Get("/v1/alerts", Json.Default.Alerts)
        );
        await Task.WhenAll(setup, reader, hosts, mended, told);
        Take(await mended);
        Take(await told);
        var s = await setup;
        general.Children.Clear();
        general.Children.Add(Ui.Label("General", "heading"));
        if (s.Autostart is { } auto)
            general.Children.Add(
                Ui.Setting(
                    "Start when I sign in",
                    "It waits in the notification area, beside the clock.",
                    Ui.Toggle("Start when I sign in", auto, on => c.Do(HttpMethod.Put, "/v1/setup/autostart", new Switch(on), Json.Default.Switch))
                )
            );
        general.Children.Add(
            Ui.Setting(
                "Let phones and other computers connect",
                s.Network ? "Listening on " + string.Join(", ", s.Listen) : "Only this computer can reach the agent now.",
                Ui.Toggle("Let phones and other computers connect", s.Network, async on =>
                {
                    await Restarting(() => c.Do(HttpMethod.Put, "/v1/setup/network", new Switch(on), Json.Default.Switch));
                    await Load();
                })
            )
        );
        if ((await reader).Useful)
            general.Children.Add(
                Ui.Setting(
                    "Read the health of external drives",
                    "Windows allows this only to administrators, so it asks once and sets up a small reader.",
                    Ui.Toggle("Read the health of external drives", (await reader).On, on =>
                        c.Do(HttpMethod.Put, "/v1/drive-reader", new Switch(on), Json.Default.Switch)
                    )
                )
            );
        if (TopLevel.GetTopLevel(this) is MainWindow window)
            general.Children.Add(
                Ui.Setting("Fit the window to each page", "Until you resize it yourself.", Ui.Toggle("Fit the window to each page", window.Fits, on =>
                    {
                        window.Fits = on;
                        return Task.CompletedTask;
                    }))
            );
        general.Children.Add(
            Ui.Setting(
                "Files",
                "In " + Path.GetDirectoryName(s.Config),
                Ui.Button("Config", () => Try(() => Launch(s.Config))),
                Ui.Button("Log", () => Try(() => Launch(Program.LogFile)))
            )
        );

        docker.Children.Clear();
        foreach (var h in (await hosts).Hosts)
        {
            var toggle = Ui.Toggle("List the containers of " + h.Name, h.On, on =>
                c.Do(HttpMethod.Put, "/v1/docker/" + Uri.EscapeDataString(h.Name), new Switch(on), Json.Default.Switch)
            );
            toggle.IsEnabled = !h.Fixed;
            docker.Children.Add(
                Ui.Setting(
                    h.Name,
                    h.Fixed ? "Switched on in the config."
                        : string.IsNullOrEmpty(h.Error) ? "Lists its Docker containers."
                        : Text.Sentence(h.Error),
                    toggle
                )
            );
        }

        // An agent that can't update itself has no such switch.
        daily.Children.Clear();
        try
        {
            var on = (await c.Get("/v1/update/daily", Json.Default.Switch)).On;
            daily.Children.Add(
                Ui.Setting(
                    "Look for updates once a day",
                    "Asks GitHub, and says so when there is one. Nothing is installed by itself.",
                    Ui.Toggle("Look for updates once a day", on, yes => c.Do(HttpMethod.Put, "/v1/update/daily", new Switch(yes), Json.Default.Switch))
                )
            );
        }
        catch (AgentException) { }
        dockerCard.IsVisible = docker.Children.Count > 0;
    }

    void Take(Alerts list)
    {
        alerts.Children.Clear();
        alerts.Children.Add(
            Ui.Column(
                4,
                Ui.Label("Alerts", "heading"),
                Ui.Label(
                    "Optional. The agent can write to you when something breaks and when it is well again, wherever you are. The app on your phone looks by itself and needs none of this.",
                    "muted small",
                    wrap: true
                )
            )
        );
        foreach (var c in list.Channels)
        {
            var name = AlertDialog.Name(c.Kind);
            var button = Ui.Button(c.On ? "Change" : "Set up", () => AlertDialog.Open(this, Session, c, Take));
            Avalonia.Automation.AutomationProperties.SetName(button, $"{button.Content} {name}");
            alerts.Children.Add(Ui.Setting(name, AlertDialog.About(c), c.On ? Ui.Badge("On", Palette.Ink) : null, button));
        }
    }

    void Take(FixList list)
    {
        fixes.Children.Clear();
        fixes.Children.Add(
            Ui.Setting(
                "Let Argus start and stop things",
                "Puts a button beside what is down, here and on phones that were paired with the code. Nothing starts by itself unless you switch that on for a service.",
                Ui.Toggle("Let Argus start and stop things", list.On, async on =>
                {
                    looking.IsVisible = on; // at every machine, which takes a while
                    try
                    {
                        Take(await Session.Client.Do(HttpMethod.Put, "/v1/fixes", new Switch(on), Json.Default.Switch, Json.Default.FixList));
                    }
                    finally
                    {
                        looking.IsVisible = false;
                    }
                    await Session.Refresh();
                })
            )
        );
        if (!list.On)
            return;
        var (ready, denied) = (list.Fixes.Count(f => f.Ready), list.Fixes.Count(f => f.Denied));
        fixes.Children.Add(
            Ui.Setting(
                "What it can start",
                $"{ready} of {Text.Count(list.Fixes.Count, "thing")}" + (denied > 0 && list.Allow.Count > 0 ? $", and {denied} more once you allow it" : ""),
                Ui.Button("Show", () => FixesDialog.Open(this, Session, list, Take))
            )
        );
        if (list.Machines.Count == 0 && list.Custom.Count == 0)
            return;
        fixes.Children.Add(
            Ui.Setting(
                "Custom fixes",
                list.Custom.Count == 0
                    ? "A name, and the script that is run for it. Phones that were paired with the code can run it, too."
                    : string.Join(", ", list.Custom.Select(c => c.Name)),
                list.Custom.Count == 0
                    ? Ui.Button("Add a fix", () => CustomFixDialog.Edit(this, Session, list, null, Take))
                    : Ui.Button("Custom fixes", () => CustomFixDialog.Open(this, Session, list, Take))
            )
        );
    }

    async Task Launch(string? path)
    {
        if (TopLevel.GetTopLevel(this) is not { } top)
            return;
        if (string.IsNullOrEmpty(path) || !File.Exists(path))
            throw new AgentException("There is no such file yet.");
        await top.Launcher.LaunchFileInfoAsync(new FileInfo(path));
    }

    static readonly FilePickerFileType Zip = new("Argus Agent backup") { Patterns = ["*.zip"] };

    async Task BackUp()
    {
        if (TopLevel.GetTopLevel(this)?.StorageProvider is not { } storage)
            return;
        var file = await storage.SaveFilePickerAsync(
            new FilePickerSaveOptions
            {
                SuggestedFileName = $"argus-agent-{DateTime.Now:yyyy-MM-dd}.zip",
                FileTypeChoices = [Zip],
                DefaultExtension = "zip",
            }
        );
        if (file is null)
            return;
        var (one, two) = (Ui.Input("", secret: true), Ui.Input("", secret: true));
        Sheet.Open(
            this,
            "Back up",
            Ui.Column(14, Ui.Field("Password", one, "You need it to restore. Nobody can recover it for you."), Ui.Field("The same again", two)),
            "Save the backup",
            async () =>
            {
                if (one.Text != two.Text)
                    throw new AgentException("The passwords differ.");
                using var made = new MemoryStream();
                await Session.Client.Backup(one.Text ?? "", made);
                made.Position = 0;
                await using (var to = await file.OpenWriteAsync())
                    await made.CopyToAsync(to);
                Sheet.Say(this, "Backed up", $"{file.Name} has everything in it, {Text.Bytes(made.Length)}.");
                return true;
            }
        );
    }

    async Task RestoreFrom()
    {
        if (TopLevel.GetTopLevel(this)?.StorageProvider is not { } storage)
            return;
        if (await storage.OpenFilePickerAsync(new FilePickerOpenOptions { FileTypeFilter = [Zip] }) is not [var file])
            return;
        var password = Ui.Input("", secret: true);
        Sheet.Open(
            this,
            "Restore " + file.Name,
            Ui.Column(14, Ui.Field("Its password", password), Ui.Label("The agent restarts with the data from the backup.", "muted small", wrap: true)),
            "Restore",
            async () =>
            {
                await using var from = await file.OpenReadAsync();
                await Restarting(() => Session.Client.Restore(from, password.Text ?? ""));
                await Load();
                return true;
            }
        );
    }

    async Task Update()
    {
        check.IsEnabled = false;
        try
        {
            if (newVersion is not null)
            {
                update.Text = $"Installing {newVersion}…";
                await Restarting(() => Session.Client.Do(HttpMethod.Post, "/v1/update", Json.Default.Installed));
                update.Text = $"Updated to {newVersion}. Open this window again to see what is new in it.";
                newVersion = null;
                Ui.Say(check, "Check for updates");
                return;
            }
            update.Text = "Asking GitHub…";
            var r = await Session.Client.Get("/v1/update", Json.Default.Release);
            if (!r.Newer)
                update.Text = $"You have the latest version, {r.Current}.";
            else
            {
                update.Text = $"Version {r.Latest} is out.";
                newVersion = r.Latest;
                Ui.Say(check, "Install and restart");
            }
        }
        catch
        {
            update.Text = "";
            throw;
        }
        finally
        {
            check.IsEnabled = true;
        }
    }

    void Licences()
    {
        (string Name, string Licence)[] parts =
        [
            ("Avalonia", "MIT"),
            ("SkiaSharp", "MIT"),
            ("HarfBuzzSharp", "MIT"),
            ("MicroCom", "MIT"),
            (".NET", "MIT"),
            ("Inter", "SIL Open Font License"),
            ("JetBrains Mono", "SIL Open Font License"),
            ("Lucide icons", "ISC"),
        ];
        var list = Ui.Column(8, [.. parts.Select(p => Ui.Row(10, Ui.Label(p.Name, "", Palette.Ink), Ui.Label(p.Licence, "muted small")))]);
        Sheet.Open(
            this,
            "Licences",
            Ui.Column(
                16,
                Ui.Label("This window is built with these. The libraries of the agent itself are listed on its page.", "muted", wrap: true),
                list,
                Ui.Row(
                    8,
                    Ui.Button("Read them", () => Try(() => Launch(Path.Combine(AppContext.BaseDirectory, "licences.txt")))),
                    Ui.Button("The agent's", () => Ui.Browse(this, new Uri(Session.Client.Page, "licences.txt").ToString()), icon: Icons.Out)
                )
            )
        );
    }

    public override void Refresh()
    {
        if (Session.Status is not { } s)
            return;
        if (update.Text == "")
            update.Text = "You have version " + s.Agent.Version + ".";
        if (string.IsNullOrEmpty(s.Update) || newVersion is not null || !check.IsEnabled)
            return;
        update.Text = $"Version {s.Update} is out.";
        newVersion = s.Update;
        Ui.Say(check, "Install and restart");
    }
}
