package app.music.data.local

import app.cash.sqldelight.driver.jdbc.sqlite.JdbcSqliteDriver
import app.music.db.MusicDatabase
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.Track
import app.music.domain.TrackSource
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class SqlDelightDownloadedTracksStoreTest {

    private lateinit var driver: JdbcSqliteDriver
    private lateinit var store: SqlDelightDownloadedTracksStore

    @Before
    fun setUp() {
        driver = JdbcSqliteDriver(JdbcSqliteDriver.IN_MEMORY)
        MusicDatabase.Schema.create(driver)
        store = SqlDelightDownloadedTracksStore(MusicDatabase(driver))
    }

    @After
    fun tearDown() {
        driver.close()
    }

    @Test
    fun upsertAndSelectRoundTripTrackMetadataAndFileInfo() {
        val record = record(
            trackKey = "id:track-1",
            trackId = "track-1",
            sourceKey = "source:$PROVIDER_YT_MUSIC:video-1",
            title = "Song",
            fromLiked = true,
        )

        store.upsert(record)

        assertEquals(listOf(record), store.selectAll())
        assertEquals(record, store.selectByTrackKey("id:track-1"))
        assertEquals(record, store.selectByTrackId("track-1"))
        assertEquals(record, store.selectBySourceKey("source:$PROVIDER_YT_MUSIC:video-1"))
    }

    @Test
    fun updatesLikedOwnershipAndDeletesDownload() {
        val record = record(
            trackKey = "id:track-1",
            trackId = "track-1",
            sourceKey = "source:$PROVIDER_YT_MUSIC:video-1",
            title = "Song",
            fromLiked = true,
        )
        store.upsert(record)

        store.updateLikedOwnership("id:track-1", false)
        assertFalse(store.selectByTrackKey("id:track-1")!!.fromLikedCollection)

        store.updateLikedOwnership("id:track-1", true)
        assertTrue(store.selectByTrackKey("id:track-1")!!.fromLikedCollection)

        store.deleteByTrackKey("id:track-1")
        assertNull(store.selectByTrackKey("id:track-1"))
        assertEquals(emptyList<DownloadedTrackRecord>(), store.selectAll())
    }

    @Test
    fun upsertReplacesExistingRecordForSameTrackKey() {
        val original = record(
            trackKey = "id:track-1",
            trackId = "track-1",
            sourceKey = "source:$PROVIDER_YT_MUSIC:video-1",
            title = "Old title",
            fromLiked = false,
        )
        val replacement = original.copy(
            track = original.track.copy(title = "New title"),
            filePath = "/downloads/new.audio",
            fileSizeBytes = 2048,
            fromLikedCollection = true,
        )
        store.upsert(original)
        store.upsert(replacement)

        val stored = store.selectAll().single()
        assertEquals("New title", stored.track.title)
        assertEquals("/downloads/new.audio", stored.filePath)
        assertEquals(2048, stored.fileSizeBytes)
        assertTrue(stored.fromLikedCollection)
    }

    @Test
    fun deleteAllClearsDownloads() {
        store.upsert(
            record(
                trackKey = "id:track-1",
                trackId = "track-1",
                sourceKey = "source:$PROVIDER_YT_MUSIC:video-1",
                title = "One",
                fromLiked = false,
            ),
        )
        store.upsert(
            record(
                trackKey = "id:track-2",
                trackId = "track-2",
                sourceKey = "source:$PROVIDER_YT_MUSIC:video-2",
                title = "Two",
                fromLiked = true,
            ),
        )

        store.deleteAll()

        assertEquals(emptyList<DownloadedTrackRecord>(), store.selectAll())
    }

    private fun record(
        trackKey: String,
        trackId: String,
        sourceKey: String,
        title: String,
        fromLiked: Boolean,
    ): DownloadedTrackRecord = DownloadedTrackRecord(
        trackKey = trackKey,
        trackId = trackId,
        sourceKey = sourceKey,
        track = Track(
            id = trackId,
            artist = "Artist",
            title = title,
            album = "Album",
            durationSec = 180,
            coverUrl = "https://cdn.example.com/cover.jpg",
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "video-${trackId.takeLast(1)}")),
            likedAt = "2026-12-26T10:00:00Z",
        ),
        filePath = "/downloads/$trackId.audio",
        mimeType = "audio/mp4",
        fileSizeBytes = 1024,
        downloadedAt = 123456789L,
        fromLikedCollection = fromLiked,
    )
}
