package app.music.domain

import kotlinx.coroutines.flow.StateFlow

enum class TrackDownloadStatus {
    QUEUED,
    DOWNLOADING,
    DOWNLOADED,
    FAILED,
}

data class TrackDownload(
    val trackKey: String,
    val status: TrackDownloadStatus,
    val bytesDownloaded: Long = 0,
    val totalBytes: Long? = null,
    val errorMessage: String? = null,
) {
    val progress: Float?
        get() = totalBytes
            ?.takeIf { it > 0 }
            ?.let { total -> (bytesDownloaded.toFloat() / total.toFloat()).coerceIn(0f, 1f) }
}

data class LikedSongsDownloadState(
    val enabled: Boolean = false,
    val isSyncing: Boolean = false,
    val total: Int = 0,
    val downloaded: Int = 0,
    val pending: Int = 0,
    val failed: Int = 0,
    val errorMessage: String? = null,
) {
    val isFullyDownloaded: Boolean
        get() = enabled && total > 0 && downloaded >= total && pending == 0
}

data class DownloadsState(
    val tracks: Map<String, TrackDownload> = emptyMap(),
    val aliases: Map<String, String> = emptyMap(),
    val likedSongs: LikedSongsDownloadState = LikedSongsDownloadState(),
) {
    fun downloadFor(track: Track): TrackDownload? {
        tracks[track.downloadKey]?.let { return it }
        val sourceKey = track.downloadSourceKey
        aliases[sourceKey]?.let { canonicalKey ->
            tracks[canonicalKey]?.let { return it }
        }
        return tracks[sourceKey]
    }
}

data class LocalDownloadedAudio(
    val uri: String,
    val mimeType: String? = null,
    val track: Track,
)

/**
 * Optional offline downloads managed by the user. Downloading is never started
 * implicitly unless the user enables offline copies of the liked songs
 * collection; individual tracks can be added or removed independently.
 */
interface TrackDownloadManager {
    val state: StateFlow<DownloadsState>

    fun downloadTrack(track: Track)
    fun cancelTrackDownload(track: Track)
    fun removeTrackDownload(track: Track)

    fun toggleTrackDownload(track: Track) {
        when (state.value.downloadFor(track)?.status) {
            TrackDownloadStatus.DOWNLOADED -> removeTrackDownload(track)
            TrackDownloadStatus.QUEUED,
            TrackDownloadStatus.DOWNLOADING,
            -> cancelTrackDownload(track)

            TrackDownloadStatus.FAILED,
            null,
            -> downloadTrack(track)
        }
    }

    fun setLikedSongsDownloadEnabled(enabled: Boolean)
    fun syncLikedSongs()

    /** Returns a local playable URI when the track is downloaded and the file exists. */
    suspend fun localAudioFor(track: Track): LocalDownloadedAudio?
}

/**
 * Stable key for a downloaded track. Canonical backend ids win so the same
 * track is recognized across favorites, playlists and search after syncing.
 */
val Track.downloadKey: String
    get() = id
        ?.trim()
        ?.takeIf { it.isNotEmpty() }
        ?.let { "id:$it" }
        ?: downloadSourceKey

/**
 * Provider-scoped key used as an alias while a freshly searched track has no
 * canonical backend id yet.
 */
val Track.downloadSourceKey: String
    get() {
        val source = primarySource
        if (source != null && source.externalId.isNotBlank()) {
            return "source:${source.provider}:${source.externalId.trim()}"
        }
        return "meta:${artist.trim().lowercase()}:${title.trim().lowercase()}:$durationSec"
    }
