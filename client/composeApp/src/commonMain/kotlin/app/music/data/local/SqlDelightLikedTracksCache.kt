package app.music.data.local

import app.music.db.MusicDatabase
import app.music.domain.Track
import app.music.domain.TrackSource
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json

class SqlDelightLikedTracksCache(
    private val database: MusicDatabase,
    private val json: Json = Json { ignoreUnknownKeys = true },
) : LikedTracksCache {

    private val sourcesSerializer = ListSerializer(TrackSource.serializer())

    override fun replaceAll(tracks: List<Track>) {
        database.transaction {
            database.cachedLikesQueries.deleteAll()
            upsertInternal(tracks)
        }
    }

    override fun upsertAll(tracks: List<Track>) {
        database.transaction {
            upsertInternal(tracks)
        }
    }

    private fun upsertInternal(tracks: List<Track>) {
        tracks.forEach { track ->
            if (track.id.isNullOrBlank()) return@forEach
            database.cachedLikesQueries.replaceTrack(
                track_id = track.id,
                artist = track.artist,
                title = track.title,
                album = track.album,
                duration_sec = track.durationSec.toLong(),
                cover_url = track.coverUrl,
                liked_at = track.likedAt.orEmpty(),
                sources_json = json.encodeToString(sourcesSerializer, track.sources),
            )
        }
    }

    override fun selectAll(): List<Track> =
        database.cachedLikesQueries
            .selectAll()
            .executeAsList()
            .map { row ->
                val sources = try {
                    json.decodeFromString(
                        sourcesSerializer,
                        row.sources_json,
                    )
                } catch (_: Exception) {
                    emptyList()
                }
                Track(
                    id = row.track_id,
                    artist = row.artist,
                    title = row.title,
                    album = row.album,
                    durationSec = row.duration_sec.toInt(),
                    coverUrl = row.cover_url,
                    sources = sources,
                    likedAt = row.liked_at.ifBlank { null },
                )
            }

    override fun deleteById(trackId: String) {
        database.cachedLikesQueries.deleteById(trackId)
    }
}
