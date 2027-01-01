using Argus.Desktop.Controls;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Controls.Primitives;
using Avalonia.Controls.Templates;
using Avalonia.Layout;

namespace Argus.Desktop.Dialogs;

/// <summary>Says how a service runs: as which program, service or container, and where its logs are.</summary>
static class RunsDialog
{
    static readonly (string Kind, string Name)[] Kinds =
    [
        ("", "Find out"),
        ("program", "Program"),
        ("windows", "Service"),
        ("systemd", "Service"),
        ("docker", "Container"),
    ];

    public static void Open(Control from, Session session, Service service, Controlled now, Action<Controlled> saved)
    {
        var body = Ui.Column(16, Ui.Label($"Looking around on {now.Host}…", "muted"));
        var looking = new Pulse { HorizontalAlignment = HorizontalAlignment.Stretch };
        looking.Show("ok", Beat.Waking);
        body.Children.Add(looking);
        Form? form = null;
        Sheet.Open(
            from,
            $"How {service.Name} runs",
            body,
            "Save",
            async () =>
            {
                if (form is null)
                    return false;
                saved(await session.Client.Do(HttpMethod.Put, "/v1/controls/" + service.Id, form.Read(), Json.Default.Choice, Json.Default.Controlled));
                await session.Refresh();
                return true;
            },
            width: 560
        );
        _ = Look();

        async Task Look()
        {
            Control next;
            try
            {
                var there = await session.Client.Get($"/v1/controls/{service.Id}/options", Json.Default.Candidates);
                next = form = new Form(now, there);
            }
            catch (Exception e) when (Sheet.Expected(e))
            {
                next = Ui.Label(Sheet.Explain(e), "", Palette.Red, wrap: true);
            }
            body.Children.Clear();
            body.Children.Add(next);
        }
    }

    sealed class Form : UserControl
    {
        readonly List<string> kinds;
        readonly Choice was;
        readonly TextBox path = Ui.Input("", @"Such as C:\ProgramData\Sonarr\bin\Sonarr.exe"),
            options = Ui.Input("", "As it was started before");
        readonly ComboBox services,
            containers;
        readonly StackPanel logs = new() { Spacing = 8 };
        readonly WrapPanel ideas = new() { ItemSpacing = 6, LineSpacing = 6 };
        readonly Candidates there;
        readonly bool local;
        int kind;

        public Form(Controlled now, Candidates there)
        {
            this.there = there;
            was = now.Choice;
            local = there.Kinds.Contains("program"); // only the agent's own computer can have any
            kinds = ["", .. there.Kinds];
            kind = Math.Max(0, kinds.IndexOf(was.Kind));
            services = Pick(there.Services, was.Kind is "windows" or "systemd" ? was : null);
            containers = Pick(there.Containers, was.Kind == "docker" ? was : null);
            (path.Text, options.Text) = (was.Path ?? there.Programs.Find(p => p.Fits)?.Path ?? "", was.Options ?? "");
            foreach (var l in was.Logs ?? [])
                Add(l);

            var found =
                now.Choice.Kind == "" && !string.IsNullOrEmpty(now.Kind)
                    ? $"Argus found out by itself: {now.Does}"
                    : "Argus finds out by itself while it runs, and looks again now and then.";
            var fitting = new WrapPanel { ItemSpacing = 6, LineSpacing = 6 };
            foreach (var p in there.Programs.Where(p => p.Fits && p.Path is not null).Take(4))
                fitting.Children.Add(Chip(p.Path!, p.Runs ? "runs now" : null, () => path.Text = p.Path));
            var browse = Ui.Button("Browse…", () => _ = Browse());
            browse.IsVisible = local;
            var parts = new Control[]
            {
                Ui.Label(found, "muted small", wrap: true),
                Ui.Column(
                    12,
                    Ui.Column(8, Beside(Ui.Field("The program's file", path), browse), fitting.Children.Count > 0 ? fitting : null),
                    Ui.Field("Started with", options, "Only needed if it takes options and Argus never saw it run.")
                ),
                Ui.Field("The service, closest first", services),
                Ui.Field("The container, closest first", containers),
            };
            var place = new ContentControl();
            Control Part() =>
                kinds[kind] switch
                {
                    "" => parts[0],
                    "program" => parts[1],
                    "docker" => parts[3],
                    _ => parts[2],
                };
            place.Content = Part();
            var choice = Ui.Choice(kinds.Select(k => Kinds.First(x => x.Kind == k).Name), kind, i =>
            {
                kind = i;
                place.Content = Part();
                Suggest();
            });
            var add = Ui.Button("Add a log", () => _ = AddLog(), "small", Icons.Add);
            Content = Ui.Column(
                18,
                Ui.Column(12, choice, place),
                Ui.Column(
                    10,
                    Ui.Spread(
                        Ui.Column(
                            2,
                            Ui.Label("Log files", "", Palette.Ink),
                            Ui.Label("A container brings its own log. A folder stands for the newest log in it.", "muted small", wrap: true)
                        ),
                        add
                    ),
                    logs,
                    ideas
                )
            );
            Suggest();
        }

