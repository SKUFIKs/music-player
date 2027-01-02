package app.music.domain

import kotlinx.coroutines.flow.StateFlow

class ApiException(
    val statusCode: Int,
    val errorCode: String,
    override val message: String,
) : Exception(message)

class AuthenticationExpiredException(
    message: String = "Сессия истекла, войдите снова",
) : Exception(message)

interface SettingsRepository {
    fun serverUrl(): String
    fun setServerUrl(url: String)
    fun proxyConfig(): ProxyConfig
    fun setProxyConfig(config: ProxyConfig)

    fun language(): AppLanguage = AppLanguage.RUSSIAN
    fun setLanguage(language: AppLanguage) = Unit

    fun themeMode(): AppThemeMode = AppThemeMode.SYSTEM
    fun setThemeMode(mode: AppThemeMode) = Unit
}

interface AuthRepository {
    fun isLoggedIn(): Boolean
    suspend fun register(
        username: String,
        password: String,
        inviteCode: String,
        deviceName: String = "Android",
    ): User

    suspend fun login(
        username: String,
        password: String,
        deviceName: String = "Android",
    ): User

    suspend fun currentUser(): User
    suspend fun refreshSession(): Boolean
    fun logout()
}

interface MusicRepository {
    /**
     * Calls POST /tracks/resolve-sync and returns the track enriched with its
     * canonical backend id. The returned stream URL is never persisted.
     */
    suspend fun resolveAndSync(track: Track): Track

    /** Searches YouTube Music through the backend search endpoint. */
    suspend fun searchTracks(query: String): List<Track> = emptyList()

    suspend fun likedTracks(limit: Int = 50, offset: Int = 0): LibraryPage

    /**
     * Loads every liked track page for the optional offline copy of the
     * Liked Songs collection.
     */
    suspend fun allLikedTracks(): List<Track> {
        val collected = ArrayList<Track>()
        var offset = 0
        var total = Int.MAX_VALUE
        while (offset < total) {
            val page = likedTracks(limit = 100, offset = offset)
            if (page.items.isEmpty()) break
            collected += page.items
            total = page.total
            offset += page.items.size
        }
        return collected.distinctBy { it.id ?: it.playbackKey }
    }

    suspend fun cachedLikedTracks(): LibraryPage
    suspend fun setReaction(trackId: String, reaction: Int)

    suspend fun setReaction(trackId: String, reaction: Int, recommendationId: String?) =
        setReaction(trackId, reaction)

    suspend fun enqueueEvent(event: ListeningEvent)
    suspend fun flushPendingEvents(): Int

    /**
     * Returns true when the track (or its normalized artist/song metadata) is
     * present in the local blacklist. Default implementations keep existing
     * test/fake repositories source-compatible.
     */
    suspend fun isTrackBlocked(track: Track): Boolean = false

    /** Persists a disliked track locally so metadata variants cannot leak back. */
    suspend fun recordDislike(track: Track) = Unit

    /** Permanently excludes all tracks of the given artist. */
    suspend fun banArtist(artistId: String) = Unit

    suspend fun recommendationWave(limit: Int = 20): RecommendationWave =
        unsupportedStage3("recommendationWave")

    suspend fun recommendationWave(limit: Int, sessionId: String?): RecommendationWave =
        recommendationWave(limit)

    suspend fun submitRelatedTracks(trackId: String, items: List<RelatedTrack>) = Unit

    suspend fun playlists(): List<Playlist> = unsupportedStage3("playlists")
    suspend fun createPlaylist(title: String, isCollaborative: Boolean = false): Playlist =
        unsupportedStage3("createPlaylist")

    suspend fun playlist(id: String): Playlist = unsupportedStage3("playlist")
    suspend fun updatePlaylist(
        id: String,
        title: String? = null,
        isCollaborative: Boolean? = null,
    ): Playlist = unsupportedStage3("updatePlaylist")

    suspend fun deletePlaylist(id: String): Unit = unsupportedStage3("deletePlaylist")
    suspend fun addTrackToPlaylist(playlistId: String, trackId: String): Unit =
        unsupportedStage3("addTrackToPlaylist")

    suspend fun removeTrackFromPlaylist(playlistId: String, trackId: String): Unit =
        unsupportedStage3("removeTrackFromPlaylist")

    suspend fun lyrics(trackId: String): Lyrics = unsupportedStage3("lyrics")
}

interface AdminRepository {
    suspend fun overview(days: Int = 30): AdminOverview
    suspend fun invites(limit: Int = 20, offset: Int = 0): AdminInvitePage
    suspend fun createInvite(expiresInHours: Long): AdminInvite
}

interface AudioPlayerController {
    val state: StateFlow<PlaybackState>

    suspend fun play(track: Track, queue: List<Track> = listOf(track))

    suspend fun playQueue(items: List<QueueItem>, startIndex: Int = 0) {
        if (items.isEmpty()) return
        val index = startIndex.coerceIn(items.indices)
        play(items[index].track, items.map { it.track })
    }

    /**
     * Replaces the local queue while the current playback should stay intact
     * when its item is retained at the selected index. Controllers that cannot
     * update a queue in place fall back to starting the replacement queue.
     */
    suspend fun replaceQueue(items: List<QueueItem>, startIndex: Int = 0) {
        if (items.isEmpty()) return
        playQueue(items, startIndex)
    }

    suspend fun appendQueue(items: List<QueueItem>) = Unit
    fun togglePlayPause()
    suspend fun next()
    suspend fun previous()
    fun seekTo(positionMs: Long)
    suspend fun stop()

    /**
     * Enables or disables periodic UI progress polling. Playback itself keeps
     * running when the UI becomes inactive; only the polling loop is stopped.
     */
    fun setUiActive(active: Boolean)
    fun release()
}

private fun unsupportedStage3(operation: String): Nothing =
    throw UnsupportedOperationException("$operation is not implemented")
