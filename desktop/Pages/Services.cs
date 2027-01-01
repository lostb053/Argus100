using Argus.Desktop.Controls;
using Argus.Desktop.Dialogs;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Media;

namespace Argus.Desktop.Pages;

/// <summary>The services and their last day.</summary>
public sealed class Services : Page
{
    readonly TextBox search = Ui.Input("", "Search");
    readonly Tiles tiles;
    readonly Keyed<Service, ServiceCard> cards;
    readonly TextBlock nothing = Ui.Label("", "muted", wrap: true);

    public Services(Session session)
        : base(session)
    {
        search.Width = 200;
        search.TextChanged += (_, _) => Refresh();
        AutomationProperties.SetName(search, "Search services");
        tiles = new Tiles { MinTile = 220, Reordered = v => Try(() => Order(v)) };
        cards = new(
            tiles,
            s => s.Id,
            s => new ServiceCard(
                () => ServicePanel.Open(this, session, s.Id),
                url => Ui.Browse(this, url),
                () => LogDialog.Open(this, session, s.Id),
                () => Edit(s.Id)
            ),
            (v, s) => v.Show(s, session)
        );

        var more = Ui.Button("More", () => { });
        more.Flyout = new MenuFlyout
        {
            Items =
            {
                Item("Find services…", () => FindDialog.Open(this, Session)),
                Item("Fetch API keys…", () => KeysDialog.Open(this, Session)),
                Item("Fill in from a Compose file…", () => ComposeDialog.Open(this, Session)),
                Item("Import from the Argus app…", () => ImportDialog.Open(this, Session)),
            },
        };
        Show(Ui.Column(18, Header("Services", search, more, Ui.Button("Add a service", () => Edit(null), "primary", Icons.Add)), nothing, tiles));
    }

    internal static MenuItem Item(string text, Action action)
    {
        var i = new MenuItem { Header = text };
        i.Click += (_, _) => action();
        return i;
    }

    Task Order(IReadOnlyList<Control> s) =>
        Session.Client.Do(HttpMethod.Put, "/v1/order", new Order(null, [.. s.Cast<ServiceCard>().Select(x => x.Id)]), Json.Default.Order);

    public void Edit(string? id)
    {
        if (Session.Catalog is { } c)
            ServiceDialog.Open(this, Session, c.Services.Find(s => s.Id == id));
    }

    public override void Refresh()
    {
        if (Session.Catalog is not { } c || tiles.Dragging)
            return;
        var hostOf = c.Hosts.ToDictionary(h => h.Id, h => h.Name);
        var want = (search.Text ?? "").Trim();
        var list =
            want.Length == 0
                ? c.Services
                : c
                    .Services.Where(s =>
                        $"{s.Name} {Session.TypeOf(s.Type).Label} {hostOf.GetValueOrDefault(s.Host)}".Contains(want, StringComparison.CurrentCultureIgnoreCase)
                    )
                    .ToList();
        cards.Show(list);
        search.IsVisible = c.Services.Count > 6;
        nothing.IsVisible = list.Count == 0;
        nothing.Text =
            c.Services.Count == 0
                ? "Nothing here yet. Add the services you run, or let the agent find them, and see at a glance whether they are up."
                : $"No service matches “{want}”.";
    }
}

sealed class ServiceCard : Card
{
    readonly Avalonia.Controls.Shapes.Ellipse dot = Ui.Dot(Palette.InkTertiary);
    readonly TextBlock name = Ui.Label("", "heading"),
        sub = Ui.Label("", "muted small"),
        day = Ui.Label("", "small", Palette.InkMuted),
        time = Ui.Label("", "muted small");
    readonly UptimeBar bar = new();
    readonly Button open;
    string url = "";

    public string Id { get; private set; } = "";

    public ServiceCard(Action look, Action<string> browse, Action log, Action edit)
    {
        Ui.Clickable(this, "Service", look);
        ContextFlyout = new MenuFlyout
        {
            Items =
            {
                Services.Item("Open in the browser", () => browse(url)),
                Services.Item("View its logs", log),
                new Separator(),
                Services.Item("Edit…", edit),
            },
        };
        open = Ui.IconButton(Icons.Out, "Open in the browser", () => browse(url));
        Child = Ui.Column(12, Ui.Spread(Ui.Column(2, Ui.Row(9, dot, name), sub), open), bar, Ui.Spread(day, time));
    }

    public static IBrush Colour(Service s) =>
        s.Status switch
        {
            null => Palette.InkTertiary,
            { Down: true } => Palette.Red,
            { Online: true } => Palette.Green,
            _ => Palette.Amber,
        };

    /// <summary>Where a browser finds it, or nothing.</summary>
    public static string Address(Service s, ServiceHost? host)
    {
        var address = (host?.Addresses.Find(a => a.Label == s.Status?.Via) ?? host?.Addresses.MinBy(a => a.Priority))?.Value;
        if (address is null || s.Scheme is not ("http" or "https"))
            return "";
        return $"{s.Scheme}://{(address.Contains(':') ? $"[{address}]" : address)}{(s.Port > 0 ? ":" + s.Port : "")}{s.Path}";
    }

    public void Show(Service s, Session session)
    {
        Id = s.Id;
        dot.Fill = Colour(s);
        name.Text = s.Name;
        var host = session.Catalog?.Hosts.Find(h => h.Id == s.Host);
        sub.Text = $"{session.TypeOf(s.Type).Label}  ·  {host?.Name}";
        bar.Show(s.Uptime?.Levels ?? []);
        bar.IsVisible = s.Uptime is { Levels.Count: > 0 };
        day.Text = Text.Share(s.Uptime?.Day) + " last day";
        ToolTip.SetTip(day, $"{Text.Share(s.Uptime?.Week)} last week, {Text.Share(s.Uptime?.Month)} last month");
        time.Text = s.Status switch
        {
            null => "not checked yet",
            { Online: true } st => $"{st.LatencyMs} ms" + (string.IsNullOrEmpty(st.Via) ? "" : "  ·  " + st.Via),
            { } st => Text.Sentence(st.Error ?? "Down"),
        };
        time.Foreground = s.Status is { Online: false } ? Palette.Red : Palette.InkSubtle;
        time.MaxWidth = 120;
        ToolTip.SetTip(time, s.Status is { Certificate.Length: > 0 } odd ? $"Its certificate {odd.Certificate}" : s.Status?.Error);
        url = Address(s, host);
        open.IsVisible = url.Length > 0;
        AutomationProperties.SetName(this, s.Name);
    }
}
