package app.music.data.local

import app.cash.sqldelight.driver.jdbc.sqlite.JdbcSqliteDriver
import app.music.db.MusicDatabase
import app.music.domain.Track
import app.music.domain.TrackSource
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class SqlDelightLikedTracksCacheTest {

    private lateinit var driver: JdbcSqliteDriver
    private lateinit var database: MusicDatabase
    private lateinit var cache: SqlDelightLikedTracksCache

    @Before
    fun setUp() {
        driver = JdbcSqliteDriver(JdbcSqliteDriver.IN_MEMORY)
        MusicDatabase.Schema.create(driver)
        database = MusicDatabase(driver)
        cache = SqlDelightLikedTracksCache(database)
    }

    @After
    fun tearDown() {
        driver.close()
    }

    @Test
    fun replaceSelectAndDeleteRoundTripPreservesSourcesAndOrder() {
        val first = Track(
            id = "track-1",
            artist = "Rick Astley",
            title = "Never Gonna Give You Up",
            album = "Whenever You Need Somebody",
            durationSec = 213,
            coverUrl = "https://cdn.example.com/rick.jpg",
            sources = listOf(
                TrackSource("yt_music", "dQw4w9WgXcQ"),
                TrackSource("soundcloud", "sc-1"),
            ),
            likedAt = "2026-12-26T10:05:00Z",
        )
        val second = Track(
            id = "track-2",
            artist = "Artist Two",
            title = "Title Two",
            album = "",
            durationSec = 180,
            coverUrl = "",
            sources = emptyList(),
            likedAt = "2026-12-27T11:00:00Z",
        )

        cache.replaceAll(listOf(first, second))

        val selected = cache.selectAll()
        assertEquals(2, selected.size)
        assertEquals(listOf("track-2", "track-1"), selected.map { it.id })
        assertEquals(second, selected[0])
        assertEquals(first, selected[1])

        val updatedFirst = first.copy(
            title = "Updated Title",
            likedAt = "2026-12-28T00:00:00Z",
        )
        cache.replaceAll(
            listOf(
                updatedFirst,
                Track(artist = "No Id", title = "Should Be Skipped"),
            ),
        )

        val replaced = cache.selectAll()
        assertEquals(1, replaced.size)
        assertEquals(updatedFirst, replaced.single())
        assertEquals(first.sources, replaced.single().sources)

        cache.deleteById("track-1")
        assertTrue(cache.selectAll().isEmpty())
        cache.deleteById("missing")
        assertTrue(cache.selectAll().isEmpty())
    }

    @Test
    fun corruptedSourcesJsonFallsBackToEmptySourcesAndBlankLikedAtToNull() {
        database.cachedLikesQueries.replaceTrack(
            track_id = "broken",
            artist = "Artist",
            title = "Title",
            album = "Album",
            duration_sec = 42L,
            cover_url = "https://cover.test/x.jpg",
            liked_at = "",
            sources_json = "{not-json",
        )

        val track = cache.selectAll().single()

        assertEquals("broken", track.id)
        assertEquals("Artist", track.artist)
        assertEquals("Title", track.title)
        assertEquals("Album", track.album)
        assertEquals(42, track.durationSec)
        assertEquals("https://cover.test/x.jpg", track.coverUrl)
        assertTrue(track.sources.isEmpty())
        assertNull(track.likedAt)
    }

    @Test
    fun upsertAllMergesPagesWithoutDroppingEarlierLikes() {
        val first = Track(id = "track-1", artist = "A", title = "One", likedAt = "2026-12-27T10:00:00Z")
        val second = Track(id = "track-2", artist = "B", title = "Two", likedAt = "2026-12-26T10:00:00Z")
        cache.replaceAll(listOf(first))

        cache.upsertAll(listOf(second))

        assertEquals(listOf("track-1", "track-2"), cache.selectAll().map { it.id })

        val updated = second.copy(title = "Two Updated")
        cache.upsertAll(listOf(updated))
        assertEquals(listOf(first, updated), cache.selectAll().sortedByDescending { it.likedAt })
    }
}
