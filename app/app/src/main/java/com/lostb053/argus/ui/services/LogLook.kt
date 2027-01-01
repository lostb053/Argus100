package com.lostb053.argus.ui.services

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.withStyle
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.overview.worst

/** What a part of a log line is. */
internal enum class LogBit { TEXT, TIME, ADDRESS, QUOTE, BAD, WARNING, INFO, QUIET }

internal data class LogSpan(val start: Int, val end: Int, val bit: LogBit, val found: Boolean)

/**
 * A line of a log, taken apart. [shaded] tells it from the ones around it, and [weight] is what the worst word in it means.
 * An indented line goes on with the one before, like the trace of an error, and has the look of that one.
 */
internal data class LogLine(val text: String, val spans: List<LogSpan>, val shaded: Boolean, val weight: LogBit)

private fun weigh(spans: List<LogSpan>) = listOf(LogBit.BAD, LogBit.WARNING).firstOrNull { w -> spans.any { it.bit == w } } ?: LogBit.TEXT

private const val OCTET = """(?:25[0-5]|2[0-4]\d|1?\d?\d)"""
private const val HEX = "[0-9a-fA-F]{1,4}"
private const val CLOCK = """\d\d:\d\d:\d\d"""

private fun words(vararg w: String) = """\b(?i:${w.joinToString("|")})\b"""

private val quoted = Regex("\"[^\"]{1,200}\"")

/** In the order in which they count. The window of the agent does the same in LogLook.cs. */
private val known = listOf(
    LogBit.ADDRESS to """\bhttps?://[^\s"'<>|)\]]+""",
    LogBit.TIME to """\b\d{4}[-/]\d\d[-/]\d\d(?:[T ]\d\d:\d\d(?::\d\d)?(?:[.,]\d+)?(?:Z|[+-]\d\d:?\d\d)?)?(?!\d)""",
    LogBit.TIME to """\b\d\d/[A-Z][a-z]{2}/\d{4}:$CLOCK(?: [+-]\d{4})?""",
    LogBit.TIME to """\b[A-Z][a-z]{2} [ \d]\d $CLOCK\b""",
    LogBit.TIME to """(?<![\w:.])\d\d?:\d\d:\d\d(?:[.,]\d+)?(?![\w:])""",
    LogBit.ADDRESS to """(?<![\w.])(?:$OCTET\.){3}$OCTET(?::\d{1,5}|/\d{1,2})?(?!\w|\.\d)""",
    LogBit.ADDRESS to """(?<![\w:])(?:$HEX:){3,7}$HEX(?![\w:])""",
    LogBit.ADDRESS to """(?<![\w:])(?:$HEX:){1,6}(?::$HEX){1,6}(?![\w:])""",
    LogBit.BAD to words("error", "err", "fatal", "critical", "crit", "panic", "exception"),
    LogBit.WARNING to words("warn", "warning", "wrn"),
    LogBit.INFO to words("info", "inf", "notice"),
    LogBit.QUIET to words("debug", "dbg", "trace", "trc", "verbose"),
)
private val all = Regex(known.joinToString("|") { "(${it.second})" })

/** The parts of a line from its start to its end. */
internal fun logSpans(line: String, want: Regex? = null): List<LogSpan> {
    val bits = Array(line.length) { LogBit.TEXT }
    // What is known counts between quotation marks as well.
    quoted.findAll(line).forEach { bits.fill(LogBit.QUOTE, it.range.first, it.range.last + 1) }
    all.findAll(line).forEach { m ->
        val which = known.indices.first { m.groups[it + 1] != null }
        bits.fill(known[which].first, m.range.first, m.range.last + 1)
    }
    val found = BooleanArray(line.length)
    want?.findAll(line)?.forEach { found.fill(true, it.range.first, it.range.last + 1) }
    val ends = (1..line.length).filter { it == line.length || bits[it] != bits[it - 1] || found[it] != found[it - 1] }
    return ends.mapIndexed { i, end -> LogSpan(if (i == 0) 0 else ends[i - 1], end, bits[end - 1], found[end - 1]) }
}

/** The lines that have [want], or all. [onLine] is called before each, and can end it. */
internal fun logLines(text: String, want: Regex?, onLine: () -> Unit = {}): List<LogLine> {
    val out = mutableListOf<LogLine>()
    for (line in text.trimEnd('\n').lines()) {
        onLine()
        if (want != null && !want.containsMatchIn(line)) continue
        val before = out.lastOrNull()
        val goesOn = before != null && line.firstOrNull()?.isWhitespace() == true
        val spans = logSpans(line, want)
        out += if (goesOn) LogLine(line, spans, before.shaded, before.weight) else LogLine(line, spans, before?.shaded == false, weigh(spans))
    }
    return out
}

private fun colour(bit: LogBit): Color = when (bit) {
    LogBit.TEXT -> Tok.InkMuted
    LogBit.TIME -> Tok.InkSubtle
    LogBit.ADDRESS -> Tok.Sky
    LogBit.QUOTE -> Tok.Ink
    LogBit.BAD -> Tok.Danger
    LogBit.WARNING -> Tok.Warning
    LogBit.INFO -> Tok.Primary
    LogBit.QUIET -> Tok.InkTertiary
}

internal fun LogLine.coloured(): AnnotatedString = buildAnnotatedString {
    spans.forEach { s ->
        withStyle(SpanStyle(color = colour(s.bit), background = if (s.found) Tok.Warning.copy(alpha = 0.35f) else Color.Unspecified)) {
            append(text.substring(s.start, s.end))
        }
    }
}
