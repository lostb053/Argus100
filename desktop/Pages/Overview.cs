using Argus.Desktop.Controls;
using Argus.Desktop.Dialogs;
using Avalonia;
using Avalonia.Animation;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Controls.Documents;
using Avalonia.Input;
using Avalonia.Layout;
using Avalonia.Media;

namespace Argus.Desktop.Pages;

/// <summary>How everything is at a glance, and how it was.</summary>
public sealed class Overview : Page
{
    static readonly int[] Hours = [24, 24 * 7, 24 * 30];
    static readonly TimeSpan Every = TimeSpan.FromMinutes(1);

    readonly FeatherView tail = new();
    readonly TextBlock headline = Ui.Label("Looking around…", "hero", wrap: true),
        about = Ui.Label("", "muted", wrap: true);
    readonly Counter[] counters = [new("Services"), new("Machines and disks"), new("Containers")];
    readonly Tiles counts = new() { MinTile = 110, Gap = 8 };
    readonly TimelineView wave = new();
    readonly Grid timeline = new()
    {
        ColumnDefinitions = new ColumnDefinitions("Auto,*,Auto"),
        ColumnSpacing = 8,
        IsVisible = false,
    };
    readonly Button play,
        back;
    readonly HappeningRow[] rows;
    readonly StackPanel happenings;
    readonly HappeningList list;
    readonly StackPanel problems = new() { Spacing = 8 };
    readonly List<(Problem What, int At)> staying = []; // what was just started again says for a moment how it went
    readonly Keyed<Problem, ProblemRow> problemRows;
    readonly Keyed<Machine, MachineCard> machineCards;
    readonly StackPanel pauses = new() { Spacing = 8 };
    readonly StackPanel page;
    readonly Border welcome;

    Rewind? past;
    DateTime readAt;
    int range;
    bool looking; // back
    List<Pause> paused = [];
    (long At, DateTime When) last;

    public Overview(Session session, MainWindow window)
        : base(session)
    {
        problemRows = new(
            problems,
            p => p.Key,
            p => new ProblemRow(p, p => Go(this, window, p), r => _ = Start(r), r => _ = Dismiss(r)),
            (v, p) => v.Show(p, Session.Status!.Problems.Contains(p))
        );
        var machines = new Tiles { MinTile = 380 };
        machineCards = new(machines, m => m.Name, m => new MachineCard(m.Name, () => window.OpenMachine(m.Name)), (v, m) => v.Show(m, past?.History));
        welcome = Welcome(window);

        tail.Open = w =>
        {
            if (w.Kind == "service")
                ServicePanel.Open(this, Session, w.Id);
            else if (w.IsCheck)
                ((Checks)window.Open("Checks")).Edit(w.Id);
            else if (w.Host is { } host)
                window.OpenMachine(host);
        };
        rows = [.. Enumerable.Range(0, 4).Select(_ => new HappeningRow(at => wave.Go(at)))];
        list = new HappeningList(at =>
        {
            tail.BringIntoView();
            wave.Go(at);
        });
        happenings = Ui.Column(1, rows);
        happenings.Margin = new Thickness(-8, 0, 0, 0);
        back = Ui.Button("Back to now", () => wave.Go(null));
        play = Ui.IconButton(Icons.Play, "Play it back", () =>
        {
            if (wave.Playing)
                wave.Stop();
            else
                wave.Play();
        });
        play.Classes.Set("icon", false);
        play.Classes.Add("round");
        back.IsVisible = happenings.IsVisible = false;
        var words = Ui.Column(8, headline, Ui.Spread(about, back), Ui.Fill(counts, counters), happenings);
        words.VerticalAlignment = VerticalAlignment.Center;

        var ranges = Ui.Choice(["Day", "Week", "Month"], range, i =>
        {
            range = i;
            _ = Read();
        });
        ranges.VerticalAlignment = play.VerticalAlignment = VerticalAlignment.Top;
        (play.Margin, ranges.Margin) = (new Thickness(0, 9, 0, 0), new Thickness(4, 9, 0, 0));
        Grid.SetColumn(wave, 1);
        Grid.SetColumn(ranges, 2);
        timeline.Children.AddRange([play, wave, ranges]);
        wave.Moved += Look;
        wave.Played += () =>
        {
            play.Content = Ui.Icon(wave.Playing ? Icons.Pause : Icons.Play, 16);
            Call(play, wave.Playing ? "Pause" : "Play it back");
        };
        wave.Reached += all =>
        {
            foreach (var r in rows)
                r.Mark(all);
            list.Mark(all);
            tail.Tell(all.OrderByDescending(e => e.Kind == "worse").FirstOrDefault());
        };

        var hero = Ui.Card(
            Ui.Column(
                14,
                Ui.Fill(
                    new Tiles
                    {
                        MinTile = 380,
                        Gap = 24,
                        RowGap = 16,
                    },
                    tail,
                    words
                ),
                timeline
            )
        );
        hero.Padding = new Thickness(18, 14, 18, 8);
        page = Ui.Column(14, hero, problems, pauses, welcome, list, machines);
        Show(page);
        KeyDown += (_, e) =>
        {
            if (e.Key != Key.Escape || !looking)
                return;
            e.Handled = true;
            wave.Go(null);
        };
    }

