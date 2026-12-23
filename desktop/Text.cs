using System.Globalization;

namespace Argus.Desktop;

/// <summary>Numbers and times as people read them.</summary>
public static class Text
{
    static readonly CultureInfo Culture = CultureInfo.InvariantCulture;

    public static string Bytes(long b)
    {
        string[] units = ["B", "KB", "MB", "GB", "TB"];
        double v = b;
        var i = 0;
        for (; v >= 1024 && i < units.Length - 1; i++) v /= 1024;
        return v.ToString(i < 2 || v >= 100 ? "0" : "0.0", Culture) + " " + units[i];
    }

    public static string Duration(long seconds)
    {
        var t = TimeSpan.FromSeconds(seconds);
        return t.TotalDays >= 1 ? $"{(int)t.TotalDays}d {t.Hours}h" : t.TotalHours >= 1 ? $"{t.Hours}h {t.Minutes}m" : t.TotalMinutes >= 1 ? $"{t.Minutes}m" : $"{t.Seconds}s";
    }

    public static string Ago(DateTimeOffset at, DateTimeOffset now)
    {
        var s = Math.Max(0, (long)(now - at).TotalSeconds);
        return s < 5 ? "just now" : Duration(s) + " ago";
    }

    /// <summary>A share from 0 to 1, rounded down: 100% means not one failure.</summary>
    public static string Share(double? v) => v is not { } x ? "–" : x >= 1 ? "100%" : (Math.Floor(x * 1000) / 10).ToString("0.0", Culture) + "%";

    public static string Plain(int n) => n.ToString(Culture);

    public static string Percent(double v) => Math.Round(v).ToString(Culture) + "%";

    public static string Count(int n, string one, string? many = null) => n == 1 ? $"1 {one}" : $"{n} {many ?? one + "s"}";

    public static string Capital(string s) => s.Length == 0 ? s : char.ToUpper(s[0], Culture) + s[1..];

    /// <summary>The agent's messages start in lower case and have no full stop.</summary>
    public static string Sentence(string s)
    {
        s = Capital(s.Trim());
        return s.Length == 0 || char.IsPunctuation(s[^1]) ? s : s + ".";
    }
}
