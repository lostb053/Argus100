using Argus.Desktop.Controls;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Layout;
using Avalonia.Media;

namespace Argus.Desktop.Dialogs;

/// <summary>Fixes that somebody wrote: a name, and the script that is run for it.</summary>
static class CustomFixDialog
{
    /// <summary>All of them, to be run or changed.</summary>
    /// <param name="changed">Called with what there is after a change.</param>
    public static void Open(Control from, Session session, FixList list, Action<FixList> changed)
    {
        Sheet? sheet = null;
        var said = Ui.Label("", "small", Palette.Red, wrap: true);
        said.IsVisible = false;
        sheet = Sheet.Open(from, "Your own fixes", Body(), extra: Ui.Button("Add a fix", () => Edit(from, session, list, null, Take), icon: Icons.Add), width: 600);

        void Take(FixList now)
        {
            list = now;
            sheet!.Replace(Body());
            changed(now);
        }

        StackPanel Body()
        {
            (said.Parent as Panel)?.Children.Remove(said);
            return Ui.Column(18,
                Ui.Label("Argus runs one only when somebody asks for it: here, in a terminal, or on a phone that was paired with the code. A phone sees the name, and not what is run or printed.", "muted", wrap: true),
                said,
                list.Custom.Count > 0 ? Ui.Column(14, [.. list.Custom.Select(Row)]) : Ui.Label("There is none yet.", "muted"));
        }

        Grid Row(CustomFix f)
        {
            var dot = Ui.Dot(f.Last is not { } last ? Palette.InkTertiary : last.Well ? Palette.Green : Palette.Red, 7);
            (dot.VerticalAlignment, dot.Margin) = (VerticalAlignment.Top, new Thickness(0, 7, 0, 0));
            var output = string.IsNullOrWhiteSpace(f.Last?.Output) ? null : new ScrollViewer
            {
                MaxHeight = 150,
                Content = new SelectableTextBlock { Text = f.Last.Output, FontFamily = Palette.Mono, FontSize = 12, Foreground = Palette.InkMuted, TextWrapping = TextWrapping.Wrap },
            };
            var how = f.Busy ? "is running" : f.Last is null ? "has not been run yet" : $"{(f.Last.Well ? "worked" : "didn't work")} at {f.Last.At.ToLocalTime():HH:mm}";
            var words = Ui.Column(4, Ui.Label(f.Name, "", Palette.Ink), Ui.Label($"{f.Host} · {how}", "muted small", wrap: true), output);
            Button run = null!;
            run = Ui.Button("Run", () => _ = Run(f, run), "small");
            run.IsEnabled = !f.Busy;
            var change = Ui.Button("Change", () => Edit(from, session, list, f, Take), "small");
            AutomationProperties.SetName(run, "Run " + f.Name);
            AutomationProperties.SetName(change, "Change " + f.Name);
            var buttons = Ui.Row(8, run, change);
            buttons.VerticalAlignment = VerticalAlignment.Top;
            var g = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,*,Auto"), ColumnSpacing = 12 };
            Grid.SetColumn(words, 1);
            Grid.SetColumn(buttons, 2);
            g.Children.AddRange([dot, words, buttons]);
            return g;
        }

        async Task Run(CustomFix f, Button run)
        {
            (run.IsEnabled, run.Content, said.IsVisible) = (false, "Running…", false);
            string? wrong = null;
            try { await session.Client.Do(HttpMethod.Post, "/v1/fix", new FixThis(f.Key), Json.Default.FixThis, Json.Default.Fixed); }
            catch (Exception e) when (Sheet.Expected(e)) { wrong = Sheet.Explain(e); }
            try { Take(await session.Client.Get("/v1/fixes", Json.Default.FixList)); }
            catch (Exception e) when (Sheet.Expected(e))
            {
                wrong ??= Sheet.Explain(e);
                (run.IsEnabled, run.Content) = (true, "Run");
            }
            (said.Text, said.IsVisible) = (wrong ?? "", wrong is not null);
        }
    }

    /// <summary>Adds one, or changes <paramref name="old"/>.</summary>
    public static void Edit(Control from, Session session, FixList list, CustomFix? old, Action<FixList> changed)
    {
        var name = Ui.Input(old?.Name, "Clear the cache");
        var hosts = old is null || list.Machines.Contains(old.Host) ? list.Machines : [.. list.Machines, old.Host];
        var host = new ComboBox { ItemsSource = hosts, SelectedIndex = old is null ? 0 : hosts.IndexOf(old.Host) };
        var script = Ui.Input(old?.Script);
        (script.AcceptsReturn, script.FontFamily, script.FontSize, script.Height) = (true, Palette.Mono, 12, 220);
        script.TextWrapping = TextWrapping.NoWrap;
        script.VerticalContentAlignment = VerticalAlignment.Top;

        Sheet? sheet = null;
        var delete = old is null ? null : Ui.Button("Delete", () => Sheet.Ask(from, $"Delete {old.Name}?", "Its script is deleted with it.", "Delete", async () =>
        {
            var now = await session.Client.Do(HttpMethod.Delete, "/v1/fixes/custom/" + old.Id, Json.Default.FixList);
            sheet?.Close();
            changed(now);
        }), "danger");
        sheet = Sheet.Open(from, old?.Name ?? "Add a fix", Ui.Column(16, Ui.Field("Name", name), Ui.Field("On", host),
            Ui.Field("What it runs", script, "PowerShell on Windows, the shell elsewhere. It runs with the rights that the agent has there, so only add what you trust.")), "Save", async () =>
        {
            var now = await session.Client.Do(HttpMethod.Put, "/v1/fixes/custom/" + (old?.Id ?? Id.New()),
                new CustomChange(name.Text ?? "", host.SelectedItem as string ?? "", (script.Text ?? "").ReplaceLineEndings("\n")), Json.Default.CustomChange, Json.Default.FixList);
            changed(now);
            return true;
        }, delete, 560);
    }
}
