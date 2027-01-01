package com.lostb053.argus.net

/**
 * Reads the part of Markdown that the notes of releases use, and leaves out what only makes sense on GitHub.
 * The agent's window does the same in Markdown.cs, so keep them alike.
 */
object Markdown {
    enum class Kind { HEADING, POINT, TEXT }

    /** A piece of the notes. [depth] is how far a point is indented. */
    data class Block(val kind: Kind, val text: String, val depth: Int = 0)

    enum class Mark { PLAIN, BOLD, CODE }

    data class Span(val mark: Mark, val text: String)

    private val heading = Regex("""^(?:#{1,6}\s+(.+?)|\*\*([^*]+)\*\*:?)$""")
    private val point = Regex("""^[*+-]\s+(.+)$""")
    private val credit = Regex(""" by @\S+ in https?://\S+$""")
    private val marks = Regex("""\*\*(.+?)\*\*|`([^`]+)`|\[([^\]]+)\]\([^)]+\)""")

    fun blocks(notes: String): List<Block> = Reader().apply { notes.lineSequence().forEach(::take) }.blocks

    private class Reader {
        val blocks = mutableListOf<Block>()
        private var skipping = false

        /** The next line may go on with the last block. */
        private var open = false

        fun take(raw: String) {
            val line = raw.trim()
            val title = heading.matchEntire(line)?.let { m -> m.groupValues.drop(1).first { it.isNotEmpty() } }
            when {
                line.isEmpty() || line.startsWith("<!--") || line.startsWith("**Full Changelog**") -> open = false
                title != null -> head(title)
                !skipping -> add(raw, line)
            }
        }

        private fun head(title: String) {
            open = false
            skipping = title == "New Contributors"
            if (!skipping && title != "What's Changed") blocks += Block(Kind.HEADING, title)
        }

        private fun add(raw: String, line: String) {
            val said = point.matchEntire(line)?.groupValues?.get(1)
            val last = blocks.lastOrNull()
            when {
                said != null -> blocks += Block(Kind.POINT, said.replace(credit, ""), if (raw.startsWith("  ") || raw.startsWith('\t')) 1 else 0)
                open && last != null -> blocks[blocks.lastIndex] = last.copy(text = last.text + (if (last.kind == Kind.POINT) " " else "\n") + line)
                else -> blocks += Block(Kind.TEXT, line)
            }
            open = true
        }
    }

    /** The bold and code parts of a text. Of a link, only its text is kept. */
    fun spans(text: String): List<Span> = buildList {
        var at = 0
        for (m in marks.findAll(text)) {
            if (m.range.first > at) add(Span(Mark.PLAIN, text.substring(at, m.range.first)))
            val (bold, code, link) = m.destructured
            add(
                if (bold.isNotEmpty()) {
                    Span(Mark.BOLD, bold)
                } else if (code.isNotEmpty()) {
                    Span(Mark.CODE, code)
                } else {
                    Span(Mark.PLAIN, link)
                },
            )
            at = m.range.last + 1
        }
        if (at < text.length) add(Span(Mark.PLAIN, text.substring(at)))
    }
}
