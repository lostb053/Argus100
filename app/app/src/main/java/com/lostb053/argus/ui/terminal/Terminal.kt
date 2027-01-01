package com.lostb053.argus.ui.terminal

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.PersistableBundle
import android.view.KeyEvent
import android.widget.Toast
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Menu
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.Clipboard
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import com.lostb053.argus.ssh.Sessions
import com.lostb053.argus.ssh.SshSession
import com.lostb053.argus.ssh.fingerprint
import com.lostb053.argus.ssh.fingerprintCommand
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.browser.TabItem
import com.lostb053.argus.ui.browser.TabStrip
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Offline
import com.lostb053.argus.ui.common.Online
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.common.Unknown
import com.lostb053.argus.ui.overview.PasswordDialog
import com.lostb053.argus.ui.overview.colorOf
import com.termux.terminal.KeyHandler
import com.termux.terminal.TerminalEmulator
import com.termux.terminal.WcWidth
import com.termux.terminal.TextStyle as TStyle

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TerminalsScreen(vm: MainViewModel, openDrawer: () -> Unit) {
    val tabs by Sessions.tabs.collectAsState()
    val activeId by Sessions.active.collectAsState()
    val cfg by vm.config.collectAsState()
    val ctx = LocalContext.current
    val tab = tabs.firstOrNull { it.id == activeId } ?: tabs.firstOrNull()
    val session = tab?.session
    val fontSize by vm.termSize
    var picking by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    var snippetsOpen by remember { mutableStateOf(false) }
    var stripOpen by remember { mutableStateOf(true) }
    var picker by remember { mutableStateOf(false) }
    var offerKey by remember { mutableStateOf(false) }
    var inputView by remember { mutableStateOf<TermInputView?>(null) }

    val open = vm::openTerminal

    Scaffold(
        topBar = {
            TopAppBar(
                navigationIcon = { IconButton(onClick = openDrawer) { Icon(Icons.Filled.Menu, "Menu") } },
                title = {
                    Column(Modifier.clickable { stripOpen = !stripOpen }) {
                        Text(tab?.title ?: "Terminals", maxLines = 1, style = MaterialTheme.typography.titleMedium)
                        if (tab !=
                            null
                        ) {
                            Text(
                                tab.subtitle,
                                maxLines = 1,
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                },
                actions = {
                    if (session != null) {
                        TextButton(onClick = { snippetsOpen = true }) { Text("Snippets") }
                        DropdownMenu(expanded = snippetsOpen, onDismissRequest = { snippetsOpen = false }) {
                            cfg.snippets.forEach { cmd ->
                                DropdownMenuItem(
                                    text = { Text(cmd, fontFamily = Mono) },
                                    onClick = {
                                        snippetsOpen = false
                                        session.send(cmd)
                                    },
                                    trailingIcon = {
                                        TextButton(
                                            onClick = {
                                                snippetsOpen = false
                                                session.send(cmd + "\r")
                                            },
                                            modifier = Modifier.semantics { contentDescription = "Run $cmd" },
                                        ) { Text("Run") }
                                    },
                                )
                            }
                            if (cfg.snippets.isEmpty()) DropdownMenuItem(text = { Text("Add snippets in Settings") }, onClick = { snippetsOpen = false })
                        }
                    }
                    IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, "More") }
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(text = { Text(if (stripOpen) "Hide tabs" else "Show tabs") }, onClick = {
                            menu = false
                            stripOpen = !stripOpen
                        })
                        if (session != null) {
                            DropdownMenuItem(text = { Text("Paste") }, onClick = {
                                menu = false
                                val cm = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                                cm.primaryClip?.getItemAt(0)?.coerceToText(ctx)?.toString()?.let { session.paste(it) }
                            })
                            DropdownMenuItem(text = { Text("Select text") }, onClick = {
                                menu = false
                                picking = true
                            })
                            DropdownMenuItem(text = { Text("Copy all output") }, onClick = {
                                menu = false
                                (ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager).setPrimaryClip(
                                    secretClip("terminal", session.transcript()),
                                )
                                Toast.makeText(ctx, "Copied", Toast.LENGTH_SHORT).show()
                            })
                            if (session.way.collectAsState().value.let { it != null && it != SshSession.Way.PHONE }) {
                                DropdownMenuItem(text = { Text("Use this phone's key") }, onClick = {
                                    menu = false
                                    offerKey = true
                                })
                            }
                            DropdownMenuItem(text = { Text("Reconnect") }, onClick = {
                                menu = false
                                tab.let { tb ->
                                    cfg.ssh.firstOrNull { it.id == tb.targetId }?.let { t ->
                                        Sessions.close(ctx, tb.id)
                                        open(t)
                                    }
                                }
                            })
                        }
                        DropdownMenuItem(text = { Text("Larger text") }, onClick = { vm.resizeTerm(1) })
                        DropdownMenuItem(text = { Text("Smaller text") }, onClick = { vm.resizeTerm(-1) })
                    }
                },
            )
        },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize().imePadding()) {
            AnimatedVisibility(stripOpen) {
                TabStrip(
                    items = tabs.map {
                        TabItem(
                            it.id,
                            it.title,
                            when (it.session.state.collectAsState().value) {
                                SshSession.State.CONNECTED -> Online
                                SshSession.State.CONNECTING -> Unknown
                                else -> Offline
                            },
                        )
                    },
                    activeId = tab?.id,
                    onSelect = { Sessions.select(it) },
                    onClose = { Sessions.close(ctx, it) },
                    onAdd = { picker = true },
                )
            }
            if (session == null) {
                Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("No terminals open", style = MaterialTheme.typography.titleMedium)
                    if (cfg.ssh.isEmpty()) Text("Add an SSH terminal in Settings first.", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    cfg.ssh.forEach { t ->
                        Surface(
                            onClick = { open(t) },
                            shape = RoundedCornerShape(12.dp),
                            color = MaterialTheme.colorScheme.surfaceVariant,
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("${t.name}  ·  ${t.username}", Modifier.padding(14.dp))
                        }
                    }
                }
            } else {
                Box(Modifier.weight(1f).fillMaxWidth()) {
                    AndroidView(
                        factory = { c -> TermInputView(c).also { inputView = it } },
                        update = { v ->
                            v.onText = { t -> handleTyped(session, t) }
                            v.onKey = { code, ev -> handleKey(session, code, ev) }
                        },
                        modifier = Modifier.size(1.dp),
                    )
                    key(tab.id) { TerminalCanvas(session, fontSize, onTap = { inputView?.showKeyboard() }, onHold = { picking = true }) }
                }
                ExtraKeys(session)
            }
        }
    }
    if (picking && session != null) PickText(session, fontSize) { picking = false }
    if (picker) {
        AlertDialog(
            onDismissRequest = { picker = false },
            title = { Text("New terminal") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (cfg.ssh.isEmpty()) Text("Add an SSH terminal in Settings first.")
                    cfg.ssh.forEach { t ->
                        Surface(
                            onClick = {
                                picker = false
                                open(t)
                            },
                            shape = RoundedCornerShape(10.dp),
                            color = MaterialTheme.colorScheme.surfaceVariant,
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("${t.name}  ·  ${t.username}", Modifier.padding(12.dp))
                        }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { picker = false }) { Text("Cancel") } },
        )
    }
    if (session != null) {
        val target = cfg.ssh.firstOrNull { it.id == tab.targetId }
        if (session.wantsPassword.collectAsState().value && target != null) {
            PasswordDialog(target, onDismiss = session::giveUp) { pw, remember -> vm.answerPassword(session, target.id, pw, remember) }
        }
        val way by session.way.collectAsState()
        val state by session.state.collectAsState()
        LaunchedEffect(session, way, state) {
            if (state == SshSession.State.CONNECTED && way == SshSession.Way.PASSWORD && !session.offered &&
                vm.offersKey(tab.targetId)
            ) {
                session.offered = true
                offerKey = true
            }
        }
        if (offerKey) {
            PhoneKeyDialog(vm, session, tab.title, onDismiss = { offerKey = false }, onNo = {
                offerKey = false
                vm.declineKey(tab.targetId)
            })
        }
    }
    NewKeyDialog(session, tab?.title.orEmpty())
    LaunchedEffect(inputView, tab?.id) { if (tab != null) inputView?.showKeyboard() }
}

