package app.music.ui

import app.music.domain.AdminInvite
import app.music.domain.AdminOverview
import app.music.domain.AppLanguage
import app.music.domain.AppThemeMode
import app.music.domain.LyricLine
import app.music.domain.Lyrics
import app.music.domain.DownloadsState
import app.music.domain.PlaybackState
import app.music.domain.Playlist
import app.music.domain.ProxyType
import app.music.domain.RecommendationItem
import app.music.domain.Track
import app.music.domain.User
import app.music.domain.downloadKey
import app.music.domain.downloadSourceKey
import app.music.navigation.AppDestination

enum class AuthMode {
    LOGIN,
    REGISTER,
}

enum class LibraryTab {
    FAVORITES,
    PLAYLISTS,
}

sealed interface SessionUiState {
    data object Checking : SessionUiState
    data object LoggedOut : SessionUiState
    data class LoggedIn(val user: User) : SessionUiState
    data class RestoreError(val message: String) : SessionUiState
}

data class AuthFormUiState(
    val mode: AuthMode = AuthMode.LOGIN,
    val username: String = "",
    val password: String = "",
    val inviteCode: String = "",
    val isSubmitting: Boolean = false,
    val error: String? = null,
)

data class SettingsDraft(
    val serverUrl: String = DEFAULT_SERVER_URL,
    val proxyType: ProxyType = ProxyType.NONE,
    val proxyHost: String = "",
    val proxyPort: String = "",
    val proxyUsername: String = "",
    val proxyPassword: String = "",
)

data class SearchUiState(
    val query: String = "",
    val isLoading: Boolean = false,
    val hasSearched: Boolean = false,
    val results: List<Track> = emptyList(),
    val pendingLikeKeys: Set<String> = emptySet(),
    val error: String? = null,
)

data class FavoritesUiState(
    val items: List<Track> = emptyList(),
    val total: Int = 0,
    val isLoading: Boolean = false,
    val isRefreshing: Boolean = false,
    val hasLoaded: Boolean = false,
    val usingCache: Boolean = false,
    val error: String? = null,
)

data class WaveUiState(
    val isLoading: Boolean = false,
    val isActive: Boolean = false,
    val hasLoaded: Boolean = false,
    val batchId: String? = null,
    val sessionId: String? = null,
    val coldStart: Boolean = false,
    val items: List<RecommendationItem> = emptyList(),
    val current: RecommendationItem? = null,
    val upcoming: List<RecommendationItem> = emptyList(),
    val message: String? = null,
    val error: String? = null,
)

data class PlaylistsUiState(
    val items: List<Playlist> = emptyList(),
    val isLoading: Boolean = false,
    val hasLoaded: Boolean = false,
    val error: String? = null,
    val selectedPlaylist: Playlist? = null,
    val detailPlaylistId: String? = null,
    val isDetailLoading: Boolean = false,
    val detailError: String? = null,
    val createDialogOpen: Boolean = false,
    val createTitle: String = "",
    val createCollaborative: Boolean = false,
    val isCreating: Boolean = false,
    val createError: String? = null,
)

data class AddToPlaylistUiState(
    val isOpen: Boolean = false,
    val track: Track? = null,
    val playlists: List<Playlist> = emptyList(),
    val isLoading: Boolean = false,
    val error: String? = null,
    val addingPlaylistId: String? = null,
)

data class LyricsUiState(
    val isOpen: Boolean = false,
    val trackId: String? = null,
    val isLoading: Boolean = false,
    val lyrics: Lyrics? = null,
    val parsedLines: List<LyricLine> = emptyList(),
    val error: String? = null,
)

data class AdminUiState(
    val selectedDays: Int = 30,
    val overview: AdminOverview? = null,
    val isOverviewLoading: Boolean = false,
    val isOverviewRefreshing: Boolean = false,
    val overviewError: String? = null,
    val invites: List<AdminInvite> = emptyList(),
    val invitesTotal: Int = 0,
    val invitesOffset: Int = 0,
    val hasLoadedInvites: Boolean = false,
    val isInvitesLoading: Boolean = false,
    val isLoadingMoreInvites: Boolean = false,
    val invitesError: String? = null,
    val inviteDurationHours: Int = 72,
    val isCreatingInvite: Boolean = false,
    val createInviteError: String? = null,
    val createdInvite: AdminInvite? = null,
) {
    val hasMoreInvites: Boolean
        get() = hasLoadedInvites && invitesOffset < invitesTotal
}

val ADMIN_PERIOD_OPTIONS = listOf(7, 30, 90)
val ADMIN_INVITE_DURATION_OPTIONS = listOf(24, 72, 168, 720)

data class AppUiState(
    val language: AppLanguage = AppLanguage.RUSSIAN,
    val themeMode: AppThemeMode = AppThemeMode.SYSTEM,
    val session: SessionUiState = SessionUiState.Checking,
    val authNotice: String? = null,
    val authForm: AuthFormUiState = AuthFormUiState(),
    val settingsDraft: SettingsDraft = SettingsDraft(),
    val destination: AppDestination = AppDestination.WAVE,
    val libraryTab: LibraryTab = LibraryTab.FAVORITES,
    val playerExpanded: Boolean = false,
    val search: SearchUiState = SearchUiState(),
    val favorites: FavoritesUiState = FavoritesUiState(),
    val wave: WaveUiState = WaveUiState(),
    val playlists: PlaylistsUiState = PlaylistsUiState(),
    val addToPlaylist: AddToPlaylistUiState = AddToPlaylistUiState(),
    val lyrics: LyricsUiState = LyricsUiState(),
    val admin: AdminUiState = AdminUiState(),
    val downloads: DownloadsState = DownloadsState(),
    val playlistTrackKeys: Set<String> = emptySet(),
    val playback: PlaybackState = PlaybackState(),
    val reactions: Map<String, Int> = emptyMap(),
    val pendingReactionIds: Set<String> = emptySet(),
    val settingsMessage: String? = null,
    val settingsError: String? = null,
    val snackbarMessage: String? = null,
) {
    val currentUser: User?
        get() = (session as? SessionUiState.LoggedIn)?.user

    val isLoggedIn: Boolean
        get() = session is SessionUiState.LoggedIn

    val isAdmin: Boolean
        get() = currentUser?.role.equals("admin", ignoreCase = true)

    fun reactionFor(trackId: String?): Int = trackId?.let { reactions[it] } ?: 0

    fun isReactionPending(trackId: String?): Boolean =
        trackId != null && trackId in pendingReactionIds

    fun isTrackLiked(track: Track): Boolean {
        val trackId = track.id?.takeIf(String::isNotBlank)
        if (trackId != null) {
            return reactionFor(trackId) == 1
        }
        val sourceKey = track.downloadSourceKey
        val favorite = favorites.items.firstOrNull {
            it.downloadSourceKey == sourceKey
        }
        return favorite?.id?.takeIf(String::isNotBlank)?.let {
            reactionFor(it) == 1
        } == true
    }

    fun isTrackLikePending(track: Track): Boolean {
        if (track.downloadSourceKey in search.pendingLikeKeys) return true
        val trackId = track.id?.takeIf(String::isNotBlank)
        if (trackId != null && isReactionPending(trackId)) return true
        val sourceKey = track.downloadSourceKey
        val favorite = favorites.items.firstOrNull {
            it.downloadSourceKey == sourceKey
        }
        return favorite?.id?.let(::isReactionPending) == true
    }

    fun canDownloadTrack(track: Track): Boolean =
        isTrackLiked(track) ||
            track.downloadKey in playlistTrackKeys ||
            track.downloadSourceKey in playlistTrackKeys
}
