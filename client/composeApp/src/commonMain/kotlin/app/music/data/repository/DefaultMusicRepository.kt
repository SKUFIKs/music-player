package app.music.data.repository

import app.music.data.api.MusicApiClient
import app.music.data.api.TrackResolveRequestDto
import app.music.data.api.toDomain
import app.music.data.api.toDto
import app.music.data.local.EventQueue
import app.music.data.local.InMemoryTrackBlacklist
import app.music.data.local.LikedTracksCache
import app.music.data.local.TrackBlacklist
import app.music.data.sync.EventSyncManager
import app.music.domain.ApiException
import app.music.domain.LibraryPage
import app.music.domain.ListeningEvent
import app.music.domain.Lyrics
import app.music.domain.MusicRepository
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.Playlist
import app.music.domain.RecommendationWave
import app.music.domain.RelatedTrack
import app.music.domain.Track
import app.music.domain.newRecommendationSessionId
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

class DefaultMusicRepository(
    private val api: MusicApiClient,
    private val likedTracksCache: LikedTracksCache,
    private val eventQueue: EventQueue,
    private val eventSyncManager: EventSyncManager,
    private val databaseDispatcher: CoroutineDispatcher = Dispatchers.Default,
    private val trackBlacklist: TrackBlacklist = InMemoryTrackBlacklist(),
) : MusicRepository {

    override suspend fun resolveAndSync(track: Track): Track {
        if (isTrackBlocked(track)) {
            throw blockedTrackException()
        }
        val source = track.sources.firstOrNull { it.provider == PROVIDER_YT_MUSIC }
            ?: track.sources.firstOrNull()
            ?: throw ApiException(
                statusCode = 400,
                errorCode = "VALIDATION_ERROR",
                message = "Track has no source to resolve",
            )

        val response = api.resolveSync(
            TrackResolveRequestDto(
                provider = source.provider,
                externalId = source.externalId,
                artist = track.artist,
                title = track.title,
                album = track.album,
                durationSec = track.durationSec,
                coverUrl = track.coverUrl,
            ),
        )
        val resolved = track.copy(
            id = response.trackId,
            sources = listOf(source),
        )
        if (isTrackBlocked(resolved)) {
            throw blockedTrackException()
        }
        return resolved
    }

    override suspend fun searchTracks(query: String): List<Track> {
        val trimmed = query.trim()
        if (trimmed.isEmpty()) return emptyList()
        return api.searchTracks(trimmed).items.map { it.toDomain() }
    }

    override suspend fun likedTracks(limit: Int, offset: Int): LibraryPage {
        val page = api.likes(limit = limit, offset = offset).toDomain()
        withContext(databaseDispatcher) {
            if (offset == 0 && page.items.size >= page.total) {
                likedTracksCache.replaceAll(page.items)
            } else {
                likedTracksCache.upsertAll(page.items)
            }
        }
        return page
    }

    override suspend fun allLikedTracks(): List<Track> {
        val collected = ArrayList<Track>()
        var offset = 0
        var total = Int.MAX_VALUE
        while (offset < total) {
            val page = api.likes(limit = ALL_LIKES_PAGE_SIZE, offset = offset).toDomain()
            if (page.items.isEmpty()) break
            collected += page.items
            total = page.total
            offset += page.items.size
        }
        val distinct = collected.distinctBy { it.id ?: it.playbackKey }
        withContext(databaseDispatcher) {
            likedTracksCache.replaceAll(distinct)
        }
        return distinct
    }

    override suspend fun cachedLikedTracks(): LibraryPage =
        withContext(databaseDispatcher) {
            val items = likedTracksCache.selectAll()
            LibraryPage(
                items = items,
                total = items.size,
            )
        }

    override suspend fun setReaction(trackId: String, reaction: Int) {
        setReaction(trackId, reaction, null)
    }

    override suspend fun setReaction(
        trackId: String,
        reaction: Int,
        recommendationId: String?,
    ) {
        if (trackId.isBlank()) {
            throw ApiException(
                statusCode = 400,
                errorCode = "VALIDATION_ERROR",
                message = "Track id must not be blank",
            )
        }
        if (reaction !in -1..1) {
            throw ApiException(
                statusCode = 400,
                errorCode = "VALIDATION_ERROR",
                message = "Reaction must be -1, 0 or 1",
            )
        }
        api.setReaction(
            trackId = trackId,
            reaction = reaction,
            recommendationId = recommendationId?.takeIf { it.isNotBlank() },
        )
        if (reaction != 1) {
            withContext(databaseDispatcher) {
                likedTracksCache.deleteById(trackId)
                if (reaction == -1) {
                    trackBlacklist.addTrackId(trackId)
                }
            }
        }
    }

    override suspend fun enqueueEvent(event: ListeningEvent) {
        withContext(databaseDispatcher) {
            eventQueue.enqueue(event)
        }
    }

    override suspend fun flushPendingEvents(): Int =
        eventSyncManager.flushWithRetry()

    override suspend fun isTrackBlocked(track: Track): Boolean =
        withContext(databaseDispatcher) {
            trackBlacklist.isBlocked(track)
        }

    override suspend fun recordDislike(track: Track) {
        withContext(databaseDispatcher) {
            trackBlacklist.blockTrack(track)
        }
    }

    override suspend fun banArtist(artistId: String) {
        val normalized = artistId.trim()
        if (normalized.isEmpty()) {
            throw ApiException(
                statusCode = 400,
                errorCode = "VALIDATION_ERROR",
                message = "Artist id must not be blank",
            )
        }
        api.banArtist(normalized)
        withContext(databaseDispatcher) {
            trackBlacklist.blockArtist(normalized)
        }
    }

    override suspend fun recommendationWave(limit: Int): RecommendationWave {
        flushBeforeWaveSafely()
        val wave = api.recommendationWave(limit).toDomain()
        return withContext(databaseDispatcher) {
            wave.copy(
                items = wave.items.filterNot { item ->
                    trackBlacklist.isBlocked(item.track)
                },
            )
        }
    }

    override suspend fun recommendationWave(
        limit: Int,
        sessionId: String?,
    ): RecommendationWave {
        flushBeforeWaveSafely()
        val wave = api.recommendationWave(
            limit,
            sessionId?.takeIf { it.isNotBlank() } ?: newRecommendationSessionId(),
        ).toDomain()
        return withContext(databaseDispatcher) {
            wave.copy(
                items = wave.items.filterNot { item ->
                    trackBlacklist.isBlocked(item.track)
                },
            )
        }
    }

    private suspend fun flushBeforeWaveSafely() {
        try {
            eventSyncManager.flushWithRetry()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Throwable) {
            // A telemetry outage must not prevent building a fresh wave.
        }
    }

    private fun blockedTrackException(): ApiException = ApiException(
        statusCode = 403,
        errorCode = "TRACK_BLOCKED",
        message = "Track is blocked by the local blacklist",
    )

    override suspend fun submitRelatedTracks(trackId: String, items: List<RelatedTrack>) {
        if (trackId.isBlank()) {
            throw ApiException(
                statusCode = 400,
                errorCode = "VALIDATION_ERROR",
                message = "Track id must not be blank",
            )
        }
        val validItems = items
            .asSequence()
            .map { item ->
                item.copy(
                    externalId = item.externalId.trim(),
                    artist = item.artist.trim(),
                    title = item.title.trim(),
                    coverUrl = item.coverUrl.trim(),
                )
            }
            .filter { item ->
                item.externalId.isNotEmpty() &&
                    item.artist.isNotEmpty() &&
                    item.title.isNotEmpty() &&
                    item.durationSec in RELATED_MIN_DURATION_SEC..RELATED_MAX_DURATION_SEC
            }
            .distinctBy { it.externalId }
            .take(RELATED_MAX_ITEMS)
            .toList()
        if (validItems.isEmpty()) return

        api.submitRelatedTracks(
            trackId = trackId,
            items = validItems.map(RelatedTrack::toDto),
        )
    }

    override suspend fun playlists(): List<Playlist> =
        api.playlists().items.map { it.toDomain() }

    override suspend fun createPlaylist(
        title: String,
        isCollaborative: Boolean,
    ): Playlist = api.createPlaylist(
        title = title,
        isCollaborative = isCollaborative,
    ).toDomain()

    override suspend fun playlist(id: String): Playlist =
        api.playlist(id).toDomain()

    override suspend fun updatePlaylist(
        id: String,
        title: String?,
        isCollaborative: Boolean?,
    ): Playlist {
        if (title == null && isCollaborative == null) {
            throw ApiException(
                statusCode = 400,
                errorCode = "VALIDATION_ERROR",
                message = "At least one playlist field must be provided",
            )
        }
        return api.updatePlaylist(
            id = id,
            title = title,
            isCollaborative = isCollaborative,
        ).toDomain()
    }

    override suspend fun deletePlaylist(id: String) {
        api.deletePlaylist(id)
    }

    override suspend fun addTrackToPlaylist(playlistId: String, trackId: String) {
        api.addTrackToPlaylist(playlistId, trackId)
    }

    override suspend fun removeTrackFromPlaylist(playlistId: String, trackId: String) {
        api.removeTrackFromPlaylist(playlistId, trackId)
    }

    override suspend fun lyrics(trackId: String): Lyrics =
        api.lyrics(trackId).toDomain()

    private companion object {
        const val RELATED_MIN_DURATION_SEC = 60
        const val RELATED_MAX_DURATION_SEC = 600
        const val RELATED_MAX_ITEMS = 15
        const val ALL_LIKES_PAGE_SIZE = 100
    }
}
