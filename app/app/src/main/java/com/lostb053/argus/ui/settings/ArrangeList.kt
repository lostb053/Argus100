package com.lostb053.argus.ui.settings

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.lostb053.argus.data.Config
import com.lostb053.argus.data.orderKey
import com.lostb053.argus.data.orderNeighbour
import com.lostb053.argus.data.parts
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.LineIcons
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import sh.calvin.reorderable.ReorderableItem
import sh.calvin.reorderable.rememberReorderableLazyListState

/** Things that are arranged among themselves, by their keys in Order.kt, with their names. */
internal data class Arranged(val title: String, val rows: List<Pair<String, String>>)

internal fun partsOf(cfg: Config) = listOf(Arranged("", cfg.parts().map { it.orderKey to it.title }))

internal fun machinesOf(cfg: Config) = listOf(
    Arranged("Machines", cfg.hosts.map { it.orderKey to it.name }),
    Arranged("Terminals", cfg.ssh.map { it.orderKey to it.name }),
)

internal fun servicesOf(cfg: Config) = servicesByMachine(cfg).map { (name, services) -> Arranged(name, services.map { it.orderKey to it.name }) }

/** Lists to be rearranged by dragging the handles. A screen reader offers to move a row up or down instead. */
@Composable
internal fun ArrangeList(vm: MainViewModel, groups: (Config) -> List<Arranged>, modifier: Modifier = Modifier) {
    val cfg by vm.view.collectAsState()
    val haptics = LocalHapticFeedback.current
    val list = rememberLazyListState()
    // A title, or a row of another group, doesn't belong together with what is dragged, so nothing moves then.
    val reorder = rememberReorderableLazyListState(list) { from, to -> vm.move(from.key.toString(), to.key.toString()) }
    LazyColumn(modifier, state = list) {
        groups(cfg).filter { it.rows.isNotEmpty() }.forEach { g ->
            if (g.title.isNotEmpty()) item(key = "title:${g.title}") { Title(g.title) }
            items(g.rows, key = { it.first }) { (key, name) ->
                ReorderableItem(reorder, key) { dragging ->
                    Panel(Modifier.fillMaxWidth().padding(vertical = 2.dp), color = if (dragging) Tok.Surface4 else Tok.Surface1, padding = 0.dp) {
                        Row(
                            Modifier.fillMaxWidth().heightIn(min = 44.dp).padding(start = 12.dp).semantics(mergeDescendants = true) {
                                customActions = listOf(-1 to "Move up", 1 to "Move down").mapNotNull { (step, label) ->
                                    cfg.orderNeighbour(key, step)?.let { target ->
                                        CustomAccessibilityAction(label) {
                                            vm.move(key, target)
                                            true
                                        }
                                    }
                                }
                            },
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(name.ifBlank { UNNAMED }, Modifier.weight(1f), style = MaterialTheme.typography.labelLarge)
                            IconButton(
                                onClick = {},
                                modifier = Modifier.draggableHandle(onDragStarted = { haptics.performHapticFeedback(HapticFeedbackType.LongPress) }),
                            ) { Icon(LineIcons.Handle, "Drag to move", tint = Tok.InkSubtle) }
                        }
                    }
                }
            }
        }
    }
}

/** Arranges the sections of the overview from there. */
@Composable
internal fun ArrangeDialog(vm: MainViewModel, onDismiss: () -> Unit) = AlertDialog(
    onDismissRequest = onDismiss,
    title = { Text("Order of the sections") },
    text = { ArrangeList(vm, ::partsOf, Modifier.heightIn(max = 420.dp)) },
    confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
)
