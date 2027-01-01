using Xunit;

namespace Argus.Desktop.Tests;

public sealed class MarkdownTests
{
    [Fact]
    public void Notes_become_headings_points_and_text() =>
        Assert.Equal(
            [
                new Block(BlockKind.Heading, "Fixed"),
                new Block(BlockKind.Point, "One that goes on"),
                new Block(BlockKind.Point, "Below it", 1),
                new Block(BlockKind.Text, "First line\nSecond line"),
                new Block(BlockKind.Heading, "More"),
                new Block(BlockKind.Text, "**Bold** start"),
            ],
            Markdown.Blocks("**Fixed**\r\n\r\n- One\r\n  that goes on\r\n  - Below it\r\n\r\nFirst line\r\nSecond line\r\n\r\n### More\r\n**Bold** start\r\n")
        );

    [Fact]
    public void What_GitHub_adds_by_itself_is_left_out() =>
        Assert.Equal(
            [new Block(BlockKind.Point, "Add the app")],
            Markdown.Blocks(
                "<!-- made by GitHub -->\n## What's Changed\n* Add the app by @someone in https://github.com/x/y/pull/1\n\n## New Contributors\n* @someone made their first contribution\n\n**Full Changelog**: https://github.com/x/y/commits/v1"
            )
        );

    [Fact]
    public void Marks_become_spans() =>
        Assert.Equal(
            [
                new Marked(SpanKind.Bold, "Colours"),
                new Marked(SpanKind.Plain, " for "),
                new Marked(SpanKind.Code, "5\\d\\d"),
                new Marked(SpanKind.Plain, ", see "),
                new Marked(SpanKind.Plain, "the guide"),
                new Marked(SpanKind.Plain, "."),
            ],
            Markdown.Spans("**Colours** for `5\\d\\d`, see [the guide](https://example.com).")
        );
}
