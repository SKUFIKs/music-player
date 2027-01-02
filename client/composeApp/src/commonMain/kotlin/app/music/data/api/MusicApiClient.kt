package app.music.data.api

import app.music.data.local.SettingsSessionStore
import app.music.domain.ApiException
import app.music.domain.AuthenticationExpiredException
import io.ktor.client.HttpClient
import io.ktor.client.call.body
import io.ktor.client.request.HttpRequestBuilder
import io.ktor.client.request.delete
import io.ktor.client.request.get
import io.ktor.client.request.header
import io.ktor.client.request.parameter
import io.ktor.client.request.patch
import io.ktor.client.request.post
import io.ktor.client.request.put
import io.ktor.client.request.setBody
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsText
import io.ktor.http.ContentType
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.contentType
import io.ktor.http.encodeURLPathPart
import io.ktor.http.isSuccess
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.Json

/**
 * Ktor client for the backend API described in openapi.yaml.
 *
 * The server URL and session tokens are read from [SettingsSessionStore]
 * before every request, so changing the URL in settings takes effect
 * immediately. Protected calls transparently refresh an expired access token
 * once and retry the original request with the rotated token pair.
 */
class MusicApiClient(
    private val httpClient: HttpClient,
    private val sessionStore: SettingsSessionStore,
    private val errorJson: Json = Json { ignoreUnknownKeys = true },
) {
    private val refreshMutex = Mutex()

    suspend fun healthLive(): HealthResponseDto {
        val response = httpClient.get(url("/health/live"))
        return response.bodyOrThrow()
    }

    suspend fun healthReady(): HealthResponseDto {
        val response = httpClient.get(url("/health/ready"))
        return response.bodyOrThrow()
    }

    suspend fun register(
        username: String,
        password: String,
        inviteCode: String,
        deviceName: String = DEFAULT_DEVICE_NAME,
    ): AuthSessionDto {
        val response = httpClient.post(url("/api/v1/auth/register")) {
            contentType(ContentType.Application.Json)
            setBody(
                RegisterRequestDto(
                    username = username,
                    password = password,
                    inviteCode = inviteCode,
                    deviceName = deviceName,
                ),
            )
        }
        return response.bodyOrThrow()
    }

    suspend fun login(
        username: String,
        password: String,
        deviceName: String = DEFAULT_DEVICE_NAME,
    ): AuthSessionDto {
        val response = httpClient.post(url("/api/v1/auth/login")) {
            contentType(ContentType.Application.Json)
            setBody(
                LoginRequestDto(
                    username = username,
                    password = password,
                    deviceName = deviceName,
                ),
            )
        }
        return response.bodyOrThrow()
    }

    suspend fun refresh(refreshToken: String): TokenPairDto {
        val response = httpClient.post(url("/api/v1/auth/refresh")) {
            contentType(ContentType.Application.Json)
            setBody(RefreshRequestDto(refreshToken))
        }
        return response.bodyOrThrow()
    }

    suspend fun me(): UserProfileDto = authorized(
        request = { accessToken ->
            httpClient.get(url("/api/v1/me")) {
                withBearer(accessToken)
            }
        },
        parse = { it.body() },
    )

    suspend fun likes(limit: Int = DEFAULT_LIKES_LIMIT, offset: Int = 0): LibraryLikesResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/library/likes")) {
                    withBearer(accessToken)
                    parameter("limit", limit)
                    parameter("offset", offset)
                }
            },
            parse = { it.body() },
        )

    suspend fun resolveSync(request: TrackResolveRequestDto): TrackResolveResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.post(url("/api/v1/tracks/resolve-sync")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(request)
                }
            },
            parse = { it.body() },
        )

    suspend fun searchTracks(query: String): SearchResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/search")) {
                    withBearer(accessToken)
                    parameter("q", query)
                }
            },
            parse = { it.body() },
        )

    suspend fun setReaction(
        trackId: String,
        reaction: Int,
        recommendationId: String? = null,
    ) {
        authorized(
            request = { accessToken ->
                httpClient.put(url("/api/v1/tracks/$trackId/reaction")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(
                        ReactionRequestDto(
                            reaction = reaction,
                            recommendationId = recommendationId?.takeIf { it.isNotBlank() },
                        ),
                    )
                }
            },
            parse = { Unit },
        )
    }

    /** Permanently bans an artist and all of their tracks for this user. */
    suspend fun banArtist(artistId: String) {
        val normalized = artistId.trim()
        authorized(
            request = { accessToken ->
                httpClient.post(url("/api/v1/dislikes/artist/${normalized.encodeURLPathPart()}")) {
                    withBearer(accessToken)
                }
            },
            parse = { Unit },
        )
    }

    suspend fun ingestEvents(events: List<ListeningEventDto>): EventsIngestedResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.post(url("/api/v1/events")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(EventsRequestDto(events))
                }
            },
            parse = { response ->
                val text = response.bodyAsText()
                if (text.isBlank()) {
                    EventsIngestedResponseDto(ingested = events.size)
                } else {
                    try {
                        errorJson.decodeFromString(
                            EventsIngestedResponseDto.serializer(),
                            text,
                        )
                    } catch (_: Exception) {
                        EventsIngestedResponseDto(ingested = events.size)
                    }
                }
            },
        )

    suspend fun createInvite(expiresInHours: Long): InviteResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.post(url("/api/v1/invites")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(CreateInviteRequestDto(expiresInHours))
                }
            },
            parse = { it.body() },
        )

    suspend fun adminOverview(days: Int): AdminOverviewDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/admin/overview")) {
                    withBearer(accessToken)
                    parameter("days", days)
                }
            },
            parse = { it.body() },
        )

    suspend fun adminInvites(limit: Int, offset: Int): AdminInvitePageDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/admin/invites")) {
                    withBearer(accessToken)
                    parameter("limit", limit)
                    parameter("offset", offset)
                }
            },
            parse = { it.body() },
        )

    suspend fun recommendationWave(
        limit: Int = DEFAULT_WAVE_LIMIT,
    ): RecommendationWaveResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/recommendations/wave")) {
                    withBearer(accessToken)
                    parameter("limit", limit)
                }
            },
            parse = { it.body() },
        )

    /** Requests the next Stage 4 wave batch for a live session. */
    suspend fun recommendationWave(
        limit: Int,
        sessionId: String?,
    ): RecommendationWaveResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/wave/next")) {
                    withBearer(accessToken)
                    parameter("limit", limit)
                    if (!sessionId.isNullOrBlank()) {
                        parameter("session_id", sessionId)
                    }
                }
            },
            parse = { it.body() },
        )

    suspend fun submitRelatedTracks(
        trackId: String,
        items: List<RelatedTrackInputDto>,
    ): RelatedTracksIngestedResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.post(url("/api/v1/tracks/$trackId/related")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(
                        RelatedTracksRequestDto(
                            provider = RELATED_PROVIDER_YT_RELATED,
                            items = items,
                        ),
                    )
                }
            },
            parse = { it.body() },
        )

    suspend fun playlists(): PlaylistListResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/playlists")) {
                    withBearer(accessToken)
                }
            },
            parse = { it.body() },
        )

    suspend fun createPlaylist(
        title: String,
        isCollaborative: Boolean = false,
    ): PlaylistDto =
        authorized(
            request = { accessToken ->
                httpClient.post(url("/api/v1/playlists")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(
                        CreatePlaylistRequestDto(
                            title = title,
                            isCollaborative = isCollaborative,
                        ),
                    )
                }
            },
            parse = { it.body() },
        )

    suspend fun playlist(id: String): PlaylistDetailDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/playlists/$id")) {
                    withBearer(accessToken)
                }
            },
            parse = { it.body() },
        )

    suspend fun updatePlaylist(
        id: String,
        title: String? = null,
        isCollaborative: Boolean? = null,
    ): PlaylistDto =
        authorized(
            request = { accessToken ->
                httpClient.patch(url("/api/v1/playlists/$id")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(
                        UpdatePlaylistRequestDto(
                            title = title,
                            isCollaborative = isCollaborative,
                        ),
                    )
                }
            },
            parse = { it.body() },
        )

    suspend fun deletePlaylist(id: String) {
        authorized(
            request = { accessToken ->
                httpClient.delete(url("/api/v1/playlists/$id")) {
                    withBearer(accessToken)
                }
            },
            parse = { Unit },
        )
    }

    suspend fun addTrackToPlaylist(
        playlistId: String,
        trackId: String,
    ): PlaylistTrackAddedDto =
        authorized(
            request = { accessToken ->
                httpClient.post(url("/api/v1/playlists/$playlistId/tracks")) {
                    withBearer(accessToken)
                    contentType(ContentType.Application.Json)
                    setBody(AddPlaylistTrackRequestDto(trackId = trackId))
                }
            },
            parse = { it.body() },
        )

    suspend fun removeTrackFromPlaylist(
        playlistId: String,
        trackId: String,
    ) {
        authorized(
            request = { accessToken ->
                httpClient.delete(url("/api/v1/playlists/$playlistId/tracks/$trackId")) {
                    withBearer(accessToken)
                }
            },
            parse = { Unit },
        )
    }

    suspend fun lyrics(trackId: String): TrackLyricsResponseDto =
        authorized(
            request = { accessToken ->
                httpClient.get(url("/api/v1/tracks/$trackId/lyrics")) {
                    withBearer(accessToken)
                }
            },
            parse = { it.body() },
        )

    private fun url(path: String): String = "${sessionStore.serverUrl()}$path"

    private fun HttpRequestBuilder.withBearer(accessToken: String?) {
        if (!accessToken.isNullOrBlank()) {
            header(HttpHeaders.Authorization, "Bearer $accessToken")
        }
    }

    private suspend fun <T> authorized(
        request: suspend (accessToken: String?) -> HttpResponse,
        parse: suspend (HttpResponse) -> T,
    ): T {
        val initialAccessToken = sessionStore.accessToken()
        val firstResponse = request(initialAccessToken)
        if (firstResponse.status != HttpStatusCode.Unauthorized) {
            if (!firstResponse.status.isSuccess()) throw firstResponse.toApiException()
            return parse(firstResponse)
        }

        firstResponse.bodyAsText()
        val refreshedAccessToken = refreshAccessToken(initialAccessToken)
        val retryResponse = request(refreshedAccessToken)
        if (retryResponse.status == HttpStatusCode.Unauthorized) {
            retryResponse.bodyAsText()
            sessionStore.clearSession()
            throw AuthenticationExpiredException()
        }
        if (!retryResponse.status.isSuccess()) throw retryResponse.toApiException()
        return parse(retryResponse)
    }

    /**
     * Returns a valid access token after the request carrying [failedAccessToken]
     * received HTTP 401. All API and media requests share the same mutex so a
     * rotating refresh token is never redeemed twice concurrently.
     *
     * Only explicit invalid-token responses clear the local session. Transient
     * network/5xx failures are retried briefly and keep the existing tokens so a
     * seek does not lose authentication because of a temporary failure.
     */
    suspend fun refreshAccessToken(failedAccessToken: String?): String =
        refreshMutex.withLock {
            val currentAccessToken = sessionStore.accessToken()
            if (currentAccessToken != null && currentAccessToken != failedAccessToken) {
                return@withLock currentAccessToken
            }
            refreshTokensLocked()
        }

    /**
     * Forces one refresh (with the same transient retry policy). Returns false
     * without clearing valid-looking tokens on a temporary network error.
     */
    suspend fun forceRefreshAccessToken(): Boolean {
        return try {
            refreshMutex.withLock {
                refreshTokensLocked()
            }
            true
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Throwable) {
            false
        }
    }

    private suspend fun refreshTokensLocked(): String {
        val refreshToken = sessionStore.refreshToken()?.takeIf(String::isNotBlank)
            ?: run {
                sessionStore.clearSession()
                throw AuthenticationExpiredException()
            }
        var lastError: Throwable? = null
        for (attempt in 1..REFRESH_MAX_ATTEMPTS) {
            try {
                val tokenPair = refresh(refreshToken)
                sessionStore.saveTokens(tokenPair.accessToken, tokenPair.refreshToken)
                return tokenPair.accessToken
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: ApiException) {
                if (error.statusCode in PERMANENT_REFRESH_FAILURE_STATUSES) {
                    sessionStore.clearSession()
                    throw AuthenticationExpiredException()
                }
                lastError = error
            } catch (error: Throwable) {
                lastError = error
            }
            if (attempt < REFRESH_MAX_ATTEMPTS) {
                delay(REFRESH_RETRY_DELAY_MS * attempt)
            }
        }
        throw lastError ?: AuthenticationExpiredException()
    }

    private suspend inline fun <reified T> HttpResponse.bodyOrThrow(): T {
        if (!status.isSuccess()) throw toApiException()
        return body()
    }

    private suspend fun HttpResponse.toApiException(): ApiException {
        val statusCode = status.value
        val bodyText = try {
            bodyAsText()
        } catch (error: CancellationException) {
            throw error
        } catch (_: Exception) {
            ""
        }
        val errorDetail = try {
            errorJson.decodeFromString(
                ErrorResponseDto.serializer(),
                bodyText,
            ).error
        } catch (_: Exception) {
            null
        }
        return if (errorDetail != null) {
            ApiException(statusCode, errorDetail.code, errorDetail.message)
        } else {
            ApiException(
                statusCode = statusCode,
                errorCode = "HTTP_$statusCode",
                message = bodyText.ifBlank { status.description },
            )
        }
    }

    companion object {
        const val DEFAULT_DEVICE_NAME = "Android"
        const val DEFAULT_LIKES_LIMIT = 50
        const val DEFAULT_WAVE_LIMIT = 20
        const val RELATED_PROVIDER_YT_RELATED = "yt_related"

        private const val REFRESH_MAX_ATTEMPTS = 2
        private const val REFRESH_RETRY_DELAY_MS = 200L
        private val PERMANENT_REFRESH_FAILURE_STATUSES = setOf(400, 401, 403)
    }
}