/** Offers to have the server let this phone in with a key of its own, so that no password is needed any more. */
@Composable
private fun PhoneKeyDialog(vm: MainViewModel, session: SshSession, name: String, onDismiss: () -> Unit, onNo: () -> Unit) {
    var busy by remember { mutableStateOf(false) }
    var trouble by remember { mutableStateOf<String?>(null) }
    val ctx = LocalContext.current
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(if (trouble == null) "Log in without a password?" else "That didn't work") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                val why = trouble
                if (why == null) {
                    Text(
                        "This phone has an SSH key of its own, which never leaves it. Argus can add its public half to the keys that $name lets in as this user. The terminal then opens without a password.",
                    )
                    if (busy) Text("Adding it…", color = Tok.Sky)
                } else {
                    Text("$name said: $why")
                    Text("You can add the key by hand. This line belongs into ~/.ssh/authorized_keys there:")
                    Text(vm.phoneKeyLine(), fontFamily = Mono, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            if (trouble == null) {
                TextButton(enabled = !busy, onClick = {
                    busy = true
                    vm.addPhoneKey(session) { why ->
                        busy = false
                        trouble = why
                        if (why == null) {
                            onDismiss()
                            Toast.makeText(ctx, "$name now knows this phone", Toast.LENGTH_SHORT).show()
                        }
                    }
                }) { Text("Add the key") }
            } else {
                TextButton(onClick = {
                    (ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager).setPrimaryClip(ClipData.newPlainText("SSH key", vm.phoneKeyLine()))
                    onDismiss()
                }) { Text("Copy the line") }
            }
        },
        dismissButton = { TextButton(enabled = !busy, onClick = if (trouble == null) onNo else onDismiss) { Text(if (trouble == null) "No" else "Close") } },
    )
}

