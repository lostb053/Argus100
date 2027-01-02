package com.lostb053.argus.ui.settings

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.lostb053.argus.ui.common.FeatherIcon
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok

/** A card of lines that belong together. */
@Composable
internal fun Group(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) =
    Panel(modifier.fillMaxWidth().padding(vertical = 5.dp), padding = 0.dp, content = content)

/** What stands between two lines of a [Group]. */
@Composable
internal fun Rule() = HorizontalDivider(color = Tok.Hairline)

/** The title of a [Group]. */
@Composable
internal fun Title(text: String) = Text(
    text,
    Modifier.padding(start = 2.dp, top = 10.dp, bottom = 2.dp).semantics { heading() },
    style = MaterialTheme.typography.titleSmall,
    color = Tok.InkSubtle,
)

/** A sentence that explains what is next to it. */
@Composable
internal fun Hint(text: String, color: Color = Tok.InkSubtle) =
    Text(text, Modifier.padding(horizontal = 2.dp, vertical = 4.dp), style = MaterialTheme.typography.bodySmall, color = color)

@Composable
private fun RowScope.Words(title: String, sub: String, color: Color, subColor: Color, subLines: Int) = Column(Modifier.weight(1f)) {
    Text(title, style = MaterialTheme.typography.labelLarge, color = color)
    if (sub.isNotEmpty()) Text(sub, style = MaterialTheme.typography.bodySmall, color = subColor, maxLines = subLines, overflow = TextOverflow.Ellipsis)
}

/**
 * One line of a [Group]: what it is, and how it is set. [value] stands at its end. Without [onClick] it only tells
 * something, and with [leads] an arrow shows that there is a page behind it.
 */
@Composable
internal fun Line(
    title: String,
    sub: String = "",
    icon: ImageVector? = null,
    value: String = "",
    color: Color = Tok.Ink,
    subColor: Color = Tok.InkSubtle,
    leads: Boolean = false,
    subLines: Int = 2,
    onClick: (() -> Unit)? = null,
) {
    Row(
        Modifier.fillMaxWidth().then(if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier)
            .heightIn(min = 48.dp).padding(horizontal = 12.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon !=
            null
        ) {
            Icon(
                icon,
                null,
                Modifier.size(22.dp),
                tint = if (icon === FeatherIcon) {
                    Color.Unspecified
                } else if (color == Tok.Ink) {
                    Tok.InkSubtle
                } else {
                    color
                },
            )
        }
        Words(title, sub, color, subColor, subLines)
        if (value.isNotEmpty()) {
            Text(
                value,
                style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono),
                color = Tok.InkSubtle,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (leads) Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, Modifier.size(18.dp), tint = Tok.InkTertiary)
    }
}

/** A line with a switch. With [onMore], its words lead to a page about it and only the switch switches. */
@Composable
internal fun SwitchLine(
    title: String,
    sub: String,
    on: Boolean,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    onMore: (() -> Unit)? = null,
    onSwitch: (Boolean) -> Unit,
) {
    val whole = if (onMore !=
        null
    ) {
        Modifier.clickable(role = Role.Button, onClick = onMore)
    } else {
        Modifier.toggleable(on, enabled, role = Role.Switch, onValueChange = onSwitch)
    }
    Row(
        Modifier.fillMaxWidth().then(whole).heightIn(min = 48.dp).padding(horizontal = 12.dp, vertical = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) Icon(icon, null, Modifier.size(22.dp), tint = Tok.InkSubtle)
        Words(title, sub, Tok.Ink, Tok.InkSubtle, 2)
        Switch(
            on,
            if (onMore != null) onSwitch else null,
            if (onMore != null) Modifier.semantics { contentDescription = title } else Modifier,
            enabled = enabled,
        )
    }
}
