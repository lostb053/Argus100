package com.lostb053.argus.ui.services

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.agent.Check
import com.lostb053.argus.net.agent.Eye
import com.lostb053.argus.net.agent.Level
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.overview.colorOf
import com.lostb053.argus.ui.overview.noted
import com.lostb053.argus.ui.overview.whenText
import java.time.Instant
import java.time.ZoneId

/** The dashboard's "Checks" section: a title with how many are fine, then a card for each. */
internal fun LazyGridScope.checkSection(checks: List<Check>, folded: Boolean, title: @Composable (String) -> Unit, onOpen: (Check) -> Unit) {
    if (checks.isEmpty()) return
    item(span = { GridItemSpan(maxLineSpan) }, key = "checks") { title("${checks.count { it.level == Level.OK }}/${checks.size}") }
    if (folded) return
    items(checks, key = { it.key }) { c -> CheckCard(c) { onOpen(c) } }
}

@Composable
internal fun CheckCard(c: Check, onClick: () -> Unit) {
    Panel(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, onClick = onClick, padding = 8.dp, accent = colorOf(c.level)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            CheckBadge(c, Modifier.size(40.dp))
            Spacer(Modifier.width(6.dp))
            Column(Modifier.weight(1f)) {
                val small = MaterialTheme.typography.labelSmall
                // What is wrong takes up the line about where it is, so all cards are as high.
                val lines = if (c.level.bad) 2 else 1
                Text(c.name, style = MaterialTheme.typography.labelLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    noted(c.note),
                    style = small,
                    color = if (c.level.bad) colorOf(c.level) else Tok.InkSubtle,
                    minLines = lines,
                    maxLines = lines,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(top = 2.dp),
                )
                if (!c.level.bad) Text(where(c, Instant.now()), style = small, color = Tok.InkTertiary, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/** The address without what goes without saying, or when the last backup came. */
internal fun where(c: Check, now: Instant): String = if (c.kind == Eye.LOGIN) address(c.url) else c.newestAt?.let { "Last one " + ago(it, now) } ?: c.path

private fun address(url: String) = url.substringAfter("://").trimEnd('/')

private fun ago(at: Instant, now: Instant) = whenText(at.epochSecond, maxOf(at, now).epochSecond, ZoneId.systemDefault()).second

/** How often a backup has to come. */
internal fun every(hours: Int): String = when (hours) {
    1 -> "every hour"
    24 -> "every day"
    7 * 24 -> "every week"
    31 * 24 -> "every month"
    else -> "every $hours hours"
}

/** What was found, and where, each with a word before it. */
internal fun facts(c: Check, now: Instant, zone: ZoneId): List<Pair<String, String>> = if (c.kind == Eye.LOGIN) {
    listOfNotNull(
        "Address" to address(c.url),
        c.by.takeIf { it.isNotEmpty() && it != address(c.url).substringBefore('/').substringBefore(':') }?.let { "Login at" to it },
        c.checkedAt?.let { "Checked" to ago(it, now) },
    )
} else {
    listOfNotNull(
        "Folder" to listOf(c.host, c.path).filter { it.isNotEmpty() }.joinToString(" · "),
        c.newest.takeIf { it.isNotEmpty() }?.let { "Newest file" to it },
        c.newestAt?.let { "From" to whenText(it.epochSecond, maxOf(it, now).epochSecond, zone).first },
        "Has to come" to every(c.hours),
    )
}

/** All about one check. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CheckSheet(c: Check, onDismiss: () -> Unit, onOpen: (String) -> Unit, onOpenExternal: (String) -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Tok.Surface1) { CheckPage(c, onOpen, onOpenExternal) }
}

@Composable
internal fun CheckPage(c: Check, onOpen: (String) -> Unit, onOpenExternal: (String) -> Unit) {
    Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(bottom = 24.dp).navigationBarsPadding()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            CheckBadge(c, Modifier.size(96.dp), knock = true)
            Column(Modifier.padding(start = 10.dp)) {
                Text(c.name, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
                Text(noted(c.note), style = MaterialTheme.typography.bodyMedium, color = if (c.level.bad) colorOf(c.level) else Tok.InkSubtle)
            }
        }
        Column(Modifier.padding(vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            facts(c, Instant.now(), ZoneId.systemDefault()).forEach { (what, fact) ->
                Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}) {
                    Text(what, style = MaterialTheme.typography.bodyMedium, color = Tok.InkSubtle)
                    Text(
                        fact,
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.Medium,
                        textAlign = TextAlign.End,
                        modifier = Modifier.weight(1f).padding(start = 16.dp),
                    )
                }
            }
        }
        val how = if (c.kind ==
            Eye.LOGIN
        ) {
            "The agent knocks here every ten minutes, like a stranger would."
        } else {
            "The agent looks here for a new file, and says so when none came in time."
        }
        Text("$how You set checks up on the agent's computer.", style = MaterialTheme.typography.bodySmall, color = Tok.InkTertiary)
        if (c.kind == Eye.LOGIN) {
            Row(Modifier.padding(top = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(onClick = { onOpen(c.url) }, modifier = Modifier.weight(1f)) { Text("Open in tab") }
                OutlinedButton(onClick = { onOpenExternal(c.url) }) { Text("Chrome") }
            }
        }
    }
}
