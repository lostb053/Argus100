using Argus.Desktop.Controls;
using Avalonia.Controls;
using Avalonia.Platform.Storage;

namespace Argus.Desktop.Dialogs;

/// <summary>Sets up a login that has to ask, or a backup that has to come. The agent tries it before it is saved.</summary>
static class CheckDialog
{
    static readonly (int Hours, string Text)[] Often = [(1, "every hour"), (24, "every day"), (7 * 24, "every week"), (31 * 24, "every month")];

    /// <summary>How often a backup comes. The command line can set other times, too.</summary>
    public static string Every(int hours) => Array.Find(Often, o => o.Hours == hours).Text ?? $"every {hours} hours";

    /// <param name="kind">What is chosen at first: login or backup.</param>
    /// <param name="changed">Gets the checks as they are after a change.</param>
    public static void Open(Control from, Session session, CheckList known, Check? old, string kind, Action<CheckList> changed)
    {
        var seal = new CheckBadge { Width = 72, Height = 72 };
        var about = Ui.Label("", "muted small", wrap: true);
        var name = Ui.Input(old?.Name, "Optional");

        var url = Ui.Input(old?.Url, "https://photos.example.com");
        var login = Ui.Field("Address", url, "One that nobody should get to see without logging in.");

        var hosts = known.Machines;
        var host = new ComboBox
        {
            ItemsSource = hosts.Select(m => m.Local ? m.Name + ", this computer" : m.Name).ToList(),
            SelectedIndex = Math.Max(0, hosts.FindIndex(m => old is null ? m.Local : m.Name == old.Host)),
        };
        var times = Often.Select(o => o.Hours).Append(old?.Hours ?? 24).Where(h => h > 0).Distinct().Order().ToList();
        var often = new ComboBox
        {
            ItemsSource = times.Select(h => Text.Capital(Every(h))).ToList(),
            SelectedIndex = times.IndexOf(old is { Hours: > 0 } ? old.Hours : 24),
        };
        var path = Ui.Input(old?.Path, "The whole path");
        var choose = Ui.Button("Choose…", async () =>
        {
            if (
                TopLevel.GetTopLevel(from)?.StorageProvider is not { } storage
                || await storage.OpenFolderPickerAsync(new FolderPickerOpenOptions { Title = "Where the backups go" }) is not [var folder]
            )
                return;
            path.Text = folder.TryGetLocalPath() ?? path.Text;
        });
        // Only the folders of this computer can be browsed.
        void Reach() => choose.IsVisible = host.SelectedIndex >= 0 && hosts[host.SelectedIndex].Local;
        host.SelectionChanged += (_, _) => Reach();
        Reach();
        choose.Margin = new Avalonia.Thickness(8, 0, 0, 0);
        var where = new Grid { ColumnDefinitions = new ColumnDefinitions("*,Auto"), Children = { path, choose } };
        Grid.SetColumn(choose, 1);
        Avalonia.Automation.AutomationProperties.SetName(path, "Folder");
        var backup = Ui.Column(
            14,
            Ui.Fill(new Tiles { MinTile = 180 }, Ui.Field("On", host), Ui.Field("A new one comes", often)),
            Ui.Column(5, Ui.Label("Folder", "section"), where, Ui.Label("The newest file counts, in the folders inside it, too.", "muted small"))
        );

        void Show(string which)
        {
            kind = which;
            (login.IsVisible, backup.IsVisible) = (kind == "login", kind == "backup");
            about.Text =
                kind == "login"
                    ? "Argus knocks every ten minutes, like a stranger would. It never logs in."
                    : "Argus only looks when a new one could be late, so a sleeping drive is left alone.";
            Calm();
        }
        void Calm() => seal.Show(kind, old?.Level ?? "unknown", kind == "backup" ? 0.3 : 0);
        foreach (var field in new[] { url, path })
            field.TextChanged += (_, _) => Calm(); // after it was refused
        var choice = old is null ? Ui.Choice(["A login", "A backup"], kind == "backup" ? 1 : 0, i => Show(i == 1 ? "backup" : "login")) : null;
        Show(kind);
        var words = Ui.Column(8, choice, about);
        words.VerticalAlignment = Avalonia.Layout.VerticalAlignment.Center;
        Grid.SetColumn(words, 1);
        var top = new Grid
        {
            ColumnDefinitions = new ColumnDefinitions("Auto,*"),
            ColumnSpacing = 14,
            Children = { seal, words },
        };

        Sheet? sheet = null;
        var delete = old is null
            ? null
            : Ui.Button(
                "Delete",
                () =>
                    Sheet.Ask(
                        from,
                        $"Stop checking {old.Name}?",
                        kind == "login"
                            ? "Nobody tells you any more if it stops asking for a login."
                            : "Nobody tells you any more if a backup is missing. The backups stay where they are.",
                        "Delete",
                        async () =>
                        {
                            changed(await session.Client.Do(HttpMethod.Delete, "/v1/checks/" + old.Id, Json.Default.CheckList));
                            sheet?.Close();
                            await session.Refresh();
                        }
                    ),
                "danger"
            );
        sheet = Sheet.Open(
            from,
            old?.Name ?? "Add a check",
            Ui.Column(16, top, login, backup, Ui.Field("Name", name)),
            "Save",
            async () =>
            {
                var change =
                    kind == "login"
                        ? new CheckChange(kind, name.Text ?? "", url.Text ?? "", null, null, 0)
                        : new CheckChange(
                            kind,
                            name.Text ?? "",
                            null,
                            host.SelectedIndex >= 0 ? hosts[host.SelectedIndex].Name : "",
                            path.Text ?? "",
                            times[often.SelectedIndex]
                        );
                seal.Busy = true;
                try
                {
                    changed(
                        await session.Client.Do(HttpMethod.Put, "/v1/checks/" + (old?.Id ?? Id.New()), change, Json.Default.CheckChange, Json.Default.CheckList)
                    );
                }
                catch (AgentException)
                {
                    seal.Show(kind, "crit", 1);
                    throw;
                }
                finally
                {
                    seal.Busy = false;
                }
                await session.Refresh();
                return true;
            },
            delete,
            500
        );
    }
}
