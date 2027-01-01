using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Controls.Shapes;
using Avalonia.Input;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Platform.Storage;
using Path = Avalonia.Controls.Shapes.Path;

namespace Argus.Desktop;

/// <summary>Short ways to build the views.</summary>
public static class Ui
{
    /// <param name="classes">Styles from App.axaml, such as "muted small".</param>
    public static TextBlock Label(string? text, string classes = "", IBrush? color = null, bool wrap = false)
    {
        var t = new TextBlock { Text = text, TextWrapping = wrap ? TextWrapping.Wrap : TextWrapping.NoWrap, TextTrimming = wrap ? TextTrimming.None : TextTrimming.CharacterEllipsis, VerticalAlignment = VerticalAlignment.Center };
        t.Classes.AddRange(classes.Split(' ', StringSplitOptions.RemoveEmptyEntries));
        if (color is not null) t.Foreground = color;
        return t;
    }

    public static TextBlock Mono(string? text, double size = 12, IBrush? color = null) =>
        new() { Text = text, FontFamily = Palette.Mono, FontSize = size, Foreground = color ?? Palette.InkSubtle, VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis };

    public static StackPanel Column(double gap, params Control?[] children) => Fill(new StackPanel { Spacing = gap }, children);
    /// <summary>Side by side. Where that is too wide, the texts in it get shorter or wrap.</summary>
    public static StackPanel Row(double gap, params Control?[] children) => Fill(new Line { Spacing = gap }, children);

    /// <summary>The first takes the space that is left, the others sit at the end.</summary>
    public static Grid Spread(Control first, params Control?[] rest)
    {
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("*,Auto"), ColumnSpacing = 12 };
        g.Children.Add(first);
        var end = Row(6, rest);
        end.VerticalAlignment = VerticalAlignment.Center;
        Grid.SetColumn(end, 1);
        g.Children.Add(end);
        return g;
    }

    public static T Fill<T>(T panel, params Control?[] children) where T : Panel
    {
        foreach (var c in children) if (c is not null) panel.Children.Add(c);
        return panel;
    }

    public static Border Card(Control content, string classes = "card")
    {
        var b = new Border { Child = content };
        b.Classes.AddRange(classes.Split(' '));
        return b;
    }

    /// <summary>A card that does something when clicked or chosen with the keyboard.</summary>
    public static Border Clickable(Border card, string name, Action action)
    {
        card.Classes.Add("click");
        card.Focusable = true;
        AutomationProperties.SetName(card, name);
        card.Tapped += (_, e) =>
        {
            if (e.Handled) return;
            e.Handled = true;
            action();
        };
        card.KeyDown += (_, e) =>
        {
            if (e.Source != card || e.Key is not (Key.Enter or Key.Space)) return;
            e.Handled = true;
            action();
        };
        return card;
    }

    public static Border Badge(string text, IBrush? color = null) => Card(Label(text, "small", color ?? Palette.InkMuted), "badge");

    public static Ellipse Dot(IBrush color, double size = 8) => new() { Width = size, Height = size, Fill = color, VerticalAlignment = VerticalAlignment.Center };

    public static Button Button(string text, Action action, string classes = "", string? icon = null)
    {
        var b = new Button { Content = icon is null ? text : Row(8, Icon(icon, 16), new TextBlock { Text = text }) };
        AutomationProperties.SetName(b, text);
        b.Classes.AddRange(classes.Split(' ', StringSplitOptions.RemoveEmptyEntries));
        b.Click += (_, e) =>
        {
            e.Handled = true;
            action();
        };
        return b;
    }

    /// <summary>Has a button without an icon say something else.</summary>
    public static void Say(Button b, string text)
    {
        b.Content = text;
        AutomationProperties.SetName(b, text);
    }

    public static Button IconButton(string icon, string name, Action action)
    {
        var b = Button("", action, "icon");
        b.Content = Icon(icon, 16);
        // A tap must not reach the card behind it.
        b.Tapped += (_, e) => e.Handled = true;
        AutomationProperties.SetName(b, name);
        ToolTip.SetTip(b, name);
        return b;
    }

    /// <summary>Takes the colour of the text around it.</summary>
    public static Path Icon(string data, double size)
    {
        var p = new Path { Data = Geometry.Parse(data), Width = size, Height = size, Stretch = Stretch.Uniform, StrokeThickness = size / 12, StrokeLineCap = PenLineCap.Round, StrokeJoin = PenLineJoin.Round };
        p[!Shape.StrokeProperty] = p[!Avalonia.Controls.Documents.TextElement.ForegroundProperty];
        return p;
    }

    public static Control Field(string label, Control input, string? hint = null)
    {
        AutomationProperties.SetName(input, label);
        input.HorizontalAlignment = HorizontalAlignment.Stretch;
        return Column(5, Label(label, "section"), input, hint is null ? null : Label(hint, "muted small", wrap: true));
    }

    public static TextBox Input(string? value, string? placeholder = null, bool secret = false) =>
        new() { Text = value ?? "", PlaceholderText = placeholder, PasswordChar = secret ? '•' : default };

    /// <summary>A setting: what it is on the left, how to change it on the right.</summary>
    public static Grid Setting(string title, string? about, params Control?[] controls) =>
        Spread(Column(2, Label(title, "", Palette.Ink), about is null ? null : Label(about, "muted small", wrap: true)), controls);

    public static ToggleSwitch Toggle(string name, bool on, Func<bool, Task> change)
    {
        var t = new ToggleSwitch { IsChecked = on, OnContent = null, OffContent = null };
        AutomationProperties.SetName(t, name);
        var setting = false;
        t.IsCheckedChanged += async (_, _) =>
        {
            if (setting) return;
            var want = t.IsChecked == true;
            t.IsEnabled = false;
            try { await change(want); }
            catch (Exception e) when (Sheet.Expected(e))
            {
                setting = true;
                t.IsChecked = !want;
                setting = false;
                Sheet.Say(t, "That did not work", Sheet.Explain(e));
            }
            finally { t.IsEnabled = true; }
        };
        return t;
    }

    public static ListBox Choice(IEnumerable<string> options, int selected, Action<int> chosen)
    {
        var l = new ListBox { ItemsSource = options.ToList(), SelectedIndex = selected, HorizontalAlignment = HorizontalAlignment.Left, ItemsPanel = new Avalonia.Controls.Templates.FuncTemplate<Panel?>(() => new StackPanel { Orientation = Orientation.Horizontal }) };
        l.Classes.Add("choice");
        l.SelectionChanged += (_, _) => { if (l.SelectedIndex >= 0) chosen(l.SelectedIndex); };
        return l;
    }

    /// <summary>Opens a link in the browser, never in this window.</summary>
    public static async void Browse(Visual from, string url)
    {
        if (TopLevel.GetTopLevel(from) is { } top && Uri.TryCreate(url, UriKind.Absolute, out var uri) && uri.Scheme is "http" or "https") await top.Launcher.LaunchUriAsync(uri);
    }
}

