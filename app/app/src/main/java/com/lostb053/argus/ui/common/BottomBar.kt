package com.lostb053.argus.ui.common

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.vector.ImageVector

/** The screens of the app. An intent names them by [id] too. */
enum class Screen(val id: String, val title: String, val icon: ImageVector) {
    OVERVIEW("dashboard", "Overview", Icons.Filled.Home),
    BROWSE("browse", "Browse", Icons.Filled.Search),
    TERMINALS("terminals", "Terminals", LineIcons.Terminal),
    SETTINGS("settings", "Settings", Icons.Filled.Settings),
    ;

    companion object {
        fun of(id: String?): Screen = entries.firstOrNull { it.id == id } ?: OVERVIEW
    }
}

/** The way from one screen to another. [count] is how many tabs or terminals are open on one. */
@Composable
internal fun BottomBar(shown: Screen, count: (Screen) -> Int, onGo: (Screen) -> Unit) {
    NavigationBar(containerColor = Tok.Surface1) {
        Screen.entries.forEach { s ->
            NavigationBarItem(
                selected = s == shown,
                onClick = { onGo(s) },
                icon = {
                    val n = count(s)
                    BadgedBox(badge = { if (n > 0) Badge(containerColor = Tok.Sky, contentColor = Tok.OnSky) { Text("$n") } }) { Icon(s.icon, null) }
                },
                label = { Text(s.title) },
                colors = NavigationBarItemDefaults.colors(
                    selectedIconColor = Tok.Ink,
                    selectedTextColor = Tok.Ink,
                    indicatorColor = Tok.Surface4,
                    unselectedIconColor = Tok.InkSubtle,
                    unselectedTextColor = Tok.InkSubtle,
                ),
            )
        }
    }
}
