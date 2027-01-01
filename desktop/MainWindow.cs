using System.Text.Json;
using Argus.Desktop.Controls;
using Argus.Desktop.Pages;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Controls.Chrome;
using Avalonia.Input;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Platform;
using Page = Argus.Desktop.Pages.Page;

namespace Argus.Desktop;

/// <summary>The rail on the left, and the page it chose.</summary>
public sealed class MainWindow : Avalonia.Controls.Window
{
    const double TitleBar = 36;
    static readonly string StateFile = System.IO.Path.Combine(AppContext.BaseDirectory, "..", "window.json");

    // Made again when the colours change.
    ContentControl content = null!;
    Eye eye = null!;
    TextBlock version = null!,
        lostText = null!;
    Border lost = null!;
    ListBox rail = null!;
    int colours;
    readonly (string Name, string Icon, Func<Page> Make)[] places;
    readonly Dictionary<int, Page> made = [];

    bool fits = true;

    /// <summary>Whether the window takes the height of the page it shows, as far as the screen allows.</summary>
    public bool Fits
    {
        get => fits;
        set
        {
            fits = value;
            Fit();
        }
    }

    public Session Session { get; }
    public Panel Sheets { get; } = new() { IsVisible = false };

    public MainWindow(Session session)
    {
        Session = session;
        Title = "Argus Agent";
        Icon = new WindowIcon(AssetLoader.Open(new Uri("avares://ArgusAgent/Assets/argus.ico")));
        (Width, Height, MinWidth, MinHeight) = (1180, 660, 760, 560);
        WindowStartupLocation = WindowStartupLocation.CenterScreen;
        ExtendClientAreaToDecorationsHint = true;
        ExtendClientAreaTitleBarHeightHint = TitleBar;
        WindowDrawnDecorations.SetTitleBarDecorations(
            this,
            TitleBarDecorations.MinimizeButton | TitleBarDecorations.MaximizeButton | TitleBarDecorations.CloseButton
        );

        places =
        [
            ("Overview", Icons.Overview, () => new Overview(session, this)),
            ("Machines", Icons.Machines, () => new Machines(session)),
            ("Services", Icons.Services, () => new Services(session)),
            ("Checks", Icons.Checks, () => new Checks(session)),
            ("Connections", Icons.Connections, () => new Connections(session)),
            ("Phone", Icons.Phone, () => new Phone(session)),
            ("Access", Icons.Key, () => new Access(session)),
            ("Settings", Icons.Settings, () => new Pages.Settings(session)),
        ];
        Build();
        session.Changed += Refresh;
        Resized += (_, e) =>
        {
            if (e.Reason == WindowResizeReason.User)
                fits = false;
        };
        KeyDown += (_, e) =>
        {
            var n = e.Key - Key.D1;
            if (e.KeyModifiers != KeyModifiers.Control || n < 0 || n >= places.Length || Sheets.IsVisible)
                return;
            rail.SelectedIndex = n;
            e.Handled = true;
        };
        if (Application.Current is App app)
            app.Recoloured += Refresh;
    }

    void Build(int page = 0)
    {
        colours = Palette.Version;
        made.Clear();
        content = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, VerticalContentAlignment = VerticalAlignment.Stretch };
        eye = new() { Width = 30, Height = 30 };
        version = Ui.Label("", "muted small");
        lostText = Ui.Label("", "small", Palette.Amber, wrap: true);
        rail = new ListBox
        {
            ItemsSource = places.Select(p => new ListBoxItem { Content = Ui.Row(12, Ui.Icon(p.Icon, 18), new TextBlock { Text = p.Name }) }).ToList(),
            Margin = new Thickness(10, 14),
        };
        rail.Classes.Add("rail");
        for (var i = 0; i < places.Length; i++)
            Avalonia.Automation.AutomationProperties.SetName((Control)rail.Items[i]!, places[i].Name);
        rail.SelectionChanged += (_, _) =>
        {
            if (rail.SelectedIndex >= 0)
                Go(rail.SelectedIndex);
        };

        var brand = Ui.Row(10, eye, Ui.Label("Argus Agent", "heading"));
        brand.Margin = new Thickness(18, 16, 12, 0);
        var foot = version;
        foot.Margin = new Thickness(22, 0, 12, 16);
        foot.VerticalAlignment = VerticalAlignment.Bottom;
        var side = new Border
        {
            Width = 196,
            Background = Palette.Rail,
            BorderBrush = Palette.Hairline,
            BorderThickness = new Thickness(0, 0, 1, 0),
            Child = new DockPanel { Children = { Docked(brand, Dock.Top), Docked(foot, Dock.Bottom), rail } },
        };
        lost = new Border
        {
            Background = Palette.AmberTint,
            Padding = new Thickness(14, 8),
            CornerRadius = new CornerRadius(8),
            Margin = new Thickness(28, 0, 28, 8),
            Child = lostText,
            IsVisible = false,
        };
        // The empty strip on top moves the window; the pages start below it.
        var strip = new Border { Height = TitleBar, Background = Brushes.Transparent };
        WindowDecorationProperties.SetElementRole(strip, WindowDecorationsElementRole.TitleBar);
        var main = new DockPanel { Children = { Docked(strip, Dock.Top), Docked(lost, Dock.Top), content } };
        (Sheets.Parent as Panel)?.Children.Remove(Sheets);
        Content = new Panel
        {
            Children =
            {
                new DockPanel { Children = { Docked(side, Dock.Left), main } },
                Sheets,
            },
        };