/// <summary>
/// A horizontal StackPanel that stays within its width. The plain one lets its children be
/// as wide as they like, so that a long text runs under whatever comes next to it.
/// </summary>
sealed class Line : StackPanel
{
    const double Least = 24;

    public Line() => Orientation = Orientation.Horizontal;

    protected override Type StyleKeyOverride => typeof(StackPanel);

    protected override Size MeasureOverride(Size availableSize)
    {
        var size = base.MeasureOverride(availableSize);
        var over = size.Width - availableSize.Width;
        if (!(over > 0.5)) return size;
        // Only texts give way, the longest first. Buttons, badges and signs stay whole.
        foreach (var c in Children.Where(c => c.IsVisible && c is TextBlock or Panel).OrderByDescending(c => c.DesiredSize.Width).ToList())
        {
            var was = c.DesiredSize.Width;
            c.Measure(availableSize.WithWidth(Math.Max(Least, was - over)));
            over -= was - c.DesiredSize.Width;
            if (over <= 0.5) break;
        }
        return new Size(availableSize.Width + Math.Max(0, over), Children.Where(c => c.IsVisible).Max(c => c.DesiredSize.Height));
    }
}

/// <summary>Files of this computer, chosen in the dialog of Windows.</summary>
public static class Files
{
    public static async Task<List<string>> Pick(Visual from, string title, bool several, params string[] endings)
    {
        if (TopLevel.GetTopLevel(from)?.StorageProvider is not { CanOpen: true } files) return [];
        List<FilePickerFileType> kinds = endings.Length == 0 ? [] : [new(title) { Patterns = endings }];
        var chosen = await files.OpenFilePickerAsync(new FilePickerOpenOptions { Title = title, AllowMultiple = several, FileTypeFilter = [.. kinds, FilePickerFileTypes.All] });
        return [.. chosen.Select(f => f.TryGetLocalPath()).OfType<string>()];
    }
}

