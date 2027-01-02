package com.lostb053.argus.ui.common

import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp

private const val SIZE = 24f

private fun drawn(name: String, path: String): ImageVector = ImageVector.Builder(name, SIZE.dp, SIZE.dp, SIZE, SIZE).addPath(
    addPathNodes(path),
    stroke = SolidColor(Color.Black),
    strokeLineWidth = 1.8f,
    strokeLineCap = StrokeCap.Round,
    strokeLineJoin = StrokeJoin.Round,
).build()

/** Argus's own icons, all drawn with the same line. */
internal object LineIcons {
    val Machine = drawn("machine", "M5 4h14v6.5H5z M5 13.5h14V20H5z M8.5 7.25h.01 M8.5 16.75h.01")
    val Services = drawn("services", "M4.5 4.5h6v6h-6z M13.5 4.5h6v6h-6z M4.5 13.5h6v6h-6z M13.5 13.5h6v6h-6z")
    val Snippets = drawn("snippets", "M8.5 7L3.5 12l5 5 M15.5 7l5 5-5 5")
    val Terminal = drawn("terminal", "M5 6.5l5.5 5.5L5 17.5 M13 18h6.5")
    val Bell = drawn("bell", "M6 17V11a6 6 0 0 1 12 0v6 M4 17h16 M10.5 20.5h3 M12 5V3.5")
    val Lock = drawn("lock", "M5.5 11h13v9.5h-13z M8.5 11V8a3.5 3.5 0 0 1 7 0v3 M12 15v2")
    val Network = drawn("network", "M12 3.5l7.5 2.8v5.2c0 4.3-3 7.7-7.5 9-4.5-1.3-7.5-4.7-7.5-9V6.3z M9 12l2.2 2.2L15.2 10")
    val Order = drawn("order", "M4 6.5h9 M4 12h7 M4 17.5h5 M17.5 5v14 M14.5 16l3 3 3-3")
    val Backup = drawn("backup", "M12 4v10 M8 10.5l4 4 4-4 M4.5 15.5V20h15v-4.5")
    val Info = drawn("info", "M12 3.5a8.5 8.5 0 1 1 0 17a8.5 8.5 0 1 1 0-17z M12 11.5v5 M12 7.75h.01")
    val Scan = drawn("scan", "M4 8.5V4h4.5 M15.5 4H20v4.5 M20 15.5V20h-4.5 M8.5 20H4v-4.5 M7.5 12h9")
    val Handle = drawn("handle", "M5 9.5h14 M5 14.5h14")
}

private const val FEATHER = 54f

/** A feather of the overview with its eye, in its own colours. */
internal val FeatherIcon: ImageVector = ImageVector.Builder("feather", SIZE.dp, SIZE.dp, FEATHER, FEATHER).addGroup(translationX = -27f, translationY = -24f)
    .addPath(
        addPathNodes("M54,26C72,40 76,56 70,68C65,78 43,78 38,68C32,56 36,40 54,26Z"),
        fill = Brush.verticalGradient(listOf(Color(0xFF4FC3F7), Color(0xFF2EC4A0)), startY = 26f, endY = 76f),
    )
    .addPath(addPathNodes("M54,40C64,49 66,58 62,66C59,72 49,72 46,66C42,58 44,49 54,40Z"), fill = SolidColor(Color(0xFF12323A)))
    .addPath(addPathNodes("M54,53a7,7 0 1 1 0,14a7,7 0 1 1 0,-14z"), fill = SolidColor(Color(0xFF4FC3F7)))
    .clearGroup().build()
