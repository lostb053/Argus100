package com.lostb053.argus.ssh

import com.jcraft.jsch.ChannelShell
import com.jcraft.jsch.JSch
import com.jcraft.jsch.JSchException
import com.jcraft.jsch.Session
import com.lostb053.argus.net.services.StatusChecker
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
    /** A saved password, or the passphrase of [privateKey]. Without one it is asked for when it is needed. See [wantsPassword]. */
    @Volatile private var password: String,
    private val privateKey: String,
    /** Pinned host key (base64), or blank to have a person look at it first. See [newKey]. */
    @Volatile private var pinnedKey: String = "",
    /** Called with the server's key once a person has agreed to it. */
    private val onPinKey: (String) -> Unit = {},
    /** This phone's own key, which is tried first. */
    private val phoneKey: PhoneKey? = null,
    /** Called when the server lets [phoneKey] in, or no longer does. */
    private val onPhoneKey: (Boolean) -> Unit = {},
) {
    enum class State { CONNECTING, CONNECTED, CLOSED, FAILED }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var session: Session? = null
    private var channel: ChannelShell? = null

    @Volatile private var out: OutputStream? = null
    private val outgoing = Channel<ByteArray>(Channel.UNLIMITED)

    /** Guard every access to [emulator] with `synchronized(lock)`. */
    val lock = Any()
    var cols = 80
        private set
    var rows = 24
        private set

    private val output = object : TerminalOutput() {
        override fun write(data: ByteArray, offset: Int, count: Int) {
            outgoing.trySend(data.copyOfRange(offset, offset + count))
        }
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

    /** The key of a server that isn't known yet, until [trust] or [distrust] says whether it is the right one. Nothing is sent before. */
    private val _newKey = MutableStateFlow<String?>(null)
    val newKey: StateFlow<String?> = _newKey

    /** The server wants a password that isn't saved, or not the saved one. [answer] gives it. */
    private val _wantsPassword = MutableStateFlow(false)
    val wantsPassword: StateFlow<Boolean> = _wantsPassword

    /** How the login went: with a password, a key that somebody gave this terminal, or the phone's own. */
    enum class Way { PASSWORD, KEY, PHONE }
    private val _way = MutableStateFlow<Way?>(null)
    val way: StateFlow<Way?> = _way

    /** Whether the phone's own key was offered in this session. */
    var offered = false

    /** What to do with an answered password once it was the right one. */
    private var onRight: () -> Unit = {}

    private fun local(text: String) {
        val b = text.toByteArray()
        synchronized(lock) { emulator.append(b, b.size) }
        _version.value++
    }

    fun connect() {
        local("Connecting to $user@$host:$port…\r\n")
        if (pinnedKey.isBlank()) meet() else logIn()
    }

    /** Asks a server that isn't known yet for its key, and hangs up. */
    private fun meet() {
        scope.launch {
            try {
                val key = readHostKey(host, port, user)
                local("The server's key is new here: ${fingerprint(key)}\r\n")
                _newKey.value = key
            } catch (e: JSchException) {
                failed(e)
            }
        }
    }

    /** The new key is the right one: remembers it, and logs in to the server that has it. */
    fun trust() {
        val key = _newKey.value ?: return
        _newKey.value = null
        pinnedKey = key
        onPinKey(key)
        logIn()
    }

    fun distrust() {
        if (_newKey.value == null) return
        _newKey.value = null
        _error.value = "Not connected"
        local("Not connected. Neither password nor key was sent.\r\n")
        _state.value = State.FAILED
    }

    /** Logs in with this [password], and calls [onRight] if that worked. */
    fun answer(password: String, onRight: () -> Unit) {
        if (!_wantsPassword.value) return
        _wantsPassword.value = false
        this.password = password
        this.onRight = onRight
        logIn()
    }

    fun giveUp() {
        if (!_wantsPassword.value) return
        _wantsPassword.value = false
        _error.value = "Not logged in"
        local("Not logged in.\r\n")
        _state.value = State.FAILED
    }

    /** Has the server let this phone in with its own key, and tries that. Returns what went wrong, or null. It takes a moment. */
    fun addPhoneKey(name: String): String? {
        val (s, key) = (session ?: return "not connected") to (phoneKey ?: return "this phone has no key")
        return try {
            addKey(s, key.line(name)) ?: tryPhoneKey(key).also {
                if (it == null) {
                    _way.value = Way.PHONE
                    onPhoneKey(true)
                }
            }
        } catch (e: Exception) { // jsch can throw more than its own. skipcq: KT-W1009
            why(e)
        }
    }

    private fun tryPhoneKey(key: PhoneKey): String? {
        val jsch = JSch().apply { addIdentity(identity("phone", key.private, ""), null) }
        val s = jsch.getSession(user, host, port)
        s.hostKeyRepository = PinnedKeys(pinnedKey)
        s.setConfig(
            Properties().apply {
                put(STRICT, "yes")
                put(METHODS, "publickey")
            },
        )
        return try {
            s.connect(CONNECT_MILLIS)
            null
        } catch (e: JSchException) {
            if (refused(e)) "it was added there, but the server still refuses it. Its settings may not allow keys." else throw e
        } finally {
            s.disconnect()
        }
    }

    private fun failed(e: Exception) {
        _error.value = why(e)
        local("\r\n\u001b[31mConnection failed: ${_error.value}\u001b[0m\r\n")
        _state.value = State.FAILED
    }

    private fun JSch.addKeys() {
        phoneKey?.let { addIdentity(Noticed(identity("phone", it.private, "")) { _way.value = Way.PHONE }, null) }
        if (privateKey.isBlank()) return
        try {
            addIdentity(Noticed(identity("key", privateKey, password)) { _way.value = Way.KEY }, null)
        } catch (e: JSchException) {
            // What was typed may be the password of the server, not the passphrase of the key.
            local("\u001b[2mThe private key was not used: ${e.message}\u001b[0m\r\n")
        }
    }

    private fun logIn() {
        _way.value = null
        scope.launch {
            try {
                val jsch = JSch().apply { addKeys() }
                val s = jsch.getSession(user, host, port)
                if (password.isNotEmpty()) s.setPassword(password)
                s.hostKeyRepository = PinnedKeys(pinnedKey)
                s.setConfig(
                    Properties().apply {
                        // Any key but the pinned one ends the connection before a password is sent.
                        put(STRICT, "yes")
                        put(METHODS, "publickey,keyboard-interactive,password")
                    },
                )
                s.serverAliveInterval = 30_000
                s.connect(CONNECT_MILLIS)
                session = s
                if (_way.value == null) _way.value = Way.PASSWORD
                onPhoneKey(_way.value == Way.PHONE)
                onRight()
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
            } catch (e: Exception) { // jsch can throw more than its own, and here that would crash the app. skipcq: KT-W1009
                if (refused(e)) {
                    if (password.isNotEmpty()) local("That login was refused.\r\n")
                    _wantsPassword.value = true
                    return@launch
                }
                if (e.javaClass.simpleName != "JSchChangedHostKeyException" && e.message?.contains("HostKey has been changed") != true) {
                    failed(e)
                    return@launch
                }
                _error.value = "Host key changed"
                local(
                    "\r\n\u001b[31;1mWARNING: the server's host key has changed.\u001b[0m\r\n" +
                        "\u001b[31mExpected ${fingerprint(pinnedKey)}\r\nGot      ${PinnedKeys.lastOffered?.let(::fingerprint) ?: "?"}\u001b[0m\r\n" +
                        "Nothing was sent. If you reinstalled the server or its SSH keys, open Settings > this terminal > Forget host key.\r\n",
                )
                _state.value = State.FAILED
            }
        }
    }

    /** Sends queued keystrokes; if the link breaks, drops it so the reader ends and the tab shows the session as closed. */
    private suspend fun pump() {
        for (bytes in outgoing) {
            try {
                out?.write(bytes)
                out?.flush()
            } catch (e: Exception) { // skipcq: KT-W1009 (jsch can throw non-IO exceptions; one escaping here would crash the app)
                _error.value = why(e)
                try {
                    channel?.disconnect()
                } catch (_: Exception) {}
                try {
                    session?.disconnect()
                } catch (_: Exception) {}
                return
            }
        }
    }

    fun send(s: String) = sendBytes(s.toByteArray(Charsets.UTF_8))
    fun sendBytes(b: ByteArray) {
        if (_state.value == State.CONNECTED) outgoing.trySend(b)
    }

    /** Paste with bracketed-paste support when the remote program asked for it. */
    fun paste(text: String) {
        synchronized(lock) { emulator.paste(text) }
    }

    fun resize(newCols: Int, newRows: Int) {
        if (newCols < 4 || newRows < 2 || (newCols == cols && newRows == rows)) return
        cols = newCols
        rows = newRows
        synchronized(lock) { emulator.resize(newCols, newRows) }
        _version.value++
        scope.launch {
            try {
                channel?.setPtySize(newCols, newRows, 0, 0)
            } catch (_: Exception) {}
        }
    }

    fun transcript(): String = synchronized(lock) { emulator.screen.transcriptText }

    fun close() {
        try {
            channel?.disconnect()
        } catch (_: Exception) {}
        try {
            session?.disconnect()
        } catch (_: Exception) {}
        outgoing.close()
        _newKey.value = null
        _wantsPassword.value = false
        if (_state.value == State.CONNECTING || _state.value == State.CONNECTED) _state.value = State.CLOSED
        scope.cancel()
    }
}

private const val TYPE_AT = 4
private const val METHODS = "PreferredAuthentications"
private const val STRICT = "StrictHostKeyChecking"
private const val CONNECT_MILLIS = 15_000

/** What went wrong, in words. jsch only says "timeout: socket is not established" when nobody answers. */
private fun why(e: Exception): String =
    StatusChecker.words(e) ?: if (e.message.orEmpty().startsWith("timeout: ")) "no answer in time" else e.message ?: e.javaClass.simpleName

/** The server didn't accept any login. */
private fun refused(e: Exception): Boolean = e is JSchException && e.message.orEmpty().let { it.startsWith("Auth ") || it.startsWith("USERAUTH") }

/** The key that a server shows. It is unknown here, which ends the connection before any login. */
internal fun readHostKey(host: String, port: Int, user: String): String {
    val keys = PinnedKeys("")
    val s = JSch().getSession(user, host, port)
    s.hostKeyRepository = keys
    s.setConfig(STRICT, "yes")
    try {
        s.connect(CONNECT_MILLIS)
    } catch (e: JSchException) {
        if (keys.seen == null) throw e
    } finally {
        s.disconnect()
    }
    return keys.seen ?: throw JSchException("The server showed no key")
}

/** The command that shows the fingerprint of this key on the server itself. */
fun fingerprintCommand(base64Key: String): String {
    // It starts with the name of its type, after four bytes with the length of that.
    val start = runCatching { java.util.Base64.getDecoder().decode(base64Key).decodeToString(TYPE_AT, TYPE_AT + 7) }.getOrDefault("")
    val type = when (start) {
        "ssh-rsa" -> "rsa"
        "ecdsa-s" -> "ecdsa"
        else -> "ed25519"
    }
    return "ssh-keygen -lf /etc/ssh/ssh_host_${type}_key.pub"
}

/** SHA256 fingerprint in OpenSSH format, so it can be compared with `ssh-keygen -lf`. */
fun fingerprint(base64Key: String): String = runCatching {
    val raw = java.util.Base64.getDecoder().decode(base64Key)
    "SHA256:" + java.util.Base64.getEncoder().withoutPadding().encodeToString(java.security.MessageDigest.getInstance("SHA-256").digest(raw))
}.getOrDefault("?")

/** A one-key host key repository: only the pinned key will do. Without one none does, but [seen] tells what the server showed. */
internal class PinnedKeys(private val pinned: String) : com.jcraft.jsch.HostKeyRepository {
    var seen: String? = null
    override fun check(host: String?, key: ByteArray?): Int {
        val k = java.util.Base64.getEncoder().encodeToString(key ?: return com.jcraft.jsch.HostKeyRepository.NOT_INCLUDED)
        lastOffered = k
        if (pinned.isBlank()) {
            seen = k
            return com.jcraft.jsch.HostKeyRepository.NOT_INCLUDED
        }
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

    companion object {
        @Volatile var lastOffered: String? = null
    }
}
