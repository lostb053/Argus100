using Avalonia.Controls;
using Avalonia.Platform.Storage;

namespace Argus.Desktop.Dialogs;

/// <summary>Adds a machine, or changes how it is reached.</summary>
static class MachineDialog
{
    static readonly (string Mode, string Label)[] Ways =
    [
        ("ssh", "SSH"),
        ("agent", "Its own agent"),
        ("both", "Both"),
        ("local", "This computer"),
        (OnlyAddress, "Only its address"),
    ];
    const string OnlyAddress = "address";

    public static void Open(Control from, Session session, Func<Func<Task>, Task> restarting, Setup setup, string? which, ServiceHost? known = null)
    {
        if (!setup.Writable && (which ?? known?.Id) is not null)
        {
            Sheet.Say(from, "The agent may not change its config", $"Edit {setup.Config} as an administrator, then restart the agent.");
            return;
        }
        var old = setup.Machines.Find(m => m.Name == which);
        // Only one machine is this computer.
        var ways = Ways.Where(w =>
                w.Mode switch
                {
                    OnlyAddress => old is null && known is null,
                    "local" => setup.Writable && (old?.Mode == "local" || !setup.Machines.Exists(m => m.Mode == "local")),
                    _ => setup.Writable,
                }
            )
            .ToList();
        var name = Ui.Input(old?.Name ?? known?.Name, "Such as server");
        var address = Ui.Input(old?.Address ?? known?.Addresses.MinBy(a => a.Priority)?.Value, "IP address or name");
        var user = Ui.Input(old?.User);
        var url = Ui.Input(old?.AgentUrl, "http://192.168.1.10:7780");
        var token = Ui.Input("", old?.AgentUrl is null ? "From Access on the other agent" : "Saved. Leave empty to keep it", secret: true);
        var watch = Ui.Input(string.Join(", ", old?.Watch ?? []), "Optional, such as nginx, plex");
        var keyName = Ui.Label(
            old is null ? "None chosen"
                : string.IsNullOrEmpty(old.KeyFile) ? "Saved in the agent"
                : old.KeyFile,
            "muted small"
        );
        string key = "",
            hostKey = "";
        var choose = Ui.Button(
            "Choose the key file",
            async () =>
            {
                if (
                    TopLevel.GetTopLevel(from)?.StorageProvider is not { } storage
                    || await storage.OpenFilePickerAsync(new FilePickerOpenOptions { Title = "SSH private key" }) is not [var file]
                )
                    return;
                try
                {
                    using var reader = new StreamReader(await file.OpenReadAsync());
                    (key, keyName.Text) = (await reader.ReadToEndAsync(), file.Name);
                }
                catch (Exception e) when (Sheet.Expected(e))
                {
                    keyName.Text = e.Message;
                }
            },
            icon: Icons.Key
        );

        var userField = Ui.Field("User", user);
        var login = Ui.Column(
            5,
            Ui.Label("Private key", "section"),
            Ui.Row(10, choose, keyName),
            Ui.Label("Without a passphrase. The agent keeps an encrypted copy.", "muted small")
        );
        var ssh = Ui.Column(14, Ui.Fill(new Controls.Tiles { MinTile = 200 }, Ui.Field("Address", address), userField), login);
        var alone = Ui.Label(
            "For a machine whose services you want to see, and nothing else of it."
                + (setup.Writable ? "" : $" To watch more, edit {setup.Config} as an administrator and restart the agent."),
            "muted small",
            wrap: true
        );
        var watchField = Ui.Field("Programs to watch", watch, "Containers and system services by name. You hear about it when one stops.");
        var agent = Ui.Column(14, Ui.Field("The other agent's address", url), Ui.Field("Its token", token));
        var way = 0;
        void Way(int i)
        {
            way = i;
            ssh.IsVisible = ways[i].Mode is "ssh" or "both" or OnlyAddress;
            alone.IsVisible = ways[i].Mode == OnlyAddress;
            userField.IsVisible = login.IsVisible = watchField.IsVisible = !alone.IsVisible;
            agent.IsVisible = ways[i].Mode is "agent" or "both";
        }
        var start = Math.Max(0, ways.FindIndex(w => w.Mode == old?.Mode));
        var choice = Ui.Choice(ways.Select(w => w.Label), start, Way);
        Way(start);

        string Called() => (name.Text ?? "").Trim();
        MachineChange Read() =>
            new(
                old?.Name ?? Called(),
                ways[way].Mode,
                (address.Text ?? "").Trim(),
                (user.Text ?? "").Trim(),
                key.Length > 0 ? null : old?.KeyFile,
                (url.Text ?? "").Trim(),
                [.. (watch.Text ?? "").Split(',', StringSplitOptions.TrimEntries | StringSplitOptions.RemoveEmptyEntries)],
                key,
                hostKey,
                token.Text,
                old is null || old.Name == Called() ? null : Called()
            );
        async Task<bool> Save()
        {
            var m = Read();
            await restarting(() => session.Client.Do(HttpMethod.Put, "/v1/machines/" + Uri.EscapeDataString(m.Name), m, Json.Default.MachineChange));
            return true;
        }

        Sheet? sheet = null;
        var delete =
            old is null || setup.Machines.Count < 2
                ? null
                : Ui.Button(
                    "Remove",
                    () =>
                        Sheet.Ask(
                            from,
                            $"Stop watching {old.Name}?",
                            "Nothing changes on the machine itself. Its history stays in the agent for as long as it is kept.",
                            "Remove",
                            async () =>
                            {
                                await restarting(() => session.Client.Do(HttpMethod.Delete, "/v1/machines/" + Uri.EscapeDataString(old.Name)));
                                sheet?.Close();
                            }
                        ),
                    "danger"
                );
        sheet = Sheet.Open(
            from,
            old?.Name ?? "Add a machine",
            Ui.Column(16, Ui.Field("Name", name), Ui.Column(6, Ui.Label("Reach it through", "section"), choice), alone, ssh, agent, watchField),
            "Save",
            async () =>
            {
                var m = Read();
                if (Called().Length == 0)
                    throw new AgentException("Give it a name.");
                if (m.Mode == OnlyAddress)
                {
                    await session.Client.Do(
                        HttpMethod.Put,
                        "/v1/hosts/" + Id.New(),
                        new HostChange(Called(), [new Address("", m.Address ?? "", 1)]),
                        Json.Default.HostChange
                    );
                    await session.Refresh();
                    return true;
                }
                if (m.Mode is not ("ssh" or "both") || (old is not null && old.Address == m.Address && old.User == m.User && key.Length == 0))
                    return await Save();
                var probe = await session.Client.Do(HttpMethod.Post, "/v1/machines/probe", m, Json.Default.MachineChange, Json.Default.Probe);
                if (!probe.LoggedIn)
                    throw new AgentException($"{m.Address} answers, but doesn't let {m.User} in with this key. {Text.Sentence(probe.Error ?? "")}");
                // A person decides whether it is the right machine.
                Sheet.Open(
                    from,
                    "Is this your machine?",
                    Ui.Column(
                        12,
                        Ui.Label($"The login works. {m.Address} shows this fingerprint:", "muted", wrap: true),
                        Ui.Mono(probe.Fingerprint, 13, Palette.Ink),
                        Ui.Label("To be sure, compare it with what this prints on the machine:", "muted", wrap: true),
                        Ui.Mono("ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub")
                    ),
                    "Yes, trust it",
                    async () =>
                    {
                        hostKey = probe.HostKey;
                        await Save();
                        sheet?.Close();
                        return true;
                    },
                    width: 560
                );
                return false;
            },
            delete,
            520
        );
    }
}
