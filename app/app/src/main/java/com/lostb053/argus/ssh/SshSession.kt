package com.lostb053.argus.ssh

import com.jcraft.jsch.ChannelShell
import com.jcraft.jsch.JSch
import com.jcraft.jsch.Session
import com.termux.terminal.TerminalEmulator
import com.termux.terminal.TerminalOutput
import com.termux.terminal.TerminalSession
import com.termux.terminal.TerminalSessionClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.io.OutputStream
import java.util.Properties

/** An SSH shell rendered by a real VT100/xterm emulator, so full-screen programs (htop, nano, vim) work. */
class SshSession(
    private val host: String,
    private val port: Int,
    private val user: String,
    private val password: String,
    private val privateKey: String,
    /** Pinned host key (base64), or blank to trust and pin on first use. */
    private val pinnedKey: String = "",
    /** Called once with the server key after a first-use connection succeeds. */
    private val onPinKey: (String) -> Unit = {},
) {
    enum class State { CONNECTING, CONNECTED, CLOSED, FAILED }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var session: Session? = null
    private var channel: ChannelShell? = null
    @Volatile private var out: OutputStream? = null
    private val outgoing = Channel<ByteArray>(Channel.UNLIMITED)

    /** Guard every access to [emulator] with `synchronized(lock)`. */
    val lock = Any()
    var cols = 80; private set
    var rows = 24; private set

    private val output = object : TerminalOutput() {
        override fun write(data: ByteArray, offset: Int, count: Int) { outgoing.trySend(data.copyOfRange(offset, offset + count)) }
        override fun titleChanged(oldTitle: String?, newTitle: String?) = Unit
        override fun onCopyTextToClipboard(text: String?) = Unit
        override fun onPasteTextFromClipboard() = Unit
        override fun onBell() = Unit
        override fun onColorsChanged() = Unit
    }

    private val client = object : TerminalSessionClient {
        override fun onTextChanged(changedSession: TerminalSession) = Unit
        override fun onTitleChanged(changedSession: TerminalSession) = Unit
        override fun onSessionFinished(finishedSession: TerminalSession) = Unit
        override fun onCopyTextToClipboard(session: TerminalSession, text: String?) = Unit
        override fun onPasteTextFromClipboard(session: TerminalSession?) = Unit
        override fun onBell(session: TerminalSession) = Unit
        override fun onColorsChanged(session: TerminalSession) = Unit
        override fun onTerminalCursorStateChange(state: Boolean) = Unit
        override fun getTerminalCursorStyle(): Int = TerminalEmulator.TERMINAL_CURSOR_STYLE_BLOCK
        override fun logError(tag: String?, message: String?) = Unit
        override fun logWarn(tag: String?, message: String?) = Unit
        override fun logInfo(tag: String?, message: String?) = Unit
        override fun logDebug(tag: String?, message: String?) = Unit
        override fun logVerbose(tag: String?, message: String?) = Unit
        override fun logStackTraceWithMessage(tag: String?, message: String?, e: Exception?) = Unit
        override fun logStackTrace(tag: String?, e: Exception?) = Unit
    }

    val emulator = TerminalEmulator(output, cols, rows, 3000, client)

    /** Bumped whenever the screen changes; the UI redraws on change. */
    private val _version = MutableStateFlow(0L)
    val version: StateFlow<Long> = _version
    private val _state = MutableStateFlow(State.CONNECTING)
    val state: StateFlow<State> = _state
    private val _error = MutableStateFlow<String?>(null)
    val error: StateFlow<String?> = _error

    private fun local(text: String) {
        val b = text.toByteArray()
        synchronized(lock) { emulator.append(b, b.size) }
        _version.value++
    }

    fun connect() {
        local("Connecting to $user@$host:$port…\r\n")
        scope.launch {
            try {
                val jsch = JSch()
                if (privateKey.isNotBlank()) {
                    jsch.addIdentity("key", privateKey.trim().toByteArray(), null, password.takeIf { it.isNotEmpty() }?.toByteArray())
                }
                val s = jsch.getSession(user, host, port)
                if (password.isNotEmpty()) s.setPassword(password)
                val pins = PinnedKeys(pinnedKey)
                s.hostKeyRepository = pins
                s.setConfig(Properties().apply {
                    // With our repository, "yes" means: unknown keys are accepted once (first use) and a changed key aborts before any password is sent.
                    put("StrictHostKeyChecking", "yes")
                    put("PreferredAuthentications", "publickey,keyboard-interactive,password")
                })
                s.serverAliveInterval = 30_000
                s.connect(15_000)
                session = s
                if (pinnedKey.isBlank()) pins.seen?.let { k ->
                    onPinKey(k)
                    local("\u001b[2mHost key pinned: ${fingerprint(k)}\u001b[0m\r\n")
                }
                val ch = s.openChannel("shell") as ChannelShell
                ch.setPtyType("xterm-256color", cols, rows, 0, 0)
                ch.setEnv("LANG", "en_US.UTF-8")
                ch.setEnv("COLORTERM", "truecolor")
                val input = ch.inputStream
                out = ch.outputStream
                ch.connect(10_000)
                channel = ch
                _state.value = State.CONNECTED
                scope.launch { pump() }
                val buf = ByteArray(16384)
                while (isActive) {
                    val n = input.read(buf)
                    if (n < 0) break
                    synchronized(lock) { emulator.append(buf, n) }
                    _version.value++
                }
                local("\r\n\u001b[2m[session closed]\u001b[0m\r\n")
                _state.value = State.CLOSED
            } catch (e: Exception) {
                if (e.javaClass.simpleName != "JSchChangedHostKeyException" && e.message?.contains("HostKey has been changed") != true) {
                    _error.value = e.message ?: e.javaClass.simpleName
                    local("\r\n\u001b[31mConnection failed: ${_error.value}\u001b[0m\r\n")
                    _state.value = State.FAILED
                    return@launch
                }
                _error.value = "Host key changed"
                local("\r\n\u001b[31;1mWARNING: the server's host key has changed.\u001b[0m\r\n" +
                    "\u001b[31mExpected ${fingerprint(pinnedKey)}\r\nGot      ${PinnedKeys.lastOffered?.let(::fingerprint) ?: "?"}\u001b[0m\r\n" +
                    "Nothing was sent. If you reinstalled the server or its SSH keys, open Settings > this terminal > Forget host key.\r\n")
                _state.value = State.FAILED
            }
        }
    }

    /** Sends queued keystrokes; if the link breaks, drops it so the reader ends and the tab shows the session as closed. */
    private suspend fun pump() {
        for (bytes in outgoing) {
            try { out?.write(bytes); out?.flush() } catch (e: Exception) { // skipcq: KT-W1009 (jsch can throw non-IO exceptions; one escaping here would crash the app)
                _error.value = e.message ?: e.javaClass.simpleName
                try { channel?.disconnect() } catch (_: Exception) {}
                try { session?.disconnect() } catch (_: Exception) {}
                return
            }
        }
    }

    fun send(s: String) = sendBytes(s.toByteArray(Charsets.UTF_8))
    fun sendBytes(b: ByteArray) { if (_state.value == State.CONNECTED) outgoing.trySend(b) }

    /** Paste with bracketed-paste support when the remote program asked for it. */
    fun paste(text: String) { synchronized(lock) { emulator.paste(text) } }

    fun resize(newCols: Int, newRows: Int) {
        if (newCols < 4 || newRows < 2 || (newCols == cols && newRows == rows)) return
        cols = newCols; rows = newRows
        synchronized(lock) { emulator.resize(newCols, newRows) }
        _version.value++
        scope.launch { try { channel?.setPtySize(newCols, newRows, 0, 0) } catch (_: Exception) {} }
    }

    fun transcript(): String = synchronized(lock) { emulator.screen.transcriptText }

    fun close() {
        try { channel?.disconnect() } catch (_: Exception) {}
        try { session?.disconnect() } catch (_: Exception) {}
        outgoing.close()
        if (_state.value == State.CONNECTING || _state.value == State.CONNECTED) _state.value = State.CLOSED
        scope.cancel()
    }
}

