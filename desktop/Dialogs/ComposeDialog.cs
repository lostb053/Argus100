using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Layout;

namespace Argus.Desktop.Dialogs;

/// <summary>Reads from a Compose file which container each service runs in, and where its logs are.</summary>
static class ComposeDialog
{
    public static async void Open(Control from, Session session)
    {
        try
        {
            Choose(from, session, await session.Client.Get("/v1/compose", Json.Default.Composes));
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            Sheet.Say(from, "That did not work", Sheet.Explain(e));
        }
    }

    static void Choose(Control from, Session session, Composes known)
    {
        if (known.Machines.Count == 0)
        {
            Sheet.Say(from, "Fill in from a Compose file", "The agent can't read files on any machine right now.");
            return;
        }
        var path = Ui.Input(known.Files.FirstOrDefault()?.Path, "The whole path of the file");
        var machine = new ComboBox
        {
            ItemsSource = known.Machines.Select(m => m.Name).ToList(),
            SelectedIndex = Math.Max(0, known.Machines.FindIndex(m => known.Files.Count > 0 ? m.Name == known.Files[0].Machine : m.Local)),
        };
        var browse = Ui.Button("Browse…", async () =>
        {
            if (await Files.Pick(from, "Compose files", false, "*.yml", "*.yaml") is [var file, ..])
                path.Text = file;
        });
        browse.VerticalAlignment = VerticalAlignment.Bottom;
        machine.SelectionChanged += (_, _) => browse.IsVisible = known.Machines[machine.SelectedIndex].Local;
        browse.IsVisible = known.Machines[machine.SelectedIndex].Local;
        var files = Ui.Column(
            6,
            [
                .. known.Files.Select(f =>
                    Ui.Clickable(
                        Ui.Card(
                            Ui.Row(10, Ui.Mono(f.Path, 12, Palette.InkMuted), known.Machines.Count > 1 ? Ui.Label(f.Machine, "muted small") : null),
                            "badge"
                        ),
                        f.Path,
                        () => (machine.SelectedIndex, path.Text) = (known.Machines.FindIndex(m => m.Name == f.Machine), f.Path)
                    )
                ),
            ]
        );
        var place = new Grid { ColumnDefinitions = new ColumnDefinitions("*,Auto"), ColumnSpacing = 8 };
        Grid.SetColumn(browse, 1);
        place.Children.AddRange([Ui.Field("File", path), browse]);
        Sheet.Open(
            from,
            "Fill in from a Compose file",
            Ui.Column(
                16,
                Ui.Label(
                    "Argus finds the container of each service in it, and its logs in the folders that the container uses. You see all of that before anything is saved.",
                    "muted",
                    wrap: true
                ),
                known.Files.Count > 1 ? Ui.Column(6, Ui.Label("Known from your containers", "section"), files) : null,
                known.Machines.Count > 1 ? Ui.Field("On", machine) : null,
                place
            ),
            "Read it",
            async () =>
            {
                var file = new ComposeFile(known.Machines[machine.SelectedIndex].Name, (path.Text ?? "").Trim().Trim('"'));
                Match(from, session, await session.Client.Do(HttpMethod.Post, "/v1/compose", file, Json.Default.ComposeFile, Json.Default.Composed));
                return true;
            },
            width: 560
        );
    }

    // The matches are only suggestions: every entry can be given another service, or none.
    static void Match(Control from, Session session, Composed read)
    {
        List<LogName> services = [new("", "Not a service of mine"), .. read.Services];
        var boxes = new List<(ComposeRow Row, ComboBox Box)>();
        var rows = Ui.Column(14);
        foreach (var r in read.Rows.OrderBy(r => string.IsNullOrEmpty(r.Service)))
        {
            var box = new ComboBox
            {
                ItemsSource = services.Select(s => s.Name).ToList(),
                SelectedIndex = Math.Max(0, services.FindIndex(s => s.Id == (r.Service ?? ""))),
                HorizontalAlignment = HorizontalAlignment.Stretch,
                VerticalAlignment = VerticalAlignment.Center,
            };
            AutomationProperties.SetName(box, "Service of " + r.Entry);
            var about = Ui.Label(
                string.Join(
                    "  ·  ",
                    new[]
                    {
                        r.Container,
                        r.Ports.Count > 0 ? "port " + string.Join(", ", r.Ports.Take(3)) : null,
                        r.Logs.Count > 0 ? Text.Count(r.Logs.Count, "log") : null,
                        r.Set ? "set already" : null,
                    }.Where(x => x is not null)
                ),
                "muted small"
            );
            ToolTip.SetTip(about, r.Logs.Count > 0 ? string.Join('\n', r.Logs) : r.Image);
            var g = new Grid { ColumnDefinitions = new ColumnDefinitions("*,220"), ColumnSpacing = 14 };
            Grid.SetColumn(box, 1);
            g.Children.AddRange([Ui.Column(2, Ui.Label(r.Entry, "", Palette.Ink), about), box]);
            rows.Children.Add(g);
            boxes.Add((r, box));
        }
        Sheet.Open(
            from,
            "Which container is which service?",
            Ui.Column(
                16,
                Ui.Label("What Argus wasn't sure about is left open. What you set by hand before stays, unless you choose it here.", "muted", wrap: true),
                rows
            ),
            "Save",
            async () =>
            {
                List<ComposeMatch> matches =
                [
                    .. boxes.Where(b => b.Box.SelectedIndex > 0).Select(b => new ComposeMatch(b.Row.Entry, services[b.Box.SelectedIndex].Id)),
                ];
                if (matches.GroupBy(m => m.Service).FirstOrDefault(g => g.Count() > 1) is { } twice)
                    throw new AgentException($"{services.Find(s => s.Id == twice.Key)!.Name} is chosen twice. A service runs in one container.");
                await session.Client.Do(HttpMethod.Put, "/v1/compose", new UseCompose(read.Machine, read.Path, matches), Json.Default.UseCompose);
                await session.Refresh();
                Sheet.Say(from, "Saved", $"{Text.Count(matches.Count, "service")} can now be started, stopped and read here.");
                return true;
            },
            width: 600
        );
    }
}
