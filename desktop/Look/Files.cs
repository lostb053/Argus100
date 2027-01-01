using Avalonia;
using Avalonia.Controls;
using Avalonia.Platform.Storage;

namespace Argus.Desktop;

/// <summary>Files of this computer, chosen in the dialog of Windows.</summary>
public static class Files
{
    public static async Task<List<string>> Pick(Visual from, string title, bool several, params string[] endings)
    {
        if (TopLevel.GetTopLevel(from)?.StorageProvider is not { CanOpen: true } files)
            return [];
        List<FilePickerFileType> kinds = endings.Length == 0 ? [] : [new(title) { Patterns = endings }];
        var chosen = await files.OpenFilePickerAsync(
            new FilePickerOpenOptions
            {
                Title = title,
                AllowMultiple = several,
                FileTypeFilter = [.. kinds, FilePickerFileTypes.All],
            }
        );
        return [.. chosen.Select(f => f.TryGetLocalPath()).OfType<string>()];
    }
}
