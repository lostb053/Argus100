using System.Globalization;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.Documents;
using Avalonia.Media;

namespace Argus.Desktop.Dialogs;

/// <summary>What changed in each version, from the notes of the releases on GitHub.</summary>
static class ChangelogDialog
{
    /// <summary>Keeps long text clear of the scroll bar.</summary>
    public static readonly Thickness BesideTheBar = new(0, 0, 14, 0);

    public static async void Open(Control from, Session session)
    {
        var sheet = Sheet.Open(from, "Changelog", Ui.Label("Asking GitHub…", "muted"), width: 640);
        try
        {
            var log = await session.Client.Get("/v1/changelog", Json.Default.Changelog);
            var versions = Ui.Column(26, [.. log.Releases.Select(r => Version(r, log.Current))]);
            versions.Margin = BesideTheBar;
            sheet.Replace(log.Releases.Count == 0 ? Ui.Label("There is no release yet.", "muted") : versions);
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            sheet.Replace(Ui.Label(Sheet.Explain(e), "", Palette.Red, wrap: true));
        }
    }

    static StackPanel Version(ReleaseNotes r, string current)
    {
        var badge =
            r.Newer ? Ui.Badge("New", Palette.Sky)
            : r.Version == current ? Ui.Badge("Installed", Palette.Green)
            : null;
        var title = Ui.Label(r.Version, "heading");
        title.FontSize = 18;
        var blocks = Markdown.Blocks(r.Notes);
        var notes = blocks.Count == 0 ? [Ui.Label("Nothing was written about this version.", "muted")] : blocks.Select(Show);
        return Ui.Column(
            7,
            [
                Ui.Spread(Ui.Row(10, title, badge), Ui.Label(r.Published.ToLocalTime().ToString("d MMMM yyyy", CultureInfo.InvariantCulture), "muted small")),
                .. notes,
            ]
        );
    }

    /// <summary>A piece of the notes, or of the privacy policy.</summary>
    public static Control Show(Block b)
    {
        if (b.Kind == BlockKind.Heading)
        {
            var heading = Ui.Label(b.Text, "", Palette.Ink, wrap: true);
            heading.FontWeight = FontWeight.SemiBold;
            heading.Margin = new Thickness(0, 6, 0, 0);
            return heading;
        }
        var text = Ui.Label(null, "", Palette.InkMuted, wrap: true);
        text.LineHeight = 21;
        text.Inlines = [.. Markdown.Spans(b.Text).Select(Inline)];
        if (b.Kind == BlockKind.Text)
            return text;
        var row = new Grid { ColumnDefinitions = new ColumnDefinitions("16,*"), Margin = new Thickness(b.Depth * 16, 0, 0, 0) };
        var dot = Ui.Dot(Palette.InkTertiary, 5);
        dot.Margin = new Thickness(2, 8, 0, 0);
        dot.VerticalAlignment = Avalonia.Layout.VerticalAlignment.Top;
        dot.HorizontalAlignment = Avalonia.Layout.HorizontalAlignment.Left;
        Grid.SetColumn(text, 1);
        return Ui.Fill(row, dot, text);
    }

    static Run Inline(Marked s) =>
        s.Kind switch
        {
            SpanKind.Bold => new Run(s.Text) { Foreground = Palette.Ink, FontWeight = FontWeight.SemiBold },
            SpanKind.Code => new Run(s.Text) { FontFamily = Palette.Mono, FontSize = 13 },
            _ => new Run(s.Text),
        };
}
