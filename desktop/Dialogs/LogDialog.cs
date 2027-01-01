using System.Text.RegularExpressions;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Threading;

namespace Argus.Desktop.Dialogs;

/// <summary>The end of a service's logs, which goes on while it is open.</summary>
sealed class LogDialog : UserControl
{
    static readonly TimeSpan Every = TimeSpan.FromSeconds(5);

    readonly Session session;
    readonly string id;
    readonly List<LogName> logs;

    // A pattern that takes longer than this for one line would freeze the window.
    static readonly TimeSpan Patience = TimeSpan.FromMilliseconds(100);

    readonly LogPaper text = new()
    {
        FontFamily = Palette.Mono,
        FontSize = 12,
        LineHeight = 20,
        Padding = new Thickness(14, 0),
        Foreground = Palette.InkMuted,
        TextWrapping = TextWrapping.Wrap,
    };
    readonly ScrollViewer paper;
    readonly TextBox search = Ui.Input("", "Only lines with");
    readonly TextBlock count = Ui.Label("", "muted small");
    readonly Button pattern;
    bool patterns;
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
            (chosen, said) = (i, "");
            text.Say("");
            _ = Read(true);
        });
        tabs.IsVisible = logs.Count > 1;
        search.Width = 240;
        count.VerticalAlignment = VerticalAlignment.Center;
        pattern = Ui.Button(".*", () =>
        {
            patterns = !patterns;
            pattern!.Classes.Set("primary", patterns);
            search.PlaceholderText = patterns ? "Lines that match, like 5\\d\\d|timeout" : "Only lines with";
            Show(true);
        });
        pattern.FontFamily = Palette.Mono;
        AutomationProperties.SetName(pattern, "Regular expression");
        ToolTip.SetTip(pattern, "Search with a regular expression");
        AutomationProperties.SetName(search, "Only lines with");
        search.TextChanged += (_, _) => Show(true);
        AutomationProperties.SetName(text, "Log");
        Content = Ui.Column(
            12,
            Ui.Spread(tabs, count, search, pattern),
            new Border
            {
                Child = paper,
                Background = Palette.Canvas,
                BorderBrush = Palette.Hairline,
                BorderThickness = new Thickness(1),
                CornerRadius = new CornerRadius(10),
                Padding = new Thickness(0, 10),
                ClipToBounds = true,
            }
        );
        timer = new DispatcherTimer(Every, DispatcherPriority.Background, (_, _) => _ = Read(false));
    }

    public static async void Open(Control from, Session session, string id)
    {
        if (session.Catalog?.Services.Find(s => s.Id == id) is not { } service)
            return;
        try
        {
            var c = await session.Client.Get("/v1/controls/" + id, Json.Default.Controlled);
            if (c.Logs.Count == 0)
            {
                Sheet? none = null;
                none = Sheet.Open(
                    from,
                    $"No log of {service.Name} yet",
                    Ui.Label("Say which files it writes its log to. Argus suggests those that it finds.", "muted", wrap: true),
                    extra: Ui.Button(
                        "Choose logs",
                        () =>
                        {
                            none!.Close();
                            RunsDialog.Open(from, session, service, c, _ => Open(from, session, id));
                        },
                        "primary"
                    )
                );
                return;
            }
            var dialog = new LogDialog(session, id, c.Logs);
            var sheet = Sheet.Open(from, $"Logs of {service.Name}", dialog, width: 920);
            sheet.Closed = dialog.timer.Stop;
            dialog.timer.Start();
            await dialog.Read(true);
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            Sheet.Say(from, "That did not work", Sheet.Explain(e));
        }
    }

    async Task Read(bool first)
    {
        if (asking)
            return;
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
            if (which == chosen)
            {
                (said, count.Text) = ("", "");
                text.Say(Sheet.Explain(e));
            }
        }
        finally
        {
            asking = false;
        }
        if (which != chosen)
            await Read(true); // another one was chosen meanwhile
    }

    // Somebody who reads further up stays there.
    void Show(bool toEnd)
    {
        toEnd |= paper.Offset.Y >= paper.Extent.Height - paper.Viewport.Height - 30;
        var want = (search.Text ?? "").Trim();
        count.Text = "";
        if (said.Length == 0)
        {
            text.Say("There is nothing in it yet.");
            return;
        }
        try
        {
            var wanted = want.Length == 0 ? null : new Regex(patterns ? want : Regex.Escape(want), RegexOptions.IgnoreCase, Patience);
            var all = said.TrimEnd('\n').Split('\n');
            var lines = wanted is null ? all : [.. all.Where(l => wanted.IsMatch(l))];
            if (lines.Length == 0)
                text.Say("No line has that.");
            else
                text.Show(lines, wanted);
            if (wanted is not null)
                count.Text = $"{Text.Plain(lines.Length)} of {Text.Count(all.Length, "line")}";
        }
        catch (RegexParseException)
        {
            text.Say("That isn't a complete regular expression yet.");
        }
        catch (RegexMatchTimeoutException)
        {
            text.Say("That regular expression takes too long. Try a simpler one.");
        }
        if (toEnd)
            Dispatcher.UIThread.Post(paper.ScrollToEnd, DispatcherPriority.Loaded);
    }
}