    static void Call(Control c, string name)
    {
        AutomationProperties.SetName(c, name);
        ToolTip.SetTip(c, name);
    }

    static void Go(Overview page, MainWindow window, Problem p)
    {
        if (p.Key.StartsWith("check:", StringComparison.Ordinal))
            ((Checks)window.Open("Checks")).Edit(p.Key["check:".Length..]);
        else if (p.Key.StartsWith("service:", StringComparison.Ordinal))
            ServicePanel.Open(page, page.Session, p.Key["service:".Length..]);
        else if (string.IsNullOrEmpty(p.Host))
            window.Open("Services");
        else
            window.OpenMachine(p.Host);
    }

    // Shown until there is more than this computer.
    static Border Welcome(MainWindow window) =>
        Ui.Card(
            Ui.Column(
                12,
                Ui.Label("Make it yours", "heading"),
                Ui.Label("Argus Agent is watching this computer. Add your servers over SSH, the services you run, and your phone.", "muted", wrap: true),
                Ui.Row(
                    8,
                    Ui.Button("Add a machine", () => ((Machines)window.Open("Machines")).Add(), "primary", Icons.Add),
                    Ui.Button("Add a service", () => ((Services)window.Open("Services")).Edit(null), icon: Icons.Services),
                    Ui.Button("Pair a phone", () => window.Open("Phone"), icon: Icons.Phone)
                )
            )
        );

    public override void Refresh()
    {
        if (looking)
            return; // until it is back to now
        if (DateTime.UtcNow - readAt >= Every)
            _ = Read();
        tail.Level = Session.Level;
        if (Session.Status is not { } s || Session.Catalog is not { } c)
        {
            if (Session.Lost is not null)
                (headline.Text, about.Text) = ("Can't see anything", "The agent on this computer is not answering.");
            welcome.IsVisible = false;
            return;
        }
        // Amber starts at 80%, problems and alerts only at 90%. Then the reason stands below.
        headline.Text =
            s.Problems.Count == 0
                ? Session.Level is "warn" or "crit"
                    ? "Worth a look"
                    : "All is well"
                : Text.Count(s.Problems.Count, "thing needs", "things need") + " your attention";
        var up = c.Services.Count(x => x.Status is { Down: false });
        about.Text = string.Join(
            "  ·  ",
            new[]
            {
                s.Problems.Count == 0 && s.Worth is { Count: > 0 } worth ? string.Join(", ", worth) : null,
                Text.Count(s.Hosts.Count(h => h.Ok), "machine") + " reporting",
                c.Services.Count > 0 ? $"{up} of {Text.Count(c.Services.Count, "service")} up" : null,
                s.Hosts.Count > 0 ? "checked " + Text.Ago(s.Hosts.Max(h => h.CollectedAt), DateTimeOffset.Now) : null,
            }.Where(x => x is not null)
        );
        var eyes = s.Eyes ?? [];
        tail.Show(eyes);
        for (var i = 0; i < counters.Length; i++)
            counters[i].Show([.. eyes.Where(e => e.Side == i)]);
        counters[0].Call(eyes.Exists(e => e.IsCheck) ? "Services and checks" : "Services");
        List<Problem> now = [.. s.Problems];
        foreach (var (what, at) in staying)
            if (!now.Exists(p => p.Key == what.Key))
                now.Insert(Math.Min(at, now.Count), what);
        problems.IsVisible = now.Count > 0;
        problemRows.Show(now);
        tail.Wake(s.Problems.Find(p => p.Fix == "busy")?.Key ?? staying.Find(x => problemRows.Views[x.What.Key].Asked).What?.Key);
        Show(s.Paused ?? []);
        machineCards.Show(s.Hosts);
        welcome.IsVisible = s.Hosts.Count < 2 && c.Services.Count == 0;
    }

