using System.Text.Json;
using Argus.Desktop.Controls;
using Argus.Desktop.Pages;
using Argus.Desktop.Tests;
using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Headless;
using Avalonia.Headless.XUnit;
using Avalonia.Input;
using Avalonia.Interactivity;
using Avalonia.Styling;
using Avalonia.VisualTree;
using Xunit;

[assembly: AvaloniaTestApplication(typeof(TestApp))]

namespace Argus.Desktop.Tests;

public static class TestApp
{
    public static AppBuilder BuildAvaloniaApp() =>
        AppBuilder.Configure<App>().UseSkia().WithInterFont().UseHeadless(new AvaloniaHeadlessPlatformOptions { UseHeadlessDrawing = false });
}

public sealed class AppTests
{
    // Where to save pictures of the pages, for the docs. Not set in normal runs.
    static readonly string? Pictures = Environment.GetEnvironmentVariable("ARGUS_PICTURES");

    static bool Light { get; } = Environment.GetEnvironmentVariable("ARGUS_LIGHT") == "1";

    static async Task<MainWindow> Open(FakeAgent agent)
    {
        Application.Current!.RequestedThemeVariant = Light ? ThemeVariant.Light : ThemeVariant.Dark;
        // The size that a test before this one gave the window.
        File.Delete(Path.Combine(AppContext.BaseDirectory, "..", "window.json"));
        var window = new MainWindow(new Session(agent.Client()));
        window.Show();
        await Until(() => window.GetVisualDescendants().OfType<TextBlock>().Any(t => t.Text == "Version 1.3.0"));
        return window;
    }

    static async Task Until(Func<bool> done, int seconds = 5)
    {
        for (var i = 0; i < 40 * seconds && !done(); i++)
            await Task.Delay(25);
        Assert.True(done(), $"it did not happen in {seconds} seconds");
    }

    static T Named<T>(MainWindow w, string name)
        where T : Control =>
        w.GetVisualDescendants().OfType<T>().LastOrDefault(c => AutomationProperties.GetName(c) == name && c.IsEffectivelyVisible)
        ?? throw new InvalidOperationException($"no {typeof(T).Name} called {name}");

    static void Click(MainWindow w, string name) => Named<Button>(w, name).RaiseEvent(new RoutedEventArgs(Button.ClickEvent));

    static bool Has(MainWindow w, string button) =>
        w.GetVisualDescendants().OfType<Button>().Any(b => AutomationProperties.GetName(b) == button && b.IsEffectivelyVisible);

    static bool Says(MainWindow w, string text) =>
        w.GetVisualDescendants().OfType<TextBlock>().Any(t => t.IsEffectivelyVisible && t.Text?.Contains(text, StringComparison.Ordinal) == true);

    static JsonElement Body(FakeAgent agent, string request) => agent.Changes.Last(c => c.Request == request).Body;

    static async Task Picture(MainWindow w, string name)
    {
        if (Pictures is not null)
            await Task.Delay(1200); // the eye takes its colour
        AvaloniaHeadlessPlatform.ForceRenderTimerTick(3);
        using var frame = w.CaptureRenderedFrame();
        Assert.NotNull(frame);
        if (Pictures is not null)
            frame.Save(Path.Combine(Pictures, name + ".png"), new Avalonia.Media.Imaging.PngBitmapEncoderOptions());
    }

    [AvaloniaTheory]
    [InlineData(false, "All is well")]
    [InlineData(true, "Worth a look")]
    public async Task The_headline_agrees_with_the_colours(bool filling, string headline)
    {
        using var agent = new FakeAgent { Filling = filling };
        var w = await Open(agent);
        await Until(() => Says(w, headline));
        Assert.Equal(filling, Says(w, "server disk /media: 83% full"));
        await Picture(w, filling ? "filling" : "fine");
    }

