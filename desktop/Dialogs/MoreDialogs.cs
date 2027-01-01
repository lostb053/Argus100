using System.Text.Json;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Platform.Storage;

namespace Argus.Desktop.Dialogs;

static class FindDialog
{
    public static async void Open(Control from, Session session)
    {
        var sheet = Sheet.Say(from, "Find services", "Looking at your machines…");
        try
        {
            var found = (await session.Client.Do(HttpMethod.Post, "/v1/services/discover", Json.Default.Found)).Services;
            sheet.Close();
            if (found.Count == 0)
            {
                Sheet.Say(from, "Nothing new", "No service was found that isn't on your list already.");
                return;
            }
            var hosts = session.Catalog!.Hosts.ToDictionary(h => h.Id, h => h.Name);
            var boxes = found
                .Select(s => new CheckBox
                {
                    IsChecked = true,
                    Tag = s,
                    Content = Ui.Row(
                        10,
                        Ui.Label(s.Name, "", Palette.Ink),
                        Ui.Label(
                            $"{hosts.GetValueOrDefault(s.Host) ?? s.Host[(s.Host.IndexOf(':', StringComparison.Ordinal) + 1)..]}, port {s.Port}",
                            "muted small"
                        )
                    ),
                })
                .ToList();
            Sheet.Open(from, "Found " + Text.Count(found.Count, "service"), Ui.Column(4, [.. boxes]), "Add them", async () =>
            {
                foreach (var s in boxes.Where(b => b.IsChecked == true).Select(b => (FoundService)b.Tag!))
                    await session.Client.Do(
                        HttpMethod.Put,
                        "/v1/services/" + s.Id,
                        new ServiceChange(s.Name, s.Type, s.Host, s.Scheme, s.Port, s.Path, false, null, false),
                        Json.Default.ServiceChange
                    );
                await session.Refresh();
                return true;
            });
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            sheet.Replace(Ui.Label(Sheet.Explain(e), "", Palette.Red, wrap: true));
        }
    }
}

static class KeysDialog
{
    public static void Open(Control from, Session session)
    {
        var (user, password) = (Ui.Input(""), Ui.Input("", secret: true));
        var hosts = session.Catalog!.Hosts.ToDictionary(h => h.Id);
        var boxes = session
            .Catalog.Services.Where(s => session.TypeOf(s.Type).Fetch)
            .Select(s =>
            {
                var where = hosts.TryGetValue(s.Host, out var h) ? string.Join(" or ", h.Addresses.Select(a => a.Value)) : "?";
                var box = new CheckBox
                {
                    IsChecked = !s.HasKey,
                    Tag = s.Id,
                    Content = Ui.Row(
                        10,
                        Ui.Label(s.Name, "", Palette.Ink),
                        Ui.Label($"{s.Scheme}://{where}:{s.Port}" + (s.HasKey ? ", has a key" : ""), "muted small")
                    ),
                };
                AutomationProperties.SetName(box, s.Name);
                return box;
            })
            .ToList();
        Sheet.Open(
            from,
            "Fetch API keys",
            Ui.Column(
                14,
                Ui.Label(
                    "The agent signs in to the services you tick with this name and password and saves the keys it gets, so check that their addresses are right. AdGuard Home and Navidrome have no key of their own, so the agent keeps the name and password for those, encrypted. For the others the password is not kept.",
                    "muted",
                    wrap: true
                ),
                Ui.Field("User name", user),
                Ui.Field("Password", password),
                Ui.Column(4, [.. boxes])
            ),
            "Fetch",
            async () =>
            {
                var results = (
                    await session.Client.Do(
                        HttpMethod.Post,
                        "/v1/keys/fetch",
                        new FetchKeys((user.Text ?? "").Trim(), password.Text ?? "", [.. boxes.Where(b => b.IsChecked == true).Select(b => (string)b.Tag!)]),
                        Json.Default.FetchKeys,
                        Json.Default.KeyResults
                    )
                ).Results
                    ?? [];
                await session.Refresh();
                var rows = results
                    .Select(r =>
                        Ui.Row(10, Ui.Dot(r.Found ? Palette.Green : Palette.InkTertiary), Ui.Label(r.Name, "", Palette.Ink), Ui.Label(r.Message, "muted small"))
                    )
                    .ToArray();
                Sheet.Open(
                    from,
                    results.Count == 0 ? "Nothing to fetch" : $"{results.Count(r => r.Found)} of {Text.Count(results.Count, "key")} found",
                    Ui.Column(8, rows),
                    width: 520
                );
                return true;
            }
        );
    }
}

static class ImportDialog
{
    public static async void Open(Control from, Session session)
    {
        try
        {
            if (TopLevel.GetTopLevel(from)?.StorageProvider is not { } storage)
                return;
            if (
                await storage.OpenFilePickerAsync(
                    new FilePickerOpenOptions
                    {
                        Title = "A backup from the Argus app",
                        FileTypeFilter = [new("Argus backup") { Patterns = ["*.argus", "*.json"] }, FilePickerFileTypes.All],
                    }
                )
                is not [var file]
            )
                return;
            var password = Ui.Input("", "Empty if it has none", secret: true);
            Sheet.Open(from, "Import " + file.Name, Ui.Field("Password", password), "Import", async () =>
            {
                await using var stream = await file.OpenReadAsync();
                JsonDocument doc;
                try
                {
                    doc = await JsonDocument.ParseAsync(stream);
                }
                catch (JsonException)
                {
                    throw new AgentException("This is not a backup of the Argus app.");
                }
                using (doc)
                {
                    var n = await session.Client.Do(
                        HttpMethod.Post,
                        "/v1/services/import",
                        new ImportBackup(doc.RootElement, password.Text ?? ""),
                        Json.Default.ImportBackup,
                        Json.Default.Imported
                    );
                    await session.Refresh();
                    Sheet.Say(from, "Imported", $"{Text.Count(n.Services, "service")} on {Text.Count(n.Hosts, "machine")}.");
                }
                return true;
            });
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            Sheet.Say(from, "That did not work", Sheet.Explain(e));
        }
    }
}