    // What is left alone for now, so that nobody forgets it.
    void Show(List<Pause> now)
    {
        pauses.IsVisible = now.Count > 0;
        if (now.SequenceEqual(paused))
            return;
        paused = now;
        pauses.Children.Clear();
        foreach (var p in now)
        {
            var resume = Ui.Button("Resume", () => _ = PauseDialog.Resume(this, Session, p.Key), "small");
            AutomationProperties.SetName(resume, "Resume " + p.Name);
            var line = Ui.Card(Ui.Spread(Ui.Label($"{p.Name} is paused until {Text.Clock(p.Until.ToLocalTime(), 1)}", "muted"), resume));
            line.Padding = new Thickness(14, 6);
            pauses.Children.Add(line);
        }
    }

    // It is meant to be like that.
    async Task Dismiss(ProblemRow row)
    {
        try
        {
            await Session.Client.Do(HttpMethod.Post, "/v1/dismiss", new DismissThis(row.Problem.Key), Json.Default.DismissThis);
            await Session.Refresh();
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            row.Regret(Sheet.Explain(e));
        }
    }

    // Has the agent start it again. The row says how that goes.
    async Task Start(ProblemRow row)
    {
        var what = row.Problem;
        staying.Add((what, problems.Children.IndexOf(row)));
        row.Ask();
        tail.Wake(what.Key);
        try
        {
            var done = await Session.Client.Do(HttpMethod.Post, "/v1/fix", new FixThis(what.Key), Json.Default.FixThis, Json.Default.Fixed);
            await Session.Refresh();
            row.Rejoice(done.Text);
            await Task.Delay(TimeSpan.FromSeconds(4.5));
            await row.Leave();
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            row.Regret(Sheet.Explain(e));
        }
        staying.RemoveAll(x => x.What.Key == what.Key);
        Refresh();
    }

    async Task Read()
    {
        readAt = DateTime.UtcNow;
        var hours = Hours[range];
        try
        {
            var now = await Session.Client.Get($"/v1/rewind?hours={hours}", Json.Default.Rewind);
            if (hours != Hours[range])
                return; // another one was chosen meanwhile
            wave.Show(now);
            if (looking)
                return; // at the one before
            past = now;
            timeline.IsVisible = true;
            list.Show(now);
            Refresh();
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            readAt = default;
        } // the window says that the agent is gone
    }

