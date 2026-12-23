using Argus.Desktop.Controls;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Layout;
using Avalonia.Media;

namespace Argus.Desktop.Pages;

/// <summary>How everything is, at a glance.</summary>
public sealed class Overview : Page
{
    readonly Tail tail = new();
    readonly TextBlock headline = Ui.Label("Looking around…", "hero", wrap: true), about = Ui.Label("", "muted", wrap: true);
    readonly Counter[] counters = [new("Services"), new("Machines and disks"), new("Containers")];
    readonly StackPanel problems = new() { Spacing = 8 };
    readonly Keyed<Problem, ProblemRow> problemRows;
    readonly Keyed<Machine, MachineCard> machineCards;
    readonly Keyed<Service, ServiceChip> chips;
    readonly TextBlock servicesTitle = Ui.Label("Services", "heading");
    readonly StackPanel servicesPart;
    readonly Control welcome;

    public Overview(Session session, MainWindow window) : base(session)
    {
        problemRows = new(problems, p => p.Key + p.Host + p.Text, p => new ProblemRow(p, () => Go(window, p)), (_, _) => { });
        var machines = new Tiles { MinTile = 380 };
        machineCards = new(machines, m => m.Name, m => new MachineCard(m.Name, () => window.OpenMachine(m.Name)), (v, m) => v.Show(m, session.History));
        var services = new WrapPanel { ItemSpacing = 8, LineSpacing = 8 };
        chips = new(services, s => s.Id, s => new ServiceChip(() => ((Services)window.Open("Services")).Edit(s.Id)), (v, s) => v.Show(s));
        servicesPart = Ui.Column(12, servicesTitle, services);
        welcome = Welcome(window);

        tail.Open = w =>
        {
            if (w.Kind == "service") ((Services)window.Open("Services")).Edit(w.Key["service:".Length..]);
            else if (w.Host is { } host) window.OpenMachine(host);
        };
        var words = Ui.Column(8, headline, about, Ui.Fill(new Tiles { MinTile = 110, Gap = 8 }, counters));
        words.VerticalAlignment = VerticalAlignment.Center;
        var hero = Ui.Card(Ui.Fill(new Tiles { MinTile = 380, Gap = 24, RowGap = 16 }, tail, words));
        hero.Padding = new Thickness(18, 14);
        Show(Ui.Column(14, hero, problems, welcome, machines, servicesPart));
    }

    static void Go(MainWindow window, Problem p)
    {
        if (string.IsNullOrEmpty(p.Host)) window.Open("Services");
        else window.OpenMachine(p.Host);
    }

    // Shown until there is more than this computer.
    static Border Welcome(MainWindow window) => Ui.Card(Ui.Column(12,
        Ui.Label("Make it yours", "heading"),
        Ui.Label("Argus Agent is watching this computer. Add your servers over SSH, the services you host, and your phone.", "muted", wrap: true),
        Ui.Row(8,
            Ui.Button("Add a machine", () => ((Machines)window.Open("Machines")).Add(), "primary", Icons.Add),
            Ui.Button("Add a service", () => ((Services)window.Open("Services")).Edit(null), icon: Icons.Services),
            Ui.Button("Pair a phone", () => window.Open("Phone"), icon: Icons.Phone))));

    public override void Refresh()
    {
        tail.Level = Session.Level;
        if (Session.Status is not { } s || Session.Catalog is not { } c)
        {
            if (Session.Lost is not null) (headline.Text, about.Text) = ("Can't see anything", "The agent on this computer is not answering.");
            welcome.IsVisible = servicesPart.IsVisible = false;
            return;
        }
        // Amber starts at 80%, problems and alerts only at 90%.
        headline.Text = s.Problems.Count == 0 ? Session.Level is "warn" or "crit" ? "Worth a look" : "All is well" : Text.Count(s.Problems.Count, "thing needs", "things need") + " your attention";
        var up = c.Services.Count(x => x.Status is { Down: false });
        about.Text = string.Join("  ·  ", new[]
        {
            Text.Count(s.Hosts.Count(h => h.Ok), "machine") + " reporting",
            c.Services.Count > 0 ? $"{up} of {Text.Count(c.Services.Count, "service")} up" : null,
            s.Hosts.Count > 0 ? "checked " + Text.Ago(s.Hosts.Max(h => h.CollectedAt), DateTimeOffset.Now) : null,
        }.Where(x => x is not null));
        var eyes = s.Eyes ?? [];
        tail.Show(eyes);
        for (var i = 0; i < counters.Length; i++) counters[i].Show([.. eyes.Where(e => e.Side == i)]);
        problems.IsVisible = s.Problems.Count > 0;
        problemRows.Show(s.Problems);
        machineCards.Show(s.Hosts);
        chips.Show(c.Services);
        servicesTitle.Text = "Services";
        servicesPart.IsVisible = c.Services.Count > 0;
        welcome.IsVisible = s.Hosts.Count < 2 && c.Services.Count == 0;
    }
}

