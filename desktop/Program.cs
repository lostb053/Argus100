using System.Security.Cryptography;
using System.Text;
using Avalonia;
using Avalonia.Threading;

namespace Argus.Desktop;

public static class Program
{
    /// <summary>The page's address with its token. The agent passes it in the environment, where other users can't see it.</summary>
    public static string? Page { get; private set; }
    public static string? LogFile { get; private set; }

    [STAThread]
    public static int Main(string[] args)
    {
        Page = Environment.GetEnvironmentVariable("ARGUS_AGENT_PAGE");
        LogFile = Environment.GetEnvironmentVariable("ARGUS_AGENT_LOG");
        if (string.IsNullOrEmpty(Page))
        {
            Native.Message("Open Argus Agent from its icon beside the clock, or from the Start menu.");
            return 1;
        }
        // One window per agent: a second one only brings the first to the front.
        var name = "Local\\ArgusAgent-" + Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(Page)))[..16];
        using var show = new EventWaitHandle(false, EventResetMode.AutoReset, name, out var first);
        if (!first)
        {
            show.Set();
            return 0;
        }
        ThreadPool.RegisterWaitForSingleObject(show, (_, _) => Dispatcher.UIThread.Post(MainWindow.BringToFront), null, Timeout.Infinite, false);
        return BuildAvaloniaApp().StartWithClassicDesktopLifetime(args);
    }

    // Drawn by the processor: a window with little movement needs no graphics
    // driver, which would take three times the memory and more time to start.
    public static AppBuilder BuildAvaloniaApp() => AppBuilder.Configure<App>().UsePlatformDetect().WithInterFont()
        .With(new Win32PlatformOptions { RenderingMode = [Win32RenderingMode.Software] });
}
