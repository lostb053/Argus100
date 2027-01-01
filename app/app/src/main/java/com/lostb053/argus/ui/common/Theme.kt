package com.lostb053.argus.ui.common

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Text
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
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
import com.lostb053.argus.ui.services.where

/** One look of the app: a colour for each use. Every text colour has a contrast of 4.5 to 1 or more on the cards. */
internal class Look(
    val canvas: Color,
    val surface1: Color,
    val surface2: Color,
    val surface3: Color,
    val surface4: Color,
    val hairline: Color,
    val hairlineStrong: Color,
    val ink: Color,
    val inkMuted: Color,
    val inkSubtle: Color,
    val inkTertiary: Color,
    val primary: Color,
    val primaryHover: Color,
    val primaryTint: Color,
    val onPrimary: Color,
    val sky: Color,
    val onSky: Color,
    val skyTint: Color,
    val success: Color,
    val danger: Color,
    val onDanger: Color,
    val warning: Color,
    val cpu: Color,
    val ram: Color,
)

private val Dark = Look(
    canvas = Color(0xFF0A0F14), surface1 = Color(0xFF111920), surface2 = Color(0xFF16212A), surface3 = Color(0xFF1C2934),
    surface4 = Color(0xFF22313D), hairline = Color(0xFF1F2C36), hairlineStrong = Color(0xFF2C3D4A), ink = Color(0xFFF2F6F8),
    inkMuted = Color(0xFFC9D5DD), inkSubtle = Color(0xFF93A3AF), inkTertiary = Color(0xFF7D8E9B), primary = Color(0xFF2EC4A0),
    primaryHover = Color(0xFF5FDDBE), primaryTint = Color(0xFF0F2E2A), onPrimary = Color(0xFF00201A), sky = Color(0xFF4FC3F7),
    onSky = Color(0xFF00121C), skyTint = Color(0xFF0E2633), success = Color(0xFF2EC4A0), danger = Color(0xFFF2545B),
    onDanger = Color(0xFFFFFFFF), warning = Color(0xFFF5B841), cpu = Color(0xFF3987E5), ram = Color(0xFF22B08F),
)

private val Light = Look(
    canvas = Color(0xFFF3F6F8), surface1 = Color(0xFFFFFFFF), surface2 = Color(0xFFEDF2F5), surface3 = Color(0xFFDFE7EC),
    surface4 = Color(0xFFD3DDE4), hairline = Color(0xFFDCE4EA), hairlineStrong = Color(0xFFC2CED7), ink = Color(0xFF101A21),
    inkMuted = Color(0xFF33444F), inkSubtle = Color(0xFF4D5E6A), inkTertiary = Color(0xFF596A76), primary = Color(0xFF0A7560),
    primaryHover = Color(0xFF075A4A), primaryTint = Color(0xFFDDF3ED), onPrimary = Color(0xFFFFFFFF), sky = Color(0xFF0A6A9C),
    onSky = Color(0xFFFFFFFF), skyTint = Color(0xFFDCEEF9), success = Color(0xFF0A7560), danger = Color(0xFFC22B38),
    onDanger = Color(0xFFFFFFFF), warning = Color(0xFF8A5600), cpu = Color(0xFF2F6FD0), ram = Color(0xFF0F7F66),
)

/**
 * The colours in use, dark or light as the phone is. Read them where something is drawn and don't keep them: they
 * change with the phone. The agent's page and its window use the same ones.
 */
object Tok {
    internal var look by mutableStateOf(Dark)

