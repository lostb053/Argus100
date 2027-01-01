using Argus.Desktop.Controls;
using Argus.Desktop.Dialogs;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;

namespace Argus.Desktop.Pages;

/// <summary>Everything about one machine at a time.</summary>
public sealed class Machines : Page
{
    static readonly int[] Hours = [1, 24, 24 * 7];
    static readonly TimeSpan Every = TimeSpan.FromMinutes(1);

    readonly ContentControl tabs = new(),
        body = new();
    readonly StackPanel edit = Ui.Row(6);
    readonly Button pause;
    readonly Tiles hostTiles;
    readonly Keyed<ServiceHost, HostCard> hosts;
    readonly StackPanel hostsPart;
    List<string> names = [];
    string? selected;
    MachineDetail? detail;
    History? history;
    DateTime readAt;
    int range = 1;

    public Machines(Session session)
        : base(session)
    {
        pause = PauseDialog.Button(session, () => "machine:" + selected, () => selected ?? "");
        edit.Children.Add(pause);
        edit.Children.Add(
            Ui.IconButton(Icons.Edit, "Change this machine", () => Try(async () => MachineDialog.Open(this, Session, Restarting, await Known(), selected)))
        );
        edit.Children.Add(Ui.Button("Add a machine", Add, icon: Icons.Add));
        tabs.VerticalAlignment = Avalonia.Layout.VerticalAlignment.Center;
        hostTiles = new Tiles { MinTile = 290, Reordered = v => Try(() => Order(v)) };
        hosts = new(
            hostTiles,
            h => h.Id,
            h => new HostCard(() => EditHost(h.Id)),
            (v, h) => v.Show(h, Session.Catalog?.Machines?.Exists(m => m.Host == h.Id) != false)
        );
        hostsPart = Ui.Column(
            12,
            Ui.Column(
                2,
                Ui.Label("Addresses", "heading"),
                Ui.Label("Where your services are reached. The first address of a machine that answers is used.", "muted small", wrap: true)
            ),
            hostTiles
        );
        Show(Ui.Column(16, Ui.Spread(Ui.Row(20, Ui.Label("Machines", "title"), tabs), edit), body, hostsPart));
    }

    Task Order(IReadOnlyList<Control> h) =>
        Session.Client.Do(HttpMethod.Put, "/v1/order", new Order([.. h.Cast<HostCard>().Select(x => x.Id)], null), Json.Default.Order);

    void EditHost(string id)
    {
        if (Session.Catalog?.Hosts.Find(h => h.Id == id) is not { } host)
            return;
        var watched = Session.Catalog.Machines?.Exists(m => m.Host == id) != false;
        HostDialog.Open(this, Session, host, watched ? null : () => Try(async () => MachineDialog.Open(this, Session, Restarting, await Known(), null, host)));
    }

    async Task<Setup> Known() => await Session.Client.Get("/v1/setup", Json.Default.Setup);

    public void Add() => Try(async () => MachineDialog.Open(this, Session, Restarting, await Known(), null));

    public void Select(string name)
    {
        selected = name;
        names = []; // draws the tabs again
        Refresh();
    }

    public override void Refresh()
    {
        if (Session.Catalog is { } c && !hostTiles.Dragging)
        {
            hosts.Show(c.Hosts);
            hostsPart.IsVisible = c.Hosts.Count > 0;
        }
        if (Session.Status is not { } s)
            return;
        var now = s.Hosts.Select(h => h.Name).ToList();
        if (!now.Contains(selected!))
            selected = now.FirstOrDefault();
        if (!now.SequenceEqual(names))
        {
            names = now;
            tabs.Content = Ui.Choice(now, now.IndexOf(selected!), i =>
            {
                selected = names[i];
                Refresh();
            });
            tabs.IsVisible = now.Count > 1;
        }
        if (s.Hosts.Find(h => h.Name == selected) is not { } m)
            return;
        if (detail?.Machine != m.Name)
        {
            detail = new MachineDetail(m.Name, range, i =>
            {
                range = i;
                _ = Read();
            });
            body.Content = detail;
        }
        PauseDialog.Dress(pause, Session, "machine:" + m.Name);
        detail.Update(m, history);
        if (DateTime.UtcNow - readAt >= Every)
            _ = Read();
    }

