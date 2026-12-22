package com.lostb053.argus.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.LoadHistory
import com.lostb053.argus.net.LoadPoint
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlin.math.abs

private val clock = DateTimeFormatter.ofPattern("HH:mm")

// The app's sky blue and sea green, moved apart: as thin lines the originals look too much alike.
private val CpuColor = Color(0xFF3987E5)
private val RamColor = Color(0xFF22B08F)

/** CPU and memory over the last day, from 0 to 100 percent. Tap it to read one moment. */
@Composable
internal fun LoadChart(h: LoadHistory, modifier: Modifier = Modifier) {
    var pickedAt by remember { mutableStateOf<Long?>(null) }
    val picked = pickedAt?.let { at -> h.points.minByOrNull { abs(it.at - at) } }
    val summary = "Last 24 hours: CPU ${h.points.map { it.cpu }.average().toInt()} percent, RAM ${h.points.map { it.memory }.average().toInt()} percent on average"
    Column(modifier.fillMaxWidth().semantics(mergeDescendants = true) { contentDescription = summary }) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Key(CpuColor, "CPU", picked?.cpu)
            Key(RamColor, "RAM", picked?.memory)
            Spacer(Modifier.weight(1f))
            Text(
                picked?.let { clock.format(Instant.ofEpochSecond(it.at).atZone(ZoneId.systemDefault())) } ?: "last 24 hours",
                style = MaterialTheme.typography.labelSmall, color = Tok.InkTertiary,
            )
        }
        Canvas(
            Modifier.padding(top = 6.dp).fillMaxWidth().height(56.dp).pointerInput(h) {
                detectTapGestures { tap ->
                    pickedAt = if (pickedAt == null) h.from + ((h.to - h.from) * (tap.x / size.width)).toLong() else null
                }
            },
        ) {
            listOf(0f, 0.5f, 1f).forEach { y -> drawLine(Tok.Hairline, Offset(0f, size.height * y), Offset(size.width, size.height * y), 1.dp.toPx()) }
            line(h, RamColor) { it.memory }
            line(h, CpuColor) { it.cpu }
            picked?.let { p ->
                val at = x(h, p)
                drawLine(Tok.InkTertiary, Offset(at, 0f), Offset(at, size.height), 1.dp.toPx())
                listOf(p.memory to RamColor, p.cpu to CpuColor).forEach { (v, color) ->
                    drawCircle(Tok.Surface1, 6.dp.toPx(), Offset(at, y(v)))
                    drawCircle(color, 4.dp.toPx(), Offset(at, y(v)))
                }
            }
        }
    }
}

@Composable
private fun Key(color: Color, label: String, value: Double?) {
    Box(Modifier.size(6.dp).background(color, CircleShape))
    Spacer(Modifier.width(5.dp))
    Text(if (value == null) label else "$label %.0f%%".format(value), style = MaterialTheme.typography.labelSmall, color = Tok.InkSubtle)
    Spacer(Modifier.width(12.dp))
}

private fun DrawScope.x(h: LoadHistory, p: LoadPoint): Float = size.width * ((p.at - h.from).toFloat() / (h.to - h.from)).coerceIn(0f, 1f)

private fun DrawScope.y(percent: Double): Float = size.height * (1 - (percent / 100).toFloat().coerceIn(0f, 1f))

/** One line, broken where the agent has no data. */
private fun DrawScope.line(h: LoadHistory, color: Color, value: (LoadPoint) -> Double) {
    val path = Path()
    h.runs().forEach { run ->
        run.forEachIndexed { i, p -> if (i == 0) path.moveTo(x(h, p), y(value(p))) else path.lineTo(x(h, p), y(value(p))) }
    }
    drawPath(path, color, style = Stroke(2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
}
