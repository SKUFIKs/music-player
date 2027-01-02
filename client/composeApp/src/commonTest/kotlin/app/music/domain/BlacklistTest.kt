package app.music.domain

import app.music.data.local.InMemoryTrackBlacklist
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class BlacklistTest {

    @Test
    fun songKeyNormalizationIgnoresBracketsNoiseWordsAndTokenOrder() {
        assertEquals(
            normalizeSongKey("Artist", "Song [Radio Edit] (feat. Emmi)"),
            normalizeSongKey("Artist", "Song (Official Audio)"),
        )
        assertEquals(
            normalizeSongKey("Artist", "Blind [Radio Edit] (feat. Emmi)"),
            normalizeSongKey("Artist", "Blind (feat. Emmi) (Radio Edit)"),
        )
        assertEquals(
            normalizeSongKey("Artist", "Song Official Audio HD 4K"),
            normalizeSongKey("Artist", "Song"),
        )
        assertEquals(
            normalizeSongKey("Artist", "One Two"),
            normalizeSongKey("Artist", "Two One"),
        )
        assertTrue(
            normalizeSongKey("Artist A", "Song") != normalizeSongKey("Artist B", "Song"),
        )
        assertEquals(
            normalizeSongKey("Artist", "Song (Live [Remastered])"),
            normalizeSongKey("Artist", "Song"),
        )
        assertTrue(
            normalizeSongKey("Artist", "Song (unclosed") !=
                normalizeSongKey("Artist", "Song"),
        )
    }

    @Test
    fun inMemoryBlacklistBlocksTrackIdArtistAndSongKeyVariants() {
        val blacklist = InMemoryTrackBlacklist()
        blacklist.blockTrack(
            Track(id = "track-1", artist = "Artist", title = "Song (Official Audio)"),
        )

        assertTrue(
            blacklist.isBlocked(
                Track(id = null, artist = "Artist", title = "Song [Radio Edit]"),
            ),
        )
        assertTrue(blacklist.isBlocked(trackId = "track-1"))
        assertFalse(blacklist.isBlocked(artistId = "artist"))
        assertFalse(blacklist.isBlocked(Track(artist = "Artist", title = "Another Song")))
        assertFalse(blacklist.isBlocked(trackId = "other-track"))

        blacklist.blockArtist("Artist")
        assertTrue(blacklist.isBlocked(artistId = "artist"))
        assertTrue(blacklist.isBlocked(Track(artist = "Artist", title = "Another Song")))
    }
}
