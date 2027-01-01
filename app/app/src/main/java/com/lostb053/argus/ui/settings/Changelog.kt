package com.lostb053.argus.ui.settings

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.Markdown
import com.lostb053.argus.net.Notes
import com.lostb053.argus.net.Updates
import com.lostb053.argus.net.services.StatusChecker
import com.lostb053.argus.ui.common.Badge
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.overview.was
import java.io.IOException
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/** What changed in each version, from the notes of the releases on GitHub. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ChangelogSheet(installed: String, onDismiss: () -> Unit) {
    var releases by remember { mutableStateOf(emptyList<Notes>()) }
    var note by remember { mutableStateOf("Asking GitHub…") }
    LaunchedEffect(Unit) {
        try {
            releases = Updates.changelog()
            note = if (releases.isEmpty()) "There is no release yet" else ""
        } catch (e: IOException) {
            note = StatusChecker.words(e)?.let { "GitHub can't be reached: $it" } ?: e.message ?: "GitHub can't be reached"
        }
    }
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Tok.Surface1) { ChangelogList(releases, installed, note) }
}

@Composable
internal fun ChangelogList(releases: List<Notes>, installed: String, note: String) {
    LazyColumn(Modifier.fillMaxWidth().padding(horizontal = 16.dp).navigationBarsPadding(), verticalArrangement = Arrangement.spacedBy(22.dp)) {
        item { Text("Changelog", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() }) }
        if (note.isNotEmpty()) item { Text(note, style = MaterialTheme.typography.bodyMedium, color = Tok.InkSubtle) }
        items(releases, key = { it.version }) { Version(it, installed) }
        item { Spacer(Modifier.size(8.dp)) }
    }
}

@Composable
private fun Version(release: Notes, installed: String) {
    val blocks = remember(release) { Markdown.blocks(release.text) }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(release.version, style = MaterialTheme.typography.titleLarge, modifier = Modifier.semantics { heading() })
            Spacer(Modifier.width(10.dp))
            if (release.version == installed) {
                Badge("Installed", color = Tok.Primary)
            } else if (Updates.isNewer(installed, release.version)) {
                Badge("New", color = Tok.Sky)
            }
            Spacer(Modifier.weight(1f))
            Text(date(release.at), style = MaterialTheme.typography.labelMedium, color = Tok.InkSubtle)
        }
        if (blocks.isEmpty()) Text("Nothing was written about this version", style = MaterialTheme.typography.bodyMedium, color = Tok.InkSubtle)
        blocks.forEach { BlockText(it) }
    }
}

/** A piece of the notes, or of the privacy policy. */
@Composable
internal fun BlockText(block: Markdown.Block) = when (block.kind) {
    Markdown.Kind.HEADING -> Text(block.text, style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(top = 6.dp).semantics { heading() })
    Markdown.Kind.TEXT -> Text(styled(block.text), style = MaterialTheme.typography.bodyMedium, color = Tok.InkMuted)
    Markdown.Kind.POINT -> Row(Modifier.padding(start = (block.depth * 16).dp)) {
        Box(Modifier.padding(start = 2.dp, top = 8.dp).size(5.dp).background(Tok.InkTertiary, CircleShape))
        Spacer(Modifier.width(10.dp))
        Text(styled(block.text), style = MaterialTheme.typography.bodyMedium, color = Tok.InkMuted)
    }
}

private fun styled(text: String): AnnotatedString = buildAnnotatedString {
    Markdown.spans(text).forEach {
        when (it.mark) {
            Markdown.Mark.PLAIN -> append(it.text)
            Markdown.Mark.BOLD -> withStyle(SpanStyle(color = Tok.Ink, fontWeight = FontWeight.SemiBold)) { append(it.text) }
            Markdown.Mark.CODE -> withStyle(SpanStyle(fontFamily = Mono)) { append(it.text) }
        }
    }
}

private fun date(at: Instant): String = DateTimeFormatter.ofPattern("d MMMM yyyy", Locale.ENGLISH).withZone(ZoneId.systemDefault()).format(at)
