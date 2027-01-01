using System.Runtime.InteropServices;

namespace Argus.Desktop;

static partial class Native
{
    const uint Information = 0x40;

    public static void Message(string text)
    {
        if (OperatingSystem.IsWindows())
            MessageBox(0, text, "Argus Agent", Information);
    }

    [LibraryImport("user32.dll", EntryPoint = "MessageBoxW", StringMarshalling = StringMarshalling.Utf16)]
    private static partial int MessageBox(nint owner, string text, string caption, uint type);
}
