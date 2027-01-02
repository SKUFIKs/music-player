package app.music.extractor

import app.music.domain.AudioStreamOption
import app.music.domain.MusicRepository
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.ResolvedAudioStream
import app.music.domain.SettingsRepository
import app.music.domain.Track

/**
 * Routes search and audio playback exclusively through the HTTPS backend API.
 * No YouTube traffic or client-side proxy is used by the Android device.
 */
class BackendAudioSourceProvider(
    private val musicRepository: MusicRepository,
    private val settingsRepository: SettingsRepository,
) : AudioSourceProvider {

    override suspend fun searchSongs(query: String): List<Track> {
        val trimmed = query.trim()
        if (trimmed.isEmpty()) return emptyList()
        return musicRepository.searchTracks(trimmed)
    }

    override suspend fun resolveAudioSource(track: Track): ResolvedAudioStream {
        if (musicRepository.isTrackBlocked(track)) {
            throw blockedTrackException()
        }
        val baseUrl = settingsRepository.serverUrl().trimEnd('/')
        val trackId = track.id?.trim()?.takeIf(String::isNotEmpty)
        if (trackId != null) {
            return streamResult(
                url = "$baseUrl/api/v1/tracks/$trackId/stream",
                track = track,
            )
        }
        val existingVideoId = track.sources
            .firstOrNull {
                it.provider == PROVIDER_YT_MUSIC && it.externalId.isNotBlank()
            }
            ?.externalId
            ?.trim()
        if (!existingVideoId.isNullOrEmpty()) {
            return streamResult(
                url = "$baseUrl/api/v1/stream/$existingVideoId",
                track = track,
            )
        }

        // Deezer/graph items may have neither a canonical id nor a yt_music
        // source. Search by metadata on the backend and use the best ±20s
        // match; the controller then runs resolve-sync to bind its canonical id.
        val query = listOf(track.artist.trim(), track.title.trim())
            .filter(String::isNotEmpty)
            .joinToString(" ")
        if (query.isEmpty()) {
            throw AudioSourceException(
                "Не удалось определить источник трека для воспроизведения",
            )
        }
        val match = selectBestTrackMatch(track, musicRepository.searchTracks(query))
            ?: throw AudioSourceException(
                "Не удалось найти трек «${track.artist} — ${track.title}» в YouTube Music",
            )
        val videoId = match.sources
            .firstOrNull {
                it.provider == PROVIDER_YT_MUSIC && it.externalId.isNotBlank()
            }
            ?.externalId
            ?.trim()
            ?: throw AudioSourceException(
                "Не удалось определить источник трека для воспроизведения",
            )
        val resolvedTrack = match.copy(
            id = track.id?.takeIf(String::isNotBlank),
            album = track.album.ifBlank { match.album },
            coverUrl = match.coverUrl.ifBlank { track.coverUrl },
            likedAt = track.likedAt,
        )
        // Deezer metadata may only be matched to a YouTube Music candidate at
        // playback time. Re-check the matched identity so a disliked song or an
        // explicitly banned artist cannot leak through the match.
        if (musicRepository.isTrackBlocked(resolvedTrack)) {
            throw blockedTrackException()
        }
        return streamResult(
            url = "$baseUrl/api/v1/stream/$videoId",
            track = resolvedTrack,
        )
    }

    private fun streamResult(
        url: String,
        track: Track,
    ): ResolvedAudioStream {
        return ResolvedAudioStream(
            url = url,
            mimeType = null,
            bitrate = null,
            durationSec = track.durationSec.coerceAtLeast(0).toLong(),
            relatedTracks = emptyList(),
            resolvedTrack = track,
            candidates = listOf(AudioStreamOption(url = url)),
        )
    }

    private fun blockedTrackException(): AudioSourceException =
        AudioSourceException("Трек недоступен: он находится в чёрном списке")
}
