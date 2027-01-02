package app.music.domain

import kotlinx.serialization.Serializable

const val PROVIDER_YT_MUSIC = "yt_music"
const val PROVIDER_SOUNDCLOUD = "soundcloud"

object EventTypes {
    const val PLAY_COMPLETE = "play_complete"
    const val SKIP = "skip"
    const val SOFT_SKIP = "soft_skip"
    const val REPEAT = "repeat"
    const val LIKE = "like"
    const val DISLIKE = "dislike"

    val all = setOf(PLAY_COMPLETE, SKIP, SOFT_SKIP, REPEAT, LIKE, DISLIKE)
}

@Serializable
data class TrackSource(
    val provider: String,
    val externalId: String,
)

@Serializable
data class Track(
    val id: String? = null,
    val artist: String,
    val title: String,
    val album: String = "",
    val durationSec: Int = 0,
    val coverUrl: String = "",
    val sources: List<TrackSource> = emptyList(),
    val likedAt: String? = null,
) {
    val primarySource: TrackSource?
        get() = sources.firstOrNull { it.provider == PROVIDER_YT_MUSIC } ?: sources.firstOrNull()

    /** True when the track can be resolved without a YouTube Music search. */
    val hasUsableYouTubeSource: Boolean
        get() = sources.any {
            it.provider == PROVIDER_YT_MUSIC && it.externalId.isNotBlank()
        }

    val playbackKey: String
        get() = id ?: primarySource?.let { "${it.provider}:${it.externalId}" } ?: "track:$artist:$title"
}

@Serializable
data class User(
    val id: String,
    val username: String,
    val role: String,
    val createdAt: String = "",
)

@Serializable
data class LibraryPage(
    val items: List<Track> = emptyList(),
    val total: Int = 0,
    val limit: Int = 50,
    val offset: Int = 0,
)

data class ResolvedAudioStream(
    val url: String,
    val mimeType: String?,
    val bitrate: Int?,
    val durationSec: Long = 0,
    val relatedTracks: List<RelatedTrack> = emptyList(),
    val resolvedTrack: Track? = null,
    val candidates: List<AudioStreamOption> = emptyList(),
) {
    /**
     * Ordered fallback list: the primary URL first, followed by extractor
     * candidates, with blank URLs and duplicate links removed.
     */
    val playableCandidates: List<AudioStreamOption>
        get() {
            val ordered = ArrayList<AudioStreamOption>(1 + candidates.size)
            if (url.isNotBlank()) {
                ordered += AudioStreamOption(url = url, mimeType = mimeType, bitrate = bitrate)
            }
            ordered += candidates
            return ordered
                .filter { it.url.isNotBlank() }
                .distinctBy { it.url }
        }
}

data class AudioStreamOption(
    val url: String,
    val mimeType: String? = null,
    val bitrate: Int? = null,
    val codec: String? = null,
)

data class ListeningEvent(
    val trackId: String,
    val eventType: String,
    val listenPercent: Int,
    val occurredAt: String,
    val recommendationId: String? = null,
)

data class AuthTokens(
    val accessToken: String,
    val refreshToken: String,
)

data class QueueItem(
    val track: Track,
    val recommendationId: String? = null,
)

data class RecommendationItem(
    val recommendationId: String,
    val track: Track,
    val sourceBucket: String,
    val graphProvider: String,
)

data class RecommendationWave(
    val batchId: String,
    val coldStart: Boolean,
    val items: List<RecommendationItem> = emptyList(),
    val sessionId: String? = null,
)

/** Generates a UUID v4 string for the Stage 4 recommendation session. */
fun newRecommendationSessionId(): String {
    val bytes = kotlin.random.Random.nextBytes(16)
    bytes[6] = ((bytes[6].toInt() and 0x0f) or 0x40).toByte()
    bytes[8] = ((bytes[8].toInt() and 0x3f) or 0x80).toByte()
    val hex = "0123456789abcdef"
    val builder = StringBuilder(36)
    bytes.forEachIndexed { index, byte ->
        if (index == 4 || index == 6 || index == 8 || index == 10) {
            builder.append('-')
        }
        val value = byte.toInt() and 0xff
        builder.append(hex[value ushr 4])
        builder.append(hex[value and 0x0f])
    }
    return builder.toString()
}

data class RelatedTrack(
    val externalId: String,
    val artist: String,
    val title: String,
    val durationSec: Int,
    val coverUrl: String = "",
)

data class Playlist(
    val id: String,
    val ownerId: String = "",
    val ownerUsername: String = "",
    val title: String,
    val isCollaborative: Boolean = false,
    val trackCount: Int = 0,
    val tracks: List<PlaylistTrack> = emptyList(),
    val createdAt: String = "",
    val updatedAt: String = "",
)

data class PlaylistTrack(
    val track: Track,
    val position: Int,
    val addedBy: String? = null,
    val addedAt: String = "",
)

data class Lyrics(
    val trackId: String,
    val syncedLyrics: String = "",
    val plainLyrics: String = "",
    val instrumental: Boolean = false,
)

data class LyricLine(
    val timeMs: Long,
    val text: String,
)
