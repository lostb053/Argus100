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
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalDrawerSheet
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.NavigationDrawerItem
import androidx.compose.material3.Text
import androidx.compose.material3.rememberDrawerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.lostb053.argus.browser.BrowserTabs
import com.lostb053.argus.net.network.Away
import com.lostb053.argus.ssh.Sessions
import com.lostb053.argus.ui.MainViewModel
import com.lostb053.argus.ui.browser.BrowseScreen
import com.lostb053.argus.ui.common.ArgusTheme
import com.lostb053.argus.ui.common.LocalLock
import com.lostb053.argus.ui.common.Lock
import com.lostb053.argus.ui.common.Locked
import com.lostb053.argus.ui.overview.DashboardScreen
import com.lostb053.argus.ui.settings.SettingsScreen
import com.lostb053.argus.ui.terminal.TerminalsScreen
import kotlinx.coroutines.launch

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
                    val screen = rememberSaveable { mutableStateOf(intent?.getStringExtra("screen") ?: DASHBOARD) } // kept while it is locked
                    if (vm.guard.open) Screens(screen) else Locked("Show that this is your phone") { }
                }
            }
        }
    }

    @Composable
    private fun Screens(shown: MutableState<String>) {
        val drawer = rememberDrawerState(DrawerValue.Closed)
        val scope = rememberCoroutineScope()
        var screen by shown
        val requested by requestedScreen
        LaunchedEffect(requested) {
            requested?.let {
                screen = it
                requestedScreen.value = null
            }
        }
        val openDrawer: () -> Unit = { scope.launch { drawer.open() } }
        fun go(s: String) {
            screen = s
            scope.launch { drawer.close() }
        }
        AskOnceNeeded()
        BackHandler(enabled = screen != DASHBOARD) { screen = DASHBOARD }
        ModalNavigationDrawer(
            drawerState = drawer,
            gesturesEnabled = drawer.isOpen || screen == DASHBOARD || screen == SETTINGS,
            drawerContent = {
                ModalDrawerSheet {
                    Text("Argus", style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(24.dp))
                    listOf(
                        Triple(DASHBOARD, "Overview", Icons.Filled.Home),
                        Triple(BROWSE, "Browse", Icons.Filled.Search),
                        Triple(TERMINALS, "Terminals", Icons.Filled.PlayArrow),
                        Triple(SETTINGS, "Settings", Icons.Filled.Settings),
                    ).forEach { (id, label, icon) ->
                        NavigationDrawerItem(
                            label = { Text(label) },
                            icon = { Icon(icon, null) },
                            badge = { Count(id) },
                            selected = screen == id,
                            onClick = { go(id) },
                            modifier = Modifier.padding(horizontal = 12.dp),
                        )
                    }
                }
            },
        ) {
            when (screen) {
                SETTINGS -> SettingsScreen(vm, openDrawer = openDrawer, onNeedWifiName = ::askLocation, onNeedNotifications = ::askNotifications)
                TERMINALS -> if (vm.guard.shell) {
                    TerminalsScreen(vm, openDrawer = openDrawer)
                } else {
                    Locked("To use the terminals") { vm.guard.enterShell() }
                }
                BROWSE -> BrowseScreen(vm, openDrawer = openDrawer)
                else -> DashboardScreen(
                    vm,
                    openDrawer = openDrawer,
                    onOpenInTab = { url ->
                        BrowserTabs.restore(this@MainActivity)
                        BrowserTabs.openUrl(this@MainActivity, url, vm.addresses())
                        screen = BROWSE
                    },
                    onTerminals = { screen = TERMINALS },
                    onSettings = { screen = SETTINGS },
                )
            }
        }
    }

    /** How many tabs or terminals are open. */
    @Composable
    private fun Count(screen: String) {
        val terminals by Sessions.tabs.collectAsState()
        val n = when (screen) {
            BROWSE -> BrowserTabs.tabs.count { !it.isEmpty }
            TERMINALS -> terminals.size
            else -> 0
        }
        if (n > 0) Text("$n")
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

    private companion object {
        // The screens, as an intent names them too.
        const val DASHBOARD = "dashboard"
        const val BROWSE = "browse"
        const val TERMINALS = "terminals"
        const val SETTINGS = "settings"
    }
}
