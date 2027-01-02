package com.lostb053.argus

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.core.content.ContextCompat
import com.lostb053.argus.browser.BrowserTabs
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.ssh.Sessions
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.browser.BrowseScreen
import com.lostb053.argus.ui.common.ArgusTheme
import com.lostb053.argus.ui.common.BottomBar
import com.lostb053.argus.ui.common.LocalLock
import com.lostb053.argus.ui.common.Lock
import com.lostb053.argus.ui.common.Locked
import com.lostb053.argus.ui.common.Screen
import com.lostb053.argus.ui.overview.DashboardScreen
import com.lostb053.argus.ui.settings.SettingsScreen
import com.lostb053.argus.ui.terminal.TerminalsScreen

class MainActivity : ComponentActivity() {
    private val vm: MainViewModel by viewModels()

    private val lock = Lock(this) { vm.guard }

    private val networkPermissions =
        registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { vm.refresh() }

    /** What was asked for since the app was opened, so that a no is taken for one. */
    private val asked = mutableSetOf<String>()

    private val notifPermission =
        registerForActivityResult(ActivityResultContracts.RequestPermission()) { }

    private fun showStorageProblem() {
        vm.storageProblem?.let { android.widget.Toast.makeText(this, it, android.widget.Toast.LENGTH_LONG).show() }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) showStorageProblem()
        setContent {
            ArgusTheme {
                CompositionLocalProvider(LocalLock provides lock) {
                    val screen = rememberSaveable { mutableStateOf(intent?.getStringExtra("screen") ?: Screen.OVERVIEW.id) } // kept while it is locked
                    if (vm.guard.open) Screens(screen) else Locked("Show that this is your phone") { }
                }
            }
        }
    }

    @OptIn(ExperimentalLayoutApi::class)
    @Composable
    private fun Screens(shown: MutableState<String>) {
        val screen = Screen.of(shown.value)
        // Which pages of the settings are open, and whether the bar makes room for a web page that is read.
        var settings by rememberSaveable { mutableStateOf("") }
        var reading by remember { mutableStateOf(false) }
        val requested by requestedScreen
        // Not a local function: a reference to one counts as unchanged, so the bar would keep an old one.
        val go: (Screen) -> Unit = { s ->
            if (s == Screen.of(shown.value)) settings = ""
            shown.value = s.id
            reading = false
        }
        LaunchedEffect(requested) {
            requested?.let {
                shown.value = it
                requestedScreen.value = null
            }
        }
        AskOnceNeeded()
        BackHandler(enabled = screen != Screen.OVERVIEW) { go(Screen.OVERVIEW) }
        val terminals by Sessions.tabs.collectAsState()
        val bar = !WindowInsets.isImeVisible && !(reading && screen == Screen.BROWSE)
        Column(Modifier.fillMaxSize()) {
            // With the bar, the edge at the bottom is its own. Without, each screen leaves room for it.
            Box(Modifier.weight(1f).then(if (bar) Modifier.consumeWindowInsets(WindowInsets.navigationBars) else Modifier)) {
                Shown(screen, go, settings, { settings = it }) { reading = it }
            }
            if (bar) BottomBar(screen, { openOn(it, terminals.size) }, go)
        }
    }

    @Composable
    private fun Shown(screen: Screen, go: (Screen) -> Unit, settings: String, onSettings: (String) -> Unit, onReading: (Boolean) -> Unit) {
        when (screen) {
            Screen.SETTINGS -> SettingsScreen(vm, settings, onSettings, onNeedWifiName = ::askLocation, onNeedNotifications = ::askNotifications)
            Screen.TERMINALS -> if (vm.guard.shell) {
                TerminalsScreen(vm)
            } else {
                Locked("To use the terminals") { vm.guard.enterShell() }
            }
            Screen.BROWSE -> BrowseScreen(vm, onReading)
            Screen.OVERVIEW -> DashboardScreen(
                vm,
                onOpenInTab = { url ->
                    BrowserTabs.restore(this@MainActivity)
                    BrowserTabs.openUrl(this@MainActivity, url, vm.addresses())
                    go(Screen.BROWSE)
                },
                onTerminals = { go(Screen.TERMINALS) },
                onSettings = { go(Screen.SETTINGS) },
            )
        }
    }

    /** How many tabs or [terminals] are open. */
    private fun openOn(screen: Screen, terminals: Int): Int = when (screen) {
        Screen.BROWSE -> BrowserTabs.tabs.count { !it.isEmpty }
        Screen.TERMINALS -> terminals
        else -> 0
    }

    private val requestedScreen = mutableStateOf<String?>(null)

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        intent.getStringExtra("screen")?.let { requestedScreen.value = it }
    }

    override fun onStart() {
        super.onStart()
        vm.guard.back()
        // Without this the list of recent apps shows what the lock hides.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) setRecentsScreenshotEnabled(!vm.guard.wanted)
        askNetwork()
        vm.startAutoRefresh()
    }

    override fun onStop() {
        super.onStop()
        vm.guard.left()
        vm.stopAutoRefresh()
    }

    private fun askNotifications() {
        if (android.os.Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            notifPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
    }

    /** Asks as well after the first agent was paired or the first host added. */
    @Composable
    private fun AskOnceNeeded() {
        val cfg by vm.config.collectAsState()
        val home = Away.looksAtHome(cfg)
        LaunchedEffect(home) { if (home) askNetwork() }
    }

    private fun askLocation() = askFor(listOf(Manifest.permission.ACCESS_FINE_LOCATION))

    /** Asks for what the hosts need, all at once: Android drops a question while another one is open. */
    private fun askNetwork() {
        val cfg = vm.config.value
        val needed = buildList {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.CINNAMON_BUN && Away.looksAtHome(cfg)) add(Manifest.permission.ACCESS_LOCAL_NETWORK)
            if (cfg.hosts.any { h -> h.addresses.any { it.ssid.isNotBlank() } }) add(Manifest.permission.ACCESS_FINE_LOCATION)
        }
        askFor(needed.filter { it !in asked })
    }

    private fun askFor(permissions: List<String>) {
        val missing = permissions.filter { ContextCompat.checkSelfPermission(this, it) != PackageManager.PERMISSION_GRANTED }
        asked += missing
        if (missing.isNotEmpty()) networkPermissions.launch(missing.toTypedArray())
    }
}
