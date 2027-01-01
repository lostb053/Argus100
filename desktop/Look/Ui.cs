using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Controls.Shapes;
using Avalonia.Input;
using Avalonia.Layout;
using Avalonia.Media;
using Path = Avalonia.Controls.Shapes.Path;

namespace Argus.Desktop;

/// <summary>Short ways to build the views.</summary>
public static class Ui
{
    /// <param name="classes">Styles from App.axaml, such as "muted small".</param>
    public static TextBlock Label(string? text, string classes = "", IBrush? color = null, bool wrap = false)
    {
        var t = new TextBlock
        {
            Text = text,
            TextWrapping = wrap ? TextWrapping.Wrap : TextWrapping.NoWrap,
            TextTrimming = wrap ? TextTrimming.None : TextTrimming.CharacterEllipsis,
            VerticalAlignment = VerticalAlignment.Center,
        };
        t.Classes.AddRange(classes.Split(' ', StringSplitOptions.RemoveEmptyEntries));
        if (color is not null)
            t.Foreground = color;
        return t;
    }

    public static TextBlock Mono(string? text, double size = 12, IBrush? color = null) =>
        new()
        {
            Text = text,
            FontFamily = Palette.Mono,
            FontSize = size,
            Foreground = color ?? Palette.InkSubtle,
            VerticalAlignment = VerticalAlignment.Center,
            TextTrimming = TextTrimming.CharacterEllipsis,
        };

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

    public static T Fill<T>(T panel, params Control?[] children)
        where T : Panel
    {
        foreach (var c in children)
            if (c is not null)
                panel.Children.Add(c);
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
            if (e.Handled)
                return;
            e.Handled = true;
            action();
        };
        card.KeyDown += (_, e) =>
        {
            if (e.Source != card || e.Key is not (Key.Enter or Key.Space))
                return;
            e.Handled = true;
            action();
        };
        return card;
    }

    public static Border Badge(string text, IBrush? color = null) => Card(Label(text, "small", color ?? Palette.InkMuted), "badge");

    public static Ellipse Dot(IBrush color, double size = 8) =>
        new()
        {
            Width = size,
            Height = size,
            Fill = color,
            VerticalAlignment = VerticalAlignment.Center,
        };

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
        var p = new Path
        {
            Data = Geometry.Parse(data),
            Width = size,
            Height = size,
            Stretch = Stretch.Uniform,
            StrokeThickness = size / 12,
            StrokeLineCap = PenLineCap.Round,
            StrokeJoin = PenLineJoin.Round,
        };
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
        new()
        {
            Text = value ?? "",
            PlaceholderText = placeholder,
            PasswordChar = secret ? '•' : default,
        };

    /// <summary>A setting: what it is on the left, how to change it on the right.</summary>
    public static Grid Setting(string title, string? about, params Control?[] controls) =>
        Spread(Column(2, Label(title, "", Palette.Ink), about is null ? null : Label(about, "muted small", wrap: true)), controls);

    public static ToggleSwitch Toggle(string name, bool on, Func<bool, Task> change)
    {
        var t = new ToggleSwitch
        {
            IsChecked = on,
            OnContent = null,
            OffContent = null,
        };
        AutomationProperties.SetName(t, name);
        var setting = false;
        t.IsCheckedChanged += async (_, _) =>
        {
            if (setting)
                return;
            var want = t.IsChecked == true;
            t.IsEnabled = false;
            try
            {
                await change(want);
            }
            catch (Exception e) when (Sheet.Expected(e))
            {
                setting = true;
                t.IsChecked = !want;
                setting = false;
                Sheet.Say(t, "That did not work", Sheet.Explain(e));
            }
            finally
            {
                t.IsEnabled = true;
            }
        };
        return t;
    }

    public static ListBox Choice(IEnumerable<string> options, int selected, Action<int> chosen)
    {
        var l = new ListBox
        {
            ItemsSource = options.ToList(),
            SelectedIndex = selected,
            HorizontalAlignment = HorizontalAlignment.Left,
            ItemsPanel = new Avalonia.Controls.Templates.FuncTemplate<Panel?>(() => new StackPanel { Orientation = Orientation.Horizontal }),
        };
        l.Classes.Add("choice");
        l.SelectionChanged += (_, _) =>
        {
            if (l.SelectedIndex >= 0)
                chosen(l.SelectedIndex);
        };
        return l;
    }

    /// <summary>Opens a link in the browser, never in this window.</summary>
    public static async void Browse(Visual from, string url)
    {
        if (TopLevel.GetTopLevel(from) is { } top && Uri.TryCreate(url, UriKind.Absolute, out var uri) && uri.Scheme is "http" or "https")
            await top.Launcher.LaunchUriAsync(uri);
    }
}

/// <summary>A card with a class of its own. It is styled like any other.</summary>
public abstract class Card : Border
{
    protected override Type StyleKeyOverride => typeof(Border);

    protected Card() => Classes.Add("card");
}