    [AvaloniaTheory]
    [InlineData("Overview")]
    [InlineData("Machines")]
    [InlineData("Services")]
    [InlineData("Checks")]
    [InlineData("Connections")]
    [InlineData("Phone")]
    [InlineData("Access")]
    [InlineData("Settings")]
    public async Task Every_page_is_shown_without_scrolling(string name)
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        var page = w.Open(name);
        if (name == "Machines")
            w.OpenMachine("server");
        await Task.Delay(400);
        var scroll = (ScrollViewer)page.Content!;
        Assert.True(scroll.Extent.Height <= scroll.Viewport.Height + 1, $"{scroll.Extent.Height} does not fit in {scroll.Viewport.Height}");
        await Picture(w, name.ToLowerInvariant());
        w.Close();
    }

    [AvaloniaFact]
    public async Task The_window_takes_the_colours_of_Windows()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Services");
        var card = Palette.Surface1;
        Application.Current!.RequestedThemeVariant = Light ? ThemeVariant.Dark : ThemeVariant.Light;
        Assert.NotEqual(card, Palette.Surface1);
        await Until(() => Says(w, "Jellyfin"));
        Assert.All(w.GetVisualDescendants().OfType<Border>().Where(b => b.Classes.Contains("card") && !b.Classes.Contains("click")), b =>
            Assert.Equal(Palette.Surface1, b.Background)
        );
        w.Close();
    }

    [AvaloniaFact]
    public async Task Problems_come_first()
    {
        using var agent = new FakeAgent { Trouble = true };
        var w = await Open(agent);
        Assert.True(Says(w, "2 things need your attention"));
        Assert.True(Says(w, "/media is 94% full"));
        await Picture(w, "trouble");
        w.Close();
    }

    [AvaloniaFact]
    public async Task What_is_down_is_started_again_with_one_click()
    {
        var going = new TaskCompletionSource();
        using var agent = new FakeAgent
        {
            Trouble = true,
            Mends = true,
            Mending = going.Task,
        };
        var w = await Open(agent);
        await Until(() => Says(w, "2 things need your attention"));
        await Picture(w, "fix");
        Click(w, "Restart");
        await Until(() => Says(w, "Starting…"));
        await Until(() => agent.Changes.Any(c => c.Request == "POST /v1/fix"));
        Assert.Equal("service:s5", Body(agent, "POST /v1/fix").GetProperty("key").GetString());
        Assert.Throws<InvalidOperationException>(() => Named<Button>(w, "Restart"));
        await Picture(w, "fix-going");
        going.SetResult();
        await Until(() => Says(w, "Navidrome answers again after 12 seconds"));
        Assert.True(Says(w, "1 thing needs your attention"));
        Assert.False(w.Sheets.IsVisible);
        await Picture(w, "fix-done");
        await Until(() => !Says(w, "Navidrome answers again"), 10);
        Assert.True(Says(w, "/media is 94% full"));
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_fix_that_fails_says_why()
    {
        using var agent = new FakeAgent { Trouble = true, Mends = true };
        var w = await Open(agent);
        await Until(() => Says(w, "Navidrome is down"));
        agent.Refuse = "Navidrome was started, but isn't well after a minute. Its own log may say why";
        Click(w, "Restart");
        await Until(() => Says(w, "Its own log may say why."));
        Assert.True(Says(w, "Navidrome is down"));
        await Picture(w, "fix-failed");
        Click(w, "Try again");
        await Until(() => Says(w, "Navidrome answers again after 12 seconds"));
        w.Close();
    }

    [AvaloniaFact]
    public async Task Fixes_are_switched_on_first()
    {
        using var agent = new FakeAgent { Trouble = true };
        var w = await Open(agent);
        Assert.Throws<InvalidOperationException>(() => Named<Button>(w, "Restart"));
        w.Open("Settings");
        await Until(() => Says(w, "Let Argus start and stop things"));
        Assert.False(Says(w, "What it can start"));
        Named<ToggleSwitch>(w, "Let Argus start and stop things").IsChecked = true;
        await Until(() => Says(w, "5 of 7 things, and 1 more once you allow it"));
        await Picture(w, "fixes");
        Click(w, "Show");
        await Until(() => Says(w, "docker restart navidrome"));
        Assert.True(Says(w, "server has to allow it once"));
        Assert.True(Says(w, "Nothing was found that Argus could start"));
        await Task.Delay(200);
        await Picture(w, "fixes-list");
        Click(w, "Look again");
        await Until(() => agent.Changes.Any(c => c.Request == "POST /v1/fixes/find"));
        w.Open("Overview");
        await Until(() => Named<Button>(w, "Restart") is not null);
        w.Close();
    }

    [AvaloniaFact]
    public async Task AlertsAreSetUpHere()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Settings");
        await Until(() => Says(w, "it answered 404 Not Found"));
        Click(w, "Set up ntfy");
        await Until(() => Says(w, "Subscribe to it in the ntfy app"));
        Click(w, "Send a test");
        await Until(() => Says(w, "It should arrive in a moment"));
        await Picture(w, "alerts");
        Click(w, "Save");
        await Until(() => Says(w, "To the topic argus-k3v9qx7m2p4w8r6t"));
        var sent = Body(agent, "PUT /v1/alerts/ntfy");
        Assert.True(sent.GetProperty("on").GetBoolean());
        Assert.Equal("argus-k3v9qx7m2p4w8r6t", sent.GetProperty("topic").GetString());
    }

    [AvaloniaFact]
    public async Task A_fix_of_ones_own_is_a_name_and_a_script()
    {
        using var agent = new FakeAgent { Mends = true };
        var w = await Open(agent);
        w.Open("Settings");
        await Until(() => Says(w, "Custom fixes"));
        Click(w, "Add a fix");
        await Until(() => Says(w, "What it runs"));
        Named<TextBox>(w, "Name").Text = "Clear the cache";
        Named<ComboBox>(w, "On").SelectedIndex = 1;
        Named<TextBox>(w, "What it runs").Text = "cd /srv/cache\nrm -rf old";
        await Picture(w, "fix-new");
        Click(w, "Save");
        await Until(() => Says(w, "Clear the cache"));
        Click(w, "Custom fixes");
        await Until(() => Says(w, "has not been run yet"));
        var (request, body) = agent.Changes.Single(c => c.Request.StartsWith("PUT /v1/fixes/custom/", StringComparison.Ordinal));
        Assert.Equal("Clear the cache", body.GetProperty("name").GetString());
        Assert.Equal("server", body.GetProperty("host").GetString());
        Assert.Equal("cd /srv/cache\nrm -rf old", body.GetProperty("script").GetString());

        Click(w, "Run Clear the cache");
        await Until(() => Says(w, "1.4 GB freed"));
        Assert.Equal("custom:" + request.Split('/')[^1], Body(agent, "POST /v1/fix").GetProperty("key").GetString());
        await Picture(w, "fix-own");

        Click(w, "Change Clear the cache");
        await Until(() => Says(w, "What it runs"));
        Click(w, "Delete");
        await Until(() => Says(w, "Delete Clear the cache?"));
        Click(w, "Delete");
        await Until(() => agent.Changes.Any(c => c.Request == "DELETE " + request["PUT ".Length..]));
        await Until(() => Says(w, "There is none yet"));
        w.Close();
    }

    [AvaloniaTheory]
    [InlineData("service", "Windows has to allow it once", "Allow", "Argus may start and stop Paperless-svc now.")]
    [InlineData("program", "Let it run as you", "Take over", "Paperless answers again after 4 seconds.")]
    public async Task Windows_is_asked_for_an_administrator(string guarded, string title, string button, string said)
    {
        using var agent = new FakeAgent { Mends = true, Guarded = guarded };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        Press(w, "Paperless");
        await Until(() => Says(w, title));
        Assert.Throws<InvalidOperationException>(() => Named<Button>(w, "Restart"));
        await Picture(w, "allow-" + guarded);
        Click(w, button);
        await Until(() => Says(w, said) || Says(w, said.TrimEnd('.')));
        await Until(() => Says(w, "paperless.exe") && !Says(w, title));
        var (_, body) = agent.Changes.Single(c => c.Request == "POST /v1/fixes/allow");
        Assert.Equal("service:s7", body.GetProperty("key").GetString());
        Named<Button>(w, "Restart");
        w.Close();
    }

    // Services and checks lie on the left of the tail.
    static void PointAt(MainWindow w, string feather)
    {
        var tail = w.GetVisualDescendants().OfType<FeatherView>().Single();
        var from = tail.TranslatePoint(new(0, 0), w)!.Value;
        for (var x = 0.0; x < tail.Bounds.Width / 2 && !Says(w, feather); x += 6)
        for (var y = 0.0; y < tail.Bounds.Height && !Says(w, feather); y += 6)
            w.MouseMove(from + new Vector(x, y));
        Assert.True(Says(w, feather));
    }

    [AvaloniaFact]
    public async Task Every_feather_says_what_it_is_and_opens_it()
    {
        using var agent = new FakeAgent { Trouble = true };
        var w = await Open(agent);
        await Task.Delay(1000); // the tail unfolds
        PointAt(w, "Down: connection refused");
        Assert.True(Says(w, "Navidrome on Server"));
        await Picture(w, "feather");
        w.GetVisualDescendants().OfType<Control>().Single(c => AutomationProperties.GetName(c) == "27 things watched, 2 in trouble").Focus();
        w.KeyPressQwerty(PhysicalKey.Enter, RawInputModifiers.None);
        await Until(() => Says(w, "Down: connection refused"));
        Click(w, "Edit");
        await Until(() => w.GetVisualDescendants().OfType<TextBox>().Any(t => AutomationProperties.GetName(t) == "Name" && t.Text == "Navidrome"));
        w.Close();
    }

    static async Task<(MainWindow Window, TimelineView Wave)> OpenPast(FakeAgent agent)
    {
        var w = await Open(agent);
        await Until(() => w.GetVisualDescendants().OfType<TimelineView>().SingleOrDefault() is { IsEffectivelyVisible: true, Bounds.Width: > 0 });
        await Task.Delay(1000); // the tail unfolds
        return (w, w.GetVisualDescendants().OfType<TimelineView>().Single());
    }

    [AvaloniaFact]
    public async Task Dragging_the_wave_looks_back()
    {
        using var agent = new FakeAgent { Trouble = true };
        var (w, wave) = await OpenPast(agent);
        var height = w.Height;
        Avalonia.Point At(double share) => wave.TranslatePoint(new(12 + share * (wave.Bounds.Width - 24), 26), w)!.Value;
        w.MouseDown(At(0.9), MouseButton.Left);
        w.MouseMove(At(0.7));
        Assert.True(Says(w, "All was well"));
        Assert.False(Says(w, "/media is 94% full")); // that is now
        w.MouseMove(At(0.53));
        Assert.True(Says(w, "3 things needed attention"));
        Assert.True(Says(w, "ago"));
        await Task.Delay(300);
        await Picture(w, "rewind");
        w.MouseMove(At(0.58));
        Assert.True(Says(w, "2 things needed attention")); // Sonarr is back
        w.MouseMove(At(0.33));
        Assert.True(Says(w, "vaultwarden was unhealthy"));
        w.MouseMove(At(0.05));
        Assert.True(Says(w, "Argus was asleep"));
        await Picture(w, "asleep");
        w.MouseMove(At(1));
        w.MouseUp(At(1), MouseButton.Left);
        Assert.True(Says(w, "2 things need your attention"));
        Assert.True(Says(w, "/media is 94% full"));
        await Task.Delay(100);
        Assert.Equal(height, w.Height);
        w.Close();
    }

    [AvaloniaFact]
    public async Task The_keyboard_steps_through_what_happened()
    {
        using var agent = new FakeAgent();
        var (w, wave) = await OpenPast(agent);
        wave.Focus();
        void Press(PhysicalKey key) => w.KeyPressQwerty(key, RawInputModifiers.None);
        Press(PhysicalKey.ArrowLeft);
        await Until(() => Says(w, "Updated to 10.11.1")); // the feather says it, too
        Press(PhysicalKey.Home);
        await Until(() => Says(w, "Argus was asleep"));
        Press(PhysicalKey.ArrowRight);
        await Until(() => Says(w, "All was well"));
        Press(PhysicalKey.Escape);
        await Until(() => Says(w, "All is well"));
        Assert.Null(wave.At);
        w.Close();
    }

    [AvaloniaFact]
    public async Task What_happened_is_listed_and_a_click_looks_back_at_it()
    {
        using var agent = new FakeAgent();
        var (w, wave) = await OpenPast(agent);
        List<HappeningRow> Rows() => [.. w.GetVisualDescendants().OfType<HappeningList>().Single().GetVisualDescendants().OfType<HappeningRow>()];
        string First() => AutomationProperties.GetName(Rows()[0])!;
        Assert.Equal(6, Rows().Count);
        Assert.Contains("jellyfin on server updated to 10.11.1", First(), StringComparison.Ordinal);
        await Picture(w, "happenings");
        Click(w, "Show all 11");
        Assert.Equal(11, Rows().Count);
        Assert.Contains("Argus Agent is back", AutomationProperties.GetName(Rows()[^1])!, StringComparison.Ordinal);
        await Picture(w, "happenings-all");
        Rows()[^2].Focus(); // vaultwarden
        w.KeyPressQwerty(PhysicalKey.Enter, RawInputModifiers.None);
        await Until(() => Says(w, "Back to now") && Rows()[^2].Background == Palette.Surface3);
        Assert.NotNull(wave.At);
        Assert.Equal((0.45, 1.0), (Rows()[0].Opacity, Rows()[^1].Opacity)); // what came later is dimmed
        await Picture(w, "happenings-back");
        Click(w, "Back to now");
        await Until(() => Says(w, "All is well"));
        Assert.Equal(1, Rows()[0].Opacity);
        await Until(() => Rows()[^2].Background != Palette.Surface3); // it fades
        Click(w, "Show fewer");
        Assert.Equal(6, Rows().Count);
        w.Close();
    }

    [AvaloniaFact]
    public async Task It_can_be_played()
    {
        using var agent = new FakeAgent();
        var (w, wave) = await OpenPast(agent);
        var seen = new List<string>();
        wave.Reached += all => seen.AddRange(all.Select(e => e.Name));
        Click(w, "Play it back");
        await Until(() => seen.Contains("Argus Agent"));
        Click(w, "Pause");
        var at = wave.At;
        await Task.Delay(300);
        Assert.Equal(at, wave.At);
        Click(w, "Back to now");
        await Until(() => Says(w, "All is well"));
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_new_agent_says_what_to_do_first()
    {
        using var agent = new FakeAgent { Empty = true, Network = false };
        var w = await Open(agent);
        Assert.True(Says(w, "Make it yours"));
        await Picture(w, "welcome");
        w.Open("Phone");
        await Until(() => Says(w, "Your phone can't reach the agent yet"));
        Click(w, "Let phones connect");
        await Until(() => Says(w, "192.168.1.20"));
        w.Close();
    }

    static void Press(MainWindow w, string card) =>
        Named<Border>(w, card)
            .RaiseEvent(
                new KeyEventArgs
                {
                    RoutedEvent = InputElement.KeyDownEvent,
                    Key = Key.Enter,
                    Source = Named<Border>(w, card),
                }
            );

    [AvaloniaFact]
    public async Task Clicking_a_service_shows_what_can_be_done()
    {
        using var agent = new FakeAgent { Mends = true };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        var card = Named<Border>(w, "Sonarr");
        var middle = card.TranslatePoint(new(40, card.Bounds.Height / 2), w)!.Value;
        w.MouseDown(middle, MouseButton.Left);
        w.MouseUp(middle, MouseButton.Left);
        await Until(() => Says(w, "When it goes down"));
        Assert.False(Says(w, "Kind")); // that is the form to edit it
        await Picture(w, "service");
        Click(w, "RSS sync");
        await Until(() => Says(w, "RSS sync has started"));
        Assert.Equal("rss", Body(agent, "POST /v1/services/s2/do").GetProperty("action").GetString());
        Click(w, "Restart");
        await Until(() => Says(w, "Sonarr answers again after 7 seconds"));
        Assert.Equal("restart", Body(agent, "POST /v1/fix").GetProperty("do").GetString());
        Named<ComboBox>(w, "When it goes down").SelectedIndex = 1;
        await Until(() => agent.Auto && Says(w, "Ten seconds after it stops"));
        Click(w, "Edit");
        await Until(() => Says(w, "Kind"));
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_service_can_have_fixes_of_its_own()
    {
        using var agent = new FakeAgent { Mends = true, Auto = true };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        Press(w, "Sonarr");
        await Until(() => Says(w, "Custom fixes"));
        Assert.Equal(2, Named<ComboBox>(w, "When it goes down").ItemCount);
        Click(w, "Add a fix");
        await Until(() => Says(w, "What it runs"));
        Assert.True(Says(w, "A fix for Sonarr"));
        Named<TextBox>(w, "Name").Text = "Remove stale locks";
        Named<TextBox>(w, "What it runs").Text = "cd /srv/sonarr\nrm -f *.lock";
        await Picture(w, "service-fix-new");
        Click(w, "Save");
        await Until(() => Says(w, "Remove stale locks") && Says(w, "Has not been run yet"));
        Assert.Equal("cd /srv/sonarr\nrm -f *.lock", agent.OwnFixes.Single().Value.GetProperty("script").GetString());
        var first = agent.OwnFixes.Single().Key;

        Click(w, "Add a fix");
        await Until(() => Says(w, "What it runs"));
        Named<TextBox>(w, "Name").Text = "Clear the cache";
        Named<TextBox>(w, "What it runs").Text = "rm -rf /srv/sonarr/cache";
        Click(w, "Save");
        await Until(() => Says(w, "Clear the cache") && agent.OwnFixes.Count == 2 && Named<ComboBox>(w, "When it goes down").ItemCount == 4);

        // One of them takes the place of starting it again.
        Named<ComboBox>(w, "When it goes down").SelectedIndex = 2;
        await Until(() => agent.AutoFix == first && Says(w, "as soon as it counts as down"));
        Assert.False(agent.Auto);
        Assert.Equal("auto-fix:" + first, Body(agent, "POST /v1/fix").GetProperty("do").GetString());

        Click(w, "Run Remove stale locks");
        await Until(() => Says(w, "Its script runs on server"));
        Click(w, "Run");
        await Until(() => w.GetVisualDescendants().OfType<SelectableTextBlock>().Any(t => t.Text == "Removed 3 stale locks"));
        Assert.Equal("fix:" + first, Body(agent, "POST /v1/fix").GetProperty("do").GetString());
        await Picture(w, "service-fix");

        Click(w, "Change Remove stale locks");
        await Until(() => Says(w, "What it runs"));
        Assert.Equal("cd /srv/sonarr\nrm -f *.lock", Named<TextBox>(w, "What it runs").Text);
        Click(w, "Delete");
        await Until(() => Says(w, "Delete Remove stale locks?"));
        Click(w, "Delete");
        await Until(() => Says(w, "Argus only tells you"));
        Assert.Equal(3, Named<ComboBox>(w, "When it goes down").ItemCount);
        w.Close();
    }

    [AvaloniaFact]
    public async Task Stopping_a_program_is_asked_about()
    {
        using var agent = new FakeAgent { Mends = true };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        Press(w, "Paperless");
        await Until(() => Says(w, "When it goes down"));
        Click(w, "Stop");
        await Until(() => Says(w, "Stop Paperless?"));
        Assert.DoesNotContain(agent.Changes, c => c.Request == "POST /v1/fix");
        await Picture(w, "service-stop");
        Click(w, "Stop");
        await Until(() => Says(w, "Paperless is stopped"));
        Assert.Equal("stop", Body(agent, "POST /v1/fix").GetProperty("do").GetString());
        await Until(() => w.GetVisualDescendants().OfType<Button>().Any(b => AutomationProperties.GetName(b) == "Start" && b.IsEffectivelyEnabled));
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_right_click_offers_to_edit()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        var menu = Assert.IsType<MenuFlyout>(Named<Border>(w, "Sonarr").ContextFlyout);
        var edit = menu.Items.OfType<MenuItem>().Single(i => i.Header as string == "Edit…");
        edit.RaiseEvent(new RoutedEventArgs(MenuItem.ClickEvent));
        await Until(() => Says(w, "Kind"));
        Assert.Equal("Sonarr", Named<TextBox>(w, "Name").Text);
        w.Close();
    }

    [AvaloniaFact]
    public async Task How_a_service_runs_can_be_chosen()
    {
        using var agent = new FakeAgent { Mends = true };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        Press(w, "Sonarr");
        await Until(() => Says(w, "When it goes down"));
        Click(w, "Change");
        await Until(() => Says(w, "Argus found out by itself"));
        w.GetVisualDescendants().OfType<ListBox>().Last(l => l.IsEffectivelyVisible).SelectedIndex = 2;
        await Until(() => Says(w, "The container, closest first"));
        Press(w, "/srv/sonarr/logs/sonarr.debug.txt");
        await Task.Delay(100);
        await Picture(w, "runs-container");
        Click(w, "Save");
        await Until(() => agent.Changes.Any(c => c.Request == "PUT /v1/controls/s2"));
        var sent = Body(agent, "PUT /v1/controls/s2");
        Assert.Equal("docker", sent.GetProperty("kind").GetString());
        Assert.Equal("sonarr", sent.GetProperty("name").GetString()); // the closest was chosen already
        Assert.Equal(
            ["/srv/sonarr/logs/sonarr.txt", "/srv/sonarr/logs/sonarr.debug.txt"],
            sent.GetProperty("logs").EnumerateArray().Select(l => l.GetString())
        );
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_program_is_chosen_by_its_file()
    {
        using var agent = new FakeAgent { Mends = true };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        Press(w, "Paperless");
        await Until(() => Says(w, "When it goes down"));
        Click(w, "Change");
        await Until(() => Says(w, "The program's file"));
        await Picture(w, "runs-program");
        Named<TextBox>(w, "Started with").Text = "--quiet";
        Click(w, "Save");
        await Until(() => agent.Changes.Any(c => c.Request == "PUT /v1/controls/s7"));
        var sent = Body(agent, "PUT /v1/controls/s7");
        Assert.Equal(@"C:\Tools\Paperless\paperless.exe", sent.GetProperty("path").GetString());
        Assert.Equal("--quiet", sent.GetProperty("options").GetString());
        w.Close();
    }

    [AvaloniaFact]
    public async Task Logs_can_be_searched()
    {
        using var agent = new FakeAgent { Mends = true };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        Press(w, "Sonarr");
        await Until(() => Says(w, "When it goes down"));
        Click(w, "Logs");
        LogPaper Log() => Named<LogPaper>(w, "Log");
        string[] Lines() => string.Concat(Log().Inlines!.OfType<Avalonia.Controls.Documents.Run>().Select(r => r.Text)).Split('\n');
        await Until(() => w.GetVisualDescendants().OfType<LogPaper>().Any(t => t.Inlines?.Count > 60));
        Assert.Equal(62, Lines().Length);
        await Task.Delay(100);
        await Picture(w, "logs");
        var search = Named<TextBox>(w, "Only lines with");
        search.Text = "couldn't reach";
        await Until(() => Lines().Length == 1 && Says(w, "1 of 62 lines"));
        Assert.Contains("DownloadService", Lines()[0], StringComparison.Ordinal);
        search.Text = @"192\.168\.1\.2\d:|warn";
        await Until(() => Says(w, "No line has that."));
        Click(w, "Regular expression");
        await Until(() => Says(w, "5 of 62 lines")); // four addresses, and the warning
        await Task.Delay(100);
        await Picture(w, "logs-pattern");
        search.Text = "(";
        await Until(() => Says(w, "That isn't a complete regular expression yet."));
        search.Text = "";
        await Until(() => Lines().Length == 62);
        w.Close();
    }

    // The same lines as in the tests of the phone app and the page.
    [Fact]
    public void Log_lines_are_taken_apart()
    {
        using var samples = JsonDocument.Parse(File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "log-lines.json")));
        foreach (var sample in samples.RootElement.EnumerateArray())
        {
            var line = sample.GetProperty("line").GetString()!;
            var spans = LogLook.Read(line);
            Assert.Equal(line, string.Concat(spans.Select(s => line[s.Start..s.End])));
            Assert.Equal(
                sample.GetProperty("parts").EnumerateArray().Select(p => p.GetString()),
                spans.Where(s => s.Part != LogPart.Text).Select(s => $"{s.Part.ToString().ToLowerInvariant()} {line[s.Start..s.End]}")
            );
        }
    }

    [AvaloniaFact]
    public async Task A_compose_file_fills_in_what_fits()
    {
        using var agent = new FakeAgent { Mends = true };
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        ((MenuFlyout)Named<Button>(w, "More").Flyout!)
            .Items.OfType<MenuItem>()
            .Single(i => i.Header as string == "Fill in from a Compose file…")
            .RaiseEvent(new RoutedEventArgs(MenuItem.ClickEvent));
        await Until(() => Says(w, "Known from your containers"));
        await Picture(w, "compose");
        Click(w, "Read it");
        await Until(() => w.GetVisualDescendants().OfType<ComboBox>().Any(b => AutomationProperties.GetName(b) == "Service of sonarr"));
        Assert.Equal("Sonarr", Named<ComboBox>(w, "Service of sonarr").SelectedItem);
        Assert.Equal(0, Named<ComboBox>(w, "Service of caddy").SelectedIndex);
        Named<ComboBox>(w, "Service of caddy").SelectedItem = "Sonarr";
        Click(w, "Save");
        await Until(() => Says(w, "Sonarr is chosen twice"));
        Named<ComboBox>(w, "Service of caddy").SelectedItem = "Jellyfin";
        await Task.Delay(100);
        await Picture(w, "compose-matches");
        Named<ComboBox>(w, "Service of navidrome").SelectedIndex = 0;
        Click(w, "Save");
        await Until(() => Says(w, "2 services can now"));
        Assert.Equal(
            ["sonarr s2", "caddy s1"],
            Body(agent, "PUT /v1/compose")
                .GetProperty("matches")
                .EnumerateArray()
                .Select(m => m.GetProperty("entry").GetString() + " " + m.GetProperty("service").GetString())
        );
        w.Close();
    }

    [AvaloniaFact]
    public async Task Adding_a_service_sends_it()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        ((Services)w.Open("Services")).Edit(null);
        await Task.Delay(100);
        Named<ComboBox>(w, "Kind").SelectedIndex = 1;
        Assert.Equal("Jellyfin", Named<TextBox>(w, "Name").Text);
        Assert.Equal("8096", Named<TextBox>(w, "Port").Text);
        await Picture(w, "service-dialog");
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        var (request, body) = agent.Changes.Last();
        Assert.StartsWith("PUT /v1/services/", request, StringComparison.Ordinal);
        Assert.Equal("jellyfin", body.GetProperty("type").GetString());
        Assert.Equal("h1", body.GetProperty("host").GetString());
        Assert.False(body.TryGetProperty("apiKey", out _));
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_saved_key_stays_unless_it_is_removed()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        var page = (Services)w.Open("Services");
        page.Edit("s1");
        await Task.Delay(100);
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        Assert.False(Body(agent, "PUT /v1/services/s1").TryGetProperty("apiKey", out _));
        page.Edit("s1");
        await Task.Delay(100);
        w.GetVisualDescendants().OfType<CheckBox>().First(c => c.Content as string == "Remove the saved key").IsChecked = true;
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        Assert.Equal("", Body(agent, "PUT /v1/services/s1").GetProperty("apiKey").GetString());
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_refusal_is_explained_and_the_form_stays()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        ((Services)w.Open("Services")).Edit("s2");
        await Task.Delay(100);
        agent.Refuse = "the name is taken";
        Click(w, "Save");
        await Until(() => Says(w, "The name is taken."));
        Assert.True(w.Sheets.IsVisible);
        w.Close();
    }

    [AvaloniaFact]
    public async Task Checks_say_what_is_wrong()
    {
        using var agent = new FakeAgent { Ajar = true };
        var w = await Open(agent);
        await Until(() => Says(w, "Services and checks"));
        w.Open("Checks");
        await Until(() => Says(w, "Open to everyone, without a login"));
        Assert.True(Says(w, "photos.example.com  ·  login at login.example.com"));
        Assert.True(Says(w, "Not changed for 2 days"));
        Assert.True(Says(w, "Last one 2d 5h ago, every day"));
        await Task.Delay(1200);
        await Picture(w, "checks-trouble");
        Click(w, "Look now");
        await Until(() => agent.Changes.Any(c => c.Request == "POST /v1/checks/c4/look"));
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_check_opens_from_its_feather()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        await Task.Delay(1000); // the tail unfolds
        PointAt(w, "Nightly on server");
        w.GetVisualDescendants().OfType<Control>().Single(c => AutomationProperties.GetName(c) == "27 things watched, all fine").Focus();
        w.KeyPressQwerty(PhysicalKey.Enter, RawInputModifiers.None);
        await Until(() => w.Sheets.IsVisible);
        await Task.Delay(100);
        Assert.Equal("Nightly", Named<TextBox>(w, "Name").Text);
        Assert.Equal("/srv/backups/nightly", Named<TextBox>(w, "Folder").Text);
        Assert.Equal("server", Named<ComboBox>(w, "On").SelectedItem);
        await Picture(w, "check-dialog");
        Named<ComboBox>(w, "A new one comes").SelectedIndex = 2;
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        var body = Body(agent, "PUT /v1/checks/c3");
        Assert.Equal(168, body.GetProperty("hours").GetInt32());
        Assert.Equal("server", body.GetProperty("host").GetString());
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_check_opens_from_its_problem()
    {
        using var agent = new FakeAgent { Ajar = true };
        var w = await Open(agent);
        var problem = Named<Border>(w, "Photos is open to everyone, without a login");
        problem.RaiseEvent(
            new KeyEventArgs
            {
                RoutedEvent = InputElement.KeyDownEvent,
                Key = Key.Enter,
                Source = problem,
            }
        );
        await Until(() => w.Sheets.IsVisible);
        await Task.Delay(100);
        Assert.Equal("https://photos.example.com", Named<TextBox>(w, "Address").Text);
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_check_that_can_not_work_is_refused()
    {
        using var agent = new FakeAgent { Unchecked = true };
        var w = await Open(agent);
        w.Open("Checks");
        await Until(() => Says(w, "A login that has to ask") && Says(w, "A backup that has to come"));
        await Task.Delay(1200);
        await Picture(w, "checks-empty");
        Click(w, "Add a check");
        await Task.Delay(100);
        Named<TextBox>(w, "Address").Text = "photos.example.com";
        agent.Refuse = "nobody asks for a login there";
        Click(w, "Save");
        await Until(() => Says(w, "Nobody asks for a login there."));
        await Task.Delay(700);
        await Picture(w, "check-refused");
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        var (request, body) = agent.Changes.Last();
        Assert.StartsWith("PUT /v1/checks/", request, StringComparison.Ordinal);
        Assert.Equal("login", body.GetProperty("kind").GetString());
        Assert.Equal("photos.example.com", body.GetProperty("url").GetString());
        w.Close();
    }

    [AvaloniaFact]
    public async Task Addresses_are_sent_in_the_order_shown()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Machines");
        await Until(() => Says(w, "Addresses"));
        Named<Border>(w, "Server")
            .RaiseEvent(
                new KeyEventArgs
                {
                    RoutedEvent = InputElement.KeyDownEvent,
                    Key = Key.Enter,
                    Source = Named<Border>(w, "Server"),
                }
            );
        await Task.Delay(100);
        await Picture(w, "host-dialog");
        w.GetVisualDescendants().OfType<Button>().First(b => AutomationProperties.GetName(b) == "Try later").RaiseEvent(new RoutedEventArgs(Button.ClickEvent));
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        var sent = Body(agent, "PUT /v1/hosts/h1").GetProperty("addresses").EnumerateArray().ToList();
        Assert.Equal(["10.0.0.1", "192.168.1.10"], sent.Select(a => a.GetProperty("address").GetString()));
        Assert.Equal([1, 2], sent.Select(a => a.GetProperty("priority").GetInt32()));
        Assert.Equal("Home", sent[1].GetProperty("ssid").GetString()); // the phone's, kept
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_service_can_go_on_a_machine_that_is_there_already()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        ((Services)w.Open("Services")).Edit(null);
        await Until(() => Says(w, "Runs on"));
        var runsOn = Named<ComboBox>(w, "Runs on");
        Assert.Equal(["Server", "desktop", "Another machine…"], runsOn.ItemsSource!.Cast<string>()); // server is there by its address
        Named<TextBox>(w, "Name").Text = "Notes";
        Named<TextBox>(w, "Port").Text = "8080";
        runsOn.SelectedIndex = 1;
        Assert.False(Says(w, "Its address"));
        await Picture(w, "service-new");
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        Assert.Equal(
            "machine:desktop",
            agent.Changes.Single(c => c.Request.StartsWith("PUT /v1/services/", StringComparison.Ordinal)).Body.GetProperty("host").GetString()
        );

        ((Services)w.Open("Services")).Edit(null);
        await Until(() => Says(w, "Runs on"));
        Named<ComboBox>(w, "Runs on").SelectedIndex = 2;
        await Until(() => Says(w, "Its address"));
        Named<TextBox>(w, "Name").Text = "Router";
        Named<TextBox>(w, "Port").Text = "80";
        Named<TextBox>(w, "Its name").Text = "Hallway";
        Named<TextBox>(w, "Its address").Text = "192.168.1.1";
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        var (request, body) = agent.Changes.Single(c => c.Request.StartsWith("PUT /v1/hosts/", StringComparison.Ordinal));
        Assert.Equal("192.168.1.1", body.GetProperty("addresses")[0].GetProperty("address").GetString());
        Assert.Equal(
            request["PUT /v1/hosts/".Length..],
            agent.Changes.Last(c => c.Request.StartsWith("PUT /v1/services/", StringComparison.Ordinal)).Body.GetProperty("host").GetString()
        );
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_machine_can_be_only_an_address()
    {
        using var agent = new FakeAgent { Router = true };
        var w = await Open(agent);
        w.OpenMachine("server");
        await Until(() => Says(w, "Only its address is known"));
        await Picture(w, "machines-addresses");
        Press(w, "Router");
        await Until(() => Says(w, "Watch it"));
        Click(w, "Watch it");
        await Until(() => Says(w, "Reach it through"));
        Assert.Equal("Router", Named<TextBox>(w, "Name").Text);
        Assert.Equal("192.168.1.1", Named<TextBox>(w, "Address").Text);
        Click(w, "Cancel");
        await Until(() => !w.Sheets.IsVisible);

        ((Machines)w.Open("Machines")).Add();
        await Until(() => Says(w, "Reach it through"));
        var ways = w.GetVisualDescendants().OfType<ListBox>().First(l => l.ItemsSource is IEnumerable<string> names && names.Contains("Only its address"));
        ways.SelectedIndex = ways.ItemCount - 1;
        Assert.False(Says(w, "Private key"));
        await Picture(w, "machine-address");
        Named<TextBox>(w, "Name").Text = "Printer";
        Named<TextBox>(w, "Address").Text = "192.168.1.5";
        Click(w, "Save");
        await Until(() => !w.Sheets.IsVisible);
        var body = agent.Changes.Single(c => c.Request.StartsWith("PUT /v1/hosts/", StringComparison.Ordinal)).Body;
        Assert.Equal("Printer", body.GetProperty("name").GetString());
        Assert.Equal("192.168.1.5", body.GetProperty("addresses")[0].GetProperty("address").GetString());
        w.Close();
    }

    [AvaloniaTheory]
    [InlineData(false)]
    [InlineData(true)]
    public async Task Long_texts_stay_clear_of_the_buttons(bool narrow)
    {
        using var agent = new FakeAgent
        {
            Trouble = true,
            Mends = true,
            Long = true,
            Router = true,
        };
        var w = await Open(agent);
        if (narrow)
            w.Width = w.MinWidth;
        List<string> over = [];
        // What is only so while a page is being laid out doesn't count.
        async Task<List<string>> Settled(string where)
        {
            for (var i = 0; ; i++)
            {
                var found = Overlaps(w, where).ToList();
                if (found.Count == 0 || i == 10)
                    return found;
                await Task.Delay(100);
            }
        }
        foreach (var page in new[] { "Overview", "Services", "Machines", "Checks", "Connections", "Access", "Settings" })
        {
            w.Open(page);
            if (page == "Machines")
                w.OpenMachine("server");
            await Task.Delay(300);
            over.AddRange(await Settled(page));
            await Picture(w, $"long-{page.ToLowerInvariant()}{(narrow ? "-narrow" : "")}");
        }
        w.Open("Services");
        await Task.Delay(200);
        Press(w, "Navidrome");
        await Until(() => Says(w, "When it goes down"));
        over.AddRange(await Settled("service"));
        await Picture(w, "long-service" + (narrow ? "-narrow" : ""));
        Assert.True(over.Count == 0, string.Join("\n", over));
        w.Close();
    }

    // Texts that end beyond where the next column begins. A scroll bar lies over the page on purpose.
    static IEnumerable<string> Overlaps(MainWindow w, string where) =>
        from g in w.GetVisualDescendants().OfType<Grid>()
        where g.IsEffectivelyVisible && g.ColumnDefinitions.Count > 1 && g.Children.Count > 1
        let first = g.Children[0]
        from t in first.GetVisualDescendants().OfType<TextBlock>().Concat(first is TextBlock own ? [own] : [])
        where t.IsEffectivelyVisible
        from next in g.Children.Skip(1)
        where next is not Avalonia.Controls.Primitives.ScrollBar
        where Grid.GetColumn(next) > Grid.GetColumn(first) && Grid.GetRow(next) == Grid.GetRow(first) && next.Bounds.Width > 0
        let end = t.TranslatePoint(new(t.Bounds.Width, 0), g)
        where end?.X > next.Bounds.X + 1
        select $"{where}: '{t.Text}' ends at {end.Value.X:0}, the next starts at {next.Bounds.X:0}";

    [AvaloniaFact]
    public async Task Cards_can_be_dragged()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Services");
        await Task.Delay(300);
        Avalonia.Point Middle(string name) => Named<Border>(w, name) is var b ? b.TranslatePoint(new(40, b.Bounds.Height / 2), w)!.Value : default;
        var (from, to) = (Middle("Jellyfin"), Middle("Radarr"));
        w.MouseDown(from, MouseButton.Left);
        w.MouseMove(from + new Vector(20, 0));
        w.MouseMove(to);
        w.MouseUp(to, MouseButton.Left);
        await Until(() => agent.Changes.Any(c => c.Request == "PUT /v1/order"));
        Assert.Equal(["s2", "s3", "s1", "s4"], Body(agent, "PUT /v1/order").GetProperty("services").EnumerateArray().Take(4).Select(s => s.GetString()));
        Assert.False(w.Sheets.IsVisible); // dragging is not a click
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_new_machine_is_trusted_by_a_person()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        ((Machines)w.Open("Machines")).Add();
        await Until(() => w.FocusManager!.GetFocusedElement() is TextBox t && AutomationProperties.GetName(t) == "Name");
        Named<TextBox>(w, "Name").Text = "nas";
        Named<TextBox>(w, "Address").Text = "192.168.1.30";
        Named<TextBox>(w, "User").Text = "argus";
        await Task.Delay(100);
        await Picture(w, "machine-dialog");
        Click(w, "Save");
        await Until(() => Says(w, "SHA256:uNiV"));
        Assert.DoesNotContain(agent.Changes, c => c.Request.StartsWith("PUT", StringComparison.Ordinal));
        Click(w, "Yes, trust it");
        await Until(() => !w.Sheets.IsVisible);
        Assert.Equal("nas ssh-ed25519 AAAA", Body(agent, "PUT /v1/machines/nas").GetProperty("hostKey").GetString());
        w.Close();
    }

    [AvaloniaFact]
    public async Task The_pairing_code_is_shown_only_when_asked()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Phone");
        await Until(() => Says(w, "192.168.1.20"));
        Assert.DoesNotContain(agent.Changes, c => c.Request == "POST /v1/pairing");
        Click(w, "Show the code");
        await Until(() => w.GetVisualDescendants().OfType<Image>().Any(i => i.IsEffectivelyVisible && i.Source is not null));
        w.Open("Overview");
        w.Open("Phone");
        Assert.DoesNotContain(w.GetVisualDescendants().OfType<Image>(), i => i.IsEffectivelyVisible);
        w.Close();
    }

    [AvaloniaFact]
    public async Task It_says_when_the_agent_is_gone()
    {
        var agent = new FakeAgent();
        var w = await Open(agent);
        agent.Dispose();
        await w.Session.Refresh();
        await Until(() => Says(w, "The agent is not answering"));
        w.Close();
    }

    [AvaloniaFact]
    public async Task The_changelog_is_read_in_the_window()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Settings");
        await Until(() => Says(w, "Let phones and other computers connect") && Says(w, "Let Argus start and stop things"));
        Click(w, "Changelog");
        await Until(() => Says(w, "Logs you can read"));
        Assert.True(Says(w, "1.3.6") && Says(w, "New") && Says(w, "Installed") && Says(w, "22 December 2026"));
        Assert.False(Says(w, "What's Changed"));
        await Picture(w, "changelog");
        w.Close();
    }

    [AvaloniaFact]
    public async Task The_privacy_policy_is_read_in_the_window()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Settings");
        await Until(() => Says(w, "Let phones and other computers connect") && Says(w, "Let Argus start and stop things"));
        Click(w, "Privacy policy");
        await Until(() => Says(w, "What is sent, and where"));
        await Picture(w, "privacy");
        w.Close();
    }

    [AvaloniaFact]
    public async Task A_changelog_that_does_not_come_says_so()
    {
        using var agent = new FakeAgent { NoGitHub = true };
        var w = await Open(agent);
        w.Open("Settings");
        await Until(() => Says(w, "Let phones and other computers connect") && Says(w, "Let Argus start and stop things"));
        Click(w, "Changelog");
        await Until(() => Says(w, "The agent answered 404"));
        w.Close();
    }

    [AvaloniaFact]
    public async Task PauseAndResume()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.OpenMachine("server");
        await Until(() => Has(w, "Pause"));
        Click(w, "Pause");
        await Until(() => Says(w, "Pause server"));
        await Picture(w, "pause");
        Click(w, "Pause");
        await Until(() => agent.Changes.Any(c => c.Request == "POST /v1/pauses"));
        Assert.Equal(
            ("machine:server", 60),
            (Body(agent, "POST /v1/pauses").GetProperty("key").GetString(), Body(agent, "POST /v1/pauses").GetProperty("minutes").GetInt32())
        );
        w.Open("Overview");
        await Until(() => Says(w, "server is paused until"));
        Click(w, "Resume server");
        await Until(() => !Says(w, "server is paused until"));
        Assert.Equal(0, Body(agent, "POST /v1/pauses").GetProperty("minutes").GetInt32());
    }

    [AvaloniaFact]
    public async Task WhoHasAccess()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.Open("Access");
        await Until(() => Has(w, "Remove Old phone"));
        Assert.True(Says(w, "2 of 4 connected") && Says(w, "Also used from 203.0.113.9") && Says(w, "with its own SSH key on server"));
        await Picture(w, "access");
        Click(w, "Remove Old phone");
        await Until(() => Says(w, "Remove Old phone?"));
        Click(w, "Remove");
        await Until(() => !Has(w, "Remove Old phone"));
        Assert.Contains(agent.Changes, c => c.Request == "DELETE /v1/access/l2");
        Click(w, "Switch off the shared login");
        await Until(() => Has(w, "Switch off"));
        Click(w, "Switch off");
        await Until(() => !Has(w, "Switch off the shared login"));
        Assert.False(Body(agent, "PUT /v1/access/shared").GetProperty("on").GetBoolean());

        Click(w, "Change addresses");
        await Until(() => Says(w, "It hides nothing"));
        Named<TextBox>(w, "One address or range per line").Text = "192.168.1.20-29\n10.0.0.4";
        Click(w, "Save");
        await Until(() => Says(w, "192.168.1.20-29"));
        Assert.Equal(2, Body(agent, "PUT /v1/access/plain").GetProperty("addresses").GetArrayLength());

        Click(w, "Sign in a browser");
        await Until(() => Says(w, "K3V9-QX7M"));
        await Picture(w, "access-code");
        Click(w, "Close");
        Click(w, "Choose networks");
        await Until(() => Says(w, "The agent restarts to change it"));
        Named<CheckBox>(w, "Listen on 10.0.0.2").IsChecked = true;
        Click(w, "Save");
        await Until(() => agent.Changes.Any(c => c.Request == "PUT /v1/setup/network"));
        Assert.Equal(2, Body(agent, "PUT /v1/setup/network").GetProperty("addresses").GetArrayLength());
        w.Close();
    }

    [AvaloniaFact]
    public async Task DismissWhatIsMeantToBeGone()
    {
        using var agent = new FakeAgent { Gone = true };
        var w = await Open(agent);
        await Until(() => Says(w, "server /backup is gone"));
        await Picture(w, "gone");
        Click(w, "Dismiss");
        await Until(() => !Says(w, "server /backup is gone"));
        Assert.Equal("server:disk:/backup", Body(agent, "POST /v1/dismiss").GetProperty("key").GetString());
    }

    [AvaloniaFact]
    public async Task DailyLookForUpdates()
    {
        using var agent = new FakeAgent { Update = "1.4.0" };
        var w = await Open(agent);
        w.Open("Settings");
        await Until(() => Says(w, "Version 1.4.0 is out") && Says(w, "Look for updates once a day"));
        Named<Button>(w, "Install and restart");
        Named<ToggleSwitch>(w, "Look for updates once a day").IsChecked = true;
        await Until(() => agent.Changes.Any(c => c.Request == "PUT /v1/update/daily"));
        Assert.True(Body(agent, "PUT /v1/update/daily").GetProperty("on").GetBoolean());
    }

    [AvaloniaFact]
    public async Task RenameAMachine()
    {
        using var agent = new FakeAgent();
        var w = await Open(agent);
        w.OpenMachine("server");
        await Until(() => Has(w, "Change this machine"));
        Click(w, "Change this machine");
        await Until(() => w.GetVisualDescendants().OfType<TextBox>().Any(t => t.Text == "server"));
        w.GetVisualDescendants().OfType<TextBox>().First(t => t.Text == "server").Text = "box";
        Click(w, "Save");
        await Until(() => agent.Changes.Any(c => c.Request == "PUT /v1/machines/server"));
        var sent = Body(agent, "PUT /v1/machines/server");
        Assert.Equal(("server", "box"), (sent.GetProperty("name").GetString(), sent.GetProperty("rename").GetString()));
    }
}

