using System.Text.Json.Serialization;
using Avalonia.Media;

namespace Argus.Desktop;

/// <summary>How everything was over the last day, week or month.</summary>
public sealed record Rewind(
    DateTimeOffset From,
    DateTimeOffset To,
    List<Past> Eyes,
    List<Happening> Events,
    List<Span> Blind,
    List<Step> Steps,
    History? History
)
{
    [JsonIgnore]
    public long Start => From.ToUnixTimeSeconds();

    [JsonIgnore]
    public long End => To.ToUnixTimeSeconds();

    [JsonIgnore]
    public long Length => Math.Max(1, End - Start);

    /// <summary>Whether the agent was running then.</summary>
    public bool Knows(long at) => !Blind.Exists(b => b.From <= at && at < b.To);

    /// <summary>Everything as it was. What nobody watched then has the level "none".</summary>
    public List<Watched> At(long at)
    {
        var known = Knows(at);
        return Eyes.ConvertAll(e =>
            e.Was.FindLast(w => w.At <= at) is { Gone: false } was
                ? new Watched(e.Key, e.Kind, e.Name, e.Host, known ? was.Level : "unknown", known ? was.Note ?? "" : "nobody was looking")
                : new Watched(e.Key, e.Kind, e.Name, e.Host, "none", "not watched yet")
        );
    }

    /// <summary>How busy a machine was, if that was noted.</summary>
    public Point? Load(string machine, long at)
    {
        if (History?.Hosts.Find(h => h.Name == machine) is not { Points.Count: > 0 } host || !Knows(at))
            return null;
        var near = host.Points.MinBy(p => Math.Abs(p.At + History.StepSec / 2 - at))!;
        return Math.Abs(near.At + History.StepSec / 2 - at) <= 2 * History.StepSec ? near : null;
    }

    /// <summary>What happened, in groups no further apart than anyone could tell on the wave.</summary>
    public List<List<Happening>> Moments()
    {
        var all = new List<List<Happening>>();
        foreach (var e in Events)
        {
            if (all.Count > 0 && e.At - all[^1][0].At < Length / 144)
                all[^1].Add(e);
            else
                all.Add([e]);
        }
        return all;
    }

    /// <summary>The so many events around a time, the latest one before it among them.</summary>
    public List<Happening> Around(long at, int count)
    {
        var before = Events.FindLastIndex(e => e.At <= at);
        return [.. Events.Skip(Math.Clamp(before - 1, 0, Math.Max(0, Events.Count - count))).Take(count)];
    }
}

public sealed record Past(string Key, string Kind, string Name, string? Host, List<Was> Was);

/// <summary>How something was from At on, until the next one.</summary>
public sealed record Was(long At, string Level, string? Note, bool Gone);

/// <summary>Kind is restart, update, worse, better, fix, unfixed, asleep or awake.</summary>
public sealed record Happening(long At, string Key, string Kind, string Level, string Name, string? Host, string Text)
{
    [JsonIgnore]
    public string Title => string.IsNullOrEmpty(Host) || Host == Name ? Name : $"{Name} on {Host}";

    [JsonIgnore]
    public string Says => Kind == "better" && !char.IsDigit(Text.FirstOrDefault()) ? Text + " again" : Text;

    /// <summary>The colour that goes with it.</summary>
    [JsonIgnore]
    public IBrush Colour =>
        Kind switch
        {
            "worse" or "better" => Palette.ForLevel(Level),
            "restart" or "update" => Palette.Sky,
            "fix" => Palette.Green,
            "unfixed" => Palette.Red,
            _ => Palette.InkTertiary,
        };
}

public sealed record Span(long From, long To);

/// <summary>One of 144 parts of the time. Load is that of the busiest machine.</summary>
public sealed record Step(string Level, double? Load);