    // Everything as it was at the time that the wave is at.
    void Look()
    {
        if (wave.At is not { } at || past is null)
        {
            if (looking)
                Turn(false);
            return;
        }
        if (!looking)
            Turn(true);
        Sway(at);
        tail.Watch(wave.TranslatePoint(wave.Knob, tail));

        var (was, known) = (past.At(at), past.Knows(at));
        tail.Show(was, news: false);
        var level = Levels.Worst(was.Select(w => w.Level));
        (tail.Level, tail.Asleep) = (level, !known);
        headline.Text = known ? Story([.. was.Where(w => w.Trouble)], level) : "Argus was asleep";
        var when = DateTimeOffset.FromUnixTimeSeconds(at).ToLocalTime();
        about.Text = Text.When(when, DateTimeOffset.Now) + "  ·  " + Text.Ago(when, DateTimeOffset.Now);
        var around = past.Around(at, rows.Length);
        for (var i = 0; i < rows.Length; i++)
            rows[i].Show(i < around.Count ? around[i] : null, at, past.Length / 86400.0);
        list.Look(at);
        foreach (var (name, card) in machineCards.Views)
            card.Show(past, at, name, [.. was.Where(w => w.Host == name)]);
    }

    static string Story(List<Watched> trouble, string level) =>
        trouble switch
        {
            [] => level == "warn" ? "Worth a look" : "All was well",
            [var one] => $"{one.Name} {Text.Was(one.Note)}",
            _ => trouble.Count + " things needed attention",
        };

    // What is only true now makes room, but the window stays as high as it is.
    void Turn(bool back)
    {
        page.MinHeight = back ? page.Bounds.Height : 0;
        looking = this.back.IsVisible = happenings.IsVisible = back;
        counts.IsVisible = !back;
        if (back)
        {
            problems.IsVisible = pauses.IsVisible = welcome.IsVisible = false;
            tail.Wake(null);
        }
        // On one line, so that nothing moves while time goes by.
        (headline.TextWrapping, headline.TextTrimming) = back ? (TextWrapping.NoWrap, TextTrimming.CharacterEllipsis) : (TextWrapping.Wrap, TextTrimming.None);
        if (back)
            return;
        list.Look(null);
        tail.Asleep = false;
        tail.Watch(null);
        readAt = default;
        Refresh();
    }

    // Time rushes past the feathers.
    void Sway(long at)
    {
        var now = DateTime.UtcNow;
        var seconds = (now - last.When).TotalSeconds;
        if (seconds < 0.2)
            tail.Push((last.At - at) / (double)past!.Length * 260);
        last = (at, now);
    }
}

/// <summary>How many of one kind there are, and whether they are fine.</summary>
sealed class Counter : UserControl
{
    readonly TextBlock number = Ui.Label("", "big"),
        name = Ui.Label("", "muted small");
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary, 6);

    public Counter(string name)
    {
        Margin = new Thickness(0, 12, 0, 0);
        Call(name);
        Content = Ui.Column(0, number, Ui.Row(6, dot, this.name));
    }

    public void Call(string of) => name.Text = of;

    public void Show(List<Watched> watched)
    {
        number.Text = Text.Plain(watched.Count);
        number.Foreground = watched.Count > 0 ? Palette.Ink : Palette.InkTertiary;
        dot.Fill =
            watched.Exists(w => w.Level is "crit" or "down") ? Palette.Red
            : watched.Exists(w => w.Level == "warn") ? Palette.Amber
            : watched.Exists(w => w.Level == "ok") ? Palette.Green
            : Palette.InkTertiary;
    }
}

