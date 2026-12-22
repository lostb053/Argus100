using Avalonia.Media;
using Avalonia.Media.Immutable;

namespace Argus.Desktop;

/// <summary>The colours of the Argus app (Palette.kt), so both look like one family.</summary>
public static class Palette
{
    public static readonly Color CanvasColor = Color.Parse("#0A0F14"), GreenColor = Color.Parse("#2EC4A0"), SkyColor = Color.Parse("#4FC3F7"),
        RedColor = Color.Parse("#F2545B"), AmberColor = Color.Parse("#F5B841"), GreyColor = Color.Parse("#5C6D79");

    public static readonly IImmutableBrush Canvas = Solid("#0A0F14"), Rail = Solid("#0D141A"), Surface1 = Solid("#111920"), Surface2 = Solid("#16212A"), Surface3 = Solid("#1C2934"),
        Hairline = Solid("#1F2C36"), HairlineStrong = Solid("#2C3D4A"), Ink = Solid("#F2F6F8"), InkMuted = Solid("#C9D5DD"), InkSubtle = Solid("#8798A5"),
        InkTertiary = Solid("#5C6D79"), Green = Solid("#2EC4A0"), GreenTint = Solid("#0F2E2A"), Sky = Solid("#4FC3F7"), Red = Solid("#F2545B"), RedTint = Solid("#2B171B"),
        Amber = Solid("#F5B841"), AmberTint = Solid("#2A2315");

    public static readonly FontFamily Mono = new("avares://Argus Agent/Assets#JetBrains Mono");

    public const double Warn = 80, Critical = 90;

    static ImmutableSolidColorBrush Solid(string hex) => new(Color.Parse(hex));

    public static IBrush ForPercent(double p) => p >= Critical ? Red : p >= Warn ? Amber : Green;

    /// <summary>The agent's levels: ok, warn, crit, down and unknown.</summary>
    public static IBrush ForLevel(string level) => level switch { "ok" => Green, "warn" => Amber, "crit" or "down" => Red, _ => InkTertiary };

    public static Color ColorFor(string level) => level switch { "ok" => GreenColor, "warn" => AmberColor, "crit" or "down" => RedColor, _ => GreyColor };
}
