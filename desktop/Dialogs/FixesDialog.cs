using Argus.Desktop.Controls;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Threading;

namespace Argus.Desktop.Dialogs;

/// <summary>What the agent can start again, how it would do that, and what it still needs for the rest.</summary>
static class FixesDialog
{
    /// <param name="found">Called with what there is after another look.</param>
    public static void Open(Control from, Session session, FixList list, Action<FixList> found)
    {
        Sheet? sheet = null;
        Button? again = null;
        var looking = new Pulse { IsVisible = false };
        looking.Show("ok", Beat.Waking);
        again = Ui.Button("Look again", () => _ = Look(), icon: Icons.Again);
        sheet = Sheet.Open(from, "What Argus can start", Body(list), extra: Ui.Row(12, again, looking), width: 600);

        async Task Look()
        {
            (again!.IsEnabled, looking.IsVisible) = (false, true);
            try
            {
                var now = await session.Client.Do(HttpMethod.Post, "/v1/fixes/find", Json.Default.FixList);
                sheet!.Replace(Body(now));
                found(now);
            }
            catch (Exception e) when (Sheet.Expected(e)) { sheet!.Replace(Ui.Label(Sheet.Explain(e), "", Palette.Red, wrap: true)); }
            (again.IsEnabled, looking.IsVisible) = (true, false);
        }
    }

    static StackPanel Body(FixList list)
    {
        var rows = list.Fixes.OrderBy(f => f.Ready ? 0 : f.Denied ? 1 : 2).Select(Row).ToArray();
        return Ui.Column(18,
            Ui.Label("Argus finds out by itself how things run while they are well, and does nothing until somebody asks for it, or switches on for a service that it starts again by itself. Click a service to say how it runs yourself.", "muted", wrap: true),
            Ui.Column(10, [.. list.Allow.Select(Ask)]) is { Children.Count: > 0 } asked ? asked : null,
            rows.Length > 0 ? Ui.Column(12, rows) : Ui.Label("There is nothing to start yet. Add a service, or switch on a machine's containers.", "muted", wrap: true));
    }

    static Grid Row(Fix f)
    {
        var dot = Ui.Dot(f.Ready ? Palette.Green : f.Denied ? Palette.Amber : Palette.InkTertiary, 7);
        (dot.VerticalAlignment, dot.Margin) = (VerticalAlignment.Top, new Thickness(0, 7, 0, 0));
        var does = string.IsNullOrEmpty(f.Does) ? null : Ui.Mono(f.Does, 12);
        ToolTip.SetTip(does ?? (Control)dot, f.Does);
        var words = Ui.Column(2, Ui.Label(f.Name, "", Palette.Ink), does, string.IsNullOrEmpty(f.Note) ? null : Ui.Label(f.Note, "muted small", wrap: true));
        var host = Ui.Label(f.Host, "muted small");
        host.VerticalAlignment = VerticalAlignment.Top;
        host.Margin = new Thickness(0, 2, 0, 0);
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,*,Auto"), ColumnSpacing = 12 };
        Grid.SetColumn(words, 1);
        Grid.SetColumn(host, 2);
        g.Children.AddRange([dot, words, host]);
        return g;
    }

    // Nothing is set up behind anyone's back: the command is there to be read, and run by hand.
    internal static Border Ask(Allow a)
    {
        var command = new SelectableTextBlock { Text = a.Command, FontFamily = Palette.Mono, FontSize = 12, Foreground = Palette.InkMuted, TextWrapping = TextWrapping.Wrap };
        var paper = new Border { Background = Palette.Canvas, BorderBrush = Palette.Hairline, BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(8), Padding = new Thickness(12, 9), Child = command };
        Button copy = null!;
        copy = Ui.Button("Copy", async () =>
        {
            if (TopLevel.GetTopLevel(copy)?.Clipboard is not { } clipboard) return;
            await Avalonia.Input.Platform.ClipboardExtensions.SetTextAsync(clipboard, a.Command);
            copy.Content = "Copied";
            DispatcherTimer.RunOnce(() => copy.Content = "Copy", TimeSpan.FromSeconds(2));
        }, "small");
        var card = Ui.Card(Ui.Column(10,
            Ui.Spread(Ui.Column(2, Ui.Label(a.Host + " has to allow it once", "", Palette.Ink),
                Ui.Label(a.Windows ? "Run this there, in a terminal as administrator. It allows only this." : "Run this there. It allows exactly these restarts and nothing else.", "muted small", wrap: true)), copy),
            paper));
        (card.Background, card.Padding) = (Palette.AmberTint, new Thickness(14, 12));
        return card;
    }
}
