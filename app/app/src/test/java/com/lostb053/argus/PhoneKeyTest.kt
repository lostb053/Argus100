package com.lostb053.argus

import com.lostb053.argus.ssh.PhoneKey
import com.lostb053.argus.ssh.SshSession
import com.lostb053.argus.ssh.addKeyScript
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import java.nio.file.Files

class PhoneKeyTest {
    @Test fun staysTheSameKey() {
        val key = PhoneKey.make()
        assertEquals(key.public, PhoneKey(key.private).public)
        assertTrue(key.public.startsWith("ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTY"))
        assertEquals("${key.public} argus-phone Kek's  phone", key.line("Kek's \n phone"))
    }

    @Test fun addsItsLineOnce() {
        val home = Files.createTempDirectory("home").toFile()
        val file = home.resolve(".ssh/authorized_keys").apply {
            parentFile.mkdirs()
            writeText("ssh-x MINE me@pc")
        }
        val line = PhoneKey.make().line("Kek's phone")
        repeat(2) {
            val p = ProcessBuilder("/bin/sh", "-c", addKeyScript(line)).redirectErrorStream(true).apply { environment()["HOME"] = home.path }.start()
            assertEquals("argus-key-added", p.inputStream.bufferedReader().readText().trim())
        }
        assertEquals("ssh-x MINE me@pc\n$line\n", file.readText())
        home.deleteRecursively()
    }

    /** Only where ARGUS_SSH names a server as user:password@host:port that doesn't know this key. */
    @Test fun logsInWithAPasswordOnce() {
        val (user, password, host, port) = Regex("(.+):(.+)@(.+):(\\d+)").matchEntire(System.getenv("ARGUS_SSH").orEmpty())?.destructured?.toList()
            ?: listOf("", "", "", "")
        assumeTrue(host.isNotEmpty())
        val key = PhoneKey.make()
        var pinned = ""
        val works = mutableListOf<Boolean>()
        fun open() = SshSession(host, port.toInt(), user, "", "", pinned, { pinned = it }, key, { works += it }).also { it.connect() }
        fun <T> wait(what: String, get: () -> T?): T {
            repeat(200) {
                get()?.let { return it }
                Thread.sleep(50)
            }
            error("no $what")
        }
        val first = open()
        wait("host key") { first.newKey.value }
        first.trust()
        wait("question") { first.wantsPassword.value.takeIf { it } }
        first.answer("wrong") { error("not right") }
        wait("second question") { first.wantsPassword.value.takeIf { it } }
        var right = false
        first.answer(password) { right = true }
        wait("connection") { (first.state.value == SshSession.State.CONNECTED).takeIf { it } }
        assertTrue(right)
        assertEquals(SshSession.Way.PASSWORD, first.way.value)
        assertNull(first.addPhoneKey("Kek's phone"))
        first.close()
        val second = open()
        wait("connection") { (second.state.value == SshSession.State.CONNECTED).takeIf { it } }
        assertEquals(SshSession.Way.PHONE, second.way.value)
        assertEquals(listOf(false, true, true), works)
        second.close()
    }
}