    async Task Read()
    {
        readAt = DateTime.UtcNow;
        var hours = Hours[range];
        try
        {
            var now = await Session.Client.Get($"/v1/history?hours={hours}", Json.Default.History);
            if (hours != Hours[range])
                return; // another one was chosen meanwhile
            history = now;
            Refresh();
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            readAt = default;
        } // the window says that the agent is gone
    }
}

sealed class MachineDetail : UserControl
{
    readonly TextBlock sub = Ui.Label("", "muted", wrap: true),
        cpu = Ui.Label("", "big"),
        cores = Ui.Label("", "muted small"),
        memory = Ui.Label("", "big"),
        memoryUse = Ui.Label("", "muted small"),
        swap = Ui.Label("", "big"),
        swapUse = Ui.Label("", "muted small"),
        up = Ui.Label("", "big"),
        drivesNote = Ui.Label("", "muted small", wrap: true),
        unitsTitle = Ui.Label("", "heading"),
        unitsNote = Ui.Label("", "muted small", wrap: true);
    readonly StackPanel routes = Ui.Row(6),
        swapPart;
    readonly Chart chart = new() { Height = 140 };
    readonly Border error,
        drivesCard,
        unitsCard;
    readonly TextBlock errorText = Ui.Label("", "", Palette.Red, wrap: true);
    readonly Keyed<Disk, DiskRow> disks;
    readonly Keyed<Drive, DriveRow> drives;
    readonly Keyed<Unit, UnitRow> units;
    readonly Border disksCard;
    readonly Tiles storage = new() { MinTile = 420, Gap = 14 };

    public string Machine { get; }

    public MachineDetail(string name, int range, Action<int> chooseRange)
    {
        Machine = name;
        error = Ui.Card(errorText);
        error.Background = Palette.RedTint;
        swapPart = Ui.Column(0, swap, Ui.Row(6, Ui.Label("Swap", "muted small"), swapUse));
        var numbers = Ui.Row(
            38,
            Ui.Column(0, cpu, Ui.Row(6, Ui.Dot(Palette.Sky, 6), Ui.Label("CPU", "muted small"), cores)),
            Ui.Column(0, memory, Ui.Row(6, Ui.Dot(Palette.Green, 6), Ui.Label("RAM", "muted small"), memoryUse)),
            swapPart,
            Ui.Column(0, up, Ui.Label("Uptime", "muted small"))
        );
        var load = Ui.Card(Ui.Column(22, Ui.Spread(numbers, Ui.Choice(["Hour", "Day", "Week"], range, chooseRange)), chart));

        var diskRows = new Tiles { MinTile = 190, Gap = 18 };
        disks = new(diskRows, d => d.Mount, d => new DiskRow(d.Mount), (v, d) => v.Show(d));
        disksCard = Ui.Card(Ui.Column(14, Ui.Label("Disks", "heading"), diskRows));
        var driveRows = new Tiles { MinTile = 360, Gap = 12 };
        drives = new(driveRows, d => d.Device, _ => new DriveRow(), (v, d) => v.Show(d));
        drivesCard = Ui.Card(Ui.Column(14, Ui.Label("Drive health", "heading"), drivesNote, driveRows));
        storage.Children.AddRange([disksCard, drivesCard]);
        var unitRows = new Tiles
        {
            MinTile = 270,
            Gap = 22,
            RowGap = 10,
        };
        units = new(unitRows, u => u.Kind + u.Name, _ => new UnitRow(), (v, u) => v.Show(u));
        unitsCard = Ui.Card(Ui.Column(14, unitsTitle, unitsNote, unitRows));
        Content = Ui.Column(14, Ui.Spread(sub, routes), error, load, storage, unitsCard);
    }

