package com.lostb053.argus.ui.browser

import android.content.Intent
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.Menu
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.net.toUri
import com.lostb053.argus.browser.BrowserTabs
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.common.Mono
import com.lostb053.argus.ui.common.Panel
import com.lostb053.argus.ui.common.Tok
import com.lostb053.argus.ui.overview.colorOf

@Composable
fun BrowseScreen(vm: MainViewModel, openDrawer: () -> Unit) {
    val ctx = LocalContext.current
    LaunchedEffect(Unit) {
        BrowserTabs.restore(ctx)
        if (BrowserTabs.tabs.isEmpty()) BrowserTabs.newTab(ctx)
    }
    val tab = BrowserTabs.current()
    var stripOpen by remember { mutableStateOf(true) }
    var menu by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }

    var pendingFiles by remember { mutableStateOf<android.webkit.ValueCallback<Array<Uri>>?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        pendingFiles?.onReceiveValue(uris.toTypedArray())
        pendingFiles = null
    }
    DisposableEffect(Unit) {
        BrowserTabs.fileChooser = { cb, params ->
            pendingFiles?.onReceiveValue(null)
            pendingFiles = cb
            val types = params.acceptTypes.filter { it.isNotBlank() }.ifEmpty { listOf("*/*") }
            picker.launch(types.toTypedArray())
            true
        }
        onDispose { BrowserTabs.fileChooser = null }
    }

    BackHandler(enabled = tab?.canGoBack?.value == true) { tab?.webView?.goBack() }

    Surface(color = Tok.Canvas, contentColor = Tok.Ink, modifier = Modifier.fillMaxSize()) {
        Column(Modifier.fillMaxSize().statusBarsPadding().imePadding()) {
            // Address bar
            Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                IconButton(onClick = openDrawer) { Icon(Icons.Filled.Menu, "Menu", tint = Tok.InkSubtle) }
                if (editing && tab != null) {
                    var text by remember(tab.id) { mutableStateOf(tab.url.value) }
                    val focus = remember { androidx.compose.ui.focus.FocusRequester() }
                    LaunchedEffect(Unit) { focus.requestFocus() }
                    androidx.compose.foundation.text.BasicTextField(
                        text, { text = it }, singleLine = true,
                        textStyle = MaterialTheme.typography.bodyMedium.copy(color = Tok.Ink),
                        cursorBrush = androidx.compose.ui.graphics.SolidColor(Tok.Primary),
                        modifier = Modifier.weight(1f).focusRequester(focus),
                        decorationBox = { inner ->
                            Box(
                                Modifier.clip(RoundedCornerShape(8.dp)).background(Tok.Surface1).border(1.dp, Tok.HairlineStrong, RoundedCornerShape(8.dp))
                                    .padding(horizontal = 12.dp, vertical = 10.dp),
                            ) {
                                if (text.isEmpty()) Text("Address or service name", style = MaterialTheme.typography.bodyMedium, color = Tok.InkTertiary)
                                inner()
                            }
                        },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = {
                            resolveInput(vm, text)?.let { BrowserTabs.load(ctx, tab, it) }
                            editing = false
                        }),
                    )
                    IconButton(onClick = { editing = false }) { Icon(Icons.Filled.Close, "Cancel", tint = Tok.InkSubtle) }
                } else {
                    Column(
                        Modifier.weight(1f).clip(RoundedCornerShape(8.dp)).background(Tok.Surface1).border(1.dp, Tok.Hairline, RoundedCornerShape(8.dp))
                            .clickable { editing = true }.padding(horizontal = 12.dp, vertical = 6.dp),
                    ) {
                        Text(
                            tab?.title?.value?.ifBlank { null } ?: if (tab?.isEmpty != false) "Address or service name" else tab.url.value,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            style = MaterialTheme.typography.labelLarge,
                            color = if (tab?.isEmpty != false) Tok.InkTertiary else Tok.Ink,
                        )
                        if (tab != null && !tab.isEmpty) {
                            Text(
                                hostOf(tab.url.value),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono),
                                color = Tok.InkSubtle,
                            )
                        }
                    }
                    Spacer(Modifier.width(6.dp))
                    Surface(
                        onClick = { stripOpen = !stripOpen },
                        shape = RoundedCornerShape(8.dp),
                        color = Tok.Surface1,
                        contentColor = Tok.InkMuted,
                        border = androidx.compose.foundation.BorderStroke(1.dp, Tok.Hairline),
                    ) {
                        Row(Modifier.padding(horizontal = 8.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                            Text("${BrowserTabs.tabs.size}", fontWeight = FontWeight.Bold)
                            Icon(if (stripOpen) Icons.Filled.KeyboardArrowUp else Icons.Filled.KeyboardArrowDown, "Tabs", Modifier.size(18.dp))
                        }
                    }
                    IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, "More", tint = Tok.InkSubtle) }
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(
                            text = { Text("Reload") },
                            leadingIcon = { Icon(Icons.Filled.Refresh, null) },
                            onClick = {
                                menu = false
                                tab?.webView?.reload()
                            },
                        )
                        DropdownMenuItem(text = { Text("Forward") }, onClick = {
                            menu = false
                            tab?.webView?.goForward()
                        })
                        DropdownMenuItem(text = { Text("Open in Chrome / other app") }, onClick = {
                            menu = false
                            tab?.url?.value?.takeIf { it.isNotBlank() }?.let { ctx.startActivity(Intent(Intent.ACTION_VIEW, it.toUri())) }
                        })
                        DropdownMenuItem(
                            text = { Text(if (tab?.desktop?.value == true) "Mobile site" else "Desktop site") },
                            onClick = {
                                menu = false
                                tab?.let { BrowserTabs.setDesktop(it, !it.desktop.value) }
                            },
                        )
                        DropdownMenuItem(text = { Text("New tab") }, onClick = {
                            menu = false
                            BrowserTabs.newTab(ctx)
                        })
                        DropdownMenuItem(text = { Text("Close tab") }, onClick = {
                            menu = false
                            tab?.let { BrowserTabs.close(ctx, it.id) }
                        })
                    }
                }
            }
            // Collapsible tab strip
            AnimatedVisibility(stripOpen) {
                TabStrip(
                    items = BrowserTabs.tabs.map { TabItem(it.id, it.title.value.ifBlank { if (it.isEmpty) "New tab" else hostOf(it.url.value) }, null) },
                    activeId = tab?.id,
                    onSelect = {
                        BrowserTabs.active.value = it
                        BrowserTabs.persist(ctx)
                    },
                    onClose = { BrowserTabs.close(ctx, it) },
                    onAdd = {
                        BrowserTabs.newTab(ctx)
                        editing = false
                    },
                )
            }
            if (tab != null &&
                tab.progress.floatValue < 1f
            ) {
                LinearProgressIndicator(progress = { tab.progress.floatValue }, modifier = Modifier.fillMaxWidth().height(2.dp))
            }

            Box(Modifier.weight(1f).fillMaxWidth()) {
                when {
                    tab == null -> {}
                    tab.isEmpty -> NewTabPage(vm) { url -> BrowserTabs.load(ctx, tab, url) }
                    else -> key(tab.id) {
                        AndroidView(factory = { c -> BrowserTabs.webViewFor(c, tab) }, modifier = Modifier.fillMaxSize())
                    }
                }
            }
        }
    }

    BrowserTabs.auth.value?.let { req ->
        var user by remember { mutableStateOf("") }
        var pass by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = {
                req.handler.cancel()
                BrowserTabs.auth.value = null
            },
            title = { Text("Sign in to ${req.host}") },
            text = {
                Column {
                    OutlinedTextField(user, { user = it }, label = { Text("Username") }, singleLine = true)
                    OutlinedTextField(
                        pass,
                        { pass = it },
                        label = { Text("Password") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    req.handler.proceed(user, pass)
                    BrowserTabs.auth.value = null
                }) { Text("Sign in") }
            },
            dismissButton = {
                TextButton(onClick = {
                    req.handler.cancel()
                    BrowserTabs.auth.value = null
                }) { Text("Cancel") }
            },
        )
    }
    LeaveDialog()
    BrowserTabs.ssl.value?.let { req ->
        AlertDialog(
            onDismissRequest = {
                req.handler.cancel()
                BrowserTabs.ssl.value = null
            },
            title = { Text("Connection not secure") },
            text = { Text("${hostOf(req.url)}: ${req.error}. Only continue if this is your own server.") },
            confirmButton = {
                TextButton(onClick = {
                    req.handler.proceed()
                    BrowserTabs.ssl.value = null
                }) { Text("Continue anyway") }
            },
            dismissButton = {
                TextButton(onClick = {
                    req.handler.cancel()
                    BrowserTabs.ssl.value = null
                }) { Text("Go back") }
            },
        )
    }
}

