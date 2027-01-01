using System.Runtime.InteropServices;
using Avalonia.Threading;

namespace Argus.Desktop;

/// <summary>Whether Windows is set to show animations (Accessibility, Visual effects).</summary>
public static partial class Motion
{
    const uint GetClientAreaAnimation = 0x1042;

    public static bool Allowed { get; } = Read();

    static bool Read()
    {
        if (!OperatingSystem.IsWindows())
            return true;
        var on = 1;
        return !SystemParametersInfo(GetClientAreaAnimation, 0, ref on, 0) || on != 0;
    }

    [LibraryImport("user32.dll", EntryPoint = "SystemParametersInfoW")]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static partial bool SystemParametersInfo(uint action, uint parameter, ref int value, uint flags);
}

/// <summary>Draws something that moves: calls a step with the seconds since the last one, until it returns false.</summary>
public sealed class Frames
{
    readonly DispatcherTimer timer;
    DateTime last;

    /// <param name="step">Returns whether there is more to move.</param>
    public Frames(Func<double, bool> step)
    {
        timer = new DispatcherTimer(TimeSpan.FromMilliseconds(16), DispatcherPriority.Render, (_, _) =>
        {
            var now = DateTime.UtcNow;
            var passed = Math.Clamp((now - last).TotalSeconds, 0, 0.05);
            last = now;
            if (!step(passed))
                timer!.Stop();
        }) { IsEnabled = false };
        timer.Stop();
    }

    public void Start()
    {
        if (timer.IsEnabled)
            return;
        last = DateTime.UtcNow;
        timer.Start();
    }

    public void Stop() => timer.Stop();
}