    public void Update(Machine m, History? history)
    {
        sub.Text = string.Join(
            "  ·  ",
            new[]
            {
                m.Host?.Platform,
                m.Host?.Hostname,
                m.Host is { Load.Length: 3 } h
                    ? "load " + string.Join(" ", h.Load!.Select(x => x.ToString("0.00", System.Globalization.CultureInfo.InvariantCulture)))
                    : null,
            }
                .Where(x => !string.IsNullOrEmpty(x))
                .Distinct()
        );
        ShowRoutes(m);
        error.IsVisible = !m.Ok;
        errorText.Text =
            Text.Sentence(m.Error ?? "Not reporting") + (m.LastOkAt is { } last ? $" The numbers below are from {Text.Ago(last, DateTimeOffset.Now)}." : "");
        cpu.Text = m.Cpu is { } c ? Text.Percent(c.Percent) : "–";
        cores.Text = m.Cpu is { Cores: > 0 } k ? Text.Count(k.Cores, "core") : "";
        memory.Text = m.Memory is { } r ? Text.Percent(r.UsedPercent) : "–";
        memoryUse.Text = m.Memory is { } r2 ? $"{Text.Bytes(r2.Used)} of {Text.Bytes(r2.Total)}" : "";
        swapPart.IsVisible = m.Memory is { SwapTotal: > 0 };
        if (m.Memory is { SwapTotal: > 0 } w)
            (swap.Text, swapUse.Text) = (Text.Percent(100.0 * w.SwapUsed / w.SwapTotal), $"{Text.Bytes(w.SwapUsed)} of {Text.Bytes(w.SwapTotal)}");
        up.Text = m.Host is { UptimeSec: > 0 } i ? Text.Duration(i.UptimeSec) : "–";
        if (history is not null)
            chart.Show(history, m.Name);

        disksCard.IsVisible = m.Disks is { Count: > 0 };
        disks.Show(m.Disks ?? []);
        drivesCard.IsVisible = m.Drives is { Count: > 0 } || !string.IsNullOrEmpty(m.DrivesError);
        Note(drivesNote, m.DrivesError);
        drives.Show(m.Drives ?? []);
        var list = (m.Units ?? []).OrderBy(UnitRow.Rank).ThenBy(u => u.Name, StringComparer.OrdinalIgnoreCase).ToList();
        unitsCard.IsVisible = list.Count > 0 || !string.IsNullOrEmpty(m.UnitsError);
        unitsTitle.Text = $"Containers and system services   {list.Count(u => u.Up)} of {list.Count} up";
        Note(unitsNote, m.UnitsError);
        units.Show(list);
    }

    static void Note(TextBlock t, string? text)
    {
        t.IsVisible = !string.IsNullOrEmpty(text);
        t.Text = Text.Sentence(text ?? "");
    }

    void ShowRoutes(Machine m)
    {
        routes.Children.Clear();
        foreach (var r in m.Routes ?? [new Route(m.Source, m.Ok, m.Error)])
        {
            var name = r.Source switch
            {
                "ssh" => "SSH",
                "agent" => "Agent",
                "local" => "This computer",
                var x => x,
            };
            var b = Ui.Badge(
                name,
                r.Ok
                    ? r.Source == m.Source
                        ? Palette.Green
                        : Palette.InkMuted
                    : Palette.Red
            );
            ToolTip.SetTip(
                b,
                r.Ok
                    ? r.Source == m.Source
                        ? "In use"
                        : "Works"
                    : r.Error
            );
            routes.Children.Add(b);
        }
    }
}

sealed class DiskRow : UserControl
{
    // The agent warns a week ahead, but there is no harm in knowing sooner.
    const double Worth = 30;

    readonly TextBlock use = Ui.Label("", "muted small"),
        soon = Ui.Label("", "small"),
        percent = Ui.Label("");
    readonly Meter meter = new();

    public DiskRow(string mount) => Content = Ui.Column(7, Ui.Spread(Ui.Label(mount, "", Palette.Ink), percent), meter, Ui.Column(1, use, soon));

    public void Show(Disk d)
    {
        percent.Text = Text.Percent(d.UsedPercent);
        percent.Foreground = d.UsedPercent >= Palette.Warn ? Palette.ForPercent(d.UsedPercent) : Palette.InkMuted;
        meter.Percent = d.UsedPercent;
        use.Text = $"{Text.Bytes(d.Free)} free of {Text.Bytes(d.Total)}  ·  {d.Fs}";
        soon.IsVisible = d.FullInDays <= Worth;
        if (d.FullInDays is not { } days)
            return;
        soon.Text = "Full " + Text.Soon(days);
        soon.Foreground = days <= 7 ? Palette.Amber : Palette.InkMuted;
    }
}