/// <summary>Something that happened. A click looks back at it.</summary>
public sealed class HappeningRow : Border
{
    protected override Type StyleKeyOverride => typeof(Border);

    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary, 7);
    readonly TextBlock time = Ui.Mono(""),
        text = Ui.Label("");
    readonly Run name = new(),
        what = new();
    Happening? shown;

    public HappeningRow(Action<long> go)
    {
        (Padding, CornerRadius, Background) = (new Thickness(8, 3), new CornerRadius(6), Brushes.Transparent);
        Ui.Clickable(this, "", () =>
        {
            if (shown is { } s)
                go(s.At);
        });
        text.Inlines = [name, what];
        what.Foreground = Palette.InkSubtle;
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,Auto,*"), ColumnSpacing = 10 };
        Grid.SetColumn(time, 1);
        Grid.SetColumn(text, 2);
        g.Children.AddRange([dot, time, text]);
        Child = g;
    }

    /// <param name="at">What came later is dimmed.</param>
    public void Show(Happening? h, long at, double days)
    {
        // An empty one keeps its room.
        (IsHitTestVisible, Focusable) = (h is not null, h is not null);
        Opacity =
            h is null ? 0
            : h.At <= at ? 1
            : 0.45;
        if (h == shown)
            return;
        shown = h;
        if (h is null)
            return;
        dot.Fill = h.Colour;
        time.Text = Text.Clock(DateTimeOffset.FromUnixTimeSeconds(h.At).ToLocalTime(), days);
        (name.Text, what.Text) = (h.Title, "  " + h.Says);
        AutomationProperties.SetName(this, $"{time.Text} {h.Title} {h.Says}");
        ToolTip.SetTip(this, h.Title + ": " + h.Says);
    }

    /// <summary>Lights up when it is one of those.</summary>
    public void Mark(IReadOnlyList<Happening> all) => Background = shown is not null && all.Contains(shown) ? Palette.Surface3 : Brushes.Transparent;
}

/// <summary>What happened in the time of the wave, the latest first. A click looks back at it.</summary>
public sealed class HappeningList : Card
{
    const int Latest = 6;

    readonly Action<long> go;
    readonly TextBlock count = Ui.Mono("");
    readonly StackPanel days = new() { Spacing = 1 };
    readonly ScrollViewer scroll;
    readonly Button more;
    readonly List<(HappeningRow Row, Happening What)> rows = [];
    Rewind? past;
    bool all;

    public HappeningList(Action<long> go)
    {
        this.go = go;
        (Padding, IsVisible) = (new Thickness(18, 14, 18, 10), false);
        scroll = new ScrollViewer
        {
            Content = days,
            MaxHeight = 420,
            Margin = new Thickness(-8, 0, 0, 0),
        };
        more = Ui.Button(
            "",
            () =>
            {
                all = !all;
                Fill();
            },
            "small"
        );
        more.HorizontalAlignment = HorizontalAlignment.Left;
        Child = Ui.Column(8, Ui.Spread(Ui.Label("What happened", "heading"), count), scroll, more);
    }

    public void Show(Rewind now)
    {
        // Every minute there is a new one, and mostly with the same in it.
        var same =
            past is not null && past.Events.SequenceEqual(now.Events) && past.To.ToLocalTime().Date == now.To.ToLocalTime().Date && Days(past) == Days(now);
        past = now;
        if (!same)
            Fill();
    }

    /// <summary>Dims what came after that time.</summary>
    public void Look(long? at)
    {
        foreach (var (row, what) in rows)
            row.Show(what, at ?? long.MaxValue, 1);
        if (at is null)
            Mark([]);
    }

    public void Mark(IReadOnlyList<Happening> which)
    {
        foreach (var (row, _) in rows)
            row.Mark(which);
    }

    static double Days(Rewind r) => Math.Round(r.Length / 86400.0);

    void Fill()
    {
        IsVisible = true;
        rows.Clear();
        days.Children.Clear();
        var events = past!.Events;
        count.Text = events.Count > 0 ? Text.Plain(events.Count) : "";
        if (events.Count == 0)
            days.Children.Add(
                Named(Days(past) is 1 ? "Nothing happened in the last day" : $"Nothing happened in the last {Text.Plain((int)Days(past))} days", 0)
            );
        foreach (var day in events.TakeLast(all ? events.Count : Latest).Reverse().GroupBy(e => Local(e.At).Date))
        {
            days.Children.Add(Named(Text.Day(Local(day.First().At), past.To.ToLocalTime()), days.Children.Count > 0 ? 8 : 0));
            foreach (var what in day)
            {
                var row = new HappeningRow(go);
                row.Show(what, long.MaxValue, 1);
                rows.Add((row, what));
                days.Children.Add(row);
            }
        }
        more.IsVisible = events.Count > Latest;
        var name = all ? "Show fewer" : $"Show all {Text.Plain(events.Count)}";
        more.Content = name;
        AutomationProperties.SetName(more, name);
    }

