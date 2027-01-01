using Avalonia.Controls;

namespace Argus.Desktop.Dialogs;

/// <summary>Leaves a machine or a service alone for a while, for when somebody works on it.</summary>
static class PauseDialog
{
    static readonly (string Name, int Minutes)[] Times = [("One hour", 60), ("4 hours", 4 * 60), ("8 hours", 8 * 60), ("24 hours", 24 * 60)];

    /// <summary>A button that pauses it, or goes on with it.</summary>
    /// <param name="key">"machine:" and its name, or "service:" and its ID.</param>
    public static Button Button(Session session, Func<string> key, Func<string> name)
    {
        Button? b = null;
        b = Ui.Button("Pause", () =>
        {
            if (Paused(session, key()) is null)
                Open(b!, session, key(), name());
            else
                _ = Resume(b!, session, key());
        });
        return b;
    }

    /// <summary>Has the button say what it does now.</summary>
    public static void Dress(Button b, Session session, string key)
    {
        var until = Paused(session, key)?.Until;
        Ui.Say(b, until is null ? "Pause" : "Resume");
        ToolTip.SetTip(b, until is { } t ? $"Paused until {Text.Clock(t.ToLocalTime(), 1)}" : "Say nothing about it for a while");
    }

    static Pause? Paused(Session session, string key) => session.Status?.Paused?.Find(p => p.Key == key);

    static void Open(Control from, Session session, string key, string name)
    {
        var at = 0;
        Sheet.Open(
            from,
            $"Pause {name}",
            Ui.Column(
                14,
                Ui.Label("For when you work on it. Argus says nothing about it and starts nothing again until then.", "muted", wrap: true),
                Ui.Choice(Times.Select(t => t.Name), at, i => at = i)
            ),
            "Pause",
            async () =>
            {
                await session.Client.Do(HttpMethod.Post, "/v1/pauses", new PauseChange(key, Times[at].Minutes), Json.Default.PauseChange);
                await session.Refresh();
                return true;
            }
        );
    }

    public static async Task Resume(Control from, Session session, string key)
    {
        try
        {
            await session.Client.Do(HttpMethod.Post, "/v1/pauses", new PauseChange(key, 0), Json.Default.PauseChange);
            await session.Refresh();
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            Sheet.Say(from, "That didn't work", Sheet.Explain(e));
        }
    }
}
