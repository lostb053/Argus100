package com.lostb053.argus.ui.common

import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.wrapContentSize
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties

/**
 * A dialog to type in. An ordinary one lets the keyboard cover its buttons. This one covers the whole screen, so that it
 * can keep its card above the keyboard, where [content] scrolls if it has to.
 */
@Composable
internal fun FormDialog(
    onDismiss: () -> Unit,
    title: @Composable () -> Unit,
    confirm: @Composable () -> Unit,
    cancel: @Composable () -> Unit,
    content: @Composable () -> Unit,
) {
    var card by remember { mutableStateOf(Rect.Zero) }
    val dismiss by rememberUpdatedState(onDismiss)
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = confirm,
        modifier = Modifier
            .fillMaxSize()
            // The whole screen belongs to the dialog, so it has to notice a tap beside the card itself.
            .pointerInput(Unit) { detectTapGestures { if (!card.contains(it)) dismiss() } }
            .safeDrawingPadding()
            .padding(horizontal = 24.dp, vertical = 8.dp)
            .wrapContentSize()
            .onGloballyPositioned { card = it.boundsInRoot() },
        dismissButton = cancel,
        title = title,
        text = { Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) { content() } },
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    )
}
