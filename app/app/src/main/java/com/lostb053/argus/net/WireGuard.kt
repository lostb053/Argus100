package com.lostb053.argus.net

import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.provider.Settings
import androidx.core.content.ContextCompat

/** Switches a tunnel on in the WireGuard app, which has to allow that in its settings ("Allow remote control apps"). */
object WireGuard {
    /** Asked for the first time it is needed. */
    const val PERMISSION = "com.wireguard.android.permission.CONTROL_TUNNELS"
    private const val APP = "com.wireguard.android"

    fun installed(ctx: Context): Boolean = appIntent(ctx) != null

    fun allowed(ctx: Context): Boolean = ContextCompat.checkSelfPermission(ctx, PERMISSION) == PackageManager.PERMISSION_GRANTED

    /** WireGuard doesn't answer, so look whether a VPN comes on. */
    fun turnOn(ctx: Context, tunnel: String) = ctx.sendBroadcast(
        Intent("$APP.action.SET_TUNNEL_UP").setPackage(APP).putExtra("tunnel", tunnel).addFlags(Intent.FLAG_INCLUDE_STOPPED_PACKAGES),
    )

    fun appIntent(ctx: Context): Intent? = ctx.packageManager.getLaunchIntentForPackage(APP)

    /** Where to switch on any other VPN. */
    fun systemSettings(): Intent = Intent(Settings.ACTION_VPN_SETTINGS)
}
