package com.lostb053.argus.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Text
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.lostb053.argus.R

/** Colours, sizes and type used throughout. The agent's page uses the same ones. */
object Tok {
    // Argus palette: nzb360-style deep blue-slate surfaces, sea green + sky blue accents.
    val Canvas = Color(0xFF0A0F14)
    val Surface1 = Color(0xFF111920)
    val Surface2 = Color(0xFF16212A)
    val Surface3 = Color(0xFF1C2934)
    val Surface4 = Color(0xFF22313D)
    val Hairline = Color(0xFF1F2C36)
    val HairlineStrong = Color(0xFF2C3D4A)
    val Ink = Color(0xFFF2F6F8)
    val InkMuted = Color(0xFFC9D5DD)
    val InkSubtle = Color(0xFF8798A5)
    val InkTertiary = Color(0xFF5C6D79)
    val Primary = Color(0xFF2EC4A0)      // sea green
    val PrimaryHover = Color(0xFF5FDDBE)
    val PrimaryTint = Color(0xFF0F2E2A)
    val Sky = Color(0xFF4FC3F7)          // sky blue
    val SkyTint = Color(0xFF0E2633)
    val Success = Color(0xFF2EC4A0)
    val Danger = Color(0xFFF2545B)
    val Warning = Color(0xFFF5B841)
}

val Online = Tok.Success
val Offline = Tok.Danger
val Unknown = Tok.InkTertiary

@OptIn(androidx.compose.ui.text.ExperimentalTextApi::class)
private fun inter(w: Int) = Font(R.font.inter, FontWeight(w), variationSettings = FontVariation.Settings(FontVariation.weight(w)))
val Inter = FontFamily(inter(400), inter(500), inter(600), inter(700))
val Mono = FontFamily(Font(R.font.jetbrains_mono_regular), Font(R.font.jetbrains_mono_bold, FontWeight.Bold))

private fun t(size: Int, weight: Int, lh: Float, ls: Float) =
    TextStyle(fontFamily = Inter, fontSize = size.sp, fontWeight = FontWeight(weight), lineHeight = (size * lh).sp, letterSpacing = ls.sp)

private val AppTypography = Typography(
    displaySmall = t(36, 600, 1.15f, -1.0f),
    headlineLarge = t(32, 600, 1.15f, -0.8f),
    headlineMedium = t(28, 600, 1.2f, -0.6f),
    headlineSmall = t(22, 500, 1.25f, -0.4f),
    titleLarge = t(20, 600, 1.3f, -0.3f),
    titleMedium = t(16, 500, 1.4f, -0.1f),
    titleSmall = t(13, 500, 1.3f, 0.4f),
    bodyLarge = t(16, 400, 1.5f, -0.05f),
    bodyMedium = t(14, 400, 1.5f, 0f),
    bodySmall = t(12, 400, 1.4f, 0f),
    labelLarge = t(14, 500, 1.2f, 0f),
    labelMedium = t(12, 500, 1.3f, 0f),
    labelSmall = t(11, 400, 1.3f, 0f),
)

private val AppScheme = darkColorScheme(
    primary = Tok.Primary, onPrimary = Color(0xFF00201A),
    primaryContainer = Tok.PrimaryTint, onPrimaryContainer = Tok.PrimaryHover,
    secondary = Tok.Sky, onSecondary = Color(0xFF00121C),
    secondaryContainer = Tok.Surface3, onSecondaryContainer = Tok.Ink,
    tertiary = Tok.Sky, tertiaryContainer = Tok.SkyTint, onTertiaryContainer = Tok.Sky,
    background = Tok.Canvas, onBackground = Tok.Ink,
    surface = Tok.Canvas, onSurface = Tok.Ink,
    surfaceVariant = Tok.Surface2, onSurfaceVariant = Tok.InkSubtle,
    surfaceContainerLowest = Tok.Canvas, surfaceContainerLow = Tok.Surface1,
    surfaceContainer = Tok.Surface1, surfaceContainerHigh = Tok.Surface2, surfaceContainerHighest = Tok.Surface3,
    surfaceBright = Tok.Surface3, surfaceDim = Tok.Canvas, surfaceTint = Color.Transparent,
    outline = Tok.HairlineStrong, outlineVariant = Tok.Hairline,
    error = Tok.Danger, onError = Color.White,
    inverseSurface = Tok.Ink, inverseOnSurface = Tok.Canvas, scrim = Color.Black,
)

private val AppShapes = Shapes(
    extraSmall = RoundedCornerShape(4.dp), small = RoundedCornerShape(6.dp),
    medium = RoundedCornerShape(8.dp), large = RoundedCornerShape(12.dp), extraLarge = RoundedCornerShape(16.dp),
)

@Composable
fun ArgusTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = AppScheme, typography = AppTypography, shapes = AppShapes, content = content)
}

/** Charcoal panel with a hairline border: the app's card. */
@Composable
fun Panel(
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    color: Color = Tok.Surface1,
    radius: Dp = 12.dp,
    padding: Dp = 12.dp,
    accent: Color? = null,
    /** Gestures that come before [onClick], such as dragging. */
    gestures: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    val shape = RoundedCornerShape(radius)
    Column(
        modifier.clip(shape).background(color)
            .then(if (accent != null) Modifier.drawBehind { drawRect(accent, size = Size(3.dp.toPx(), size.height)) } else Modifier)
            .border(1.dp, Tok.Hairline, shape)
            .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
            .then(gestures)
            .padding(padding),
        content = content,
    )
}

/** Small pill badge. */
@Composable
fun Badge(text: String, color: Color = Tok.InkMuted, bg: Color = Tok.Surface2, modifier: Modifier = Modifier) {
    Box(modifier.clip(RoundedCornerShape(50)).background(bg).border(1.dp, Tok.Hairline, RoundedCornerShape(50)).padding(horizontal = 8.dp, vertical = 2.dp)) {
        Text(text, color = color, style = MaterialTheme.typography.labelMedium)
    }
}
// lint group half at 1798050972
