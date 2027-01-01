package app.music.data.api

import app.music.data.ApiTestHarness
import app.music.data.InMemoryKeyValueStorage
import app.music.data.asText
import app.music.data.jsonHeaders
import app.music.data.local.SettingsSessionStore
import app.music.domain.ApiException
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.long
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class MusicApiClientAdminTest {
    private val json = Json { ignoreUnknownKeys = true }

    private fun storeWithTokens(): SettingsSessionStore =
        SettingsSessionStore(InMemoryKeyValueStorage()).apply {
            saveTokens("access-1", "refresh-1")
        }

    @Test
    fun adminOverviewSendsDaysAndBearerAndParsesAllFields() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("/api/v1/admin/overview", request.url.encodedPath)
            assertEquals("7", request.url.parameters["days"])
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(
                content = OVERVIEW_JSON,
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val overview = api.adminOverview(days = 7)

            assertEquals("2026-01-01T12:00:00Z", overview.generatedAt)
            assertEquals(7, overview.period.days)
            assertEquals("2025-12-25T12:00:00Z", overview.period.from)
            assertEquals("2026-01-01T12:00:00Z", overview.period.to)
            val summary = overview.summary
            assertEquals(120, summary.totalUsers)
            assertEquals(15, summary.newUsers)
            assertEquals(42, summary.activeListeners)
            assertEquals(5000, summary.totalEvents)
            assertEquals(3000, summary.playComplete)
            assertEquals(1200, summary.skips)
            assertEquals(500, summary.repeats)
            assertEquals(250, summary.likes)
            assertEquals(50, summary.dislikes)
            assertEquals(0.6, summary.completionRate)
            assertEquals(0.24, summary.skipRate)
            assertEquals(12345.5, summary.listeningMinutes)
            assertEquals(900, summary.totalTracks)
            assertEquals(37, summary.totalPlaylists)

            val daily = overview.daily.single()
            assertEquals("2025-12-31", daily.date)
            assertEquals(800, daily.events)
            assertEquals(40, daily.activeListeners)
            assertEquals(500, daily.playComplete)
            assertEquals(200, daily.skips)
            assertEquals(70, daily.repeats)
            assertEquals(30, daily.likes)
            assertEquals(5, daily.dislikes)
            assertEquals(2500.25, daily.listeningMinutes)

            assertEquals(2, overview.eventTypes.size)
            val firstType = overview.eventTypes[0]
            assertEquals("play_complete", firstType.eventType)
            assertEquals(3000, firstType.count)
            assertEquals(0.6, firstType.share)
            assertEquals("skip", overview.eventTypes[1].eventType)

            val top = overview.topTracks.single()
            assertEquals("tr-1", top.trackId)
            assertEquals("Artist A", top.artist)
            assertEquals("Song A", top.title)
            assertEquals(300, top.events)
            assertEquals(200, top.playComplete)
            assertEquals(50, top.skips)
            assertEquals(30, top.repeats)
            assertEquals(20, top.likes)
            assertEquals(2, top.dislikes)
            assertEquals(75, top.uniqueListeners)
            assertEquals(900.5, top.listeningMinutes)
        } finally {
            harness.close()
        }
    }

    @Test
    fun adminInvitesSendsPaginationAndBearerAndParsesNullableFields() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Get, request.method)
            assertEquals("/api/v1/admin/invites", request.url.encodedPath)
            assertEquals("20", request.url.parameters["limit"])
            assertEquals("40", request.url.parameters["offset"])
            assertEquals("Bearer access-1", request.headers["Authorization"])
            respond(
                content = INVITES_JSON,
                status = HttpStatusCode.OK,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val page = api.adminInvites(limit = 20, offset = 40)

            assertEquals(12, page.total)
            assertEquals(20, page.limit)
            assertEquals(40, page.offset)
            assertEquals(2, page.items.size)

            val active = page.items[0]
            assertEquals("INV-1", active.code)
            assertEquals("active", active.status)
            assertEquals("root", active.createdByUsername)
            assertNull(active.usedByUsername)
            assertEquals("2026-01-05T10:00:00Z", active.expiresAt)
            assertNull(active.usedAt)
            assertEquals("2026-01-01T10:00:00Z", active.createdAt)

            val used = page.items[1]
            assertEquals("INV-2", used.code)
            assertEquals("used", used.status)
            assertEquals("root", used.createdByUsername)
            assertEquals("alice", used.usedByUsername)
            assertEquals("2026-01-03T10:00:00Z", used.expiresAt)
            assertEquals("2026-01-02T09:00:00Z", used.usedAt)
            assertEquals("2026-01-01T10:00:00Z", used.createdAt)
        } finally {
            harness.close()
        }
    }

    @Test
    fun adminEndpointsParseMissingOptionalCollectionsWithDefaults() = runTest {
        val harness = ApiTestHarness { request ->
            when (request.url.encodedPath) {
                "/api/v1/admin/overview" -> respond(
                    content = """{"generated_at":"2026-01-01T12:00:00Z"}""",
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )
                else -> respond(
                    content = """{"total":0}""",
                    status = HttpStatusCode.OK,
                    headers = jsonHeaders(),
                )
            }
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val overview = api.adminOverview(days = 30)
            assertEquals("2026-01-01T12:00:00Z", overview.generatedAt)
            assertEquals(30, overview.period.days)
            assertEquals(0, overview.summary.totalUsers)
            assertEquals(0.0, overview.summary.completionRate)
            assertEquals(emptyList(), overview.daily)
            assertEquals(emptyList(), overview.eventTypes)
            assertEquals(emptyList(), overview.topTracks)

            val page = api.adminInvites(limit = 20, offset = 0)
            assertEquals(0, page.total)
            assertEquals(emptyList(), page.items)
        } finally {
            harness.close()
        }
    }

    @Test
    fun adminOverviewForbiddenThrowsApiException() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/admin/overview", request.url.encodedPath)
            respond(
                content = """{"error":{"code":"FORBIDDEN","message":"Admin access required"}}""",
                status = HttpStatusCode.Forbidden,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val error = assertFailsWith<ApiException> {
                api.adminOverview(days = 30)
            }
            assertEquals(403, error.statusCode)
            assertEquals("FORBIDDEN", error.errorCode)
            assertEquals("Admin access required", error.message)
            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    @Test
    fun adminInvitesForbiddenThrowsApiException() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals("/api/v1/admin/invites", request.url.encodedPath)
            respond(
                content = """{"error":{"code":"FORBIDDEN","message":"Admin access required"}}""",
                status = HttpStatusCode.Forbidden,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val error = assertFailsWith<ApiException> {
                api.adminInvites(limit = 20, offset = 0)
            }
            assertEquals(403, error.statusCode)
            assertEquals("FORBIDDEN", error.errorCode)
            assertEquals("Admin access required", error.message)
        } finally {
            harness.close()
        }
    }

    @Test
    fun createInvitePostsBodyAndParsesResponse() = runTest {
        val harness = ApiTestHarness { request ->
            assertEquals(HttpMethod.Post, request.method)
            assertEquals("/api/v1/invites", request.url.encodedPath)
            assertEquals("Bearer access-1", request.headers["Authorization"])
            val body = json.parseToJsonElement(request.body.asText()).jsonObject
            assertEquals(72L, body.getValue("expires_in_hours").jsonPrimitive.long)
            respond(
                content = """{"code":"INV-NEW","expires_at":"2026-01-04T12:00:00Z"}""",
                status = HttpStatusCode.Created,
                headers = jsonHeaders(),
            )
        }
        try {
            val api = MusicApiClient(harness.httpClient, storeWithTokens())

            val response = api.createInvite(expiresInHours = 72)

            assertEquals("INV-NEW", response.code)
            assertEquals("2026-01-04T12:00:00Z", response.expiresAt)
            assertEquals(1, harness.requests.size)
        } finally {
            harness.close()
        }
    }

    private companion object {
        val OVERVIEW_JSON = """
            {
              "generated_at":"2026-01-01T12:00:00Z",
              "period":{"days":7,"from":"2025-12-25T12:00:00Z","to":"2026-01-01T12:00:00Z"},
              "summary":{
                "total_users":120,
                "new_users":15,
                "active_listeners":42,
                "total_events":5000,
                "play_complete":3000,
                "skips":1200,
                "repeats":500,
                "likes":250,
                "dislikes":50,
                "completion_rate":0.6,
                "skip_rate":0.24,
                "listening_minutes":12345.5,
                "total_tracks":900,
                "total_playlists":37
              },
              "daily":[{
                "date":"2025-12-31",
                "events":800,
                "active_listeners":40,
                "play_complete":500,
                "skips":200,
                "repeats":70,
                "likes":30,
                "dislikes":5,
                "listening_minutes":2500.25
              }],
              "event_types":[
                {"event_type":"play_complete","count":3000,"share":0.6},
                {"event_type":"skip","count":1200,"share":0.24}
              ],
              "top_tracks":[{
                "track_id":"tr-1",
                "artist":"Artist A",
                "title":"Song A",
                "events":300,
                "play_complete":200,
                "skips":50,
                "repeats":30,
                "likes":20,
                "dislikes":2,
                "unique_listeners":75,
                "listening_minutes":900.5
              }]
            }
        """.trimIndent()

        val INVITES_JSON = """
            {
              "items":[
                {
                  "code":"INV-1",
                  "status":"active",
                  "created_by_username":"root",
                  "used_by_username":null,
                  "expires_at":"2026-01-05T10:00:00Z",
                  "used_at":null,
                  "created_at":"2026-01-01T10:00:00Z"
                },
                {
                  "code":"INV-2",
                  "status":"used",
                  "created_by_username":"root",
                  "used_by_username":"alice",
                  "expires_at":"2026-01-03T10:00:00Z",
                  "used_at":"2026-01-02T09:00:00Z",
                  "created_at":"2026-01-01T10:00:00Z"
                }
              ],
              "total":12,
              "limit":20,
              "offset":40
            }
        """.trimIndent()
    }
}
