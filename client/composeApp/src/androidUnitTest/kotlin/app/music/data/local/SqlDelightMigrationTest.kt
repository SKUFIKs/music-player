package app.music.data.local

import app.cash.sqldelight.driver.jdbc.sqlite.JdbcSqliteDriver
import app.music.db.MusicDatabase
import app.music.domain.ListeningEvent
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test

class SqlDelightMigrationTest {

    private lateinit var driver: JdbcSqliteDriver

    @Before
    fun setUp() {
        driver = JdbcSqliteDriver(JdbcSqliteDriver.IN_MEMORY)
    }

    @After
    fun tearDown() {
        driver.close()
    }

    @Test
    fun schemaVersionIsFourAndFreshInstallSupportsRecommendationIdDownloadsAndBlacklist() {
        assertEquals(4L, MusicDatabase.Schema.version)

        MusicDatabase.Schema.create(driver)
        val database = MusicDatabase(driver)
        val queue = SqlDelightEventQueue(database)
        queue.enqueue(
            ListeningEvent(
                trackId = "track-1",
                eventType = "play_complete",
                listenPercent = 95,
                occurredAt = "2026-12-26T10:00:00Z",
                recommendationId = "rec-fresh",
            ),
            createdAt = 100L,
        )

        assertEquals("rec-fresh", queue.selectBatch(10).single().recommendationId)
        assertEquals(
            emptyList<DownloadedTrackRecord>(),
            SqlDelightDownloadedTracksStore(database).selectAll(),
        )
        val blacklist = SqlDelightTrackBlacklist(database)
        blacklist.addSongKey("artist|song")
        assertEquals(
            true,
            SqlDelightTrackBlacklist(database).isBlocked(songKey = "artist|song"),
        )
    }

    @Test
    fun migrationFromVersionOneAddsNullableRecommendationIdAndKeepsOldRows() {
        driver.execute(
            identifier = null,
            sql = """
                CREATE TABLE pending_events (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    track_id TEXT NOT NULL,
                    event_type TEXT NOT NULL,
                    listen_percent INTEGER NOT NULL,
                    occurred_at TEXT NOT NULL,
                    created_at INTEGER NOT NULL
                )
            """.trimIndent(),
            parameters = 0,
        )
        driver.execute(
            identifier = null,
            sql = """
                INSERT INTO pending_events(
                    track_id, event_type, listen_percent, occurred_at, created_at
                ) VALUES ('track-old', 'play_complete', 95, '2026-12-26T10:00:00Z', 100)
            """.trimIndent(),
            parameters = 0,
        )

        MusicDatabase.Schema.migrate(driver, oldVersion = 1L, newVersion = 2L)

        val queue = SqlDelightEventQueue(MusicDatabase(driver))
        val oldRow = queue.selectBatch(10).single()
        assertEquals("track-old", oldRow.trackId)
        assertEquals("play_complete", oldRow.eventType)
        assertEquals(95, oldRow.listenPercent)
        assertEquals("2026-12-26T10:00:00Z", oldRow.occurredAt)
        assertEquals(100L, oldRow.createdAt)
        assertNull(oldRow.recommendationId)

        queue.enqueue(
            ListeningEvent(
                trackId = "track-new",
                eventType = "skip",
                listenPercent = 10,
                occurredAt = "2026-12-26T10:01:00Z",
                recommendationId = "rec-migrated",
            ),
            createdAt = 200L,
        )
        val newRow = queue.selectBatch(10).last()
        assertEquals("track-new", newRow.trackId)
        assertEquals("rec-migrated", newRow.recommendationId)
        assertEquals(2, queue.count())
    }

    @Test
    fun migrationFromVersionTwoAddsDownloadsTableAndKeepsEvents() {
        driver.execute(
            identifier = null,
            sql = """
                CREATE TABLE pending_events (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    track_id TEXT NOT NULL,
                    event_type TEXT NOT NULL,
                    listen_percent INTEGER NOT NULL,
                    occurred_at TEXT NOT NULL,
                    created_at INTEGER NOT NULL,
                    recommendation_id TEXT
                )
            """.trimIndent(),
            parameters = 0,
        )
        driver.execute(
            identifier = null,
            sql = """
                INSERT INTO pending_events(
                    track_id, event_type, listen_percent, occurred_at, created_at, recommendation_id
                ) VALUES ('track-v2', 'skip', 10, '2026-12-26T10:00:00Z', 100, 'rec-v2')
            """.trimIndent(),
            parameters = 0,
        )

        MusicDatabase.Schema.migrate(driver, oldVersion = 2L, newVersion = 3L)

        val database = MusicDatabase(driver)
        val queue = SqlDelightEventQueue(database)
        assertEquals("rec-v2", queue.selectBatch(10).single().recommendationId)
        assertEquals(
            emptyList<DownloadedTrackRecord>(),
            SqlDelightDownloadedTracksStore(database).selectAll(),
        )
    }

    @Test
    fun migrationFromVersionThreeAddsBlacklistTableAndKeepsEvents() {
        driver.execute(
            identifier = null,
            sql = """
                CREATE TABLE pending_events (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    track_id TEXT NOT NULL,
                    event_type TEXT NOT NULL,
                    listen_percent INTEGER NOT NULL,
                    occurred_at TEXT NOT NULL,
                    created_at INTEGER NOT NULL,
                    recommendation_id TEXT
                )
            """.trimIndent(),
            parameters = 0,
        )
        driver.execute(
            identifier = null,
            sql = """
                INSERT INTO pending_events(
                    track_id, event_type, listen_percent, occurred_at, created_at, recommendation_id
                ) VALUES ('track-v3', 'soft_skip', 42, '2026-12-26T10:00:00Z', 100, 'rec-v3')
            """.trimIndent(),
            parameters = 0,
        )

        MusicDatabase.Schema.migrate(driver, oldVersion = 3L, newVersion = 4L)

        val database = MusicDatabase(driver)
        val queue = SqlDelightEventQueue(database)
        val event = queue.selectBatch(10).single()
        assertEquals("rec-v3", event.recommendationId)
        assertEquals("soft_skip", event.eventType)

        val blacklist = SqlDelightTrackBlacklist(database)
        blacklist.addTrackId("track-blocked")
        blacklist.addArtistId("Artist Name")
        blacklist.addSongKey("artist name|song")
        val reloaded = SqlDelightTrackBlacklist(database)
        assertEquals(true, reloaded.isBlocked(trackId = "track-blocked"))
        assertEquals(true, reloaded.isBlocked(artistId = "artist name"))
        assertEquals(true, reloaded.isBlocked(songKey = "artist name|song"))
    }
}