public sealed class LicenceTests
{
    [Fact]
    public void Every_library_is_listed()
    {
        var text = File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "licences.txt"));
        // The names of the libraries in the build, without what only runs elsewhere or in tests.
        using var deps = JsonDocument.Parse(File.ReadAllText(Path.Combine(AppContext.BaseDirectory, "ArgusAgent.deps.json")));
        foreach (
            var name in deps
                .RootElement.GetProperty("libraries")
                .EnumerateObject()
                .Where(l => l.Value.GetProperty("type").GetString() == "package")
                .Select(l => l.Name.Split('/')[0])
        )
        {
            if (name.StartsWith("Tmds.", StringComparison.Ordinal) || name.StartsWith("Microsoft.", StringComparison.Ordinal))
                continue; // Linux only; .NET itself
            Assert.Contains($"\n{name.Split('.')[0]} (", text, StringComparison.Ordinal);
        }
    }
}

public sealed class PlumageTests
{
    [Fact]
    public void There_are_a_hundred_places_and_more_when_needed()
    {
        Assert.Equal(100, Plumage.Places(0).Count);
        Assert.Equal(100, Plumage.Places(100).Count);
        Assert.Equal(136, Plumage.Places(101).Count);
        Assert.Equal(300, Plumage.Taken(Plumage.Places(300), 300).Distinct().Count());
    }

