using Argus.Desktop.Controls;
using Argus.Desktop.Dialogs;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Layout;

namespace Argus.Desktop.Pages;

/// <summary>What goes wrong without a sound: logins that have to ask, and backups that have to come.</summary>
public sealed class Checks : Page
{
    static readonly TimeSpan Every = TimeSpan.FromSeconds(10);

    readonly Tiles tiles = new() { MinTile = 380 },
        ways = new() { MinTile = 300, IsVisible = false };
    readonly Keyed<Check, CheckCard> cards;
    DateTime readAt;

    public Checks(Session session)
        : base(session)
    {
        cards = new(tiles, c => c.Id, c => new CheckCard(() => Edit(c.Id), card => Look(c.Id, card)), (v, c) => v.Show(c));
        ways.Children.Add(
            new WayCard(
                "login",
                "A login that has to ask",
                "Argus knocks at an address every ten minutes, like a stranger would. You hear about it when nobody has to log in any more, when another login answers, and when a certificate runs out.",
                () => Add("login")
            )
        );
        ways.Children.Add(
            new WayCard(
                "backup",
                "A backup that has to come",
                "Argus looks for the newest file in a folder, on this computer or on a machine it reads over SSH. You hear about it when no new one came in time.",
                () => Add("backup")
            )
        );
        Show(
            Ui.Column(
                18,
                Header("Checks", Ui.Button("Add a check", () => Add("login"), "primary", Icons.Add)),
                Ui.Label("For what goes wrong without a sound.", "muted"),
                tiles,
                ways
            )
        );
    }

    public override void Opened() => readAt = default;

    public override void Refresh()
    {
        if (DateTime.UtcNow - readAt >= Every)
            _ = Read();
    }

    async Task Read()
    {
        readAt = DateTime.UtcNow;
        try
        {
            Take(await Session.Client.Get("/v1/checks", Json.Default.CheckList));
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            readAt = default;
        } // the window says that the agent is gone
    }

    void Take(CheckList now)
    {
        readAt = DateTime.UtcNow;
        cards.Show(now.Checks);
        tiles.IsVisible = now.Checks.Count > 0;
        ways.IsVisible = now.Checks.Count == 0;
    }

    public void Add(string kind) => Try(async () => CheckDialog.Open(this, Session, await Known(), null, kind, Take));

    public void Edit(string id) =>
        Try(async () =>
        {
            var known = await Known();
            if (known.Checks.Find(c => c.Id == id) is { } c)
                CheckDialog.Open(this, Session, known, c, c.Kind, Take);
        });

    // As it is right now: the command line can change it, too.
    Task<CheckList> Known() => Session.Client.Get("/v1/checks", Json.Default.CheckList);

    void Look(string id, CheckCard card) =>
        Try(async () =>
        {
            card.Busy = true;
            try
            {
                Take(await Session.Client.Do(HttpMethod.Post, $"/v1/checks/{id}/look", Json.Default.CheckList));
            }
            finally
            {
                card.Busy = false;
            }
            await Session.Refresh();
        });
}

/// <summary>A login or a backup, and how it is.</summary>
sealed class CheckCard : Card
{
    readonly CheckBadge seal = new() { Width = 66, Height = 66 };
    readonly TextBlock name = Ui.Label("", "heading"),
        what = Ui.Label("", "muted small"),
        note = Ui.Label("", "small"),
        when = Ui.Label("", "muted small");
    readonly Button look;

    public CheckCard(Action edit, Action<CheckCard> lookNow)
    {
        Ui.Clickable(this, "Check", edit);
        Padding = new Thickness(10, 10, 16, 10);
        look = Ui.IconButton(Icons.Again, "Look now", () => lookNow(this));
        var words = Ui.Column(3, name, what, Ui.Row(10, note, when));
        words.VerticalAlignment = VerticalAlignment.Center;
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,*,Auto"), ColumnSpacing = 10 };
        Grid.SetColumn(words, 1);
        Grid.SetColumn(look, 2);
        g.Children.AddRange([seal, words, look]);
        Child = g;
    }

    public bool Busy
    {
        set
        {
            seal.Busy = value;
            look.IsEnabled = !value;
        }
    }

    public void Show(Check c)
    {
        var now = DateTimeOffset.Now;
        seal.Show(c, now);
        name.Text = c.Name;
        (what.Text, when.Text) =
            c.Kind == "backup"
                ? ($"{c.Host}  ·  {c.Path}", (c.Newest is { } f ? $"Last one {Text.Ago(f.Modified, now)}, " : "") + CheckDialog.Every(c.Hours))
                : (Address(c), c.CheckedAt is { } at ? "Checked " + Text.Ago(at, now) : "");
        (note.Text, note.Foreground) = (Text.Note(c.Note), c.Level is "ok" or "unknown" ? Palette.InkMuted : Palette.ForLevel(c.Level));
        ToolTip.SetTip(what, c.Url ?? c.Path);
        ToolTip.SetTip(when, c.Newest is { } file ? $"{file.Name}, {Text.When(file.Modified.ToLocalTime(), now)}" : null);
        AutomationProperties.SetName(this, c.Name);
    }

    // Often one login stands in front of several services.
    static string Address(Check c)
    {
        var at = Uri.TryCreate(c.Url, UriKind.Absolute, out var u) ? u : null;
        var text = at is null ? c.Url ?? "" : at.Authority + at.PathAndQuery.TrimEnd('/');
        return string.IsNullOrEmpty(c.By) || c.By == at?.Host ? text : $"{text}  ·  login at {c.By}";
    }
}

/// <summary>One of the things that can be checked. It shows what may happen when it is pointed at.</summary>
sealed class WayCard : Card
{
    readonly CheckBadge seal = new()
    {
        Width = 84,
        Height = 84,
        HorizontalAlignment = HorizontalAlignment.Left,
        Margin = new Thickness(-8, -6, 0, 0),
    };
    readonly string kind;

    public WayCard(string kind, string title, string text, Action add)
    {
        this.kind = kind;
        Padding = new Thickness(20, 18);
        Ui.Clickable(this, title, add);
        Child = Ui.Column(8, seal, Ui.Label(title, "heading"), Ui.Label(text, "muted", wrap: true));
        Show(false);
        PointerEntered += (_, _) => Show(true);
        PointerExited += (_, _) => Show(false);
        GotFocus += (_, _) => Show(true);
        LostFocus += (_, _) => Show(false);
    }

    void Show(bool bad)
    {
        if (bad)
            seal.Show(kind, kind == "login" ? "crit" : "warn", 1);
        else
            seal.Show(kind, "ok", 0.4, DateTimeOffset.UtcNow); // a new one came
    }
}
