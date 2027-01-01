package app.music.data

import app.music.data.api.createMusicHttpClient
import app.music.data.local.EventQueue
import app.music.data.local.KeyValueStorage
import app.music.data.local.LikedTracksCache
import app.music.data.local.PendingEventRecord
import app.music.domain.ListeningEvent
import app.music.domain.ProxyConfig
import app.music.domain.ProxyConfigProvider
import app.music.domain.Track
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.MockEngineConfig
import io.ktor.client.engine.mock.MockRequestHandleScope
import io.ktor.client.request.HttpRequestData
import io.ktor.client.request.HttpResponseData
import io.ktor.http.ContentType
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpMethod
import io.ktor.http.content.OutgoingContent
import io.ktor.http.content.TextContent
import io.ktor.http.headersOf
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

class InMemoryKeyValueStorage : KeyValueStorage {
    private val values = mutableMapOf<String, Any>()

    override fun getString(key: String, defaultValue: String?): String? =
        values[key] as? String ?: defaultValue

    override fun putString(key: String, value: String) {
        values[key] = value
    }

    override fun getBoolean(key: String, defaultValue: Boolean): Boolean =
        values[key] as? Boolean ?: defaultValue

    override fun putBoolean(key: String, value: Boolean) {
        values[key] = value
    }

    override fun getInt(key: String, defaultValue: Int): Int =
        values[key] as? Int ?: defaultValue

    override fun putInt(key: String, value: Int) {
        values[key] = value
    }

    override fun remove(key: String) {
        values.remove(key)
    }

    fun snapshot(): Map<String, Any> = values.toMap()
}

class FakeProxyConfigProvider(
    initial: ProxyConfig = ProxyConfig(),
) : ProxyConfigProvider {
    private val _proxyConfig = MutableStateFlow(initial)
    override val proxyConfig: StateFlow<ProxyConfig> = _proxyConfig.asStateFlow()
    val updates = mutableListOf<ProxyConfig>()

    override fun updateProxyConfig(config: ProxyConfig) {
        updates += config
        _proxyConfig.value = config
    }
}

class FakeEventQueue(
    initial: List<PendingEventRecord> = emptyList(),
) : EventQueue {
    private val records = initial.toMutableList()
    private var nextId = (initial.maxOfOrNull { it.id } ?: 0L) + 1L
    val deletedIds = mutableListOf<Long>()
    var enqueueCalls: Int = 0

    override fun enqueue(event: ListeningEvent, createdAt: Long) {
        enqueueCalls++
        records += PendingEventRecord(
            id = nextId++,
            trackId = event.trackId,
            eventType = event.eventType,
            listenPercent = event.listenPercent,
            occurredAt = event.occurredAt,
            createdAt = createdAt,
            recommendationId = event.recommendationId,
        )
    }

    override fun selectBatch(limit: Int): List<PendingEventRecord> =
        if (limit <= 0) emptyList() else records.take(limit)

    override fun deleteByIds(ids: Collection<Long>) {
        deletedIds += ids
        records.removeAll { it.id in ids }
    }

    override fun count(): Int = records.size

    fun remaining(): List<PendingEventRecord> = records.toList()
}

class FakeLikedTracksCache(
    initial: List<Track> = emptyList(),
) : LikedTracksCache {
    var stored: List<Track> = initial
        private set
    var replaceCalls: Int = 0
        private set
    var upsertCalls: Int = 0
        private set
    val deletedIds = mutableListOf<String>()

    override fun replaceAll(tracks: List<Track>) {
        stored = tracks
        replaceCalls++
    }

    override fun upsertAll(tracks: List<Track>) {
        val merged = stored.associateBy { it.id ?: it.playbackKey }.toMutableMap()
        tracks.forEach { track ->
            merged[track.id ?: track.playbackKey] = track
        }
        stored = merged.values.toList()
        upsertCalls++
    }

    override fun selectAll(): List<Track> = stored

    override fun deleteById(trackId: String) {
        deletedIds += trackId
        stored = stored.filterNot { it.id == trackId }
    }
}

data class RecordedRequest(
    val method: HttpMethod,
    val url: String,
    val host: String,
    val path: String,
    val query: Map<String, String>,
    val authorization: String?,
    val body: String,
)

class ApiTestHarness(
    dispatcher: CoroutineDispatcher? = null,
    handler: suspend MockRequestHandleScope.(HttpRequestData) -> HttpResponseData,
) {
    val requests = mutableListOf<RecordedRequest>()

    private val engine = MockEngine(
        MockEngineConfig().apply {
            if (dispatcher != null) {
                this.dispatcher = dispatcher
            }
            addHandler { request ->
                requests += RecordedRequest(
                    method = request.method,
                    url = request.url.toString(),
                    host = request.url.host,
                    path = request.url.encodedPath,
                    query = request.url.parameters.entries().associate { entry ->
                        entry.key to (entry.value.firstOrNull() ?: "")
                    },
                    authorization = request.headers[HttpHeaders.Authorization],
                    body = request.body.asText(),
                )
                handler(request)
            }
        },
    )

    val httpClient = createMusicHttpClient(engine)

    fun close() {
        httpClient.close()
    }
}

fun OutgoingContent.asText(): String = when (this) {
    is TextContent -> text
    is OutgoingContent.ByteArrayContent -> bytes().decodeToString()
    else -> ""
}

fun jsonHeaders() = headersOf(HttpHeaders.ContentType, ContentType.Application.Json.toString())
