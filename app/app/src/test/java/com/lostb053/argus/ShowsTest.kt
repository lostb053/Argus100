package com.lostb053.argus

import com.lostb053.argus.browser.shows
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ShowsTest {
    private val sonarr = "http://nuc:80/sonarr"
    private val radarr = "http://nuc:80/radarr/"
    private val front = "http://nuc:80"
    private val all = listOf(sonarr, radarr, front)

    @Test fun aTabBelongsToTheServiceWhosePathItIsUnder() {
        assertTrue(shows("http://NUC:80/sonarr/series?x=1", sonarr, all))
        assertFalse(shows("http://nuc:80/sonarr/series", radarr, all))
        assertFalse(shows("http://nuc:80/sonarr2", sonarr, all))
        assertTrue(shows("http://nuc:80/radarr", radarr, all))
    }

    @Test fun theOneWithoutAPathGetsTheRest() {
        assertFalse(shows("http://nuc:80/sonarr/series", front, all))
        assertTrue(shows("http://nuc:80/login", front, all))
    }

    @Test fun anotherPortIsAnotherService() = assertFalse(shows("http://nuc:81/sonarr", sonarr, all))
}
