package app.music.data.local

import app.music.domain.Track

/**
 * Local snapshot of the user's liked tracks used when the backend is
 * unavailable.
 */
interface LikedTracksCache {
    fun replaceAll(tracks: List<Track>)
    fun upsertAll(tracks: List<Track>)
    fun selectAll(): List<Track>
    fun deleteById(trackId: String)
}
