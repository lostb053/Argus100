using System.Runtime.InteropServices;

namespace Argus.Desktop;

/// <summary>Whether Windows is set to show animations (Accessibility, Visual effects).</summary>
public static partial class Motion
{
    const uint GetClientAreaAnimation = 0x1042;

    public static bool Allowed { get; } = Read();

    static bool Read()
    {
        if (!OperatingSystem.IsWindows()) return true;
        var on = 1;
        return !SystemParametersInfo(GetClientAreaAnimation, 0, ref on, 0) || on != 0;
    }

    [LibraryImport("user32.dll", EntryPoint = "SystemParametersInfoW")]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static partial bool SystemParametersInfo(uint action, uint parameter, ref int value, uint flags);
}
