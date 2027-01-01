package com.lostb053.argus.ui.common

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.lazy.grid.LazyGridItemScope
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import sh.calvin.reorderable.ReorderableItem
import sh.calvin.reorderable.ReorderableLazyGridState
import sh.calvin.reorderable.rememberReorderableLazyGridState

/** Rearranging the dashboard's cards by holding and dragging them. */
internal class Arranging(val grid: LazyGridState, val reorder: ReorderableLazyGridState, private val finger: Finger) {
    /** Goes on the grid, which stays still while a card follows the finger. */
    fun Modifier.watchFinger(): Modifier = pointerInput(finger) {
        awaitEachGesture {
            val start = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial).position
            finger.moved = false
            do {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                if (event.changes.any { (it.position - start).getDistance() > viewConfiguration.touchSlop }) finger.moved = true
            } while (event.changes.any { it.pressed })
        }
    }

    /** Whether a card that was held is let go without having been dragged. */
    fun letGoInPlace(): Boolean = !finger.moved
}

/** Whether the finger went anywhere since it touched the screen. Only read when it lifts, so not a Compose state. */
internal class Finger {
    var moved = false
}

@Composable
internal fun rememberArranging(onMove: (key: String, target: String) -> Unit): Arranging {
    val grid = rememberLazyGridState()
    val reorder = rememberReorderableLazyGridState(grid) { from, to -> onMove(from.key.toString(), to.key.toString()) }
    return remember(grid, reorder) { Arranging(grid, reorder, Finger()) }
}

/** A card that can be dragged. [content] puts the modifier it gets on the card. [onHold] is for a hold without a move. */
@Composable
internal fun LazyGridItemScope.Arrangeable(arrange: Arranging, key: String, onHold: () -> Unit, content: @Composable (Modifier) -> Unit) {
    val haptics = LocalHapticFeedback.current
    ReorderableItem(arrange.reorder, key, Modifier) { dragging ->
        androidx.compose.foundation.layout.Box(if (dragging) Modifier.alpha(0.85f) else Modifier) {
            content(
                Modifier.longPressDraggableHandle(
                    onDragStarted = { haptics.performHapticFeedback(HapticFeedbackType.LongPress) },
                    onDragStopped = { if (arrange.letGoInPlace()) onHold() },
                ),
            )
        }
    }
}
