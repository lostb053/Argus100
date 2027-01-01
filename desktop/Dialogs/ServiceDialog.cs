using System.Globalization;
using Avalonia.Controls;

namespace Argus.Desktop.Dialogs;

static class Id
{
    public static string New() => Convert.ToHexStringLower(System.Security.Cryptography.RandomNumberGenerator.GetBytes(5));
}

static class ServiceDialog
{
    // What the agent takes instead of the ID of a host.
    const string MachinePrefix = "machine:";

    public static void Open(Control from, Session session, Service? old)
    {
        var (types, catalog) = (session.Types, session.Catalog!);
        // The machines that the agent reads are offered too. It makes an entry with their
        // address once a service is on them.
        List<(string Id, string Name)> places =
        [
            .. catalog.Hosts.Select(h => (h.Id, h.Name)),
            .. (catalog.Machines ?? []).Where(m => m.Host is null).Select(m => (MachinePrefix + m.Name, m.Name)),
            ("", "Another machine…"),
        ];
        var name = Ui.Input(old?.Name);
        var type = new ComboBox
        {
            ItemsSource = types.Select(t => t.Label).ToList(),
            SelectedIndex = Math.Max(0, types.FindIndex(t => t.Id == (old?.Type ?? "generic"))),
        };
        var host = new ComboBox { ItemsSource = places.Select(p => p.Name).ToList(), SelectedIndex = Math.Max(0, places.FindIndex(p => p.Id == old?.Host)) };
        var (hostName, hostAddress) = (Ui.Input("", "Such as Home server"), Ui.Input("", "IP address or name"));
        var another = Ui.Fill(new Controls.Tiles { MinTile = 200 }, Ui.Field("Its name", hostName), Ui.Field("Its address", hostAddress));
        void Where() => another.IsVisible = places[host.SelectedIndex].Id.Length == 0;
        host.SelectionChanged += (_, _) => Where();
        Where();
        string? made = null;
        var scheme = new ComboBox { ItemsSource = new[] { "http", "https" }, SelectedIndex = old?.Scheme == "https" ? 1 : 0 };
        var port = Ui.Input(old is { Port: > 0 } ? old.Port.ToString(CultureInfo.InvariantCulture) : "");
        var path = Ui.Input(old?.Path, "Optional, such as /sonarr");
        var key = Ui.Input("", old?.HasKey == true ? "Saved. Leave empty to keep it" : "Optional", secret: true);
        var clear = new CheckBox { Content = "Remove the saved key", IsVisible = old?.HasKey == true };
        var keep = new CheckBox { Content = "Don't share this key with phones", IsChecked = old?.KeepKey == true };
        var anyAnswer = new CheckBox { Content = "Count server errors, such as 502, as up", IsChecked = old?.AnyAnswer == true };
        var keyLabel = Ui.Label("", "section");
        Avalonia.Automation.AutomationProperties.SetName(key, "API key");
        var keyPart = Ui.Column(5, keyLabel, key, clear, keep);

        void Fill(bool changed)
        {
            var t = types[type.SelectedIndex];
            keyPart.IsVisible = t.KeyHint is not null;
            keyLabel.Text = t.KeyHint;
            if (!changed || old is not null)
                return;
            if (t.Port > 0)
                port.Text = t.Port.ToString(CultureInfo.InvariantCulture);
            path.Text = t.Path;
            if (string.IsNullOrEmpty(name.Text) || types.Exists(x => x.Label == name.Text))
                name.Text = t.Id == "generic" ? "" : t.Label;
        }
        type.SelectionChanged += (_, _) => Fill(true);
        Fill(false);

        var line = new Grid { ColumnDefinitions = new ColumnDefinitions("110,110,*"), ColumnSpacing = 10 };
        foreach (var (field, i) in new[] { Ui.Field("Scheme", scheme), Ui.Field("Port", port), Ui.Field("Path", path) }.Select((f, i) => (f, i)))
        {
            Grid.SetColumn(field, i);
            line.Children.Add(field);
        }
        Sheet? sheet = null;
        var delete = old is null ? null : Ui.Button("Delete", () => Sheet.Ask(from, $"Delete {old.Name}?", "Its uptime history goes too.", "Delete", async () =>
                    {
                        await session.Client.Do(HttpMethod.Delete, "/v1/services/" + old.Id);
                        sheet?.Close();
                        await session.Refresh();
                    }), "danger");
        sheet = Sheet.Open(
            from,
            old?.Name ?? "Add a service",
            Ui.Column(
                14,
                Ui.Field("Kind", type, "Choose Other for anything that isn't listed. Argus then only checks that it answers."),
                Ui.Field("Name", name),
                Ui.Field("Runs on", host),
                another,
                line,
                anyAnswer,
                keyPart
            ),
            "Save",
            async () =>
            {
                if (!int.TryParse(port.Text is { Length: > 0 } p ? p : "0", NumberStyles.None, CultureInfo.InvariantCulture, out var n))
                    throw new AgentException("The port must be a number.");
                var at = places[host.SelectedIndex].Id;
                if (at.Length == 0)
                {
                    made ??= Id.New(); // the same one if saving has to be tried again
                    await session.Client.Do(
                        HttpMethod.Put,
                        "/v1/hosts/" + made,
                        new HostChange(hostName.Text ?? "", [new Address("", (hostAddress.Text ?? "").Trim(), 1)]),
                        Json.Default.HostChange
                    );
                    at = made;
                }
                var newKey =
                    key.Text is { Length: > 0 } k ? k
                    : clear.IsChecked == true ? ""
                    : null;
                await session.Client.Do(
                    HttpMethod.Put,
                    "/v1/services/" + (old?.Id ?? Id.New()),
                    new ServiceChange(
                        name.Text ?? "",
                        types[type.SelectedIndex].Id,
                        at,
                        scheme.SelectedIndex == 1 ? "https" : "http",
                        n,
                        path.Text ?? "",
                        keep.IsChecked == true,
                        newKey,
                        anyAnswer.IsChecked == true
                    ),
                    Json.Default.ServiceChange
                );
                await session.Refresh();
                return true;
            },
            delete
        );
    }
}