        content.LayoutUpdated += (_, _) => Fit();
        rail.SelectedIndex = page;
    }

    static Control Docked(Control c, Dock where)
    {
        DockPanel.SetDock(c, where);
        return c;
    }

    public Page Open(string name)
    {
        rail.SelectedIndex = Array.FindIndex(places, p => p.Name == name);
        return made[rail.SelectedIndex];
    }

    public void OpenMachine(string name) => ((Machines)Open("Machines")).Select(name);

    void Fit()
    {
        if (
            !fits
            || WindowState != Avalonia.Controls.WindowState.Normal
            || content.Content is not Page { FullHeight: > 0 } page
            || Screens.ScreenFromWindow(this) is not { } screen
        )
            return;
        const double edge = 12;
        var area = screen.WorkingArea;
        var most = Math.Max(MinHeight, area.Height / screen.Scaling - 2 * edge);
        var full = page.FullHeight + TitleBar + (lost.IsVisible ? lost.Bounds.Height + 8 : 0);
        if (Sheets.Children.LastOrDefault() is Sheet sheet)
            full = Math.Max(full, sheet.FullHeight);
        var want = Math.Clamp(Math.Ceiling(full), MinHeight, most);
        if (Math.Abs(want - Height) <= 1)
            return;
        Height = want;
        // It grows upwards once it reaches the bottom of the screen.
        var over = Position.Y + (int)((want + edge) * screen.Scaling) - area.Bottom;
        if (over > 0)
            Position = Position.WithY(Math.Max(area.Y, Position.Y - over));
    }

    void Go(int i)
    {
        if (!made.TryGetValue(i, out var page))
            made[i] = page = places[i].Make();
        content.Content = page;
        page.Opened();
        page.Refresh();
    }

    void Refresh()
    {
        // What somebody is writing in a sheet is not lost to a new colour: that waits.
        if (colours != Palette.Version && !Sheets.IsVisible)
            Build(rail.SelectedIndex);
        eye.Level = Session.Level;
        version.Text = Session.Status is { } s ? "Version " + s.Agent.Version : "";
        (lost.IsVisible, lostText.Text) = (Session.Lost is not null, Session.Lost);
        (content.Content as Page)?.Refresh();
    }

    protected override void OnOpened(EventArgs e)
    {
        base.OnOpened(e);
        Recall();
        Session.Start();
    }

    protected override void OnClosing(WindowClosingEventArgs e)
    {
        Remember();
        if (Application.Current is App app)
            app.Recoloured -= Refresh;
        Session.Dispose();
        base.OnClosing(e);
    }

    // It opens where it was, unless that screen is gone.
    void Recall()
    {
        try
        {
            if (JsonSerializer.Deserialize(File.ReadAllText(StateFile), Json.Default.WindowState) is not { } s)
                return;
            var at = new PixelPoint(s.X, s.Y);
            if (!Screens.All.Any(x => x.WorkingArea.Contains(at + new PixelPoint(80, 20))))
                return;
            (Width, Height, Position) = (Math.Max(MinWidth, s.Width), Math.Max(MinHeight, s.Height), at);
            fits = s.Fits;
            if (s.Maximized)
                WindowState = Avalonia.Controls.WindowState.Maximized;
        }
        catch (Exception e) when (e is IOException or JsonException or UnauthorizedAccessException) { } // the first time, or damaged
    }

    void Remember()
    {
        try
        {
            var big = WindowState == Avalonia.Controls.WindowState.Maximized;
            File.WriteAllText(
                StateFile,
                JsonSerializer.Serialize(new WindowState(Position.X, Position.Y, big ? 1180 : Width, big ? 780 : Height, big, fits), Json.Default.WindowState)
            );
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException) { } // not worth a message
    }

    public static void BringToFront()
    {
        if (Application.Current?.ApplicationLifetime is not IClassicDesktopStyleApplicationLifetime { MainWindow: { } w })
            return;
        if (w.WindowState == Avalonia.Controls.WindowState.Minimized)
            w.WindowState = Avalonia.Controls.WindowState.Normal;
        w.Activate();
    }
}