sealed class DriveRow : UserControl
{
    readonly TextBlock name = Ui.Label("", "", Palette.Ink),
        facts = Ui.Label("", "muted small", wrap: true);
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary);

    public DriveRow()
    {
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,*"), ColumnSpacing = 11 };
        dot.VerticalAlignment = Avalonia.Layout.VerticalAlignment.Top;
        dot.Margin = new Thickness(0, 6, 0, 0);
        g.Children.Add(dot);
        var words = Ui.Column(2, name, facts);
        Grid.SetColumn(words, 1);
        g.Children.Add(words);
        Content = g;
    }

    public void Show(Drive d)
    {
        dot.Fill = Palette.ForLevel(d.Level ?? "unknown");
        name.Text = d.Model ?? d.Device;
        ToolTip.SetTip(name, d.Device);
        facts.Text = string.Join(
            "  ·  ",
            new[]
            {
                d.Passed switch
                {
                    true => "Healthy",
                    false => "Failing",
                    _ => d.Asleep ? "Asleep" : null,
                },
                d.Type,
                d.Size > 0 ? Text.Bytes(d.Size) : null,
                d.TempC > 0 ? d.TempC + " °C" : null,
                d.PowerOnHours > 0 ? Text.Duration(d.PowerOnHours * 3600) + " on" : null,
                d.WearPercent is { } w ? w + "% worn" : null,
                d.NewlyBad > 0 ? Text.Count((int)d.NewlyBad, "newly bad sector") : null,
                d.Reallocated > 0 ? d.Reallocated + " reallocated" : null,
                d.Pending > 0 ? d.Pending + " pending" : null,
                d.Uncorrectable > 0 ? d.Uncorrectable + " uncorrectable" : null,
                string.IsNullOrEmpty(d.Error) ? null : Text.Sentence(d.Error),
            }.Where(x => x is not null)
        );
    }
}

sealed class UnitRow : UserControl
{
    readonly TextBlock name = Ui.Label("", "", Palette.Ink),
        facts = Ui.Label("", "muted small"),
        use = Ui.Mono("");
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary, 7);

    public UnitRow()
    {
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,*,Auto"), ColumnSpacing = 11 };
        var words = Ui.Column(1, name, facts);
        Grid.SetColumn(words, 1);
        Grid.SetColumn(use, 2);
        g.Children.AddRange([dot, words, use]);
        Content = g;
    }

    public static int Rank(Unit u) =>
        u.Watched && !u.Up ? 0
        : u.Trouble ? 1
        : u.Up ? 2
        : 3;

    public void Show(Unit u)
    {
        dot.Fill = Rank(u) switch
        {
            0 => Palette.Red,
            1 => Palette.Amber,
            2 => Palette.Green,
            _ => Palette.InkTertiary,
        };
        name.Text = u.Name;
        facts.Text = string.Join(
            "  ·  ",
            new[] { u.Detail ?? u.State, u.Project, u.Ports is { Count: > 0 } p ? string.Join(", ", p) : null }.Where(x => !string.IsNullOrEmpty(x))
        );
        use.Text = u.Up && u.Memory > 0 ? $"{u.CpuPercent ?? 0:0.0}%  {Text.Bytes(u.Memory)}" : "";
        ToolTip.SetTip(this, u.Image);
    }
}

/// <summary>A machine that services are on, by its addresses.</summary>
sealed class HostCard : Card
{
    readonly TextBlock name = Ui.Label("", "heading");
    readonly StackPanel addresses = new() { Spacing = 4 };
    readonly TextBlock alone = Ui.Label("Only its address is known. Its processor, disks and containers are not watched.", "muted small", wrap: true);

    public string Id { get; private set; } = "";

    public HostCard(Action edit)
    {
        Ui.Clickable(this, "Machine", edit);
        Child = Ui.Column(10, name, addresses, alone);
    }

    public void Show(ServiceHost h, bool watched)
    {
        Id = h.Id;
        alone.IsVisible = !watched;
        name.Text = h.Name;
        AutomationProperties.SetName(this, h.Name);
        addresses.Children.Clear();
        var n = 0;
        foreach (var a in h.Addresses.OrderBy(a => a.Priority))
            addresses.Children.Add(
                Ui.Row(
                    10,
                    Ui.Mono((++n).ToString(System.Globalization.CultureInfo.InvariantCulture), color: Palette.InkTertiary),
                    Ui.Mono(a.Value, 13, Palette.InkMuted),
                    Ui.Label(a.Label, "muted small")
                )
            );
    }
}