/** Shows the key of a server that isn't known yet. Until a person agrees to it, no password or key is sent. */
@Composable
private fun NewKeyDialog(session: SshSession?, name: String) {
    val s = session ?: return
    val key = s.newKey.collectAsState().value ?: return
    AlertDialog(
        onDismissRequest = s::distrust,
        title = { Text("Is this the right server?") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("This phone doesn't know $name yet. The server showed this fingerprint:")
                Text(fingerprint(key), fontFamily = Mono, fontWeight = FontWeight.Bold)
                Text("To be sure, compare it with what this command shows on the server itself:", style = MaterialTheme.typography.bodySmall)
                Text(fingerprintCommand(key), fontFamily = Mono, style = MaterialTheme.typography.bodySmall)
                Text("Your password or key is only sent once you agree. Argus then remembers this server.", style = MaterialTheme.typography.bodySmall)
            }
        },
        confirmButton = { TextButton(onClick = s::trust) { Text("Yes, connect") } },
        dismissButton = { TextButton(onClick = s::distrust) { Text("Cancel") } },
    )
}

/** The output as text that parts can be selected of, starting at its end. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PickText(session: SshSession, fontSize: Float, onDismiss: () -> Unit) {
    val lines = remember(session) { session.transcript().trimEnd().lines() } // it stays as it is while somebody selects
    val list = rememberLazyListState(maxOf(0, lines.lastIndex))
    val clipboard = LocalClipboard.current
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true), containerColor = Tok.Surface1) {
        Text(
            "Hold a word, then drag the ends",
            style = MaterialTheme.typography.bodySmall,
            color = Tok.InkSubtle,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
        )
        CompositionLocalProvider(LocalClipboard provides remember(clipboard) { Discreet(clipboard) }) {
            SelectionContainer {
                LazyColumn(Modifier.fillMaxHeight(0.92f).fillMaxWidth().padding(horizontal = 12.dp).navigationBarsPadding(), state = list) {
                    items(lines) { Text(it, fontFamily = Mono, fontSize = fontSize.sp, lineHeight = (fontSize * 1.25f).sp, color = Tok.Ink) }
                }
            }
        }
    }
}

/** Marks everything that is copied as [secretClip] does. */
private class Discreet(private val real: Clipboard) : Clipboard by real {
    override suspend fun setClipEntry(clipEntry: ClipEntry?) = real.setClipEntry(clipEntry?.apply { clipData.discreet() })
}

