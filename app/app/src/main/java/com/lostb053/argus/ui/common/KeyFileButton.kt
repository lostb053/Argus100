package com.lostb053.argus.ui.common

import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalContext
import com.lostb053.argus.ssh.PrivateKeyFile

/** Picks a private key file, like ssh -i. The key is copied, so the file isn't needed afterwards. */
@Composable
internal fun KeyFileButton(onKey: (PrivateKeyFile.Ok) -> Unit) {
    val ctx = LocalContext.current
    fun say(text: String) = Toast.makeText(ctx, text, Toast.LENGTH_LONG).show()
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        runCatching {
            // One byte over the limit is enough to see that it is too big.
            requireNotNull(ctx.contentResolver.openInputStream(uri)).use { s ->
                val buffer = ByteArray(PrivateKeyFile.MAX_BYTES + 1)
                var size = 0
                while (size < buffer.size) {
                    val n = s.read(buffer, size, buffer.size - size)
                    if (n < 0) break
                    size += n
                }
                buffer.copyOf(size)
            }
        }.onFailure { say("Couldn't read: ${it.message}") }.onSuccess { bytes ->
            when (val key = PrivateKeyFile.read(bytes)) {
                is PrivateKeyFile.Bad -> say(key.why)
                is PrivateKeyFile.Ok -> {
                    onKey(key)
                    if (key.encrypted) say("This key has a passphrase. You'll be asked for it when you connect.")
                }
            }
        }
    }
    TextButton(onClick = { picker.launch(arrayOf("*/*")) }) { Text("Choose key file") }
}
