using System.Text.RegularExpressions;

namespace Argus.Desktop;

public enum BlockKind
{
    Heading,
    Point,
    Text,
}

/// <summary>A piece of the notes of a release.</summary>
/// <param name="Depth">How far a point is indented.</param>
public sealed record Block(BlockKind Kind, string Text, int Depth = 0);

public enum SpanKind
{
    Plain,
    Bold,
    Code,
}

public sealed record Marked(SpanKind Kind, string Text);

/// <summary>
/// Reads the part of Markdown that the notes of releases use, and leaves out what only makes sense on GitHub.
/// The app does the same in Markdown.kt, so keep them alike.
/// </summary>
public static partial class Markdown
{
    [GeneratedRegex(@"^(?:#{1,6}\s+(.+?)|\*\*([^*]+)\*\*:?)$")]
    private static partial Regex Heading();

    [GeneratedRegex(@"^[*+-]\s+(.+)$")]
    private static partial Regex Point();

    [GeneratedRegex(@" by @\S+ in https?://\S+$")]
    private static partial Regex Credit();

    [GeneratedRegex(@"\*\*(.+?)\*\*|`([^`]+)`|\[([^\]]+)\]\([^)]+\)")]
    private static partial Regex Mark();

    public static List<Block> Blocks(string notes)
    {
        var blocks = new List<Block>();
        var (skipping, open) = (false, false); // open: the next line may go on with the last block
        foreach (var raw in notes.ReplaceLineEndings("\n").Split('\n'))
        {
            var line = raw.Trim();
            if (line.Length == 0 || line.StartsWith("<!--", StringComparison.Ordinal) || line.StartsWith("**Full Changelog**", StringComparison.Ordinal))
            {
                open = false;
                continue;
            }
            if (Heading().Match(line) is { Success: true } h)
            {
                var title = h.Groups[1].Success ? h.Groups[1].Value : h.Groups[2].Value;
                (skipping, open) = (title == "New Contributors", false);
                if (!skipping && title != "What's Changed")
                    blocks.Add(new Block(BlockKind.Heading, title));
                continue;
            }
            if (skipping)
                continue;
            if (Point().Match(line) is { Success: true } p)
                blocks.Add(
                    new Block(
                        BlockKind.Point,
                        Credit().Replace(p.Groups[1].Value, ""),
                        raw.StartsWith("  ", StringComparison.Ordinal) || raw.StartsWith('\t') ? 1 : 0
                    )
                );
            else if (open)
                blocks[^1] = blocks[^1] with { Text = blocks[^1].Text + (blocks[^1].Kind == BlockKind.Point ? " " : "\n") + line };
            else
                blocks.Add(new Block(BlockKind.Text, line));
            open = true;
        }
        return blocks;
    }

    /// <summary>The bold and code parts of a text. Of a link, only its text is kept.</summary>
    public static List<Marked> Spans(string text)
    {
        var spans = new List<Marked>();
        var at = 0;
        foreach (Match m in Mark().Matches(text))
        {
            if (m.Index > at)
                spans.Add(new Marked(SpanKind.Plain, text[at..m.Index]));
            spans.Add(
                m.Groups[1].Success ? new Marked(SpanKind.Bold, m.Groups[1].Value)
                : m.Groups[2].Success ? new Marked(SpanKind.Code, m.Groups[2].Value)
                : new Marked(SpanKind.Plain, m.Groups[3].Value)
            );
            at = m.Index + m.Length;
        }
        if (at < text.Length)
            spans.Add(new Marked(SpanKind.Plain, text[at..]));
        return spans;
    }
}
