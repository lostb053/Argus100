package com.lostb053.argus

import com.lostb053.argus.net.Markdown
import com.lostb053.argus.net.Markdown.Block
import com.lostb053.argus.net.Markdown.Kind
import com.lostb053.argus.net.Markdown.Mark
import com.lostb053.argus.net.Markdown.Span
import org.junit.Assert.assertEquals
import org.junit.Test

class MarkdownTest {
    @Test fun notesBecomeHeadingsPointsAndText() = assertEquals(
        listOf(
            Block(Kind.HEADING, "Fixed"),
            Block(Kind.POINT, "One that goes on"),
            Block(Kind.POINT, "Below it", 1),
            Block(Kind.TEXT, "First line\nSecond line"),
            Block(Kind.HEADING, "More"),
            Block(Kind.TEXT, "**Bold** start"),
        ),
        Markdown.blocks("**Fixed**\r\n\r\n- One\r\n  that goes on\r\n  - Below it\r\n\r\nFirst line\r\nSecond line\r\n\r\n### More\r\n**Bold** start\r\n"),
    )

    @Test fun whatGitHubAddsByItselfIsLeftOut() = assertEquals(
        listOf(Block(Kind.POINT, "Add the app")),
        Markdown.blocks(
            "<!-- made by GitHub -->\n## What's Changed\n* Add the app by @someone in https://github.com/x/y/pull/1\n\n## New Contributors\n* @someone made their first contribution\n\n**Full Changelog**: https://github.com/x/y/commits/v1",
        ),
    )

    @Test fun marksBecomeSpans() = assertEquals(
        listOf(
            Span(Mark.BOLD, "Colours"),
            Span(Mark.PLAIN, " for "),
            Span(Mark.CODE, "5\\d\\d"),
            Span(Mark.PLAIN, ", see "),
            Span(Mark.PLAIN, "the guide"),
            Span(Mark.PLAIN, "."),
        ),
        Markdown.spans("**Colours** for `5\\d\\d`, see [the guide](https://example.com)."),
    )
}
