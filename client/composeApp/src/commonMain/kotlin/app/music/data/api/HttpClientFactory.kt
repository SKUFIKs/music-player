package app.music.data.api

import io.ktor.client.HttpClient
import io.ktor.client.engine.HttpClientEngine
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.plugins.contentnegotiation.ContentNegotiation
import io.ktor.serialization.kotlinx.json.json
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.json.Json

@OptIn(ExperimentalSerializationApi::class)
fun createApiJson(): Json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
}

fun createMusicHttpClient(
    engine: HttpClientEngine,
    json: Json = createApiJson(),
): HttpClient = HttpClient(engine) {
    expectSuccess = false
    install(HttpTimeout) {
        connectTimeoutMillis = 20_000
        socketTimeoutMillis = 60_000
        requestTimeoutMillis = 60_000
    }
    install(ContentNegotiation) {
        json(json)
    }
}
