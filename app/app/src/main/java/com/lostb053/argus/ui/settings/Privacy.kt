package com.lostb053.argus.ui.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.lostb053.argus.net.Markdown
import com.lostb053.argus.ui.common.Tok

/** The privacy policy, from legal/PRIVACY.md. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PrivacySheet(onDismiss: () -> Unit) {
    val ctx = LocalContext.current
    val blocks = remember { Markdown.blocks(ctx.assets.open("PRIVACY.md").use { it.readBytes().decodeToString() }) }
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Tok.Surface1) { PolicyText(blocks) }
}

/** The first of the [blocks] is the title. */
@Composable
internal fun PolicyText(blocks: List<Markdown.Block>) {
    LazyColumn(Modifier.fillMaxWidth().padding(horizontal = 16.dp).navigationBarsPadding(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        item { Text(blocks.first().text, style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() }) }
        items(blocks.drop(1)) { BlockText(it) }
        item { Spacer(Modifier.size(24.dp)) }
    }
}