        static Grid Beside(Control field, Button button)
        {
            var g = new Grid { ColumnDefinitions = new ColumnDefinitions("*,Auto"), ColumnSpacing = 8 };
            button.VerticalAlignment = VerticalAlignment.Bottom;
            Grid.SetColumn(button, 1);
            g.Children.AddRange([field, button]);
            return g;
        }

        static Border Chip(string text, string? note, Action chosen)
        {
            var b = Ui.Clickable(
                Ui.Card(Ui.Row(8, Ui.Mono(text, 12, Palette.InkMuted), note is null ? null : Ui.Label(note, "small", Palette.Green)), "badge"),
                text,
                chosen
            );
            ToolTip.SetTip(b, text);
            return b;
        }

        // The one that was chosen, or else the closest if it is close.
        static ComboBox Pick(List<Candidate> list, Choice? chosen)
        {
            if (chosen is not null && !list.Exists(c => c.Name == chosen.Name && c.Own == chosen.Own))
                list = [new(chosen.Name ?? "", "not there right now", null, chosen.Own, false, true), .. list];
            var box = new ComboBox
            {
                ItemsSource = list,
                PlaceholderText = list.Count == 0 ? "There are none" : "Choose one",
                IsEnabled = list.Count > 0,
                MaxDropDownHeight = 320,
                ItemTemplate = new FuncDataTemplate<Candidate>(
                    (c, _) =>
                    {
                        if (c is null)
                            return null;
                        var title = Ui.Label(c.Title, "muted small");
                        title.MaxWidth = 230;
                        return Ui.Row(
                            9,
                            Ui.Dot(c.Runs ? Palette.Green : Palette.InkTertiary, 7),
                            Ui.Label(c.Name, "", c.Fits ? Palette.Ink : Palette.InkMuted),
                            title
                        );
                    }
                ),
            };
            TextSearch.SetTextBinding(box, Avalonia.Data.CompiledBinding.Create((Candidate c) => c.Name));
            box.SelectedIndex =
                chosen is not null ? list.FindIndex(c => c.Name == chosen.Name && c.Own == chosen.Own)
                : list is [{ Fits: true }, ..] ? 0
                : -1;
            return box;
        }

        async Task Browse()
        {
            if (await Files.Pick(this, "Programs", false, "*.exe") is [var file, ..])
                path.Text = file;
        }

        async Task AddLog()
        {
            if (!local)
                Add("");
            else
                foreach (var f in await Files.Pick(this, "Logs", true, "*.log", "*.txt"))
                    Add(f);
        }

        void Add(string file)
        {
            if (file.Length > 0 && Logs().Contains(file))
                return;
            var input = Ui.Input(file, "The whole path of a log or folder");
            input.FontFamily = Palette.Mono;
            input.FontSize = 12;
            AutomationProperties.SetName(input, "Log file");
            var row = new Grid { ColumnDefinitions = new ColumnDefinitions("*,Auto"), ColumnSpacing = 6 };
            var remove = Ui.IconButton(Icons.Close, "Remove this log", () =>
            {
                logs.Children.Remove(row);
                Suggest();
            });
            Grid.SetColumn(remove, 1);
            row.Children.AddRange([input, remove]);
            logs.Children.Add(row);
            Suggest();
        }

        IEnumerable<string> Logs() => logs.Children.OfType<Grid>().Select(g => ((TextBox)g.Children[0]).Text ?? "").Where(t => t.Length > 0);

        // The logs that were found and aren't in the list yet.
        void Suggest()
        {
            ideas.Children.Clear();
            var have = Logs().ToHashSet();
            foreach (var l in there.Logs.Where(l => !have.Contains(l)))
                ideas.Children.Add(Chip(l, "add", () => Add(l)));
        }

        public Choice Read()
        {
            var choice = new Choice(kinds[kind], was.Auto, [.. Logs()]);
            return choice.Kind switch
            {
                "" => choice,
                "program" => choice with { Path = path.Text, Options = options.Text },
                _ => ((choice.Kind == "docker" ? containers : services).SelectedItem as Candidate ?? throw new AgentException("Choose one from the list."))
                    is var c
                    ? choice with
                    {
                        Name = c.Name,
                        Own = c.Own,
                    }
                    : choice,
            };
        }
    }
}