    [Fact]
    public void They_fill_from_the_inside_and_lie_from_left_to_right()
    {
        var taken = Plumage.Taken(Plumage.Places(0), 12);
        Assert.Equal(9, taken.Count(p => p.Radius == Plumage.Places(0)[0].Radius));
        Assert.Equal(taken.OrderBy(p => p.Angle), taken);
        Assert.True(taken[0].At().X < 0 && taken[^1].At().X > 0 && taken.All(p => p.At().Y < 0));
    }
}

public sealed class TextTests
{
    [Fact]
    public void Shares_are_rounded_down()
    {
        Assert.Equal("100%", Text.Share(1));
        Assert.Equal("99.9%", Text.Share(0.99999));
        Assert.Equal("–", Text.Share(null));
    }

    [Theory]
    [InlineData(512, "512 B")]
    [InlineData(1536L << 20, "1.5 GB")]
    [InlineData(250L << 30, "250 GB")]
    public void Sizes(long bytes, string text) => Assert.Equal(text, Text.Bytes(bytes));

    [Theory]
    [InlineData(59, "59s")]
    [InlineData(3700, "1h 1m")]
    [InlineData(180000, "2d 2h")]
    public void Durations(long seconds, string text) => Assert.Equal(text, Text.Duration(seconds));

    [Theory]
    [InlineData("is not running (exited)", "Not running (exited)", "was not running (exited)")]
    [InlineData("has 8 unreadable sectors", "8 unreadable sectors", "had 8 unreadable sectors")]
    [InlineData("down: connection refused", "Down: connection refused", "was down")]
    [InlineData("did not answer: timeout", "Did not answer: timeout", "did not answer")]
    [InlineData("is open to everyone, without a login", "Open to everyone, without a login", "was open to everyone")]
    [InlineData("has not changed for 3 days", "Not changed for 3 days", "had not changed for 3 days")]
    [InlineData("is out of reach: no connection", "Out of reach: no connection", "was out of reach")]
    [InlineData("can't be checked: a check against bots is in the way", "Can't be checked: a check against bots is in the way", "couldn't be checked")]
    [InlineData("94% full, and completely in about 2 days", "94% full, and completely in about 2 days", "was 94% full")]
    public void Notes(string note, string now, string then) => Assert.Equal((now, then), (Text.Note(note), Text.Was(note)));

    [Theory]
    [InlineData(0.02, "within the hour")]
    [InlineData(1.2, "in about 29 hours")]
    [InlineData(5.4, "in about 5 days")]
    public void Soon(double days, string text) => Assert.Equal(text, Text.Soon(days));

    [Fact]
    public void Sentences() => Assert.Equal("The port is taken.", Text.Sentence("the port is taken"));
}
