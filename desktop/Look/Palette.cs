using Avalonia.Controls;
using Avalonia.Media;
using Avalonia.Media.Immutable;

namespace Argus.Desktop;

/// <summary>The colours of the Argus app (Theme.kt), dark or light as Windows is. Read them where something is drawn: they change with it.</summary>
public static class Palette
{
    /// <summary>One set of colours. App.axaml takes them from here too, as "Argus" and their name.</summary>
    sealed record Look(IReadOnlyDictionary<string, string> Colours)
    {
        readonly Dictionary<string, ImmutableSolidColorBrush> brushes = Colours.ToDictionary(
            c => c.Key,
            c => new ImmutableSolidColorBrush(Color.Parse(c.Value))
        );
        public ImmutableSolidColorBrush this[string name] => brushes[name];
    }

    static readonly Look Dark = new(
        new Dictionary<string, string>
        {
            ["Canvas"] = "#0A0F14",
            ["Rail"] = "#0D141A",
            ["RailHover"] = "#131C24",
            ["Surface1"] = "#111920",
            ["Surface2"] = "#16212A",
            ["Surface3"] = "#1C2934",
            ["Surface4"] = "#22313D",
            ["Hairline"] = "#1F2C36",
            ["HairlineStrong"] = "#2C3D4A",
            ["HairlineHover"] = "#3A4E5D",
            ["Ink"] = "#F2F6F8",
            ["InkMuted"] = "#C9D5DD",
            ["InkSubtle"] = "#93A3AF",
            ["InkTertiary"] = "#7D8E9B",
            ["Green"] = "#2EC4A0",
            ["GreenHover"] = "#5FDDBE",
            ["GreenTint"] = "#0F2E2A",
            ["OnGreen"] = "#00201A",
            ["Sky"] = "#4FC3F7",
            ["Red"] = "#F2545B",
            ["RedTint"] = "#2B171B",
            ["Amber"] = "#F5B841",
            ["AmberTint"] = "#2A2315",
        }
    );

    static readonly Look Light = new(
        new Dictionary<string, string>
        {
            ["Canvas"] = "#F3F6F8",
            ["Rail"] = "#EAEFF3",
            ["RailHover"] = "#E0E8ED",
            ["Surface1"] = "#FFFFFF",
            ["Surface2"] = "#EDF2F5",
            ["Surface3"] = "#DFE7EC",
            ["Surface4"] = "#D3DDE4",
            ["Hairline"] = "#DCE4EA",
            ["HairlineStrong"] = "#C2CED7",
            ["HairlineHover"] = "#A9B8C3",
            ["Ink"] = "#101A21",
            ["InkMuted"] = "#33444F",
            ["InkSubtle"] = "#4D5E6A",
            ["InkTertiary"] = "#596A76",
            ["Green"] = "#0A7560",
            ["GreenHover"] = "#075A4A",
            ["GreenTint"] = "#DDF3ED",
            ["OnGreen"] = "#FFFFFF",
            ["Sky"] = "#0A6A9C",
            ["Red"] = "#C22B38",
            ["RedTint"] = "#FBE6E8",
            ["Amber"] = "#8A5600",
            ["AmberTint"] = "#FAEFD9",
        }
    );

    static Look look = Dark;

    /// <summary>Counts how often the colours changed, for whoever keeps something made of them.</summary>
    public static int Version { get; private set; }

    public static bool IsLight => look == Light;

    /// <summary>Takes the light colours or the dark ones, for the styles as well.</summary>
    public static void Use(bool light, IResourceDictionary styles)
    {
        if (light != IsLight)
            Version++;
        look = light ? Light : Dark;
        foreach (var name in look.Colours.Keys)
            styles["Argus" + name] = look[name];
    }

    public static IImmutableBrush Canvas => look["Canvas"];
    public static IImmutableBrush Rail => look["Rail"];
    public static IImmutableBrush RailHover => look["RailHover"];
    public static IImmutableBrush Surface1 => look["Surface1"];
    public static IImmutableBrush Surface2 => look["Surface2"];
    public static IImmutableBrush Surface3 => look["Surface3"];
    public static IImmutableBrush Surface4 => look["Surface4"];
    public static IImmutableBrush Hairline => look["Hairline"];
    public static IImmutableBrush HairlineStrong => look["HairlineStrong"];
    public static IImmutableBrush HairlineHover => look["HairlineHover"];
    public static IImmutableBrush Ink => look["Ink"];
    public static IImmutableBrush InkMuted => look["InkMuted"];
    public static IImmutableBrush InkSubtle => look["InkSubtle"];
    public static IImmutableBrush InkTertiary => look["InkTertiary"];
    public static IImmutableBrush Green => look["Green"];
    public static IImmutableBrush GreenHover => look["GreenHover"];
    public static IImmutableBrush GreenTint => look["GreenTint"];
    public static IImmutableBrush OnGreen => look["OnGreen"];
    public static IImmutableBrush Sky => look["Sky"];
    public static IImmutableBrush Red => look["Red"];
    public static IImmutableBrush RedTint => look["RedTint"];
    public static IImmutableBrush Amber => look["Amber"];
    public static IImmutableBrush AmberTint => look["AmberTint"];

    public static Color CanvasColor => look["Canvas"].Color;
    public static Color GreenColor => look["Green"].Color;
    public static Color SkyColor => look["Sky"].Color;
    public static Color RedColor => look["Red"].Color;
    public static Color AmberColor => look["Amber"].Color;
    public static Color GreyColor => look["InkTertiary"].Color;

    public static readonly FontFamily Mono = new("avares://ArgusAgent/Assets#JetBrains Mono");

    public const double Warn = 80,
        Critical = 90;

    public static IBrush ForPercent(double p) =>
        p >= Critical ? Red
        : p >= Warn ? Amber
        : Green;

    /// <summary>The agent's levels: ok, warn, crit, down and unknown.</summary>
    public static IBrush ForLevel(string level) =>
        level switch
        {
            "ok" => Green,
            "warn" => Amber,
            "crit" or "down" => Red,
            _ => InkTertiary,
        };

    public static Color ColorFor(string level) =>
        level switch
        {
            "ok" => GreenColor,
            "warn" => AmberColor,
            "crit" or "down" => RedColor,
            _ => GreyColor,
        };
}

/// <summary>Something made of the colours of the palette, and made again once those change.</summary>
public sealed class PerLook<T>(Func<T> make)
    where T : class
{
    T? made;
    int version;

    public T Value
    {
        get
        {
            if (made is null || version != Palette.Version)
                (made, version) = (make(), Palette.Version);
            return made;
        }
    }
}