/// <summary>A host has addresses in the order they are tried.</summary>
static class HostDialog
{
    /// <param name="watch">Has the agent read the machine too, or null if it does.</param>
    public static void Open(Control from, Session session, ServiceHost old, Action? watch)
    {
        var name = Ui.Input(old.Name);
        var rows = new StackPanel { Spacing = 8 };
        void Number()
        {
            for (var i = 0; i < rows.Children.Count; i++)
            {
                var row = (AddressRow)rows.Children[i];
                row.Number(i, rows.Children.Count);
            }
        }
        void Add(Address? a)
        {
            rows.Children.Add(new AddressRow(a, (row, step) =>
                {
                    var i = rows.Children.IndexOf(row);
                    if (step == 0)
                        rows.Children.RemoveAt(i);
                    else
                        rows.Children.Move(i, i + step);
                    Number();
                }));
            Number();
        }
        foreach (var a in old.Addresses.OrderBy(a => a.Priority))
            Add(a);
        if (rows.Children.Count == 0)
            Add(null);

        Sheet? sheet = null;
        var delete = Ui.Button(
            "Delete",
            () => Sheet.Ask(from, $"Delete the addresses of {old.Name}?", "The services on it have to be moved or deleted first.", "Delete", async () =>
                {
                    await session.Client.Do(HttpMethod.Delete, "/v1/hosts/" + old.Id);
                    sheet?.Close();
                    await session.Refresh();
                }),
            "danger"
        );
        sheet = Sheet.Open(
            from,
            old.Name,
            Ui.Column(
                14,
                Ui.Field("Name", name),
                Ui.Column(
                    8,
                    Ui.Label("Addresses, tried from the top", "section"),
                    rows,
                    Ui.Row(0, Ui.Button("Add an address", () => Add(null), icon: Icons.Add))
                ),
                watch is null
                    ? null
                    : Ui.Setting(
                        "Only its address is known",
                        "The agent can also read its processor, memory, disks and containers.",
                        Ui.Button(
                            "Watch it",
                            () =>
                            {
                                sheet!.Close();
                                watch();
                            },
                            "small"
                        )
                    )
            ),
            "Save",
            async () =>
            {
                await session.Client.Do(
                    HttpMethod.Put,
                    "/v1/hosts/" + old.Id,
                    new HostChange(name.Text ?? "", [.. rows.Children.Cast<AddressRow>().Select((r, i) => r.Read(i + 1))]),
                    Json.Default.HostChange
                );
                await session.Refresh();
                return true;
            },
            delete,
            540
        );
    }
}

sealed class AddressRow : UserControl
{
    readonly Address? old;
    readonly TextBox label,
        address;
    readonly TextBlock number = Ui.Mono("", color: Palette.InkTertiary);
    readonly Button up,
        down,
        remove;

    public AddressRow(Address? old, Action<AddressRow, int> move)
    {
        this.old = old;
        label = Ui.Input(old?.Label, "Label, such as LAN");
        address = Ui.Input(old?.Value, "IP address or name");
        Avalonia.Automation.AutomationProperties.SetName(label, "Label");
        Avalonia.Automation.AutomationProperties.SetName(address, "Address");
        (up, down, remove) = (
            Ui.IconButton(Icons.Up, "Try earlier", () => move(this, -1)),
            Ui.IconButton(Icons.Down, "Try later", () => move(this, 1)),
            Ui.IconButton(Icons.Close, "Remove", () => move(this, 0))
        );
        var g = new Grid { ColumnDefinitions = new ColumnDefinitions("16,150,*,Auto"), ColumnSpacing = 8 };
        var buttons = Ui.Row(0, up, down, remove);
        Grid.SetColumn(label, 1);
        Grid.SetColumn(address, 2);
        Grid.SetColumn(buttons, 3);
        g.Children.AddRange([number, label, address, buttons]);
        Content = g;
    }

    public void Number(int i, int count)
    {
        number.Text = (i + 1).ToString(CultureInfo.InvariantCulture);
        (up.IsEnabled, down.IsEnabled, remove.IsEnabled) = (i > 0, i < count - 1, count > 1);
    }

    // The Wi-Fi name comes from the phone and is kept.
    public Address Read(int priority) => new(label.Text ?? "", address.Text ?? "", priority, old?.Ssid);
}
