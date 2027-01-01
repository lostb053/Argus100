package com.lostb053.argus.ui.common

import android.app.Activity
import android.app.KeyguardManager
import android.hardware.biometrics.BiometricManager.Authenticators.BIOMETRIC_WEAK
import android.hardware.biometrics.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import android.hardware.biometrics.BiometricPrompt
import android.os.Build
import android.os.CancellationSignal
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.withResumed

/** Asks for the fingerprint, the face or the PIN of the phone. To be made before the activity starts. */
class Lock(private val activity: ComponentActivity, private val guard: () -> Guard) {
    private var then: () -> Unit = {}

    /** Before Android 11 the phone's own question for its PIN does it, on a screen of its own. */
    private val pin = activity.registerForActivityResult(ActivityResultContracts.StartActivityForResult()) {
        if (it.resultCode == Activity.RESULT_OK) passed()
    }

    private fun passed() {
        guard().shown()
        val todo = then
        then = {}
        todo()
    }

    /** The phone has a PIN, a pattern or a password. Without one there is nothing to ask for. */
    fun canAsk(): Boolean = activity.getSystemService(KeyguardManager::class.java).isDeviceSecure

    /** Does [todo] once whoever holds the phone has shown that it is theirs. [why] says what for. */
    fun ask(why: String, todo: () -> Unit) {
        if (!canAsk() || guard().fresh) {
            if (!guard().open) guard().shown()
            todo()
            return
        }
        then = todo
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
            @Suppress("DEPRECATION") // what replaces it is only there from Android 11 on
            pin.launch(activity.getSystemService(KeyguardManager::class.java).createConfirmDeviceCredentialIntent("Argus", why) ?: return passed())
            return
        }
        BiometricPrompt.Builder(activity).setTitle("Argus").setSubtitle(why).setAllowedAuthenticators(BIOMETRIC_WEAK or DEVICE_CREDENTIAL).build()
            .authenticate(
                CancellationSignal(),
                activity.mainExecutor,
                object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) = passed()
                },
            )
    }
}

/** The [Lock] of this activity. */
val LocalLock = staticCompositionLocalOf<Lock> { error("no lock") }

/** Stands in for what is behind it until the phone's owner has been recognised. */
@Composable
fun Locked(why: String, onOpen: () -> Unit) {
    val lock = LocalLock.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(Unit) { lifecycle.withResumed { lock.ask(why, onOpen) } } // Android shows no question for an app that isn't in front yet
    Surface(Modifier.fillMaxSize()) {
        Column(
            Modifier.padding(32.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text("Argus is locked", style = MaterialTheme.typography.titleLarge)
            Text(why, style = MaterialTheme.typography.bodyMedium, color = Tok.InkSubtle)
            Button(onClick = { lock.ask(why, onOpen) }) { Text("Unlock") }
        }
    }
}