private fun ClipData.discreet(): ClipData = apply {
    description.extras = PersistableBundle().apply { putBoolean("android.content.extra.IS_SENSITIVE", true) }
}

/** Text that may hold secrets: Android 13 and later doesn't show it when it is copied. */
private fun secretClip(label: String, text: String): ClipData = ClipData.newPlainText(label, text).discreet()

/** Sticky modifiers from the extra-keys row. */
private object Mods {
    var ctrl = mutableStateOf(false)
    var alt = mutableStateOf(false)
}

private fun handleTyped(s: SshSession, text: String) {
    var t = text.replace("\n", "\r")
    if (Mods.ctrl.value && t.length == 1) {
        val c = t[0].lowercaseChar()
        t = when (c) {
            in 'a'..'z' -> (c.code - 'a'.code + 1).toChar().toString()
            ' ', '2', '@' -> "\u0000"
            '[', '3' -> "\u001b"
            '\\', '4' -> "\u001c"
            ']', '5' -> "\u001d"
            '6' -> "\u001e"
            '-', '7', '/' -> "\u001f"
            else -> t
        }
        Mods.ctrl.value = false
    }
    if (Mods.alt.value) {
        t = "\u001b" + t
        Mods.alt.value = false
    }
    s.send(t)
}

private fun handleKey(s: SshSession, code: Int, ev: KeyEvent): Boolean {
    var mod = 0
    if (ev.isCtrlPressed || Mods.ctrl.value) mod = mod or KeyHandler.KEYMOD_CTRL
    if (ev.isAltPressed || Mods.alt.value) mod = mod or KeyHandler.KEYMOD_ALT
    if (ev.isShiftPressed) mod = mod or KeyHandler.KEYMOD_SHIFT
    val seq = sendSpecial(s, code, mod) ?: return false
    s.send(seq)
    Mods.ctrl.value = false
    Mods.alt.value = false
    return true
}

private fun sendSpecial(s: SshSession, code: Int, mod: Int): String? {
    if (code == KeyEvent.KEYCODE_DEL || code == KeyEvent.KEYCODE_ENTER) {
        if (mod == 0) return null
    }
    val (cursorApp, keypadApp) = synchronized(s.lock) { s.emulator.isCursorKeysApplicationMode to s.emulator.isKeypadApplicationMode }
    return KeyHandler.getCode(code, mod, cursorApp, keypadApp)
}

@Composable
private fun ExtraKeys(s: SshSession) {
    val ctrl by Mods.ctrl
    val alt by Mods.alt
    Surface(tonalElevation = 3.dp) {
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 4.dp, vertical = 4.dp).navigationBarsPadding(),
            horizontalArrangement = Arrangement.spacedBy(4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            @Composable
            fun Key(label: String, active: Boolean = false, onClick: () -> Unit) {
                Surface(
                    onClick = onClick,
                    shape = RoundedCornerShape(8.dp),
                    color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceVariant,
                    contentColor = if (active) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                ) {
                    Box(Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 48.dp).padding(horizontal = 10.dp), contentAlignment = Alignment.Center) {
                        Text(label, fontFamily = Mono, fontSize = 14.sp)
                    }
                }
            }
            fun special(code: Int) {
                var mod = 0
                if (Mods.ctrl.value) mod = mod or KeyHandler.KEYMOD_CTRL
                if (Mods.alt.value) mod = mod or KeyHandler.KEYMOD_ALT
                sendSpecial(s, code, mod)?.let { s.send(it) }
                Mods.ctrl.value = false
                Mods.alt.value = false
            }
            Key("ESC") { s.send("\u001b") }
            Key("TAB") { special(KeyEvent.KEYCODE_TAB) }
            Key("CTRL", ctrl) { Mods.ctrl.value = !Mods.ctrl.value }
            Key("ALT", alt) { Mods.alt.value = !Mods.alt.value }
            Key("⌫") { s.send("\u007f") }
            Key("↑") { special(KeyEvent.KEYCODE_DPAD_UP) }
            Key("↓") { special(KeyEvent.KEYCODE_DPAD_DOWN) }
            Key("←") { special(KeyEvent.KEYCODE_DPAD_LEFT) }
            Key("→") { special(KeyEvent.KEYCODE_DPAD_RIGHT) }
            Key("HOME") { special(KeyEvent.KEYCODE_MOVE_HOME) }
            Key("END") { special(KeyEvent.KEYCODE_MOVE_END) }
            Key("PGUP") { special(KeyEvent.KEYCODE_PAGE_UP) }
            Key("PGDN") { special(KeyEvent.KEYCODE_PAGE_DOWN) }
            listOf("-", "/", "|", "~", "*", "&", ">").forEach { k -> Key(k) { handleTyped(s, k) } }
            Key("F10") { special(KeyEvent.KEYCODE_F10) }
        }
    }
}

