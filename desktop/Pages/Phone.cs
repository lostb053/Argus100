using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Input.Platform;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Media.Imaging;

namespace Argus.Desktop.Pages;

/// <summary>Pairs the Argus app: one code, scanned once.</summary>
public sealed class Phone : Page
{
    readonly Image code = new() { Width = 300, Height = 300, Stretch = Stretch.Fill };
    readonly Border paper;
    readonly Button show;
    readonly StackPanel addresses = new() { Spacing = 2 }, offPart, onPart;
    readonly ToggleSwitch keys;
    readonly TextBlock copied = Ui.Label("", "muted small");
    string link = "";
    bool settingKeys;

    public Phone(Session session) : base(session)
    {
        RenderOptions.SetBitmapInterpolationMode(code, BitmapInterpolationMode.None); // sharp squares
        AutomationProperties.SetName(code, "Pairing code");
        show = Ui.Button("Show the code", () => Try(Pair), "primary");
        (show.HorizontalAlignment, show.VerticalAlignment) = (HorizontalAlignment.Center, VerticalAlignment.Center);
        code.IsVisible = false;
        paper = new Border { Width = 332, Height = 332, CornerRadius = new CornerRadius(16), Background = Palette.Surface2, Child = new Panel { Children = { show, code } } };

        keys = new ToggleSwitch { OnContent = null, OffContent = null };
        AutomationProperties.SetName(keys, "Share API and SSH keys");
        keys.IsCheckedChanged += (_, _) => { if (!settingKeys) Try(() => Session.Client.Do(HttpMethod.Put, "/v1/keys/sharing", new Switch(keys.IsChecked == true), Json.Default.Switch)); };

        var steps = Ui.Column(14,
            Step("1", "Open Argus on your phone"), Step("2", "Settings, then Scan agent code"), Step("3", "Point it at this code"),
            Ui.Label("Anyone who scans the code can read the agent, and start things again where you allow that. Show it only to your own phone.", "muted small", wrap: true));
        var side = Ui.Column(20, steps,
            Ui.Column(8, Ui.Label("Addresses your phone will try", "section"), addresses),
            Ui.Setting("Share API and SSH keys", "Encrypted, and only to phones you paired.", keys),
            Ui.Row(8, Ui.Button("Copy as text", () => Try(Copy)), Ui.Button("Revoke key access", Revoke, "danger"), copied));
        var both = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,*"), ColumnSpacing = 32 };
        both.Children.Add(paper);
        paper.VerticalAlignment = VerticalAlignment.Top;
        Grid.SetColumn(side, 1);
        both.Children.Add(side);
        onPart = Ui.Column(0, Ui.Card(both));
        ((Border)onPart.Children[0]).Padding = new Thickness(26);
        offPart = Ui.Column(0, Ui.Card(Ui.Column(14,
            Ui.Label("Your phone can't reach the agent yet", "heading"),
            Ui.Label("It only answers this computer. Let it answer your home network or VPN too, and every request still needs the token in the code. Never forward its port to the internet.", "muted", wrap: true),
            Ui.Row(8, Ui.Button("Let phones connect", () => Try(LetIn), "primary")))));
        Show(Ui.Column(18, Header("Phone"), offPart, onPart));
        offPart.IsVisible = onPart.IsVisible = false;
    }

    static StackPanel Step(string number, string text) => Ui.Row(12,
        new Border { Width = 26, Height = 26, CornerRadius = new CornerRadius(13), Background = Palette.GreenTint, Child = new TextBlock { Text = number, Foreground = Palette.Green, FontWeight = FontWeight.SemiBold, FontSize = 13, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center } },
        Ui.Label(text, "", Palette.Ink));

    public override void Opened()
    {
        // The code holds the token, so it is never left on the screen.
        code.IsVisible = false;
        show.IsVisible = true;
        paper.Background = Palette.Surface2;
        copied.Text = "";
        Try(Load);
    }

    async Task Load()
    {
        var known = (await Session.Client.Get("/v1/pairing", Json.Default.Pairing)).Addresses;
        offPart.IsVisible = known.Count == 0;
        onPart.IsVisible = known.Count > 0;
        addresses.Children.Clear();
        foreach (var a in known)
        {
            var box = new CheckBox { IsChecked = true, Tag = a.Value, Content = Ui.Row(10, Ui.Mono(a.Value, 13, Palette.InkMuted), Ui.Label(a.Label, "muted small")) };
            box.IsCheckedChanged += (_, _) => { if (code.IsVisible) Try(Pair); };
            addresses.Children.Add(box);
        }
    }

    async Task Pair()
    {
        var chosen = addresses.Children.OfType<CheckBox>().Where(b => b.IsChecked == true).Select(b => (string)b.Tag!).ToList();
        var made = await Session.Client.Do(HttpMethod.Post, "/v1/pairing", new PairWith(chosen), Json.Default.PairWith, Json.Default.PairingCode);
        link = made.Link;
        using var png = new MemoryStream(Convert.FromBase64String(made.Image[(made.Image.IndexOf(',') + 1)..]));
        code.Source = new Bitmap(png);
        code.IsVisible = true;
        show.IsVisible = false;
        paper.Background = Brushes.White;
    }

    async Task Copy()
    {
        if (link.Length == 0) await Pair();
        if (TopLevel.GetTopLevel(this)?.Clipboard is { } clipboard) await clipboard.SetTextAsync(link);
        copied.Text = "Copied";
    }

    async Task LetIn()
    {
        await Restarting(() => Session.Client.Do(HttpMethod.Put, "/v1/setup/network", new Switch(true), Json.Default.Switch));
        await Load();
    }

    void Revoke() => Sheet.Ask(this, "Revoke key access?",
        "Phones paired before can no longer read the keys, or start anything again, until they scan a new code. An SSH key they already have keeps working until you remove it from the machine. They still see the status: to end that too, change the token in the config.",
        "Revoke", () => Session.Client.Do(HttpMethod.Delete, "/v1/pairing"));

    public override void Refresh()
    {
        if (Session.Catalog is not { } c || keys.IsPointerOver) return;
        settingKeys = true;
        keys.IsChecked = c.KeysShared;
        settingKeys = false;
    }
}
