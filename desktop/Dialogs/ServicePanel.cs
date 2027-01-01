using Argus.Desktop.Controls;
using Argus.Desktop.Pages;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Layout;

namespace Argus.Desktop.Dialogs;

/// <summary>One service: how it is, what it can do, how it runs and what it wrote.</summary>
sealed class ServicePanel : UserControl
{
    readonly Session session;
    readonly string id;
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary, 9);
    readonly TextBlock state = Ui.Label("", "", wrap: true),
        about = Ui.Label("", "muted small", wrap: true),
        uptime = Ui.Label("", "small", Palette.InkMuted);
    readonly UptimeBar bar = new();
    readonly WrapPanel actions = new() { ItemSpacing = 8, LineSpacing = 8 };
    readonly Button pause;
    readonly StackPanel actionsPart,
        runs = new() { Spacing = 12 };
    readonly TextBlock said = Ui.Label("", "small", wrap: true);
    readonly Pulse pulse = new() { IsVisible = false, HorizontalAlignment = HorizontalAlignment.Stretch };
    Controlled? control;
    bool busy;

    ServicePanel(Session session, string id)
    {
        this.session = session;
        this.id = id;
        said.IsVisible = false;
        AutomationProperties.SetLiveSetting(said, AutomationLiveSetting.Polite);
        actionsPart = Ui.Column(8, Ui.Label("Actions", "section"), actions);
        actionsPart.IsVisible = false;
        pause = PauseDialog.Button(session, () => "service:" + id, () => Service?.Name ?? "it");
        var open = Ui.Button("Open", () => Ui.Browse(this, Url()), "primary", Icons.Out);
        AutomationProperties.SetName(open, "Open in the browser");
        open.IsVisible = Url().Length > 0;
        Content = Ui.Column(
            18,
            Ui.Column(3, Ui.Row(9, dot, state), about),
            Ui.Row(8, open, Ui.Button("Logs", () => LogDialog.Open(this, session, id), icon: Icons.Log), pause),
            Ui.Column(6, bar, uptime),
            actionsPart,
            Ui.Column(10, runs, pulse, said)
        );
        runs.Children.Add(Ui.Label("Looking at how it runs…", "muted small"));
        Dress();
        session.Changed += Dress;
    }

    Service? Service => session.Catalog?.Services.Find(s => s.Id == id);

    string Url() => Service is { } s ? ServiceCard.Address(s, session.Catalog!.Hosts.Find(h => h.Id == s.Host)) : "";

    public static void Open(Control from, Session session, string id)
    {
        if (session.Catalog?.Services.Find(s => s.Id == id) is not { } service)
            return;
        var panel = new ServicePanel(session, id);
        Sheet? sheet = null;
        sheet = Sheet.Open(
            from,
            service.Name,
            panel,
            extra: Ui.Button(
                "Edit",
                () =>
                {
                    sheet!.Close();
                    ServiceDialog.Open(from, session, session.Catalog?.Services.Find(s => s.Id == id));
                },
                icon: Icons.Edit
            ),
            width: 560
        );
        sheet.Closed = () => session.Changed -= panel.Dress;
        _ = panel.Load();
    }

    // What the last check said.
    void Dress()
    {
        if (Service is not { } s)
            return;
        PauseDialog.Dress(pause, session, "service:" + id);
        dot.Fill = ServiceCard.Colour(s);
        state.Text = s.Status switch
        {
            null => "Not checked yet",
            { Online: true } => "Up",
            { Down: true } st => "Down: " + (st.Error ?? "no answer"),
            { } st => "Didn't answer just now: " + (st.Error ?? "no answer"),
        };
        about.Text = string.Join(
            "  ·  ",
            new[]
            {
                session.TypeOf(s.Type).Label,
                session.Catalog?.Hosts.Find(h => h.Id == s.Host)?.Name,
                s.Status is { Online: true } up ? $"{up.LatencyMs} ms" + (string.IsNullOrEmpty(up.Via) ? "" : " via " + up.Via) : null,
                s.Status is { HttpCode: > 0 } a ? "HTTP " + Text.Plain(a.HttpCode) : null,
                s.Status is { Certificate.Length: > 0 } odd ? "its certificate " + odd.Certificate : null,
            }.Where(x => !string.IsNullOrEmpty(x))
        );
        ToolTip.SetTip(about, Url());
        bar.Show(s.Uptime?.Levels ?? []);
        bar.IsVisible = s.Uptime is { Levels.Count: > 0 };
        uptime.Text = $"{Text.Share(s.Uptime?.Day)} last day  ·  {Text.Share(s.Uptime?.Week)} last week  ·  {Text.Share(s.Uptime?.Month)} last month";
    }

    async Task Load()
    {
        try
        {
            Show(await session.Client.Get("/v1/controls/" + id, Json.Default.Controlled));
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            Say(Sheet.Explain(e), false);
        }
    }

    void Show(Controlled c)
    {
        control = c;
        actions.Children.Clear();
        foreach (var a in c.Actions)
        {
            var b = Ui.Button(
                a.Label,
                () =>
                    _ = Do("", () =>
                        session.Client.Do(HttpMethod.Post, $"/v1/services/{id}/do", new DoAction(a.Id), Json.Default.DoAction, Json.Default.Fixed)
                    ),
                "small"
            );
            b.IsEnabled = !c.NeedsKey;
            actions.Children.Add(b);
        }
        actionsPart.IsVisible = c.Actions.Count > 0;
        if (c.NeedsKey && c.Actions.Count > 0)
            actions.Children.Add(Ui.Label("These need its key. Edit adds it.", "muted small"));

        runs.Children.Clear();
        var (icon, what) = c.Kind switch
        {
            "docker" => (Icons.Container, "Container"),
            "program" => (Icons.Program, "Program"),
            "windows" => (Icons.Settings, "Windows service"),
            "systemd" => (Icons.Settings, "System service"),
            _ => (Icons.Find, "Not known yet"),
        };
        var sign = Ui.Icon(icon, 18);
        sign.VerticalAlignment = VerticalAlignment.Center;
        var line = Ui.Row(
            12,
            new Border
            {
                Child = sign,
                Padding = new Thickness(10),
                CornerRadius = new CornerRadius(10),
                Background = Palette.Surface3,
            },
            Ui.Column(
                2,
                Ui.Label("How it runs", "section"),
                Ui.Label(string.IsNullOrEmpty(c.Name) ? what : c.Name, "", Palette.Ink),
                Ui.Label(
                    string.Join(
                        "  ·  ",
                        new[] { string.IsNullOrEmpty(c.Kind) ? null : what, c.Host, Text.Capital(c.State ?? "") }.Where(x => !string.IsNullOrEmpty(x))
                    ),
                    "muted small"
                )
            )
        );
        ToolTip.SetTip(line, string.IsNullOrEmpty(c.Does) ? null : c.Does);
        runs.Children.Add(Ui.Spread(line, Ui.Button("Change", () => RunsDialog.Open(this, session, Service!, c, Show), "small")));
        if (!string.IsNullOrEmpty(c.Note))
            runs.Children.Add(Ui.Label(c.Note + ".", "small", Palette.Amber, wrap: true));
        if (c.Allow is { } allow)
            runs.Children.Add(FixesDialog.Ask(allow, Permit));
        if (c.TakeOver)
            runs.Children.Add(
                FixesDialog.Ask(
                    "Let it run as you",
                    $"Windows asks for an administrator. Argus then ends {c.Name} and starts it again with your rights, in the same folder and with the same options.",
                    "Take over",
                    Permit
                )
            );
        if (!c.On)
        {
            runs.Children.Add(
                Ui.Setting(
                    "Let Argus start and stop things",
                    "Here, and on phones that were paired with the code.",
                    Ui.Toggle("Let Argus start and stop things", false, async on =>
                    {
                        await session.Client.Do(HttpMethod.Put, "/v1/fixes", new Switch(on), Json.Default.Switch, Json.Default.FixList);
                        await Load();
                    })
                )
            );
            return;
        }
        var buttons = Ui.Row(8, [.. c.Do.Select(Button)]);
        if (buttons.Children.Count > 0)
            runs.Children.Add(buttons);
        if (c.CanWrite || c.Fixes is { Count: > 0 })
            runs.Children.Add(OwnFixes(c));
        if (c.CanAuto || c.Auto || c.Fixes is { Count: > 0 })
            runs.Children.Add(ByItself(c));
        Rest();
    }

    // The fixes that were written for this service only.
    StackPanel OwnFixes(Controlled c)
    {
        void Write(OwnFix? old) => CustomFixDialog.Edit(this, session, Service!, c.Host, old, Show);
        var add = Ui.Button("Add a fix", () => Write(null), "small", Icons.Add);
        add.IsVisible = c.CanWrite;
        var all = Ui.Column(12, Ui.Setting("Custom fixes", "Scripts that get this service going again.", add));
        foreach (var fix in c.Fixes ?? [])
        {
            var run = Ui.Button("Run", () => AskToRun(fix), "small", Icons.Play);
            run.IsEnabled = fix.Can;
            var change = Ui.Button("Change", () => Write(c.Choice.Fixes?.Find(f => f.Id == fix.Id)), "small");
            AutomationProperties.SetName(run, "Run " + fix.Name);
            AutomationProperties.SetName(change, "Change " + fix.Name);
            all.Children.Add(Ui.Column(6, Ui.Setting(fix.Name, Text.Capital(CustomFixDialog.How(fix.Ran)), run, change), CustomFixDialog.Output(fix.Ran)));
        }
        return all;
    }

    void AskToRun(OwnFixName fix)
    {
        var c = control!;
        Sheet.Ask(this, $"Run {fix.Name}?", $"Its script runs on {c.Host}.", "Run", () =>
        {
            _ = Do("fix", () => session.Client.Do(HttpMethod.Post, "/v1/fix", new FixThis(c.Key, "fix:" + fix.Id), Json.Default.FixThis, Json.Default.Fixed));
            return Task.CompletedTask;
        });
    }

    // One thing at most is done by itself.
    StackPanel ByItself(Controlled c)
    {
        List<(string Name, string Word)> ways = [("Nothing", "auto-off")];
        if (c.CanAuto || c.Auto)
            ways.Add(("Restart it", "auto-on"));
        ways.AddRange((c.Fixes ?? []).Select(f => ("Run: " + f.Name, "auto-fix:" + f.Id)));
        var byFix = !string.IsNullOrEmpty(c.AutoFix);
        var now =
            byFix ? "auto-fix:" + c.AutoFix
            : c.Auto ? "auto-on"
            : "auto-off";
        var about = now switch
        {
            _ when byFix => c.GaveUp
                ? "That fix didn't help, so Argus leaves it alone until it runs again."
                : "Once, as soon as it counts as down. Not if you stop it here.",
            "auto-on" => c.GaveUp
                ? "Three tries didn't help, so Argus leaves it alone until it runs again."
                : "Ten seconds after it stops, three times at most. Not if you stop it here.",
            _ => "Argus only tells you.",
        };
        var choice = new ComboBox
        {
            ItemsSource = ways.Select(w => w.Name).ToList(),
            SelectedIndex = ways.FindIndex(w => w.Word == now),
            MaxWidth = 240,
        };
        choice.SelectionChanged += (_, _) =>
        {
            if (choice.SelectedIndex >= 0)
                _ = Set(ways[choice.SelectedIndex].Word);
        };
        AutomationProperties.SetName(choice, "When it goes down");
        return Ui.Column(0, Ui.Setting("When it goes down", about, choice));
    }

    async Task Set(string word)
    {
        runs.IsEnabled = said.IsVisible = false;
        try
        {
            await session.Client.Do(HttpMethod.Post, "/v1/fix", new FixThis(control!.Key, word), Json.Default.FixThis, Json.Default.Fixed);
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            Say(Sheet.Explain(e), false);
        }
        await Load();
        Rest();
    }

    // Windows shows its prompt, so this one waits for an answer.
    Task Permit() =>
        Do("allow", () => session.Client.Do(HttpMethod.Post, "/v1/fixes/allow", new AllowThis(control!.Key), Json.Default.AllowThis, Json.Default.Fixed));

    Button Button(string what)
    {
        var (name, icon) = what switch
        {
            "start" => ("Start", Icons.Play),
            "stop" => ("Stop", Icons.Stop),
            _ => ("Restart", Icons.Again),
        };
        return Ui.Button(name, () => Ask(what, name), "small" + (what == "start" ? " primary" : ""), icon);
    }

    // Whatever takes something down that runs is asked about, unless it comes back by itself.
    void Ask(string what, string name)
    {
        var (c, s) = (control!, Service!);
        Task Go()
        {
            _ = Do(what, () => session.Client.Do(HttpMethod.Post, "/v1/fix", new FixThis(c.Key, what), Json.Default.FixThis, Json.Default.Fixed));
            return Task.CompletedTask;
        }
        var program = c.Kind == "program";
        if (what == "start" || what == "restart" && !program)
            _ = Go();
        else
            Sheet.Ask(
                this,
                $"{name} {s.Name}?",
                (program ? $"Argus asks {c.Name} to close, and ends it if it can't be asked or takes longer than 10 seconds. " : "")
                    + (what == "stop" ? "It stays off until somebody starts it." : "Then it starts it again."),
                name,
                Go
            );
    }

    async Task Do(string what, Func<Task<Fixed>> ask)
    {
        if (busy)
            return;
        busy = true;
        Rest();
        said.IsVisible = false;
        (pulse.IsVisible, actions.IsEnabled) = (true, false);
        pulse.Show(what == "stop" ? "warn" : "ok", Beat.Waking);
        var (text, well) = ("", true);
        try
        {
            text = (await ask()).Text;
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            (text, well) = (Sheet.Explain(e), false);
        }
        busy = false;
        actions.IsEnabled = true;
        if (well && what != "stop")
            pulse.Show("ok", Beat.Well);
        else
            pulse.IsVisible = false;
        Say(text, well);
        if (what.Length > 0)
        {
            await session.Refresh();
            await Load();
        }
        Rest();
    }

    // While something is being done, nothing else can be.
    void Rest() => runs.IsEnabled = !busy;

    void Say(string text, bool well)
    {
        (said.Text, said.Foreground, said.IsVisible) = (Text.Sentence(text), well ? Palette.Green : Palette.Red, true);
    }
}
