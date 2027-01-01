package app.music.data.local

import app.music.db.MusicDatabase
import app.music.domain.Track
import app.music.domain.TrackSource
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json

data class DownloadedTrackRecord(
    val trackKey: String,
    val trackId: String,
    val sourceKey: String,
    val track: Track,
    val filePath: String,
    val mimeType: String,
    val fileSizeBytes: Long,
    val downloadedAt: Long,
    val fromLikedCollection: Boolean,
)

interface DownloadedTracksStore {
    fun selectAll(): List<DownloadedTrackRecord>
    fun selectByTrackKey(trackKey: String): DownloadedTrackRecord?
    fun selectByTrackId(trackId: String): DownloadedTrackRecord?
    fun selectBySourceKey(sourceKey: String): DownloadedTrackRecord?
    fun upsert(record: DownloadedTrackRecord)
    fun updateLikedOwnership(trackKey: String, fromLikedCollection: Boolean)
    fun deleteByTrackKey(trackKey: String)
    fun deleteAll()
}

class SqlDelightDownloadedTracksStore(
    private val database: MusicDatabase,
    private val json: Json = Json { ignoreUnknownKeys = true },
) : DownloadedTracksStore {

    private val sourcesSerializer = ListSerializer(TrackSource.serializer())

    override fun selectAll(): List<DownloadedTrackRecord> =
        database.downloadedTrackQueries.selectAll().executeAsList().map(::toRecord)

    override fun selectByTrackKey(trackKey: String): DownloadedTrackRecord? =
        database.downloadedTrackQueries.selectByTrackKey(trackKey).executeAsOneOrNull()?.let(::toRecord)

    override fun selectByTrackId(trackId: String): DownloadedTrackRecord? =
        database.downloadedTrackQueries.selectByTrackId(trackId).executeAsOneOrNull()?.let(::toRecord)

    override fun selectBySourceKey(sourceKey: String): DownloadedTrackRecord? =
        database.downloadedTrackQueries.selectBySourceKey(sourceKey).executeAsOneOrNull()?.let(::toRecord)

    override fun upsert(record: DownloadedTrackRecord) {
        database.downloadedTrackQueries.upsert(
            trackKey = record.trackKey,
            trackId = record.trackId,
            sourceKey = record.sourceKey,
            artist = record.track.artist,
            title = record.track.title,
            album = record.track.album,
            durationSec = record.track.durationSec.toLong(),
            coverUrl = record.track.coverUrl,
            likedAt = record.track.likedAt,
            sourcesJson = json.encodeToString(sourcesSerializer, record.track.sources),
            filePath = record.filePath,
            mimeType = record.mimeType,
            fileSizeBytes = record.fileSizeBytes,
            downloadedAt = record.downloadedAt,
            fromLikedCollection = if (record.fromLikedCollection) 1L else 0L,
        )
    }

    override fun updateLikedOwnership(trackKey: String, fromLikedCollection: Boolean) {
        database.downloadedTrackQueries.updateLikedOwnership(
            fromLikedCollection = if (fromLikedCollection) 1L else 0L,
            trackKey = trackKey,
        )
    }

    override fun deleteByTrackKey(trackKey: String) {
        database.downloadedTrackQueries.deleteByTrackKey(trackKey)
    }

    override fun deleteAll() {
        database.downloadedTrackQueries.deleteAll()
    }

    private fun toRecord(row: app.music.db.Downloaded_tracks): DownloadedTrackRecord {
        val sources = try {
            json.decodeFromString(sourcesSerializer, row.sources_json)
        } catch (_: Exception) {
            emptyList()
        }
        return DownloadedTrackRecord(
            trackKey = row.track_key,
            trackId = row.track_id,
            sourceKey = row.source_key,
            track = Track(
                id = row.track_id.ifBlank { null },
                artist = row.artist,
                title = row.title,
                album = row.album,
                durationSec = row.duration_sec.toInt(),
                coverUrl = row.cover_url,
                sources = sources,
                likedAt = row.liked_at,
            ),
            filePath = row.file_path,
            mimeType = row.mime_type,
            fileSizeBytes = row.file_size_bytes,
            downloadedAt = row.downloaded_at,
            fromLikedCollection = row.from_liked_collection != 0L,
        )
    }
}