    static DateTimeOffset Local(long at) => DateTimeOffset.FromUnixTimeSeconds(at).ToLocalTime();

    static TextBlock Named(string text, double above)
    {
        var t = Ui.Label(text, "muted small");
        t.Margin = new Thickness(8, above, 0, 2);
        return t;
    }
}

/// <summary>What is wrong, and a button for what the agent can start again.</summary>
sealed class ProblemRow : Card
{
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.Red);
    readonly Pulse pulse = new();
    readonly TextBlock text = Ui.Label("", "", Palette.Ink),
        host = Ui.Label("", "muted"),
        why = Ui.Label("", "small", Palette.InkMuted, wrap: true),
        going = Ui.Label("Starting…", "muted small");
    readonly Button start,
        dismiss;
    string? said;

    public Problem Problem { get; private set; }

    /// <summary>Whether it is being started because of a click here.</summary>
    public bool Asked { get; private set; }

    public ProblemRow(Problem p, Action<Problem> open, Action<ProblemRow> startIt, Action<ProblemRow> dismissIt)
    {
        Problem = p;
        (Padding, MinHeight) = (new Thickness(14, 6), 46);
        Ui.Clickable(this, p.Text, () => open(Problem));
        start = Ui.Button("", () => startIt(this), "small");
        start.Tapped += (_, e) => e.Handled = true; // not a tap on the row
        dismiss = Ui.Button("Dismiss", () => dismissIt(this), "small");
        dismiss.Tapped += (_, e) => e.Handled = true;
        ToolTip.SetTip(dismiss, "It is meant to be like that");
        why.IsVisible = false;
        var words = Ui.Column(1, Ui.Row(12, text, host), why);
        words.VerticalAlignment = VerticalAlignment.Center;
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,*,Auto"), ColumnSpacing = 12 };
        var end = Ui.Row(12, pulse, going, dismiss, start);
        end.VerticalAlignment = VerticalAlignment.Center;
        Grid.SetColumn(words, 1);
        Grid.SetColumn(end, 2);
        g.Children.AddRange([dot, words, end]);
        Child = g;
    }

    /// <param name="still">Whether it is still a problem, and not only here to say how it went.</param>
    public void Show(Problem p, bool still)
    {
        if (still)
            (Problem, said) = (p, null);
        Dress();
    }

    public void Ask()
    {
        (Asked, why.IsVisible) = (true, false);
        Dress();
    }

    public void Rejoice(string how)
    {
        (Asked, said) = (false, how);
        Dress();
    }

    public void Regret(string reason)
    {
        (Asked, why.IsVisible, why.Text) = (false, true, reason);
        Dress();
    }

    public async Task Leave()
    {
        if (said is null || !Motion.Allowed)
            return;
        Transitions = [new DoubleTransition { Property = OpacityProperty, Duration = TimeSpan.FromMilliseconds(220) }];
        Opacity = 0;
        await Task.Delay(240);
        (Transitions, Opacity) = (null, 1);
    }

    void Dress()
    {
        var (p, well) = (Problem, said is not null);
        var waking = !well && (Asked || p.Fix == "busy");
        Background =
            well ? Palette.GreenTint
            : p.Level is "crit" or "down" ? Palette.RedTint
            : Palette.AmberTint;
        text.Text = said ?? p.Text;
        AutomationProperties.SetName(this, text.Text);
        (host.IsVisible, host.Text) = (!well && !string.IsNullOrEmpty(p.Host) && !p.Text.Contains(p.Host, StringComparison.Ordinal), p.Host);
        pulse.IsVisible = well || waking || p.Fix is "start" or "restart";
        dot.Fill = Palette.ForLevel(well ? "ok" : p.Level);
        pulse.Show(
            p.Level,
            well ? Beat.Well
                : waking ? Beat.Waking
                : Beat.None
        );
        going.IsVisible = waking;
        dismiss.IsVisible = !well && !waking && p.Dismiss;
        start.IsVisible = !well && !waking && p.Fix is "start" or "restart";
        var name = why.IsVisible ? "Try again" : "Restart";
        start.Content = name;
        AutomationProperties.SetName(start, name);
    }
}

