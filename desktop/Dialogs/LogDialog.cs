using System.Text.RegularExpressions;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Controls.Documents;
using Avalonia.Media;
using Avalonia.Threading;

namespace Argus.Desktop.Dialogs;

/// <summary>The end of a service's logs, which goes on while it is open.</summary>
sealed partial class LogDialog : UserControl
{
    static readonly TimeSpan Every = TimeSpan.FromSeconds(5);

    readonly Session session;
    readonly string id;
    readonly List<LogName> logs;
    readonly SelectableTextBlock text = new() { FontFamily = Palette.Mono, FontSize = 12, LineHeight = 18, Foreground = Palette.InkMuted, TextWrapping = TextWrapping.Wrap };
    readonly ScrollViewer paper;
    readonly TextBox search = Ui.Input("", "Only lines with");
    readonly DispatcherTimer timer;
    string said = "";
    int chosen;
    bool asking;

    LogDialog(Session session, string id, List<LogName> logs)
    {
        (this.session, this.id, this.logs) = (session, id, logs);
        paper = new ScrollViewer { Content = text, Height = 440 };
        var tabs = Ui.Choice(logs.Select(l => l.Name), 0, i =>
        {
            (chosen, said, text.Text) = (i, "", "");
            _ = Read(true);
        });
        tabs.IsVisible = logs.Count > 1;
        search.Width = 200;
        AutomationProperties.SetName(search, "Only lines with");
        search.TextChanged += (_, _) => Show(true);
        AutomationProperties.SetName(text, "Log");
        Content = Ui.Column(12, Ui.Spread(tabs, search),
            new Border { Child = paper, Background = Palette.Canvas, BorderBrush = Palette.Hairline, BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(10), Padding = new Thickness(14, 10) });
        timer = new DispatcherTimer(Every, DispatcherPriority.Background, (_, _) => _ = Read(false));
    }

    public static async void Open(Control from, Session session, string id)
    {
        if (session.Catalog?.Services.Find(s => s.Id == id) is not { } service) return;
        try
        {
            var c = await session.Client.Get("/v1/controls/" + id, Json.Default.Controlled);
            if (c.Logs.Count == 0)
            {
                Sheet? none = null;
                none = Sheet.Open(from, $"No log of {service.Name} yet", Ui.Label("Say which files it writes its log to. Argus suggests those that it finds.", "muted", wrap: true), extra: Ui.Button("Choose logs", () =>
                {
                    none!.Close();
                    RunsDialog.Open(from, session, service, c, _ => Open(from, session, id));
                }, "primary"));
                return;
            }
            var dialog = new LogDialog(session, id, c.Logs);
            var sheet = Sheet.Open(from, $"Logs of {service.Name}", dialog, width: 920);
            sheet.Closed = dialog.timer.Stop;
            dialog.timer.Start();
            await dialog.Read(true);
        }
        catch (Exception e) when (Sheet.Expected(e)) { Sheet.Say(from, "That did not work", Sheet.Explain(e)); }
    }

    async Task Read(bool first)
    {
        if (asking) return;
        asking = true;
        var which = chosen;
        try
        {
            var now = (await session.Client.Get($"/v1/controls/{id}/logs/{logs[which].Id}", Json.Default.LogText)).Text;
            if (which == chosen && (first || now != said))
            {
                said = now;
                Show(first);
            }
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            if (which == chosen) (said, text.Text) = ("", Sheet.Explain(e));
        }
        finally { asking = false; }
        if (which != chosen) await Read(true); // another one was chosen meanwhile
    }

    // Somebody who reads further up stays there.
    void Show(bool toEnd)
    {
        toEnd |= paper.Offset.Y >= paper.Extent.Height - paper.Viewport.Height - 30;
        var want = (search.Text ?? "").Trim();
        var lines = said.Split('\n').Where(l => want.Length == 0 || l.Contains(want, StringComparison.CurrentCultureIgnoreCase)).ToList();
        var inlines = new InlineCollection();
        foreach (var l in lines) inlines.Add(new Run(l + "\n") { Foreground = Colour(l) });
        if (said.Length == 0) inlines.Add(new Run("There is nothing in it yet."));
        else if (lines.Count == 0) inlines.Add(new Run("No line has that."));
        text.Inlines = inlines;
        if (toEnd) Dispatcher.UIThread.Post(paper.ScrollToEnd, DispatcherPriority.Loaded);
    }

    static IBrush Colour(string line) => Bad().IsMatch(line) ? Palette.Red : Worrying().IsMatch(line) ? Palette.Amber : Palette.InkMuted;

    [GeneratedRegex(@"\b(error|fatal|critical|panic|ERR|exception)\b", RegexOptions.IgnoreCase)]
    private static partial Regex Bad();

    [GeneratedRegex(@"\b(warn|warning|WRN)\b", RegexOptions.IgnoreCase)]
    private static partial Regex Worrying();
}
