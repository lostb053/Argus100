using Argus.Desktop.Controls;
using Avalonia.Controls;

namespace Argus.Desktop.Pages;

/// <summary>How often each route to a machine fails.</summary>
public sealed class Connections : Page
{
    static readonly TimeSpan Every = TimeSpan.FromMinutes(1);

    readonly StackPanel list = new() { Spacing = 14 };
    readonly TextBlock note = Ui.Label("", "muted", wrap: true);
    readonly ContentControl choice = new();
    Reliability? report;
    DateTime readAt;
    int window;

    public Connections(Session session)
        : base(session) => Show(Ui.Column(18, Header("Connections", choice), note, list));

    public override void Refresh()
    {
        if (DateTime.UtcNow - readAt < Every)
            return;
        readAt = DateTime.UtcNow;
        _ = Read();
    }

    async Task Read()
    {
        try
        {
            report = await Session.Client.Get("/v1/reliability", Json.Default.Reliability);
            var windows = report.Hosts.FirstOrDefault()?.Windows ?? [];
            if (choice.Content is null && windows.Count > 0)
                choice.Content = Ui.Choice(
                    windows.Select(w =>
                        w.Name switch
                        {
                            "24h" => "Day",
                            "7d" => "Week",
                            "30d" => "Month",
                            var x => x,
                        }
                    ),
                    window,
                    i =>
                    {
                        window = i;
                        Draw();
                    }
                );
            Draw();
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            note.Text = Sheet.Explain(e);
        }
    }

    void Draw()
    {
        if (report is null)
            return;
        note.Text = "Every poll of every machine is logged, so you can see whether it was the network, SSH or the machine itself.";
        list.Children.Clear();
        foreach (var r in report.Hosts)
            list.Children.Add(Route(r));
    }

    Border Route(RouteReport r)
    {
        var w = r.Windows[Math.Min(window, r.Windows.Count - 1)];
        var good = Palette.ForLevel(w.Level ?? "unknown");
        var facts = new Tiles { MinTile = 130, Gap = 18 };
        void Fact(string value, string label, Avalonia.Media.IBrush? colour = null) =>
            facts.Children.Add(Ui.Column(0, Ui.Label(value, "big", colour), Ui.Label(label, "muted small")));
        Fact(w.Polls == 0 ? "–" : Text.Share(w.SuccessPercent / 100), "polls that worked", w.Polls == 0 ? null : good);
        Fact(w.Outages.ToString(System.Globalization.CultureInfo.CurrentCulture), w.Outages == 1 ? "outage" : "outages");
        Fact(w.DowntimeSec == 0 ? "none" : Text.Duration(w.DowntimeSec), "downtime");
        Fact(w.MedianMs + " ms", "typical answer");
        Fact(w.P95Ms + " ms", "slowest 5%");
        if (r.Source == "ssh")
            Fact(w.RecoveredDrops.ToString(System.Globalization.CultureInfo.CurrentCulture), "drops it recovered from");

        var kinds = w.FailuresByKind is { Count: > 0 } k
            ? string.Join("  ·  ", k.OrderByDescending(x => x.Value).Select(x => $"{x.Key.Replace('_', ' ')} {x.Value}"))
            : null;
        var outages = Ui.Column(6);
        foreach (var o in (r.Outages ?? []).Take(5))
        {
            var row = Ui.Row(
                12,
                Ui.Dot(o.Ongoing ? Palette.Red : Palette.InkTertiary, 7),
                Ui.Mono(o.Start.ToLocalTime().ToString("d MMM HH:mm", System.Globalization.CultureInfo.CurrentCulture)),
                Ui.Label(o.Ongoing ? "since then" : Text.Duration(o.DurationSec), "", Palette.InkMuted),
                Ui.Label(o.Kind.Replace('_', ' '), "muted")
            );
            ToolTip.SetTip(row, o.Error);
            outages.Children.Add(row);
        }
        return Ui.Card(
            Ui.Column(
                16,
                Ui.Row(
                    10,
                    Ui.Label(r.Name, "heading"),
                    Ui.Badge(
                        r.Source switch
                        {
                            "ssh" => "SSH",
                            "agent" => "Agent",
                            "local" => "This computer",
                            var x => x,
                        }
                    )
                ),
                facts,
                kinds is null
                    ? null
                    : Ui.Label(
                        "Failures: " + kinds + (w.OnlyThisRoute > 0 ? $"  ·  {w.OnlyThisRoute} while the other route worked" : ""),
                        "muted small",
                        wrap: true
                    ),
                outages.Children.Count == 0 ? null : Ui.Column(8, Ui.Label("Latest outages", "section"), outages)
            )
        );
    }
}
