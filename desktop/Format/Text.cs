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
        for (; v >= 1024 && i < units.Length - 1; i++)
            v /= 1024;
        return v.ToString(i < 2 || v >= 100 ? "0" : "0.0", Culture) + " " + units[i];
    }

    public static string Duration(long seconds)
    {
        var t = TimeSpan.FromSeconds(seconds);
        return t.TotalDays >= 1 ? $"{(int)t.TotalDays}d {t.Hours}h"
            : t.TotalHours >= 1 ? $"{t.Hours}h {t.Minutes}m"
            : t.TotalMinutes >= 1 ? $"{t.Minutes}m"
            : $"{t.Seconds}s";
    }

    public static string Ago(DateTimeOffset at, DateTimeOffset now)
    {
        var s = Math.Max(0, (long)(now - at).TotalSeconds);
        return s < 5 ? "just now" : Duration(s) + " ago";
    }

    /// <summary>A moment in the past, such as "Yesterday at 03:14".</summary>
    public static string When(DateTimeOffset at, DateTimeOffset now) => $"{Day(at, now)} at {at.ToString("HH:mm", Culture)}";

    /// <summary>The day of that, such as "Yesterday", "Saturday" or "3 December".</summary>
    public static string Day(DateTimeOffset at, DateTimeOffset now) =>
        (now.Date - at.Date).Days switch
        {
            0 => "Today",
            1 => "Yesterday",
            < 7 => at.ToString("dddd", Culture),
            _ => at.ToString("d MMMM", Culture),
        };

    /// <summary>The same, as short as it can be told apart over so many days.</summary>
    public static string Clock(DateTimeOffset at, double days) =>
        at.ToString(
            days <= 1.1 ? "HH:mm"
                : days <= 7.1 ? "ddd HH:mm"
                : "d MMM HH:mm",
            Culture
        );

    /// <summary>When something is about to happen, such as "in about 5 days". The agent says it in the same words.</summary>
    public static string Soon(double days)
    {
        var (n, unit) = days < 1.5 ? (Math.Round(days * 24), "hour") : (Math.Round(days), "day");
        return n < 1 ? "within the hour" : "in about " + Count((int)n, unit);
    }

    /// <summary>A share from 0 to 1, rounded down: 100% means not one failure.</summary>
    public static string Share(double? v) =>
        v is not { } x ? "–"
        : x >= 1 ? "100%"
        : (Math.Floor(x * 1000) / 10).ToString("0.0", Culture) + "%";

    public static string Plain(int n) => n.ToString(Culture);

    public static string Percent(double v) => Math.Round(v).ToString(Culture) + "%";

    public static string Count(int n, string one, string? many = null) => n == 1 ? $"1 {one}" : $"{n} {many ?? one + "s"}";

    /// <summary>What the agent notes about something, such as "is unhealthy", without its name before it.</summary>
    public static string Note(string s) =>
        Capital(
            s.StartsWith("is ", StringComparison.Ordinal) ? s[3..]
            : s.StartsWith("has ", StringComparison.Ordinal) ? s[4..]
            : s
        );

    /// <summary>The same in the past and in a few words, to go after its name.</summary>
    public static string Was(string note)
    {
        note = note.Split(':', ',')[0];
        return note.Split(' ')[0] switch
        {
            "is" => "was" + note[2..],
            "has" => "had" + note[3..],
            "had" or "did" => note,
            "can't" => "couldn't" + note[5..],
            "will" => "was filling up",
            "memory" => "was short of memory",
            _ => "was " + note,
        };
    }

    public static string Capital(string s) => s.Length == 0 ? s : char.ToUpper(s[0], Culture) + s[1..];

    /// <summary>The agent's messages start in lower case and have no full stop.</summary>
    public static string Sentence(string s)
    {
        s = Capital(s.Trim());
        return s.Length == 0 || char.IsPunctuation(s[^1]) ? s : s + ".";
    }
}