/** Asks before a page opens another app. */
@Composable
private fun LeaveDialog() {
    val req = BrowserTabs.leave.value ?: return
    val ctx = LocalContext.current
    fun close() {
        BrowserTabs.leave.value = null
    }
    AlertDialog(
        onDismissRequest = ::close,
        title = { Text("Open another app?") },
        text = { Text("${req.site} wants to open this link outside Argus:\n\n${req.link}", maxLines = LINK_LINES, overflow = TextOverflow.Ellipsis) },
        confirmButton = {
            TextButton(onClick = {
                close()
                BrowserTabs.openOutside(ctx, req)
            }) { Text("Open") }
        },
        dismissButton = { TextButton(onClick = ::close) { Text("Stay here") } },
    )
}

private const val LINK_LINES = 8

private fun hostOf(url: String) = url.toUri().host ?: url

/** "sonarr" → that service's current URL; "1.2.3.4:80" → http://1.2.3.4:80; full URLs pass through. */
private fun resolveInput(vm: MainViewModel, input: String): String? {
    val t = input.trim()
    if (t.isEmpty()) return null
    if (t.contains("://")) return t
    val svc = vm.view.value.services.firstOrNull { it.name.equals(t, true) || it.name.replace(" ", "").equals(t, true) }
    if (svc != null) vm.status.value[svc.id]?.url?.let { return it }
    return "http://$t"
}

