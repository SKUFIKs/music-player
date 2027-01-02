package app.music.data.api

import app.music.domain.LibraryPage
import app.music.domain.ListeningEvent
import app.music.domain.Lyrics
import app.music.domain.Playlist
import app.music.domain.PlaylistTrack
import app.music.domain.RecommendationItem
import app.music.domain.RecommendationWave
import app.music.domain.RelatedTrack
import app.music.domain.Track
import app.music.domain.TrackSource
import app.music.domain.User

fun UserDto.toDomain(): User = User(
    id = id,
    username = username,
    role = role,
)

fun UserProfileDto.toDomain(): User = User(
    id = id,
    username = username,
    role = role,
    createdAt = createdAt,
)

fun TrackSourceDto.toDomain(): TrackSource = TrackSource(
    provider = provider,
    externalId = externalId,
)

fun TrackSource.toDto(): TrackSourceDto = TrackSourceDto(
    provider = provider,
    externalId = externalId,
)

fun SearchTrackDto.toDomain(): Track = Track(
    id = null,
    artist = artist,
    title = title,
    durationSec = durationSec,
    coverUrl = coverUrl,
    sources = listOf(
        TrackSource(
            provider = app.music.domain.PROVIDER_YT_MUSIC,
            externalId = videoId,
        ),
    ),
)

fun LikedTrackDto.toDomain(): Track = Track(
    id = trackId,
    artist = artist,
    title = title,
    album = album,
    durationSec = durationSec,
    coverUrl = coverUrl,
    sources = sources.map(TrackSourceDto::toDomain),
    likedAt = likedAt,
)

fun LibraryLikesResponseDto.toDomain(): LibraryPage = LibraryPage(
    items = items.map(LikedTrackDto::toDomain),
    total = total,
    limit = limit,
    offset = offset,
)

fun ListeningEvent.toDto(): ListeningEventDto = ListeningEventDto(
    trackId = trackId,
    eventType = eventType,
    listenPercent = listenPercent,
    occurredAt = occurredAt,
    recommendationId = recommendationId?.takeIf { it.isNotBlank() },
)

fun ListeningEventDto.toDomain(): ListeningEvent = ListeningEvent(
    trackId = trackId,
    eventType = eventType,
    listenPercent = listenPercent,
    occurredAt = occurredAt,
    recommendationId = recommendationId?.takeIf { it.isNotBlank() },
)

fun RecommendationWaveResponseDto.toDomain(): RecommendationWave = RecommendationWave(
    batchId = batchId,
    coldStart = coldStart,
    items = items.map(RecommendationItemDto::toDomain),
    sessionId = sessionId?.takeIf { it.isNotBlank() },
)

fun RecommendationItemDto.toDomain(): RecommendationItem = RecommendationItem(
    recommendationId = recommendationId,
    track = Track(
        id = trackId?.takeIf { it.isNotBlank() },
        artist = artist,
        title = title,
        durationSec = durationSec,
        coverUrl = coverUrl,
        sources = sources.map(TrackSourceDto::toDomain),
    ),
    sourceBucket = sourceBucket,
    graphProvider = graphProvider,
)

fun RelatedTrack.toDto(): RelatedTrackInputDto = RelatedTrackInputDto(
    externalId = externalId,
    artist = artist,
    title = title,
    durationSec = durationSec,
    coverUrl = coverUrl,
)

fun PlaylistDto.toDomain(): Playlist = Playlist(
    id = id,
    ownerId = ownerId,
    ownerUsername = ownerUsername,
    title = title,
    isCollaborative = isCollaborative,
    trackCount = trackCount,
    createdAt = createdAt,
    updatedAt = updatedAt,
)

fun PlaylistDetailDto.toDomain(): Playlist = Playlist(
    id = id,
    ownerId = ownerId,
    ownerUsername = ownerUsername,
    title = title,
    isCollaborative = isCollaborative,
    trackCount = trackCount,
    tracks = tracks.map(PlaylistTrackDto::toDomain),
    createdAt = createdAt,
    updatedAt = updatedAt,
)

fun PlaylistTrackDto.toDomain(): PlaylistTrack = PlaylistTrack(
    track = Track(
        id = trackId,
        artist = artist,
        title = title,
        album = album,
        durationSec = durationSec,
        coverUrl = coverUrl,
        sources = sources.map(TrackSourceDto::toDomain),
    ),
    position = position,
    addedBy = addedBy,
    addedAt = addedAt,
)

fun TrackLyricsResponseDto.toDomain(): Lyrics = Lyrics(
    trackId = trackId,
    syncedLyrics = syncedLyrics,
    plainLyrics = plainLyrics,
    instrumental = instrumental,
)
