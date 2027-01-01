package com.lostb053.argus

import com.lostb053.argus.net.services.StatusChecker
import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.time.LocalTime
import javax.net.ssl.SSLException

class StatusCheckerTest {
    @Test fun saysInWordsWhyNothingAnswered() {
        val refused =
            ConnectException("Failed to connect to /10.0.0.2:80").apply { initCause(ConnectException("connect failed: ECONNREFUSED (Connection refused)")) }
        val said = listOf(
            refused,
            ConnectException("connect failed: EHOSTUNREACH (No route to host)"),
            SocketTimeoutException(),
            UnknownHostException("nas"),
            SSLException("Unable to parse TLS packet header"),
            IOException("unexpected end of stream"),
            IllegalArgumentException("Invalid URL host"),
        ).map(StatusChecker::silence)
        assertEquals(
            listOf(
                StatusChecker.REFUSED,
                "no connection",
                "no answer in time",
                "its name can't be looked up",
                "no secure connection",
                "the connection broke off",
                "its address can't be used",
            ),
            said,
        )
    }

    @Test fun saysUntilWhenAdGuardIsPaused() {
        val now = LocalTime.of(23, 55, 30)
        assertEquals("on", StatusChecker.protection(true, 0, now))
        assertEquals("OFF", StatusChecker.protection(false, 0, now))
        assertEquals("paused until 00:05", StatusChecker.protection(false, 590_000, now))
    }
}