/// <summary>One machine: is it fine, and how busy has it been.</summary>
sealed class MachineCard : Card
{
    readonly TextBlock sub = Ui.Label("", "muted small"),
        cpu = Ui.Label("", "big"),
        memory = Ui.Label("", "big"),
        disk = Ui.Label("", "big"),
        diskName = Ui.Label("Disk", "muted small");
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary, 9);
    readonly Chart chart = new() { Height = 84 };
    readonly Grid numbers;

    public MachineCard(string name, Action open)
    {
        Padding = new Thickness(18);
        Ui.Clickable(this, name, open);
        numbers = new Grid { ColumnDefinitions = new ColumnDefinitions("*,*,*") };
        Add(0, cpu, Ui.Row(6, Ui.Dot(Palette.Sky, 6), Ui.Label("CPU", "muted small")));
        Add(1, memory, Ui.Row(6, Ui.Dot(Palette.Green, 6), Ui.Label("RAM", "muted small")));
        Add(2, disk, diskName);
        Child = Ui.Column(16, Ui.Spread(Ui.Column(2, Ui.Row(9, dot, Ui.Label(name, "heading")), sub)), numbers, chart);
    }

    void Add(int column, Control value, Control label)
    {
        var c = Ui.Column(0, value, label);
        Grid.SetColumn(c, column);
        numbers.Children.Add(c);
    }

    public void Show(Machine m, History? history)
    {
        dot.Fill = Palette.ForLevel(m.Ok ? m.Level : "down");
        sub.Text = m.Ok
            ? string.Join(
                "  ·  ",
                new[] { m.Host?.Platform, m.Host is { UptimeSec: > 0 } h ? "up " + Text.Duration(h.UptimeSec) : null }.Where(x => !string.IsNullOrEmpty(x))
            )
            : Text.Sentence(m.Error ?? "Not reporting");
        ToolTip.SetTip(sub, m.Ok ? null : m.Error);
        Number(cpu, m.Cpu?.Percent);
        Number(memory, m.Memory?.UsedPercent);
        var fullest = m.Disks?.MaxBy(d => d.UsedPercent);
        Number(disk, fullest?.UsedPercent);
        diskName.Text = fullest is null || m.Disks!.Count == 1 ? "Disk" : "Fullest disk, " + fullest.Mount;
        numbers.Opacity = m.Ok ? 1 : 0.45;
        if (history is not null)
            chart.Show(history, m.Name);
    }

    /// <summary>As it was at a time.</summary>
    public void Show(Rewind past, long at, string name, List<Watched> was)
    {
        var self = was.Find(w => w.Kind == "machine");
        dot.Fill = Palette.ForLevel(Levels.Worst(was.Select(w => w.Level)));
        sub.Text = Text.Capital(self?.Note ?? "not watched yet");
        var load = past.Load(name, at);
        Number(cpu, load?.Cpu);
        Number(memory, load?.Memory);
        var fullest = was.Where(w => w.Kind == "disk").Select(w => (w.Name, Full: Full(w.Note))).MaxBy(d => d.Full);
        Number(disk, fullest.Full);
        diskName.Text = fullest.Full is null ? "Disk" : "Fullest disk, " + fullest.Name;
        numbers.Opacity = self?.Level is "ok" or "warn" or "crit" ? 1 : 0.45;
        if (past.History is not null)
            chart.Show(past.History, name, at);
    }

    static double? Full(string note) =>
        note.Split('%') is [var percent, _, ..] && double.TryParse(percent, System.Globalization.CultureInfo.InvariantCulture, out var p) ? p : null;

    static void Number(TextBlock t, double? percent)
    {
        t.Text = percent is { } p ? Text.Percent(p) : "–";
        t.Foreground = percent is >= Palette.Warn ? Palette.ForPercent(percent.Value) : Palette.Ink;
    }
}
