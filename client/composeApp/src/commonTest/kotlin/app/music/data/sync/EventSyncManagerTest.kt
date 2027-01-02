package app.music.data.sync

import app.music.data.ApiTestHarness
import app.music.data.FakeEventQueue
import app.music.data.InMemoryKeyValueStorage
import app.music.data.api.MusicApiClient
import app.music.data.asText
import app.music.data.jsonHeaders
import app.music.data.local.PendingEventRecord
import app.music.data.local.SettingsSessionStore
import app.music.domain.ListeningEvent
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.async
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class EventSyncManagerTest {

    private val json = Json { ignoreUnknownKeys = true }

    private fun record(
        id: Long,
        trackId: String = "track-$id",
        eventType: String = "play_complete",
        listenPercent: Int = 95,
        occurredAt: String = "2026-12-26T10:00:0${id}Z",
        recommendationId: String? = null,
    ) = PendingEventRecord(
        id = id,
        trackId = trackId,
        eventType = eventType,
        listenPercent = listenPercent,
        occurredAt = occurredAt,
        createdAt = 1_000L + id,
        recommendationId = recommendationId,
    )

    private fun event(trackId: String = "track-1") = ListeningEvent(
        trackId = trackId,
        eventType = "skip",
        listenPercent = 10,
        occurredAt = "2026-12-26T10:00:00Z",
    )

    private fun sessionStoreWithTokens(): SettingsSessionStore {
        val store = SettingsSessionStore(InMemoryKeyValueStorage())
        store.saveTokens("access-1", "refresh-1")
        return store
    }

    @Test
    fun flushSuccessSendsBatchAndDeletesOnlyAfterSuccess() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/events", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            val events = json.parseToJsonElement(request.body.asText())
                .jsonObject.getValue("events").jsonArray
            assertEquals(2, events.size)
            val first = events[0].jsonObject
            assertEquals("track-1", first.getValue("track_id").jsonPrimitive.content)
            assertEquals("play_complete", first.getValue("event_type").jsonPrimitive.content)
            assertEquals(95, first.getValue("listen_percent").jsonPrimitive.int)
            assertEquals("2026-12-26T10:00:01Z", first.getValue("occurred_at").jsonPrimitive.content)
            respond(
                content = """{"ingested":2}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue(
                listOf(
                    record(1, trackId = "track-1", occurredAt = "2026-12-26T10:00:01Z"),
                    record(2, trackId = "track-2", eventType = "repeat", occurredAt = "2026-12-26T10:00:02Z"),
                ),
            )
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )

            val sent = manager.flushWithRetry()

            assertEquals(2, sent)
            assertEquals(0, queue.count())
            assertEquals(listOf(1L, 2L), queue.deletedIds)
            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun flushSendsRecommendationIdOnlyForWaveEvents() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/events", request.url.encodedPath)
            val events = json.parseToJsonElement(request.body.asText())
                .jsonObject.getValue("events").jsonArray
            assertEquals(2, events.size)
            val first = events[0].jsonObject
            assertEquals("rec-1", first.getValue("recommendation_id").jsonPrimitive.content)
            assertEquals("play_complete", first.getValue("event_type").jsonPrimitive.content)
            val second = events[1].jsonObject
            assertFalse(second.containsKey("recommendation_id"))
            respond(
                content = """{"ingested":2}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue(
                listOf(
                    record(
                        id = 1,
                        eventType = "play_complete",
                        recommendationId = "rec-1",
                    ),
                    record(id = 2, eventType = "skip"),
                ),
            )
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )

            assertEquals(2, manager.flushWithRetry())
            assertEquals(0, queue.count())
            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun flushSendsSoftSkipEventType() = runTest {
        val harness = ApiTestHarness { request ->
            val events = json.parseToJsonElement(request.body.asText())
                .jsonObject.getValue("events").jsonArray
            val event = events.single().jsonObject
            assertEquals("soft_skip", event.getValue("event_type").jsonPrimitive.content)
            assertEquals(47, event.getValue("listen_percent").jsonPrimitive.int)
            respond(
                content = """{"ingested":1}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue(
                listOf(record(id = 1, eventType = "soft_skip", listenPercent = 47)),
            )
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )

            assertEquals(1, manager.flushNow())
            assertEquals(0, queue.count())
        } finally {
            harness.close()
        }
    }

    @Test
    fun flushProcessesMultipleBatchesInOrder() = runTest {
        val harness = ApiTestHarness { request ->
            val events = json.parseToJsonElement(request.body.asText())
                .jsonObject.getValue("events").jsonArray
            assertTrue(events.size <= 2)
            respond(
                content = """{"ingested":${events.size}}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue(listOf(record(1), record(2), record(3)))
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
                batchSize = 2,
            )

            val sent = manager.flushNow()

            assertEquals(3, sent)
            assertEquals(2, harness.requests.size)
            val firstBatch = json.parseToJsonElement(harness.requests[0].body)
                .jsonObject.getValue("events").jsonArray
            val secondBatch = json.parseToJsonElement(harness.requests[1].body)
                .jsonObject.getValue("events").jsonArray
            assertEquals(2, firstBatch.size)
            assertEquals(1, secondBatch.size)
            assertEquals(0, queue.count())
        } finally {
            harness.close()
        }
    }

    @Test
    fun flushNowMakesSingleAttemptAndKeepsQueueOnError() = runTest {
        var attempts = 0
        val harness = ApiTestHarness { request ->
            attempts++
            respond(
                content = """{"error":{"code":"INTERNAL_ERROR","message":"Internal server error"}}""",
                status = HttpStatusCode.InternalServerError,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue(listOf(record(1)))
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
                retryAttempts = 3,
                retryDelayMs = 100,
            )

            val sent = manager.flushNow()

            assertEquals(0, sent)
            assertEquals(1, attempts)
            assertEquals(1, queue.count())
            assertTrue(queue.deletedIds.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun retrySucceedsAfterTransientFailuresWithBackoff() = runTest {
        var attempts = 0
        val harness = ApiTestHarness { request ->
            attempts++
            if (attempts < 3) {
                respond(
                    content = """{"error":{"code":"INTERNAL_ERROR","message":"Internal server error"}}""",
                    status = HttpStatusCode.InternalServerError,
                    headers = jsonHeaders(),
                )
            } else {
                respond(
                    content = """{"ingested":1}""",
                    status = HttpStatusCode.Accepted,
                    headers = jsonHeaders(),
                )
            }
        }
        try {
            val queue = FakeEventQueue(listOf(record(1)))
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
                retryAttempts = 3,
                retryDelayMs = 1_000L,
            )

            val sent = manager.flushWithRetry()

            assertEquals(1, sent)
            assertEquals(3, attempts)
            assertEquals(0, queue.count())
            assertEquals(listOf(1L), queue.deletedIds)
            assertEquals(3_000L, testScheduler.currentTime)
        } finally {
            harness.close()
        }
    }

    @Test
    fun failureKeepsEventsUntilNextSuccessfulFlush() = runTest {
        var fail = true
        var attempts = 0
        val harness = ApiTestHarness { request ->
            attempts++
            if (fail) {
                respond(
                    content = """{"error":{"code":"INTERNAL_ERROR","message":"Internal server error"}}""",
                    status = HttpStatusCode.InternalServerError,
                    headers = jsonHeaders(),
                )
            } else {
                respond(
                    content = """{"ingested":2}""",
                    status = HttpStatusCode.Accepted,
                    headers = jsonHeaders(),
                )
            }
        }
        try {
            val queue = FakeEventQueue(listOf(record(1), record(2)))
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
                retryAttempts = 3,
                retryDelayMs = 10,
            )

            val failedSent = manager.flushWithRetry()

            assertEquals(0, failedSent)
            assertEquals(3, attempts)
            assertEquals(2, queue.count())
            assertTrue(queue.deletedIds.isEmpty())

            fail = false
            val sentLater = manager.flushWithRetry()

            assertEquals(2, sentLater)
            assertEquals(4, attempts)
            assertEquals(0, queue.count())
        } finally {
            harness.close()
        }
    }

    @Test
    fun refreshFailureKeepsQueueAndStopsRetrying() = runTest {
        var eventRequests = 0
        var refreshRequests = 0
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/events" -> {
                    eventRequests++
                    respond(
                        content = """{"error":{"code":"UNAUTHORIZED","message":"Unauthorized"}}""",
                        status = HttpStatusCode.Unauthorized,
                        headers = jsonHeaders(),
                    )
                }
                "/api/v1/auth/refresh" -> {
                    refreshRequests++
                    respond(
                        content = """{"error":{"code":"INVALID_REFRESH_TOKEN","message":"Expired"}}""",
                        status = HttpStatusCode.Unauthorized,
                        headers = jsonHeaders(),
                    )
                }
                else -> error("Unexpected path ${request.url.encodedPath}")
            }
        }
        try {
            val sessionStore = sessionStoreWithTokens()
            val queue = FakeEventQueue(listOf(record(1)))
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStore),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
                retryAttempts = 3,
                retryDelayMs = 100,
            )

            val sent = manager.flushWithRetry()

            assertEquals(0, sent)
            assertEquals(1, eventRequests)
            assertEquals(1, refreshRequests)
            assertEquals(1, queue.count())
            assertTrue(queue.deletedIds.isEmpty())
            assertNull(sessionStore.accessToken())
            assertNull(sessionStore.refreshToken())
        } finally {
            harness.close()
        }
    }

    @Test
    fun periodicJobFlushesEveryIntervalAndStopsCleanly() = runTest {
        val harness = ApiTestHarness(dispatcher = StandardTestDispatcher(testScheduler)) { request ->
            val events = json.parseToJsonElement(request.body.asText())
                .jsonObject.getValue("events").jsonArray
            respond(
                content = """{"ingested":${events.size}}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue()
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
                periodicIntervalMs = 1_000L,
            )

            manager.start()
            assertTrue(manager.isRunning)
            manager.start()
            assertTrue(manager.isRunning)

            testScheduler.advanceTimeBy(1_000L)
            testScheduler.runCurrent()
            assertTrue(harness.requests.isEmpty())

            queue.enqueue(event("track-a"), createdAt = 1L)
            testScheduler.advanceTimeBy(1_000L)
            testScheduler.runCurrent()
            assertEquals(1, harness.requests.size)
            assertEquals(0, queue.count())

            queue.enqueue(event("track-b"), createdAt = 2L)
            testScheduler.advanceTimeBy(1_000L)
            testScheduler.runCurrent()
            assertEquals(2, harness.requests.size)
            assertEquals(0, queue.count())

            manager.stop()
            assertFalse(manager.isRunning)
            queue.enqueue(event("track-c"), createdAt = 3L)
            testScheduler.advanceTimeBy(5_000L)
            testScheduler.runCurrent()
            assertEquals(2, harness.requests.size)
            assertEquals(1, queue.count())
        } finally {
            harness.close()
        }
    }

    @Test
    fun concurrentFlushSendsEachEventOnlyOnce() = runTest {
        val harness = ApiTestHarness { request ->
            delay(100)
            respond(
                content = """{"ingested":2}""",
                status = HttpStatusCode.Accepted,
                headers = jsonHeaders(),
            )
        }
        try {
            val queue = FakeEventQueue(listOf(record(1), record(2)))
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )

            val first = async { manager.flushNow() }
            val second = async { manager.flushNow() }
            val total = first.await() + second.await()

            assertEquals(2, total)
            assertEquals(1, harness.requests.size)
            assertEquals(0, queue.count())
        } finally {
            harness.close()
        }
    }

    @Test
    fun flushOnEmptyQueueMakesNoRequest() = runTest {
        val harness = ApiTestHarness { error("No request expected") }
        try {
            val queue = FakeEventQueue()
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = queue,
                scope = backgroundScope,
                databaseDispatcher = UnconfinedTestDispatcher(testScheduler),
            )

            assertEquals(0, manager.flushNow())
            assertEquals(0, manager.flushWithRetry())
            assertTrue(harness.requests.isEmpty())
        } finally {
            harness.close()
        }
    }

    @Test
    fun queueOperationsUseInjectedDatabaseDispatcher() = runTest {
        val dispatcher = CountingDispatcher()
        val harness = ApiTestHarness { error("No network request expected") }
        try {
            val manager = EventSyncManager(
                api = MusicApiClient(harness.httpClient, sessionStoreWithTokens()),
                eventQueue = FakeEventQueue(),
                scope = backgroundScope,
                databaseDispatcher = dispatcher,
            )

            assertEquals(0, manager.flushNow())
            assertTrue(
                dispatcher.dispatchCount >= 1,
                "event queue access must leave the caller's (Main) dispatcher",
            )
        } finally {
            harness.close()
        }
    }

    private class CountingDispatcher : CoroutineDispatcher() {
        var dispatchCount = 0

        override fun dispatch(context: CoroutineContext, block: Runnable) {
            dispatchCount++
            block.run()
        }
    }
}