@Composable
private fun TerminalCanvas(s: SshSession, fontSizeSp: Float, onTap: () -> Unit, onHold: () -> Unit) {
    // Coalesce screen updates to at most one redraw per frame, however fast output arrives.
    var version by remember(s) { mutableLongStateOf(s.version.value) }
    LaunchedEffect(s) {
        s.version.collect { v ->
            version = v
            withFrameNanos { }
        }
    }
    // Large layout cache: unchanged rows hit the cache, so only changed lines are re-measured.
    val measurer = rememberTextMeasurer(cacheSize = 512)
    val density = LocalDensity.current
    val baseStyle = TextStyle(fontFamily = Mono, fontSize = fontSizeSp.sp, lineHeight = (fontSizeSp * 1.25f).sp)
    val cell = remember(fontSizeSp) { measurer.measure("M", baseStyle).size }
    var scrollBack by remember { mutableIntStateOf(0) }
    var dragAcc by remember { mutableFloatStateOf(0f) }
    val palette = synchronized(s.lock) { s.emulator.mColors.mCurrentColors.copyOf() }
    val bg = Color(palette[TStyle.COLOR_INDEX_BACKGROUND])

    BoxWithConstraints(
        Modifier.fillMaxSize().background(bg).padding(horizontal = 4.dp)
            .pointerInput(Unit) { detectTapGestures(onLongPress = { onHold() }, onTap = { onTap() }) }
            .pointerInput(cell) {
                detectVerticalDragGestures(onDragEnd = { dragAcc = 0f }) { _, dy ->
                    dragAcc += dy
                    val lines = (dragAcc / cell.height).toInt()
                    if (lines != 0) {
                        dragAcc -= lines * cell.height
                        val max = synchronized(s.lock) { if (s.emulator.isAlternateBufferActive) 0 else s.emulator.screen.activeTranscriptRows }
                        scrollBack = (scrollBack + lines).coerceIn(0, max)
                    }
                }
            },
    ) {
        val cols = with(density) { (maxWidth.toPx() / cell.width).toInt() }.coerceAtLeast(10)
        val rows = with(density) { (maxHeight.toPx() / cell.height).toInt() }.coerceAtLeast(4)
        LaunchedEffect(cols, rows) { s.resize(cols, rows) }
        val lines: List<AnnotatedString>
        var cursor: Pair<Int, Int>? = null
        check(version >= 0)
        synchronized(s.lock) {
            val emu = s.emulator
            val screen = emu.screen
            val sb = scrollBack.coerceAtMost(screen.activeTranscriptRows)
            lines = (0 until minOf(rows, emu.mRows)).map { r -> buildRow(emu, r - sb, palette) }
            if (sb == 0 && emu.shouldCursorBeVisible()) cursor = emu.cursorRow to emu.cursorCol
        }
        val cursorColor = Color(palette[TStyle.COLOR_INDEX_CURSOR]).copy(alpha = 0.7f)
        Canvas(Modifier.fillMaxSize()) {
            lines.forEachIndexed { r, line ->
                drawText(measurer, line, topLeft = Offset(0f, r * cell.height.toFloat()), style = baseStyle, softWrap = false, maxLines = 1)
            }
            cursor?.let { (r, c) ->
                drawRect(
                    cursorColor,
                    topLeft = Offset(c * cell.width.toFloat(), r * cell.height.toFloat()),
                    size = Size(cell.width.toFloat(), cell.height.toFloat()),
                )
            }
        }
        if (scrollBack > 0) {
            Surface(
                onClick = { scrollBack = 0 },
                shape = RoundedCornerShape(16.dp),
                color = MaterialTheme.colorScheme.primary,
                modifier = Modifier.align(Alignment.BottomEnd).padding(8.dp),
            ) { Text("↓ back to live", Modifier.padding(horizontal = 12.dp, vertical = 6.dp), color = MaterialTheme.colorScheme.onPrimary) }
        }
    }
}

