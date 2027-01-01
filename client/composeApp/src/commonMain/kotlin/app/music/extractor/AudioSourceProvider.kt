package app.music.extractor

import app.music.domain.ResolvedAudioStream
import app.music.domain.Track

/** User-facing failure of the audio source resolver. Never contains stream URLs. */
class AudioSourceException(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause)

interface AudioSourceProvider {
    suspend fun searchSongs(query: String): List<Track>

    /**
     * Returns a backend relay URL for the track. Tracks with a canonical
     * backend id use /api/v1/tracks/{id}/stream; tracks that only have a
     * YouTube video id use /api/v1/stream/{videoId}. URLs are never persisted.
     */
    suspend fun resolveAudioSource(track: Track): ResolvedAudioStream
}