/// <summary>A card with a class of its own. It is styled like any other.</summary>
public abstract class Card : Border
{
    protected override Type StyleKeyOverride => typeof(Border);

    protected Card() => Classes.Add("card");
}

/// <summary>Icons drawn like those of Lucide (lucide.dev, ISC licence), 24 by 24.</summary>
public static class Icons
{
    public const string
        Overview = "M4 3h5a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM15 3h5a1 1 0 0 1 1 1v3a1 1 0 0 1-1 1h-5a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM15 12h5a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-5a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1zM4 16h5a1 1 0 0 1 1 1v3a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-3a1 1 0 0 1 1-1z",
        Machines = "M4 2h16a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM4 14h16a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-4a2 2 0 0 1 2-2zM6 6h.01M6 18h.01",
        Services = "M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20zM12 2a14.5 14.5 0 0 0 0 20a14.5 14.5 0 0 0 0-20M2 12h20",
        Reliability = "M22 12h-2.5a2 2 0 0 0-1.9 1.5l-2.4 8.3a.25.25 0 0 1-.5 0L9.2 2.2a.25.25 0 0 0-.5 0l-2.3 8.3A2 2 0 0 1 4.5 12H2",
        Phone = "M7 2h10a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM12 18h.01",
        Settings = "M21 4h-7M10 4H3M21 12h-9M8 12H3M21 20h-5M12 20H3M14 2v4M8 10v4M16 18v4",
        Play = "M6 4.5v15a1 1 0 0 0 1.5.9l12.5-7.5a1 1 0 0 0 0-1.8L7.5 3.6a1 1 0 0 0-1.5.9z", Pause = "M7 4h2a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1zM15 4h2a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-2a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1z",
        Checks = "M20 13c0 5-3.5 7.5-7.7 9a1 1 0 0 1-.7 0C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.2-2.7a1.2 1.2 0 0 1 1.6 0C14.5 3.8 17 5 19 5a1 1 0 0 1 1 1zM9 12l2 2l4-4",
        Again = "M3 12a9 9 0 0 1 9-9a9.8 9.8 0 0 1 6.7 2.7L21 8M21 3v5h-5M21 12a9 9 0 0 1-9 9a9.8 9.8 0 0 1-6.7-2.7L3 16M8 16H3v5",
        Add = "M5 12h14M12 5v14", Search = "M11 3a8 8 0 1 0 0 16a8 8 0 1 0 0-16zM21 21l-4.3-4.3", Out = "M15 3h6v6M10 14L21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6",
        Edit = "M21.2 6.8a2.8 2.8 0 0 0-4-4L3.8 16.2a2 2 0 0 0-.5.8L2 21.4a.5.5 0 0 0 .6.6l4.4-1.3a2 2 0 0 0 .8-.5zM15 5l4 4",
        Up = "M5 12l7-7l7 7M12 19V5", Down = "M12 5v14M19 12l-7 7l-7-7", Close = "M18 6L6 18M6 6l12 12",
        Key = "M15.5 7.5l2.3 2.3a1 1 0 0 0 1.4 0l2.1-2.1a1 1 0 0 0 0-1.4L19 4M21 2l-9.6 9.6M7.5 10a5.5 5.5 0 1 0 0 11a5.5 5.5 0 1 0 0-11z",
        Copy = "M10 8h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H10a2 2 0 0 1-2-2V10a2 2 0 0 1 2-2zM4 16a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2",
        Stop = "M7 5h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z",
        Log = "M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8zM14 2v6h6M16 13H8M16 17H8M10 9H8",
        Container = "M21 8a2 2 0 0 0-1-1.7l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.7l7 4a2 2 0 0 0 2 0l7-4a2 2 0 0 0 1-1.7zM3.3 7L12 12l8.7-5M12 22V12",
        Program = "M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM2 9h20M6 6.5h.01M9 6.5h.01",
        Find = "M3 7V5a2 2 0 0 1 2-2h2M17 3h2a2 2 0 0 1 2 2v2M21 17v2a2 2 0 0 1-2 2h-2M7 21H5a2 2 0 0 1-2-2v-2M12 9a3 3 0 1 0 0 6a3 3 0 1 0 0-6z";
}