    val Canvas: Color get() = look.canvas
    val Surface1: Color get() = look.surface1
    val Surface2: Color get() = look.surface2
    val Surface3: Color get() = look.surface3
    val Surface4: Color get() = look.surface4
    val Hairline: Color get() = look.hairline
    val HairlineStrong: Color get() = look.hairlineStrong
    val Ink: Color get() = look.ink
    val InkMuted: Color get() = look.inkMuted
    val InkSubtle: Color get() = look.inkSubtle
    val InkTertiary: Color get() = look.inkTertiary
    val Primary: Color get() = look.primary
    val PrimaryHover: Color get() = look.primaryHover
    val PrimaryTint: Color get() = look.primaryTint
    val OnPrimary: Color get() = look.onPrimary
    val Sky: Color get() = look.sky
    val OnSky: Color get() = look.onSky
    val SkyTint: Color get() = look.skyTint
    val Success: Color get() = look.success
    val Danger: Color get() = look.danger
    val OnDanger: Color get() = look.onDanger
    val Warning: Color get() = look.warning

    // Sky blue and sea green, moved apart: as thin lines the originals look too much alike.
    val Cpu: Color get() = look.cpu
    val Ram: Color get() = look.ram
}

val Online: Color get() = Tok.Success
val Offline: Color get() = Tok.Danger
val Unknown: Color get() = Tok.InkTertiary

@OptIn(androidx.compose.ui.text.ExperimentalTextApi::class)
private fun inter(w: Int) = Font(R.font.inter, FontWeight(w), variationSettings = FontVariation.Settings(FontVariation.weight(w)))
val Inter = FontFamily(inter(400), inter(500), inter(600), inter(700))

/** JetBrains Mono Nerd Font (Mono variant, OFL): adds Powerline and icon glyphs used by shell prompts, at single-cell width. */
val Mono = FontFamily(Font(R.font.jbm_nerd_regular), Font(R.font.jbm_nerd_bold, FontWeight.Bold))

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

private fun scheme(base: ColorScheme) = base.copy(
    primary = Tok.Primary, onPrimary = Tok.OnPrimary,
    primaryContainer = Tok.PrimaryTint, onPrimaryContainer = Tok.PrimaryHover,
    secondary = Tok.Sky, onSecondary = Tok.OnSky,
    secondaryContainer = Tok.Surface3, onSecondaryContainer = Tok.Ink,
    tertiary = Tok.Sky, tertiaryContainer = Tok.SkyTint, onTertiaryContainer = Tok.Sky,
    background = Tok.Canvas, onBackground = Tok.Ink,
    surface = Tok.Canvas, onSurface = Tok.Ink,
    surfaceVariant = Tok.Surface2, onSurfaceVariant = Tok.InkSubtle,
    surfaceContainerLowest = Tok.Canvas, surfaceContainerLow = Tok.Surface1,
    surfaceContainer = Tok.Surface1, surfaceContainerHigh = Tok.Surface2, surfaceContainerHighest = Tok.Surface3,
    surfaceBright = Tok.Surface3, surfaceDim = Tok.Canvas, surfaceTint = Color.Transparent,
    outline = Tok.HairlineStrong, outlineVariant = Tok.Hairline,
    error = Tok.Danger, onError = Tok.OnDanger,
    inverseSurface = Tok.Ink, inverseOnSurface = Tok.Canvas, scrim = Color.Black,
)

private val AppShapes = Shapes(
    extraSmall = RoundedCornerShape(4.dp),
    small = RoundedCornerShape(6.dp),
    medium = RoundedCornerShape(8.dp),
    large = RoundedCornerShape(12.dp),
    extraLarge = RoundedCornerShape(16.dp),
)

@Composable
fun ArgusTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    val look = if (dark) Dark else Light
    if (Tok.look !== look) Tok.look = look // before anything reads it
    MaterialTheme(
        colorScheme = remember(look) { scheme(if (dark) darkColorScheme() else lightColorScheme()) },
        typography = AppTypography,
        shapes = AppShapes,
        content = content,
    )
}

/** Panel with a hairline border: the app's card. */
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
fun Badge(text: String, modifier: Modifier = Modifier, color: Color = Tok.InkMuted, bg: Color = Tok.Surface2) {
    Box(modifier.clip(RoundedCornerShape(50)).background(bg).border(1.dp, Tok.Hairline, RoundedCornerShape(50)).padding(horizontal = 8.dp, vertical = 2.dp)) {
        Text(text, color = color, style = MaterialTheme.typography.labelMedium)
    }
}