/** SHA256 fingerprint in OpenSSH format, so it can be compared with `ssh-keygen -lf`. */
fun fingerprint(base64Key: String): String = runCatching {
    val raw = java.util.Base64.getDecoder().decode(base64Key)
    "SHA256:" + java.util.Base64.getEncoder().withoutPadding().encodeToString(java.security.MessageDigest.getInstance("SHA-256").digest(raw))
}.getOrDefault("?")

/** A one-key host key repository: trust on first use, then only the pinned key. */
internal class PinnedKeys(private val pinned: String) : com.jcraft.jsch.HostKeyRepository {
    var seen: String? = null
    override fun check(host: String?, key: ByteArray?): Int {
        val k = java.util.Base64.getEncoder().encodeToString(key ?: return com.jcraft.jsch.HostKeyRepository.NOT_INCLUDED)
        lastOffered = k
        if (pinned.isBlank()) { seen = k; return com.jcraft.jsch.HostKeyRepository.OK }
        return if (k == pinned) com.jcraft.jsch.HostKeyRepository.OK else com.jcraft.jsch.HostKeyRepository.CHANGED
    }
    override fun add(hostkey: com.jcraft.jsch.HostKey?, ui: com.jcraft.jsch.UserInfo?) = Unit
    override fun remove(host: String?, type: String?) = Unit
    override fun remove(host: String?, type: String?, key: ByteArray?) = Unit
    override fun getKnownHostsRepositoryID(): String = "argus-pins"
    override fun getHostKey(): Array<com.jcraft.jsch.HostKey> = getHostKey(null, null)

    /** JSch asks the server for a key of the pinned type first. A server has several, and another one would look changed. */
    override fun getHostKey(host: String?, type: String?): Array<com.jcraft.jsch.HostKey> {
        if (pinned.isBlank()) return emptyArray()
        val key = com.jcraft.jsch.HostKey(host.orEmpty(), java.util.Base64.getDecoder().decode(pinned))
        return if (type == null || key.type == type) arrayOf(key) else emptyArray()
    }

    companion object { @Volatile var lastOffered: String? = null }
}
