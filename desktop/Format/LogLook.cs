using System.Text.RegularExpressions;
using Avalonia.Controls;
using Avalonia.Controls.Documents;
using Avalonia.Media;

namespace Argus.Desktop;

/// <summary>What a part of a log line is.</summary>
public enum LogPart
{
    Text,
    Time,
    Address,
    Quote,
    Bad,
    Warning,
    Info,
    Quiet,
}

/// <param name="Found">Whether somebody searched for it.</param>
public readonly record struct LogSpan(int Start, int End, LogPart Part, bool Found);

/// <summary>Takes log lines apart, whatever program wrote them. The app does the same in LogLook.kt.</summary>
public static partial class LogLook
{
    /// <summary>The parts of a line from its start to its end.</summary>
    public static List<LogSpan> Read(string line, Regex? want = null)
    {
        var parts = new LogPart[line.Length];
        // What is known counts between quotation marks as well.
        foreach (Match m in Quoted().Matches(line))
            Array.Fill(parts, LogPart.Quote, m.Index, m.Length);
        foreach (Match m in Known().Matches(line))
            Array.Fill(parts, Enum.Parse<LogPart>(m.Groups.Values.Skip(1).First(g => g.Success).Name), m.Index, m.Length);
        var found = new bool[line.Length];
        if (want is not null)
            foreach (Match m in want.Matches(line))
                Array.Fill(found, true, m.Index, m.Length);
        var spans = new List<LogSpan>();
        for (int from = 0, i = 1; i <= line.Length; i++)
        {
            if (i < line.Length && parts[i] == parts[from] && found[i] == found[from])
                continue;
            spans.Add(new(from, i, parts[from], found[from]));
            from = i;
        }
        return spans;
    }

    /// <summary>What a whole line is about: Bad, Warning or Text.</summary>
    public static LogPart Weight(List<LogSpan> spans) =>
        spans.Exists(s => s.Part == LogPart.Bad) ? LogPart.Bad
        : spans.Exists(s => s.Part == LogPart.Warning) ? LogPart.Warning
        : LogPart.Text;

    /// <summary>Whether a line goes on with the one before, as in the trace of an error.</summary>
    public static bool GoesOn(string line) => line.Length > 0 && char.IsWhiteSpace(line[0]);

    public static IBrush Colour(LogPart part) =>
        part switch
        {
            LogPart.Time => Palette.InkSubtle,
            LogPart.Address => Palette.Sky,
            LogPart.Quote => Palette.Ink,
            LogPart.Bad => Palette.Red,
            LogPart.Warning => Palette.Amber,
            LogPart.Info => Palette.Green,
            LogPart.Quiet => Palette.InkTertiary,
            _ => Palette.InkMuted,
        };

    [GeneratedRegex(
        """
        (?<Address>\bhttps?://[^\s"'<>|)\]]+)
        |(?<Time>\b\d{4}[-/]\d\d[-/]\d\d(?:[T\x20]\d\d:\d\d(?::\d\d)?(?:[.,]\d+)?(?:Z|[+-]\d\d:?\d\d)?)?(?!\d)
            |\b\d\d/[A-Z][a-z]{2}/\d{4}:\d\d:\d\d:\d\d(?:\x20[+-]\d{4})?
            |\b[A-Z][a-z]{2}\x20[\x20\d]\d\x20\d\d:\d\d:\d\d\b
            |(?<![\w:.])\d\d?:\d\d:\d\d(?:[.,]\d+)?(?![\w:]))
        |(?<Address>(?<![\w.])(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)(?::\d{1,5}|/\d{1,2})?(?![\w]|\.\d)
            |(?<![\w:])(?:[0-9a-fA-F]{1,4}:){3,7}[0-9a-fA-F]{1,4}(?![\w:])
            |(?<![\w:])(?:[0-9a-fA-F]{1,4}:){1,6}(?::[0-9a-fA-F]{1,4}){1,6}(?![\w:]))
        |(?<Bad>\b(?i:error|err|fatal|critical|crit|panic|exception)\b)
        |(?<Warning>\b(?i:warn|warning|wrn)\b)
        |(?<Info>\b(?i:info|inf|notice)\b)
        |(?<Quiet>\b(?i:debug|dbg|trace|trc|verbose)\b)
        """,
        RegexOptions.IgnorePatternWhitespace | RegexOptions.CultureInvariant
    )]
    private static partial Regex Known();

    [GeneratedRegex("\"[^\"]{1,200}\"")]
    private static partial Regex Quoted();
}

/// <summary>Log lines with a shade of their own, so a long one is still one when it is wrapped.</summary>
public sealed class LogPaper : SelectableTextBlock
{
    readonly record struct Entry(int Start, IBrush? Shade, IBrush? Edge);

    static IBrush Highlight => new SolidColorBrush(Palette.AmberColor, 0.35).ToImmutable();

    List<Entry> entries = [];

    protected override Type StyleKeyOverride => typeof(SelectableTextBlock);

    /// <summary>Shows lines, and marks what was searched for.</summary>
    public void Show(IReadOnlyList<string> lines, Regex? want)
    {
        var (inlines, next, at, odd) = (new InlineCollection(), new List<Entry>(), 0, true);
        for (var i = 0; i < lines.Count; i++)
        {
            var spans = LogLook.Read(lines[i], want);
            var goesOn = i > 0 && LogLook.GoesOn(lines[i]);
            if (!goesOn)
                odd = !odd;
            next.Add(
                LogLook.Weight(spans) switch
                {
                    LogPart.Bad => new(at, Palette.RedTint, Palette.Red),
                    LogPart.Warning => new(at, Palette.AmberTint, Palette.Amber),
                    _ when goesOn => next[^1] with { Start = at },
                    _ => new(at, odd ? Palette.Surface2 : null, null),
                }
            );
            foreach (var s in spans)
                inlines.Add(new Run(lines[i][s.Start..s.End]) { Foreground = LogLook.Colour(s.Part), Background = s.Found ? Highlight : null });
            if (i < lines.Count - 1)
                inlines.Add(new Run("\n"));
            at += lines[i].Length + 1;
        }
        entries = next;
        Text = null;
        Inlines = inlines;
    }

    /// <summary>Says something instead of a log.</summary>
    public void Say(string words)
    {
        entries = [];
        Inlines = [];
        Text = words;
    }

    protected override void RenderTextLayout(DrawingContext context, Avalonia.Point origin)
    {
        var (y, e) = (origin.Y, 0);
        foreach (var line in TextLayout.TextLines)
        {
            while (e + 1 < entries.Count && entries[e + 1].Start <= line.FirstTextSourceIndex)
                e++;
            if (e < entries.Count)
            {
                if (entries[e].Shade is { } shade)
                    context.FillRectangle(shade, new(0, y, Bounds.Width, line.Height));
                if (entries[e].Edge is { } edge)
                    context.FillRectangle(edge, new(0, y, 3, line.Height));
            }
            y += line.Height;
        }
        base.RenderTextLayout(context, origin);
    }
}
