package app.music.data.local

import app.music.db.MusicDatabase
import app.music.domain.Track
import app.music.domain.normalizeArtistId
import app.music.domain.normalizeSongKey
import kotlinx.datetime.Clock

/**
 * Local hard filter for disliked tracks, explicitly banned artists and
 * metadata-equivalent songs. Every entry is kept both in memory for fast wave
 * filtering and in SQLDelight so it survives process restarts.
 */
interface TrackBlacklist {
    fun addTrackId(trackId: String)
    fun addArtistId(artistId: String)
    fun addSongKey(songKey: String)
    fun isBlocked(track: Track): Boolean
    fun isBlocked(
        trackId: String? = null,
        artistId: String? = null,
        songKey: String? = null,
    ): Boolean

    fun blockTrack(track: Track) {
        track.id?.trim()?.takeIf(String::isNotEmpty)?.let(::addTrackId)
        normalizeSongKey(track.artist, track.title).takeIf(String::isNotEmpty)?.let(::addSongKey)
    }

    fun blockArtist(artistId: String) {
        normalizeArtistId(artistId).takeIf(String::isNotEmpty)?.let(::addArtistId)
    }
}

class InMemoryTrackBlacklist(
    trackIds: Collection<String> = emptyList(),
    artistIds: Collection<String> = emptyList(),
    songKeys: Collection<String> = emptyList(),
) : TrackBlacklist {
    private val blockedTrackIds = trackIds.map(String::trim).filter(String::isNotEmpty).toMutableSet()
    private val blockedArtistIds = artistIds.map(::normalizeArtistId).filter(String::isNotEmpty).toMutableSet()
    private val blockedSongKeys = songKeys.map(String::trim).filter(String::isNotEmpty).toMutableSet()

    override fun addTrackId(trackId: String) {
        trackId.trim().takeIf(String::isNotEmpty)?.let(blockedTrackIds::add)
    }

    override fun addArtistId(artistId: String) {
        normalizeArtistId(artistId).takeIf(String::isNotEmpty)?.let(blockedArtistIds::add)
    }

    override fun addSongKey(songKey: String) {
        songKey.trim().takeIf(String::isNotEmpty)?.let(blockedSongKeys::add)
    }

    override fun isBlocked(track: Track): Boolean = isBlocked(
        trackId = track.id?.trim()?.takeIf(String::isNotEmpty),
        artistId = normalizeArtistId(track.artist).takeIf(String::isNotEmpty),
        songKey = normalizeSongKey(track.artist, track.title).takeIf(String::isNotEmpty),
    )

    override fun isBlocked(
        trackId: String?,
        artistId: String?,
        songKey: String?,
    ): Boolean =
        (!trackId.isNullOrBlank() && trackId.trim() in blockedTrackIds) ||
            (!artistId.isNullOrBlank() &&
                normalizeArtistId(artistId) in blockedArtistIds) ||
            (!songKey.isNullOrBlank() && songKey.trim() in blockedSongKeys)
}

class SqlDelightTrackBlacklist(
    private val database: MusicDatabase,
) : TrackBlacklist {
    private val blockedTrackIds = mutableSetOf<String>()
    private val blockedArtistIds = mutableSetOf<String>()
    private val blockedSongKeys = mutableSetOf<String>()

    init {
        database.blacklistQueries.selectAll().executeAsList().forEach { row ->
            val value = row.entry_value.trim()
            if (value.isEmpty()) return@forEach
            when (row.entry_type) {
                TYPE_TRACK_ID -> blockedTrackIds += value
                TYPE_ARTIST_ID -> blockedArtistIds += normalizeArtistId(value)
                TYPE_SONG_KEY -> blockedSongKeys += value
            }
        }
    }

    override fun addTrackId(trackId: String) {
        val value = trackId.trim()
        if (value.isEmpty() || !blockedTrackIds.add(value)) return
        persist(TYPE_TRACK_ID, value)
    }

    override fun addArtistId(artistId: String) {
        val value = normalizeArtistId(artistId)
        if (value.isEmpty() || !blockedArtistIds.add(value)) return
        persist(TYPE_ARTIST_ID, value)
    }

    override fun addSongKey(songKey: String) {
        val value = songKey.trim()
        if (value.isEmpty() || !blockedSongKeys.add(value)) return
        persist(TYPE_SONG_KEY, value)
    }

    override fun isBlocked(track: Track): Boolean = isBlocked(
        trackId = track.id?.trim()?.takeIf(String::isNotEmpty),
        artistId = normalizeArtistId(track.artist).takeIf(String::isNotEmpty),
        songKey = normalizeSongKey(track.artist, track.title).takeIf(String::isNotEmpty),
    )

    override fun isBlocked(
        trackId: String?,
        artistId: String?,
        songKey: String?,
    ): Boolean =
        (!trackId.isNullOrBlank() && trackId.trim() in blockedTrackIds) ||
            (!artistId.isNullOrBlank() &&
                normalizeArtistId(artistId) in blockedArtistIds) ||
            (!songKey.isNullOrBlank() && songKey.trim() in blockedSongKeys)

    private fun persist(type: String, value: String) {
        database.blacklistQueries.insertEntry(
            entry_type = type,
            entry_value = value,
            created_at = Clock.System.now().toEpochMilliseconds(),
        )
    }

    private companion object {
        const val TYPE_TRACK_ID = "track_id"
        const val TYPE_ARTIST_ID = "artist_id"
        const val TYPE_SONG_KEY = "song_key"
    }
}
