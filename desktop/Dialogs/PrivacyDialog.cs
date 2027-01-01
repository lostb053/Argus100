using Avalonia;

namespace Argus.Desktop.Dialogs;

/// <summary>The privacy policy, from legal/PRIVACY.md.</summary>
static class PrivacyDialog
{
    public static void Open(Visual from)
    {
        using var file = typeof(PrivacyDialog).Assembly.GetManifestResourceStream("PRIVACY.md")
            ?? throw new InvalidOperationException("the privacy policy is missing");
        using var reader = new StreamReader(file);
        // The first heading is the title of the sheet.
        var text = Ui.Column(7, [.. Markdown.Blocks(reader.ReadToEnd()).Skip(1).Select(ChangelogDialog.Show)]);
        text.Margin = ChangelogDialog.BesideTheBar;
        Sheet.Open(from, "Privacy policy", text, width: 640);
    }
}
