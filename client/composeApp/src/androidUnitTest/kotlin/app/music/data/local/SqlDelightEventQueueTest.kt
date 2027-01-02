package app.music.data.local

import app.cash.sqldelight.driver.jdbc.sqlite.JdbcSqliteDriver
import app.music.db.MusicDatabase
import app.music.domain.ListeningEvent
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class SqlDelightEventQueueTest {

    private lateinit var driver: JdbcSqliteDriver
    private lateinit var queue: SqlDelightEventQueue

    @Before
    fun setUp() {
        driver = JdbcSqliteDriver(JdbcSqliteDriver.IN_MEMORY)
        MusicDatabase.Schema.create(driver)
        queue = SqlDelightEventQueue(MusicDatabase(driver))
    }

    @After
    fun tearDown() {
        driver.close()
    }

    @Test
    fun enqueueSelectBatchCountAndDeleteByIdsRoundTrip() {
        queue.enqueue(
            ListeningEvent("track-1", "play_complete", 95, "2026-12-26T10:00:00Z"),
            createdAt = 100L,
        )
        queue.enqueue(
            ListeningEvent("track-2", "skip", 10, "2026-12-26T10:01:00Z"),
            createdAt = 200L,
        )
        queue.enqueue(
            ListeningEvent("track-3", "repeat", 100, "2026-12-26T10:02:00Z"),
            createdAt = 300L,
        )

        assertEquals(3, queue.count())
        assertTrue(queue.selectBatch(0).isEmpty())
        assertTrue(queue.selectBatch(-5).isEmpty())

        val all = queue.selectBatch(10)
        assertEquals(3, all.size)
        assertTrue(all[0].id < all[1].id)
        assertTrue(all[1].id < all[2].id)
        assertEquals("track-1", all[0].trackId)
        assertEquals("play_complete", all[0].eventType)
        assertEquals(95, all[0].listenPercent)
        assertEquals("2026-12-26T10:00:00Z", all[0].occurredAt)
        assertEquals(100L, all[0].createdAt)
        assertEquals("track-2", all[1].trackId)
        assertEquals("skip", all[1].eventType)
        assertEquals(10, all[1].listenPercent)
        assertEquals(200L, all[1].createdAt)

        val batch = queue.selectBatch(2)
        assertEquals(listOf("track-1", "track-2"), batch.map { it.trackId })

        queue.deleteByIds(emptyList())
        assertEquals(3, queue.count())

        queue.deleteByIds(listOf(all[0].id, all[2].id))
        assertEquals(1, queue.count())
        val remaining = queue.selectBatch(10).single()
        assertEquals("track-2", remaining.trackId)

        queue.deleteByIds(listOf(remaining.id))
        assertEquals(0, queue.count())
        assertTrue(queue.selectBatch(10).isEmpty())
    }

    @Test
    fun recommendationIdIsPersistedSelectedAndBlankNormalizedToNull() {
        queue.enqueue(
            ListeningEvent(
                trackId = "track-rec",
                eventType = "play_complete",
                listenPercent = 95,
                occurredAt = "2026-12-26T10:00:00Z",
                recommendationId = "rec-1",
            ),
            createdAt = 100L,
        )
        queue.enqueue(
            ListeningEvent(
                trackId = "track-none",
                eventType = "skip",
                listenPercent = 10,
                occurredAt = "2026-12-26T10:01:00Z",
            ),
            createdAt = 200L,
        )
        queue.enqueue(
            ListeningEvent(
                trackId = "track-blank",
                eventType = "skip",
                listenPercent = 10,
                occurredAt = "2026-12-26T10:02:00Z",
                recommendationId = "   ",
            ),
            createdAt = 300L,
        )

        val records = queue.selectBatch(10)

        assertEquals(3, records.size)
        assertEquals("rec-1", records[0].recommendationId)
        assertEquals(null, records[1].recommendationId)
        assertEquals(null, records[2].recommendationId)
    }

    @Test
    fun softSkipEventTypeRoundTripsThroughQueue() {
        queue.enqueue(
            ListeningEvent(
                trackId = "track-soft",
                eventType = "soft_skip",
                listenPercent = 42,
                occurredAt = "2026-12-26T10:00:00Z",
                recommendationId = "rec-soft",
            ),
            createdAt = 100L,
        )

        val record = queue.selectBatch(10).single()
        assertEquals("soft_skip", record.eventType)
        assertEquals(42, record.listenPercent)
        assertEquals("rec-soft", record.recommendationId)
    }
}
