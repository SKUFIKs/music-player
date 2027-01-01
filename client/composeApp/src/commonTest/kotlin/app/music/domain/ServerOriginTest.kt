package app.music.domain

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ServerOriginTest {
    @Test
    fun comparesSchemeHostAndEffectivePort() {
        assertTrue(sameServerOrigin("https://Music.Example/", "https://music.example"))
        assertTrue(sameServerOrigin("http://music.example:80", "http://music.example"))
        assertTrue(sameServerOrigin("https://music.example/base", "https://music.example/other"))

        assertFalse(sameServerOrigin("http://music.example", "https://music.example"))
        assertFalse(sameServerOrigin("https://music.example", "https://other.example"))
        assertFalse(sameServerOrigin("http://music.example:18080", "http://music.example:18081"))
        assertFalse(sameServerOrigin("https://music.example", "https://music.example:8443"))
    }
}