/// <summary>How many of one kind there are, and whether they are fine.</summary>
sealed class Counter : UserControl
{
    readonly TextBlock number = Ui.Label("", "big");
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary, 6);

    public Counter(string name)
    {
        Margin = new Thickness(0, 12, 0, 0);
        Content = Ui.Column(0, number, Ui.Row(6, dot, Ui.Label(name, "muted small")));
    }

    public void Show(List<Watched> watched)
    {
        number.Text = Text.Plain(watched.Count);
        number.Foreground = watched.Count > 0 ? Palette.Ink : Palette.InkTertiary;
        dot.Fill = watched.Exists(w => w.Level is "crit" or "down") ? Palette.Red : watched.Exists(w => w.Level == "warn") ? Palette.Amber : watched.Exists(w => w.Level == "ok") ? Palette.Green : Palette.InkTertiary;
    }
}

sealed class ProblemRow : Card
{
    public ProblemRow(Problem p, Action open)
    {
        var bad = p.Level is "crit" or "down";
        Padding = new Thickness(14, 10);
        Ui.Clickable(this, p.Text, open);
        Background = bad ? Palette.RedTint : Palette.AmberTint;
        Child = Ui.Row(12, Ui.Dot(Palette.ForLevel(p.Level)), Ui.Label(p.Text, "", Palette.Ink), string.IsNullOrEmpty(p.Host) || p.Text.Contains(p.Host, StringComparison.Ordinal) ? null : Ui.Label(p.Host, "muted"));
    }
}

/// <summary>One machine: is it fine, and how busy has it been.</summary>
sealed class MachineCard : Card
{
    readonly TextBlock sub = Ui.Label("", "muted small"), cpu = Ui.Label("", "big"), memory = Ui.Label("", "big"), disk = Ui.Label("", "big"), diskName = Ui.Label("Disk", "muted small");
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
        sub.Text = m.Ok ? string.Join("  ·  ", new[] { m.Host?.Platform, m.Host is { UptimeSec: > 0 } h ? "up " + Text.Duration(h.UptimeSec) : null }.Where(x => !string.IsNullOrEmpty(x)))
            : Text.Sentence(m.Error ?? "Not reporting");
        ToolTip.SetTip(sub, m.Ok ? null : m.Error);
        Number(cpu, m.Cpu?.Percent);
        Number(memory, m.Memory?.UsedPercent);
        var fullest = m.Disks?.MaxBy(d => d.UsedPercent);
        Number(disk, fullest?.UsedPercent);
        diskName.Text = fullest is null ? "Disk" : m.Disks!.Count == 1 ? "Disk" : "Fullest disk, " + fullest.Mount;
        numbers.Opacity = m.Ok ? 1 : 0.45;
        if (history is not null) chart.Show(history, m.Name);
    }

    static void Number(TextBlock t, double? percent)
    {
        t.Text = percent is { } p ? Text.Percent(p) : "–";
        t.Foreground = percent is >= Palette.Warn ? Palette.ForPercent(percent.Value) : Palette.Ink;
    }
}

sealed class ServiceChip : Card
{
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary, 7);
    readonly TextBlock name = Ui.Label(""), time = Ui.Label("", "muted small");

    public ServiceChip(Action open)
    {
        Padding = new Thickness(12, 7);
        CornerRadius = new CornerRadius(8);
        Ui.Clickable(this, "Service", open);
        Child = Ui.Row(8, dot, name, time);
    }

    public void Show(Service s)
    {
        dot.Fill = ServiceCard.Colour(s);
        name.Text = s.Name;
        time.Text = s.Status is { Online: true } st ? st.LatencyMs + " ms" : s.Status is null ? "" : "down";
        ToolTip.SetTip(this, s.Status?.Error);
        Avalonia.Automation.AutomationProperties.SetName(this, s.Name);
    }
}
