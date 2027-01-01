using Avalonia.Controls;

namespace Argus.Desktop.Dialogs;

/// <summary>Sets up one way to hear about problems without the app.</summary>
static class AlertDialog
{
    public static string Name(string kind) =>
        kind switch
        {
            "ntfy" => "ntfy",
            "telegram" => "Telegram",
            _ => "Webhook",
        };

    /// <summary>Where it goes, in a few words.</summary>
    public static string About(AlertChannel c) =>
        (c.Error, c.On, c.Kind) switch
        {
            ({ Length: > 0 } why, true, _) => "The last message could not be sent: " + why,
            (_, true, "ntfy") => $"To the topic {c.Topic} on {c.Server}",
            (_, true, "telegram") => "From your bot, to the chat " + c.Chat,
            (_, true, _) => "To the address that you gave it",
            (_, _, "ntfy") => "A free app for Android and iPhone. No account needed.",
            (_, _, "telegram") => "A message from a bot of your own.",
            _ => "To Discord, Slack, Mattermost or something of your own.",
        };

    public static void Open(Control from, Session session, AlertChannel old, Action<Alerts> then)
    {
        var (server, topic, chat) = (Ui.Input(old.Server), Ui.Input(old.Topic), Ui.Input(old.Chat, "Found by itself"));
        var url = Ui.Input(old.Url, "https://");
        var token = Ui.Input(
            "",
            old.HasToken ? "Saved. Leave empty to keep it"
                : old.Kind == "ntfy" ? "Optional"
                : "",
            secret: true
        );
        var clear = new CheckBox { Content = "Remove the saved token", IsVisible = old.HasToken && old.Kind == "ntfy" };
        var on = new CheckBox { Content = "Send alerts this way", IsChecked = true };
        var said = Ui.Label("", "muted small", wrap: true);
        said.IsVisible = false;

        Control[] fields = old.Kind switch
        {
            "ntfy" =>
            [
                Ui.Field("Topic", topic, "Subscribe to it in the ntfy app. Whoever knows it can read your alerts, so keep one that is hard to guess."),
                Ui.Field("Server", server, "Leave it as it is, unless you run ntfy yourself."),
                Ui.Column(5, Ui.Field("Access token", token), clear),
            ],
            "telegram" =>
            [
                Ui.Label(
                    "Write to @BotFather in Telegram, send /newbot and copy the token here. Then send your new bot any message, so that it may write to you.",
                    "muted small",
                    wrap: true
                ),
                Ui.Field("The bot's token", token),
                Ui.Field("Chat", chat, "Leave it empty to use the chat that you wrote to the bot in."),
            ],
            _ => [Ui.Field("Address", url, "The alert is sent there as JSON, in a form that Discord, Slack and Mattermost show as a message.")],
        };
        AlertChange Read() =>
            new(on.IsChecked == true, server.Text ?? "", topic.Text ?? "", token.Text ?? "", chat.Text ?? "", url.Text ?? "", clear.IsChecked == true);

        Button? test = null;
        test = Ui.Button("Send a test", async () =>
        {
            test!.IsEnabled = false;
            (said.Text, said.IsVisible) = ("Sending…", true);
            try
            {
                var sent = await session.Client.Do(HttpMethod.Post, $"/v1/alerts/{old.Kind}/test", Read(), Json.Default.AlertChange, Json.Default.AlertSent);
                said.Text = string.IsNullOrEmpty(sent.Chat) ? "Sent. It should arrive in a moment." : $"Sent to {sent.Chat}. It should arrive in a moment.";
            }
            catch (Exception e) when (Sheet.Expected(e))
            {
                said.Text = Text.Sentence(Sheet.Explain(e));
            }
            finally
            {
                test.IsEnabled = true;
            }
        });
        Sheet.Open(
            from,
            Name(old.Kind),
            Ui.Column(14, [.. fields, on, said]),
            "Save",
            async () =>
            {
                then(await session.Client.Do(HttpMethod.Put, "/v1/alerts/" + old.Kind, Read(), Json.Default.AlertChange, Json.Default.Alerts));
                return true;
            },
            test
        );
    }
}