private fun colorOf(v: Int, palette: IntArray): Color =
    if ((v and 0xff000000.toInt()) == 0xff000000.toInt()) Color(v) else Color(palette[v.coerceIn(0, palette.size - 1)])

private fun buildRow(emu: TerminalEmulator, extRow: Int, palette: IntArray): AnnotatedString {
    val screen = emu.screen
    val line = screen.allocateFullLineIfNecessary(screen.externalToInternalRow(extRow))
    val text = line.mText
    val used = line.spaceUsed
    val b = AnnotatedString.Builder()
    var col = 0
    var i = 0
    val reverseAll = emu.isReverseVideo
    var runStyle = Long.MIN_VALUE
    val run = StringBuilder()
    fun flush() {
        if (run.isEmpty()) return
        b.pushStyle(spanFor(runStyle, palette, reverseAll))
        b.append(run.toString())
        b.pop()
        run.setLength(0)
    }
    while (i < used && col < emu.mColumns) {
        val c = text[i]
        val n = if (Character.isHighSurrogate(c) && i + 1 < used) 2 else 1
        val cp = if (n == 2) Character.toCodePoint(c, text[i + 1]) else c.code
        val w = WcWidth.width(cp)
        if (w <= 0) {
            run.append(text, i, n)
            i += n
            continue
        }
        val st = line.getStyle(col)
        if (st != runStyle) {
            flush()
            runStyle = st
        }
        run.append(text, i, n)
        col += w
        i += n
    }
    flush()
    return b.toAnnotatedString()
}

private fun spanFor(style: Long, palette: IntArray, reverseAll: Boolean): SpanStyle {
    val effect = TStyle.decodeEffect(style)
    var fg = TStyle.decodeForeColor(style)
    var bgIdx = TStyle.decodeBackColor(style)
    val bold = effect and TStyle.CHARACTER_ATTRIBUTE_BOLD != 0
    if (bold && fg in 0..7) fg += 8
    var inverse = effect and TStyle.CHARACTER_ATTRIBUTE_INVERSE != 0
    if (reverseAll) inverse = !inverse
    var fgC = colorOf(fg, palette)
    var bgC: Color? = if (bgIdx == TStyle.COLOR_INDEX_BACKGROUND) null else colorOf(bgIdx, palette)
    if (inverse) {
        val newFg = bgC ?: Color(palette[TStyle.COLOR_INDEX_BACKGROUND])
        bgC = fgC
        fgC = newFg
    }
    if (effect and TStyle.CHARACTER_ATTRIBUTE_DIM != 0) fgC = fgC.copy(alpha = 0.6f)
    if (effect and TStyle.CHARACTER_ATTRIBUTE_INVISIBLE != 0) fgC = Color.Transparent
    val deco = buildList {
        if (effect and TStyle.CHARACTER_ATTRIBUTE_UNDERLINE != 0) add(TextDecoration.Underline)
        if (effect and TStyle.CHARACTER_ATTRIBUTE_STRIKETHROUGH != 0) add(TextDecoration.LineThrough)
    }
    return SpanStyle(
        color = fgC,
        background = bgC ?: Color.Unspecified,
        fontWeight = if (bold) FontWeight.Bold else null,
        fontStyle = if (effect and TStyle.CHARACTER_ATTRIBUTE_ITALIC != 0) androidx.compose.ui.text.font.FontStyle.Italic else null,
        textDecoration = if (deco.isEmpty()) null else TextDecoration.combine(deco),
    )
}
