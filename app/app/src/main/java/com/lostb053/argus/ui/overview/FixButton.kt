package com.lostb053.argus.ui.overview

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Fix
import com.lostb053.argus.net.agent.FixKind
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.net.agent.Outcome
import com.lostb053.argus.ui.common.Beat
import com.lostb053.argus.ui.common.Pulse
import com.lostb053.argus.ui.common.Tok

/** Something that was asked for on this phone. [level] is how it was then, and there is an [outcome] once it is over. */
@Immutable
data class Effort(val level: Level, val outcome: Outcome? = null)

/** What the agents can do about what is in trouble, and what is being done, by the key of its feather. */
@Immutable
internal data class FixState(val fixes: Map<String, Fix> = emptyMap(), val efforts: Map<String, Effort> = emptyMap(), val onStart: (Eye) -> Unit = {}) {
    /** Null when there is nothing to say about it. */
    fun beat(key: String): Beat? {
        val (fix, effort) = fixes[key] to efforts[key]
        return when {
            effort?.outcome?.well == true -> Beat.WELL
            effort != null && effort.outcome == null || fix?.kind == FixKind.BUSY -> Beat.WAKING
            fix != null || effort != null -> Beat.NONE
            else -> null
        }
    }

    /** What is being started right now: first of all what was asked for here. */
    fun waking(): String? = (efforts.keys + fixes.keys).firstOrNull { beat(it) == Beat.WAKING }

    /** What to list: everything in trouble, or else what is worth a look, and for a moment what was just started from here. */
    fun troubles(eyes: List<Eye>): List<Eye> {
        val bad = eyes.filter { it.level.bad }
        val listed = bad.filter { it.trouble }.ifEmpty { bad }.map { it.key }.toSet() + efforts.keys
        return eyes.filter { it.key in listed }.sortedByDescending { efforts[it.key]?.level ?: it.level }
    }
}

/** A heart line for [e] if an agent can start it again, with a button for that beside it, and then how it goes. */
@Composable
internal fun FixButton(e: Eye, fixing: FixState, modifier: Modifier = Modifier) {
    val beat = fixing.beat(e.key) ?: return
    val effort = fixing.efforts[e.key]
    Column(modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite }) {
        Row(Modifier.heightIn(min = 36.dp), verticalAlignment = Alignment.CenterVertically) {
            Pulse(effort?.level ?: e.level, beat, Modifier.weight(1f))
            if (beat ==
                Beat.WAKING
            ) {
                Text("Starting…", style = MaterialTheme.typography.labelMedium, color = Tok.InkSubtle, modifier = Modifier.padding(start = 10.dp))
            }
            if (beat == Beat.NONE) StartButton(if (effort != null) "Try again" else "Restart", Modifier.padding(start = 10.dp)) { fixing.onStart(e) }
        }
        effort?.outcome?.takeUnless { it.well }?.let {
            Text(
                it.text,
                style = MaterialTheme.typography.bodySmall,
                color = Tok.InkMuted,
                modifier = Modifier.padding(start = 5.dp, top = 2.dp, bottom = 4.dp),
            )
        }
    }
}

@Composable
private fun StartButton(text: String, modifier: Modifier, onClick: () -> Unit) {
    val shape = RoundedCornerShape(9.dp)
    Box(
        modifier.clip(shape).background(Tok.Surface2).border(1.dp, Tok.HairlineStrong, shape).clickable(role = Role.Button, onClick = onClick).padding(
            horizontal = 12.dp,
            vertical = 9.dp,
        ),
    ) {
        Text(text, style = MaterialTheme.typography.labelMedium, color = Tok.Ink, maxLines = 1)
    }
}