data class TabItem(val id: String, val label: String, val dot: androidx.compose.ui.graphics.Color?)

@Composable
fun TabStrip(items: List<TabItem>, activeId: String?, onSelect: (String) -> Unit, onClose: (String) -> Unit, onAdd: () -> Unit) {
    LazyRow(
        Modifier.fillMaxWidth().background(Tok.Canvas),
        contentPadding = PaddingValues(start = 12.dp, end = 12.dp, top = 2.dp, bottom = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        items(items, key = { it.id }) { t ->
            val selected = t.id == activeId
            Surface(
                onClick = { onSelect(t.id) },
                shape = RoundedCornerShape(50),
                color = if (selected) Tok.Surface3 else Tok.Canvas,
                contentColor = if (selected) Tok.Ink else Tok.InkSubtle,
                border = androidx.compose.foundation.BorderStroke(1.dp, if (selected) Tok.HairlineStrong else Tok.Hairline),
            ) {
                Row(Modifier.padding(start = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (t.dot !=
                        null
                    ) {
                        Box(Modifier.size(8.dp).background(t.dot, androidx.compose.foundation.shape.CircleShape))
                        Spacer(Modifier.width(6.dp))
                    }
                    Text(
                        t.label,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.widthIn(max = 140.dp),
                        style = MaterialTheme.typography.labelMedium,
                    )
                    IconButton(onClick = { onClose(t.id) }, modifier = Modifier.size(30.dp)) { Icon(Icons.Filled.Close, "Close", Modifier.size(14.dp)) }
                }
            }
        }
        item {
            Surface(
                onClick = onAdd,
                shape = RoundedCornerShape(50),
                color = Tok.Canvas,
                contentColor = Tok.InkSubtle,
                border = androidx.compose.foundation.BorderStroke(1.dp, Tok.Hairline),
            ) {
                Icon(Icons.Filled.Add, "New tab", Modifier.padding(horizontal = 10.dp, vertical = 5.dp).size(18.dp))
            }
        }
    }
}

@Composable
private fun NewTabPage(vm: MainViewModel, onOpen: (String) -> Unit) {
    val cfg by vm.view.collectAsState()
    val status by vm.status.collectAsState()
    val groups = cfg.services.groupBy { it.hostId }
    LazyVerticalGrid(
        columns = GridCells.Adaptive(150.dp),
        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier.fillMaxSize(),
    ) {
        cfg.hosts.filter { groups.containsKey(it.id) }.forEach { h ->
            item(span = { GridItemSpan(maxLineSpan) }, key = "nh-" + h.id) {
                Text(
                    h.name.uppercase(),
                    style = MaterialTheme.typography.titleSmall,
                    color = Tok.InkSubtle,
                    modifier = Modifier.padding(start = 2.dp, top = 12.dp, bottom = 2.dp),
                )
            }
            items(groups.getValue(h.id), key = { "n-" + it.id }) { s ->
                val st = status[s.id]
                Panel(Modifier.fillMaxWidth(), onClick = st?.url?.let { u -> { onOpen(u) } }, padding = 10.dp) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.size(7.dp).background(colorOf(st), androidx.compose.foundation.shape.CircleShape))
                        Spacer(Modifier.width(8.dp))
                        Column(Modifier.weight(1f)) {
                            Text(
                                s.name,
                                style = MaterialTheme.typography.labelLarge,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                color = if (st?.online == true) Tok.Ink else Tok.InkSubtle,
                            )
                            Text(
                                ":${s.port}${s.path}",
                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = Mono),
                                color = Tok.InkTertiary,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }
        }
        item(span = { GridItemSpan(maxLineSpan) }) {
            Text(
                "Tip: type a service name in the address bar, e.g. \"sonarr 1\".",
                style = MaterialTheme.typography.bodySmall,
                color = Tok.InkTertiary,
                modifier = Modifier.padding(start = 2.dp, top = 12.dp, bottom = 24.dp),
            )
        }
    }
}
