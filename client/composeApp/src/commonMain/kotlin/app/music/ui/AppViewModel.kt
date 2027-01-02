package app.music.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import app.music.domain.AdminRepository
import app.music.domain.AppLanguage
import app.music.domain.AppThemeMode
import app.music.domain.AuthenticationExpiredException
import app.music.domain.AudioPlayerController
import app.music.domain.AuthRepository
import app.music.domain.LibraryPage
import app.music.domain.Lyrics
import app.music.domain.MusicRepository
import app.music.domain.PlaybackState
import app.music.domain.PlaybackStatus
import app.music.domain.Playlist
import app.music.domain.ProxyType
import app.music.domain.QueueItem
import app.music.domain.RecommendationItem
import app.music.domain.SettingsRepository
import app.music.domain.Track
import app.music.domain.TrackDownloadManager
import app.music.domain.User
import app.music.domain.newRecommendationSessionId
import app.music.domain.downloadKey
import app.music.domain.downloadSourceKey
import app.music.domain.sameServerOrigin
import app.music.extractor.AudioSourceProvider
import app.music.lyrics.LrcParser
import app.music.navigation.AppDestination
import app.music.player.ConsecutiveSkipTracker
import app.music.player.PlaybackNavigationDispatcher
import app.music.player.PlaybackQueuePlanner
import app.music.player.PlaybackQueueShuffler
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlin.random.Random

class AppViewModel(
    private val authRepository: AuthRepository,
    private val settingsRepository: SettingsRepository,
    private val musicRepository: MusicRepository,
    private val audioSourceProvider: AudioSourceProvider,
    private val audioPlayerController: AudioPlayerController,
    private val trackDownloadManager: TrackDownloadManager,
    private val adminRepository: AdminRepository,
    private val random: Random = Random.Default,
) : ViewModel() {

    private val _uiState = MutableStateFlow(
        AppUiState(
            language = readLanguage(),
            themeMode = readThemeMode(),
            settingsDraft = readSettingsDraft(),
        ),
    )
    val uiState: StateFlow<AppUiState> = _uiState.asStateFlow()

    private var sessionJob: Job? = null
    private var searchJob: Job? = null
    private var favoritesJob: Job? = null
    private var waveJob: Job? = null
    private var waveLoadJob: Job? = null
    private var waveRetryJob: Job? = null
    private var playlistsJob: Job? = null
    private var playlistDetailJob: Job? = null
    private var addToPlaylistLoadJob: Job? = null
    private var addToPlaylistJob: Job? = null
    private var lyricsJob: Job? = null
    private var adminOverviewJob: Job? = null
    private var adminInvitesJob: Job? = null
    private var adminCreateInviteJob: Job? = null
    private val reactionJobs = mutableMapOf<String, Job>()
    private val waveExcludedTrackKeys = mutableSetOf<String>()
    private var waveContinuationBlocked = false
    private var waveBlockedPlaybackToken: String? = null
    private var waveLowYieldStreak = 0
    private val skipTracker = ConsecutiveSkipTracker()

    init {
        viewModelScope.launch {
            audioPlayerController.state.collect { playback ->
                val shouldRebuildTail = skipTracker.onPlayback(playback)
                _uiState.update { state ->
                    val updatedWave = if (state.wave.isActive) {
                        val playbackRecommendationId = playback.currentRecommendationId
                            ?: playback.queueItems.getOrNull(playback.currentIndex)?.recommendationId
                        val belongsToWave = playback.currentTrack == null ||
                            (
                                playbackRecommendationId != null &&
                                    state.wave.items.any {
                                        it.recommendationId == playbackRecommendationId
                                    }
                                )
                        if (belongsToWave) {
                            syncWaveState(state.wave, playback)
                        } else {
                            state.wave.copy(
                                isLoading = false,
                                isActive = false,
                                current = null,
                                upcoming = emptyList(),
                                message = null,
                                error = null,
                            )
                        }
                    } else {
                        state.wave
                    }
                    val lyrics = if (
                        state.lyrics.isOpen &&
                        state.lyrics.trackId != null &&
                        state.lyrics.trackId != playback.currentTrack?.id?.takeIf(String::isNotBlank)
                    ) {
                        LyricsUiState()
                    } else {
                        state.lyrics
                    }
                    state.copy(
                        playback = playback,
                        wave = updatedWave,
                        lyrics = lyrics,
                        playerExpanded = state.playerExpanded && playback.currentTrack != null,
                    )
                }
                if (shouldRebuildTail) {
                    rebuildWaveTail(advanceAfterLoad = false)
                } else {
                    maybeAutoContinueWave(playback)
                }
            }
        }

        viewModelScope.launch {
            trackDownloadManager.state.collect { downloads ->
                _uiState.update { it.copy(downloads = downloads) }
            }
        }

        PlaybackNavigationDispatcher.registerToggleLike {
            val state = _uiState.value
            val track = state.playback.currentTrack
            val trackId = track?.id?.takeIf(String::isNotBlank)
            if (track == null || trackId == null || trackId in state.pendingReactionIds) {
                false
            } else {
                onLike(track)
                true
            }
        }
        PlaybackNavigationDispatcher.registerDislikeAndSkip {
            dislikeAndSkipFromNotification()
        }
        viewModelScope.launch {
            _uiState.collect { state ->
                val trackId = state.playback.currentTrack
                    ?.id
                    ?.takeIf(String::isNotBlank)
                PlaybackNavigationDispatcher.updateLikeState(
                    liked = trackId != null && state.reactionFor(trackId) == 1,
                    disliked = trackId != null && state.reactionFor(trackId) == -1,
                    enabled = trackId != null && trackId !in state.pendingReactionIds,
                    trackId = trackId,
                    recommendationId = state.playback.currentRecommendationId
                        ?.takeIf(String::isNotBlank),
                    language = state.language,
                )
            }
        }

        val loggedIn = runCatching { authRepository.isLoggedIn() }.getOrDefault(false)
        if (loggedIn) {
            restoreSession()
        } else {
            _uiState.update { it.copy(session = SessionUiState.LoggedOut) }
        }
    }

    private fun readSettingsDraft(): SettingsDraft = runCatching {
        settingsDraftFrom(
            serverUrl = settingsRepository.serverUrl(),
            proxyConfig = settingsRepository.proxyConfig(),
        )
    }.getOrDefault(SettingsDraft())

    private fun readLanguage(): AppLanguage = runCatching {
        settingsRepository.language()
    }.getOrDefault(AppLanguage.RUSSIAN)

    private fun readThemeMode(): AppThemeMode = runCatching {
        settingsRepository.themeMode()
    }.getOrDefault(AppThemeMode.SYSTEM)

    private fun currentStrings(): AppStrings = stringsFor(_uiState.value.language)

    fun retrySession() {
        restoreSession()
    }

    private fun restoreSession() {
        sessionJob?.cancel()
        _uiState.update {
            it.copy(
                session = SessionUiState.Checking,
                authNotice = null,
                authForm = it.authForm.copy(isSubmitting = false, error = null),
            )
        }
        sessionJob = viewModelScope.launch {
            try {
                val user = authRepository.currentUser()
                _uiState.update {
                    it.copy(
                        session = SessionUiState.LoggedIn(user),
                        authNotice = null,
                        settingsDraft = readSettingsDraft(),
                    )
                }
                loadFavorites()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            session = SessionUiState.RestoreError(
                                errorMessageFor(
                                    error,
                                    currentStrings().messages.serverUnreachable,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun logoutFromRestoreError() {
        logout()
    }

    fun logout() {
        cancelFeatureJobs()
        resetTransientState()
        runCatching { authRepository.logout() }
        _uiState.update {
            it.copy(
                session = SessionUiState.LoggedOut,
                authNotice = null,
                authForm = AuthFormUiState(),
                settingsDraft = readSettingsDraft(),
            )
        }
        viewModelScope.launch {
            try {
                audioPlayerController.stop()
            } catch (error: CancellationException) {
                throw error
            } catch (_: Throwable) {
                // Playback is already unavailable after a local logout.
            }
        }
    }

    private fun handleSessionExpired(error: Throwable?) {
        cancelFeatureJobs()
        resetTransientState()
        runCatching { authRepository.logout() }
        val strings = currentStrings()
        val notice = if (error is AuthenticationExpiredException) {
            strings.messages.sessionExpired
        } else {
            error?.let {
                errorMessageFor(it, strings.messages.sessionExpired)
            } ?: strings.messages.sessionExpired
        }
        _uiState.update { state ->
            state.copy(
                session = SessionUiState.LoggedOut,
                authNotice = notice,
                authForm = AuthFormUiState(mode = state.authForm.mode),
            )
        }
        viewModelScope.launch {
            try {
                audioPlayerController.stop()
            } catch (error: CancellationException) {
                throw error
            } catch (_: Throwable) {
                // Session is already cleared; nothing else to clean up.
            }
        }
    }

    private fun cancelFeatureJobs() {
        sessionJob?.cancel()
        searchJob?.cancel()
        favoritesJob?.cancel()
        waveJob?.cancel()
        waveLoadJob?.cancel()
        waveRetryJob?.cancel()
        playlistsJob?.cancel()
        playlistDetailJob?.cancel()
        addToPlaylistLoadJob?.cancel()
        addToPlaylistJob?.cancel()
        lyricsJob?.cancel()
        adminOverviewJob?.cancel()
        adminInvitesJob?.cancel()
        adminCreateInviteJob?.cancel()
        reactionJobs.values.forEach { it.cancel() }
        reactionJobs.clear()
    }

    private fun resetTransientState() {
        waveExcludedTrackKeys.clear()
        waveContinuationBlocked = false
        waveBlockedPlaybackToken = null
        waveLowYieldStreak = 0
        skipTracker.reset()
        _uiState.update { state ->
            state.copy(
                destination = AppDestination.WAVE,
                libraryTab = LibraryTab.FAVORITES,
                playerExpanded = false,
                search = SearchUiState(),
                favorites = FavoritesUiState(),
                wave = WaveUiState(),
                playlists = PlaylistsUiState(),
                addToPlaylist = AddToPlaylistUiState(),
                lyrics = LyricsUiState(),
                admin = AdminUiState(),
                reactions = emptyMap(),
                pendingReactionIds = emptySet(),
                playlistTrackKeys = emptySet(),
                settingsMessage = null,
                settingsError = null,
                snackbarMessage = null,
            )
        }
    }

    fun onAuthModeChange(mode: AuthMode) {
        _uiState.update { state ->
            state.copy(
                authForm = state.authForm.copy(
                    mode = mode,
                    error = null,
                ),
            )
        }
    }

    fun onAuthUsernameChange(value: String) {
        _uiState.update { state ->
            state.copy(authForm = state.authForm.copy(username = value, error = null))
        }
    }

    fun onAuthPasswordChange(value: String) {
        _uiState.update { state ->
            state.copy(authForm = state.authForm.copy(password = value, error = null))
        }
    }

    fun onAuthInviteCodeChange(value: String) {
        _uiState.update { state ->
            state.copy(authForm = state.authForm.copy(inviteCode = value, error = null))
        }
    }

    fun submitAuth() {
        val state = _uiState.value
        val form = state.authForm
        if (form.isSubmitting) return
        val strings = stringsFor(state.language)

        val authError = validateAuthInput(
            mode = form.mode,
            username = form.username,
            password = form.password,
            inviteCode = form.inviteCode,
            strings = strings,
        )
        if (authError != null) {
            _uiState.update { it.copy(authForm = it.authForm.copy(error = authError)) }
            return
        }

        val settingsError = validateSettingsDraft(state.settingsDraft, strings)
        if (settingsError != null) {
            _uiState.update { it.copy(authForm = it.authForm.copy(error = settingsError)) }
            return
        }

        val normalizedUrl = normalizeServerUrl(state.settingsDraft.serverUrl)
        val proxyConfig = buildProxyConfig(state.settingsDraft)
        try {
            settingsRepository.setServerUrl(normalizedUrl)
            settingsRepository.setProxyConfig(proxyConfig)
        } catch (error: Throwable) {
            _uiState.update {
                it.copy(
                    authForm = it.authForm.copy(
                        error = strings.messages.connectionSaveFailed(
                            errorMessageFor(error, strings.validation.requestFailed),
                        ),
                    ),
                )
            }
            return
        }

        _uiState.update {
            it.copy(
                authNotice = null,
                authForm = form.copy(isSubmitting = true, error = null),
                settingsDraft = it.settingsDraft.copy(serverUrl = normalizedUrl),
            )
        }

        viewModelScope.launch {
            try {
                val user = if (form.mode == AuthMode.REGISTER) {
                    authRepository.register(
                        username = form.username.trim(),
                        password = form.password,
                        inviteCode = form.inviteCode.trim(),
                    )
                } else {
                    authRepository.login(
                        username = form.username.trim(),
                        password = form.password,
                    )
                }
                handleAuthenticated(user)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                _uiState.update {
                    it.copy(
                        authForm = it.authForm.copy(
                            isSubmitting = false,
                            error = errorMessageFor(
                                error,
                                strings.messages.loginFailed,
                            ),
                        ),
                    )
                }
            }
        }
    }

    private fun handleAuthenticated(user: User) {
        _uiState.update { state ->
            state.copy(
                session = SessionUiState.LoggedIn(user),
                authNotice = null,
                authForm = AuthFormUiState(
                    mode = state.authForm.mode,
                    username = state.authForm.username.trim(),
                ),
                destination = AppDestination.WAVE,
                settingsMessage = null,
                settingsError = null,
                snackbarMessage = null,
            )
        }
        loadFavorites()
    }

    fun onServerUrlChange(value: String) {
        updateSettingsDraft { it.copy(serverUrl = value) }
    }

    fun onProxyTypeChange(type: ProxyType) {
        updateSettingsDraft { draft ->
            val port = if (draft.proxyPort.isBlank()) defaultPortFor(type) else draft.proxyPort
            draft.copy(proxyType = type, proxyPort = port)
        }
    }

    fun onProxyHostChange(value: String) {
        updateSettingsDraft { it.copy(proxyHost = value) }
    }

    fun onProxyPortChange(value: String) {
        updateSettingsDraft { it.copy(proxyPort = value.filter(Char::isDigit).take(5)) }
    }

    fun onProxyUsernameChange(value: String) {
        updateSettingsDraft { it.copy(proxyUsername = value) }
    }

    fun onProxyPasswordChange(value: String) {
        updateSettingsDraft { it.copy(proxyPassword = value) }
    }

    private fun updateSettingsDraft(transform: (SettingsDraft) -> SettingsDraft) {
        _uiState.update { state ->
            state.copy(
                settingsDraft = transform(state.settingsDraft),
                settingsMessage = null,
                settingsError = null,
                authForm = if (state.session is SessionUiState.LoggedOut) {
                    state.authForm.copy(error = null)
                } else {
                    state.authForm
                },
            )
        }
    }

    fun saveSettings() {
        val draft = _uiState.value.settingsDraft
        val strings = currentStrings()
        val validationError = validateSettingsDraft(draft, strings)
        if (validationError != null) {
            _uiState.update {
                it.copy(settingsMessage = null, settingsError = validationError)
            }
            return
        }

        val normalizedUrl = normalizeServerUrl(draft.serverUrl)
        val previousUrl = settingsRepository.serverUrl()
        val serverOriginChanged = !sameServerOrigin(previousUrl, normalizedUrl)
        try {
            settingsRepository.setServerUrl(normalizedUrl)
            settingsRepository.setProxyConfig(buildProxyConfig(draft))
        } catch (error: Throwable) {
            _uiState.update {
                it.copy(
                    settingsMessage = null,
                    settingsError = strings.messages.settingsSaveFailed(
                        errorMessageFor(error, strings.validation.requestFailed),
                    ),
                )
            }
            return
        }

        if (serverOriginChanged) {
            handleServerOriginChanged()
            return
        }

        _uiState.update {
            it.copy(
                settingsDraft = it.settingsDraft.copy(serverUrl = normalizedUrl),
                settingsMessage = strings.messages.settingsSaved,
                settingsError = null,
            )
        }
    }

    fun selectLanguage(language: AppLanguage) {
        if (_uiState.value.language == language) return
        runCatching { settingsRepository.setLanguage(language) }
        _uiState.update { state ->
            state.copy(
                language = language,
                authNotice = null,
                authForm = state.authForm.copy(error = null),
                settingsMessage = null,
                settingsError = null,
                snackbarMessage = null,
            )
        }
    }

    fun selectThemeMode(mode: AppThemeMode) {
        if (_uiState.value.themeMode == mode) return
        runCatching { settingsRepository.setThemeMode(mode) }
        _uiState.update { it.copy(themeMode = mode) }
    }

    private fun handleServerOriginChanged() {
        cancelFeatureJobs()
        resetTransientState()
        runCatching { authRepository.logout() }
        _uiState.update { state ->
            state.copy(
                session = SessionUiState.LoggedOut,
                authNotice = stringsFor(state.language).messages.serverChanged,
                authForm = AuthFormUiState(),
                settingsDraft = readSettingsDraft(),
                settingsMessage = null,
                settingsError = null,
            )
        }
        viewModelScope.launch {
            try {
                audioPlayerController.stop()
            } catch (error: CancellationException) {
                throw error
            } catch (_: Throwable) {
                // Playback is already stopped after a security-driven logout.
            }
        }
    }

    fun selectDestination(destination: AppDestination) {
        if (destination == AppDestination.ADMIN && !_uiState.value.isAdmin) return
        _uiState.update { it.copy(destination = destination) }
        when (destination) {
            AppDestination.LIBRARY -> {
                when (_uiState.value.libraryTab) {
                    LibraryTab.FAVORITES -> loadFavorites()
                    LibraryTab.PLAYLISTS -> loadPlaylists()
                }
            }
            AppDestination.ADMIN -> {
                val admin = _uiState.value.admin
                if (admin.overview == null && !admin.isOverviewLoading) {
                    loadAdminOverview(force = false)
                }
                if (!admin.hasLoadedInvites && !admin.isInvitesLoading) {
                    loadAdminInvites(force = false)
                }
            }
            else -> Unit
        }
    }

    fun selectAdminPeriod(days: Int) {
        if (!_uiState.value.isAdmin) return
        if (days !in ADMIN_PERIOD_OPTIONS) return
        adminOverviewJob?.cancel()
        _uiState.update { state ->
            state.copy(
                admin = state.admin.copy(
                    selectedDays = days,
                    overview = null,
                    isOverviewLoading = false,
                    isOverviewRefreshing = false,
                    overviewError = null,
                ),
            )
        }
        loadAdminOverview(force = true)
    }

    fun refreshAdmin() {
        if (!_uiState.value.isAdmin) return
        loadAdminOverview(force = true)
        loadAdminInvites(force = true)
    }

    fun retryAdminOverview() {
        if (!_uiState.value.isAdmin) return
        loadAdminOverview(force = true)
    }

    fun retryAdminInvites() {
        if (!_uiState.value.isAdmin) return
        loadAdminInvites(force = true)
    }

    private fun loadAdminOverview(force: Boolean) {
        val state = _uiState.value
        if (!state.isAdmin) return
        val admin = state.admin
        if (!force && admin.overview != null) return
        if (!force && adminOverviewJob?.isActive == true) return
        val requestedDays = admin.selectedDays
        adminOverviewJob?.cancel()
        val hasExisting = admin.overview != null
        _uiState.update { current ->
            current.copy(
                admin = current.admin.copy(
                    isOverviewLoading = !hasExisting,
                    isOverviewRefreshing = hasExisting,
                    overviewError = null,
                ),
            )
        }
        adminOverviewJob = viewModelScope.launch {
            try {
                val overview = adminRepository.overview(requestedDays)
                _uiState.update { current ->
                    if (current.admin.selectedDays != requestedDays) {
                        current
                    } else {
                        current.copy(
                            admin = current.admin.copy(
                                overview = overview,
                                isOverviewLoading = false,
                                isOverviewRefreshing = false,
                                overviewError = null,
                            ),
                        )
                    }
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { current ->
                        if (current.admin.selectedDays != requestedDays) {
                            current
                        } else {
                            current.copy(
                                admin = current.admin.copy(
                                    isOverviewLoading = false,
                                    isOverviewRefreshing = false,
                                    overviewError = errorMessageFor(
                                        error,
                                        currentStrings().messages.adminStatsLoadFailed,
                                    ),
                                ),
                            )
                        }
                    }
                }
            }
        }
    }

    private fun loadAdminInvites(force: Boolean) {
        val state = _uiState.value
        if (!state.isAdmin) return
        val admin = state.admin
        if (!force && admin.hasLoadedInvites) return
        if (!force && adminInvitesJob?.isActive == true) return
        adminInvitesJob?.cancel()
        _uiState.update { current ->
            current.copy(
                admin = current.admin.copy(
                    isInvitesLoading = true,
                    isLoadingMoreInvites = false,
                    invitesError = null,
                ),
            )
        }
        adminInvitesJob = viewModelScope.launch {
            try {
                val page = adminRepository.invites(limit = ADMIN_INVITES_PAGE_SIZE, offset = 0)
                _uiState.update { current ->
                    current.copy(
                        admin = current.admin.copy(
                            invites = page.items.distinctBy { it.code },
                            invitesTotal = page.total,
                            invitesOffset = page.items.size.coerceAtMost(page.total.coerceAtLeast(0)),
                            hasLoadedInvites = true,
                            isInvitesLoading = false,
                            isLoadingMoreInvites = false,
                            invitesError = null,
                        ),
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { current ->
                        current.copy(
                            admin = current.admin.copy(
                                isInvitesLoading = false,
                                invitesError = errorMessageFor(
                                    error,
                                    currentStrings().messages.adminInvitesLoadFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun loadMoreAdminInvites() {
        val state = _uiState.value
        if (!state.isAdmin) return
        val admin = state.admin
        if (admin.isInvitesLoading || admin.isLoadingMoreInvites) return
        if (!admin.hasLoadedInvites) return
        if (!admin.hasMoreInvites) return
        val offset = admin.invitesOffset
        _uiState.update { current ->
            current.copy(
                admin = current.admin.copy(
                    isLoadingMoreInvites = true,
                    invitesError = null,
                ),
            )
        }
        adminInvitesJob = viewModelScope.launch {
            try {
                val page = adminRepository.invites(
                    limit = ADMIN_INVITES_PAGE_SIZE,
                    offset = offset,
                )
                _uiState.update { current ->
                    val existing = current.admin.invites
                    val knownCodes = existing.mapTo(HashSet()) { it.code }
                    val appended = existing + page.items.filter { knownCodes.add(it.code) }
                    current.copy(
                        admin = current.admin.copy(
                            invites = appended,
                            invitesTotal = page.total,
                            invitesOffset = (offset + page.items.size)
                                .coerceAtMost(page.total.coerceAtLeast(0)),
                            isLoadingMoreInvites = false,
                            invitesError = null,
                        ),
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { current ->
                        current.copy(
                            admin = current.admin.copy(
                                isLoadingMoreInvites = false,
                                invitesError = errorMessageFor(
                                    error,
                                    currentStrings().messages.adminInvitesLoadFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun onInviteDurationHoursChange(hours: Int) {
        if (hours <= 0) return
        _uiState.update { state ->
            state.copy(
                admin = state.admin.copy(
                    inviteDurationHours = hours,
                    createInviteError = null,
                ),
            )
        }
    }

    fun createInvite() {
        val state = _uiState.value
        if (!state.isAdmin) return
        val strings = stringsFor(state.language)
        val admin = state.admin
        if (admin.isCreatingInvite) return
        val hours = admin.inviteDurationHours
        if (hours <= 0) {
            _uiState.update { current ->
                current.copy(
                    admin = current.admin.copy(
                        createInviteError = strings.messages.adminInvalidInviteDuration,
                        createdInvite = null,
                    ),
                )
            }
            return
        }
        val creatorUsername = state.currentUser?.username.orEmpty()
        adminCreateInviteJob?.cancel()
        _uiState.update { current ->
            current.copy(
                admin = current.admin.copy(
                    isCreatingInvite = true,
                    createInviteError = null,
                    createdInvite = null,
                ),
            )
        }
        adminCreateInviteJob = viewModelScope.launch {
            try {
                val invite = adminRepository.createInvite(hours.toLong())
                _uiState.update { current ->
                    current.copy(
                        admin = current.admin.copy(
                            isCreatingInvite = false,
                            createInviteError = null,
                            createdInvite = invite.copy(
                                createdByUsername = invite.createdByUsername.ifBlank {
                                    creatorUsername
                                },
                            ),
                        ),
                    )
                }
                loadAdminInvites(force = true)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { current ->
                        current.copy(
                            admin = current.admin.copy(
                                isCreatingInvite = false,
                                createInviteError = errorMessageFor(
                                    error,
                                    currentStrings().messages.adminInviteCreateFailed,
                                ),
                                createdInvite = null,
                            ),
                        )
                    }
                }
            }
        }
    }

    fun dismissCreatedInvite() {
        _uiState.update { state ->
            state.copy(admin = state.admin.copy(createdInvite = null))
        }
    }

    fun selectLibraryTab(tab: LibraryTab) {
        _uiState.update { it.copy(libraryTab = tab) }
        when (tab) {
            LibraryTab.FAVORITES -> loadFavorites()
            LibraryTab.PLAYLISTS -> loadPlaylists()
        }
    }

    fun onSearchQueryChange(value: String) {
        _uiState.update { state ->
            val hadError = state.search.error != null
            state.copy(
                search = state.search.copy(
                    query = value,
                    error = null,
                    hasSearched = if (hadError) false else state.search.hasSearched,
                    results = if (hadError) emptyList() else state.search.results,
                ),
            )
        }
    }

    fun submitSearch() {
        val query = _uiState.value.search.query.trim()
        val strings = currentStrings()
        searchJob?.cancel()
        if (query.isEmpty()) {
            _uiState.update { state ->
                state.copy(
                    search = state.search.copy(
                        isLoading = false,
                        hasSearched = false,
                        results = emptyList(),
                        error = strings.messages.searchEmptyQuery,
                    ),
                )
            }
            return
        }

        _uiState.update { state ->
            state.copy(
                search = state.search.copy(
                    query = query,
                    isLoading = true,
                    hasSearched = true,
                    results = emptyList(),
                    error = null,
                ),
            )
        }
        searchJob = viewModelScope.launch {
            try {
                val results = audioSourceProvider.searchSongs(query)
                _uiState.update { state ->
                    state.copy(
                        search = state.search.copy(
                            isLoading = false,
                            hasSearched = true,
                            results = results,
                            error = null,
                        ),
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { state ->
                        state.copy(
                            search = state.search.copy(
                                isLoading = false,
                                hasSearched = true,
                                results = emptyList(),
                                error = errorMessageFor(
                                    error,
                                    currentStrings().messages.searchFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun onWavePrimaryClick() {
        val state = _uiState.value
        val playback = state.playback
        if (!state.wave.isActive && state.wave.isLoading) return
        val currentRecommendationId = playback.currentRecommendationId
            ?: playback.queueItems.getOrNull(playback.currentIndex)?.recommendationId
        val belongsToWave = currentRecommendationId != null &&
            state.wave.items.any { it.recommendationId == currentRecommendationId }
        if (state.wave.isActive && playback.currentTrack != null && belongsToWave) {
            when (playback.status) {
                PlaybackStatus.PLAYING,
                PlaybackStatus.PAUSED,
                PlaybackStatus.LOADING,
                -> togglePlayPause()

                PlaybackStatus.ENDED,
                PlaybackStatus.ERROR,
                PlaybackStatus.IDLE,
                -> startWave()
            }
        } else {
            startWave()
        }
    }

    fun retryWave() {
        val state = _uiState.value
        if (state.wave.isActive && state.wave.items.isNotEmpty()) {
            waveRetryJob?.cancel()
            waveRetryJob = null
            waveContinuationBlocked = false
            waveBlockedPlaybackToken = null
            waveLowYieldStreak = 0
            launchWaveBatch(
                auto = false,
                advanceIfEnded = state.playback.status == PlaybackStatus.ENDED,
            )
        } else {
            startWave()
        }
    }

    fun startWave() {
        waveJob?.cancel()
        waveLoadJob?.cancel()
        waveRetryJob?.cancel()
        waveRetryJob = null
        waveExcludedTrackKeys.clear()
        waveContinuationBlocked = false
        waveBlockedPlaybackToken = null
        waveLowYieldStreak = 0
        skipTracker.reset()
        val sessionId = newRecommendationSessionId()
        _uiState.update {
            it.copy(wave = WaveUiState(isLoading = true, sessionId = sessionId))
        }
        waveJob = viewModelScope.launch {
            try {
                var resolvedSessionId = sessionId
                var batchId: String? = null
                var coldStart = false
                val collected = ArrayList<RecommendationItem>()
                val existingKeys = mutableSetOf<String>()
                val existingRecommendationIds = mutableSetOf<String>()
                var attempts = 0
                while (true) {
                    if (attempts > 0) {
                        delay(WAVE_RETRY_DELAY_MS)
                    }
                    val fetch = requestWaveBatchOnce(
                        sessionId = resolvedSessionId,
                        existingKeys = existingKeys,
                        existingRecommendationIds = existingRecommendationIds,
                    )
                    attempts++
                    fetch.sessionId?.let { resolvedSessionId = it }
                    fetch.batchId?.let { batchId = it }
                    coldStart = coldStart || fetch.coldStart
                    collected += fetch.acceptedItems
                    if (fetch.acceptedItems.isNotEmpty()) break
                    if (attempts >= 1 + MAX_WAVE_LOW_YIELD_RETRIES) break
                }
                val items = collected
                if (items.isEmpty()) {
                    _uiState.update {
                        it.copy(
                            wave = WaveUiState(
                                isLoading = false,
                                hasLoaded = true,
                                batchId = batchId,
                                sessionId = resolvedSessionId,
                                coldStart = coldStart,
                                message = currentStrings().messages.waveNoTracks,
                            ),
                        )
                    }
                    return@launch
                }
                val coldMessage = if (coldStart) currentStrings().messages.coldStartNotice else null
                _uiState.update {
                    it.copy(
                        wave = WaveUiState(
                            isLoading = true,
                            isActive = true,
                            hasLoaded = true,
                            batchId = batchId,
                            sessionId = resolvedSessionId,
                            coldStart = coldStart,
                            items = items,
                            current = items.first(),
                            upcoming = items.drop(1),
                            message = coldMessage,
                        ),
                    )
                }
                skipTracker.reset()
                audioPlayerController.playQueue(
                    items.map { QueueItem(it.track, it.recommendationId) },
                    startIndex = 0,
                )
                val latestPlayback = audioPlayerController.state.value
                _uiState.update { state ->
                    state.copy(
                        playback = latestPlayback,
                        wave = syncWaveState(
                            state.wave.copy(isLoading = false, error = null),
                            latestPlayback,
                        ),
                    )
                }
                handleLowYieldAfterBatch(
                    acceptedCount = items.size,
                    priorLowYieldStreak = attempts,
                )
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            wave = WaveUiState(
                                isLoading = false,
                                hasLoaded = true,
                                error = errorMessageFor(
                                    error,
                                    currentStrings().messages.waveStartFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    private fun maybeAutoContinueWave(playback: PlaybackState) {
        val state = _uiState.value
        val wave = state.wave
        if (!wave.isActive || wave.isLoading) return
        if (waveLoadJob?.isActive == true) return
        if (waveRetryJob?.isActive == true) return
        val playbackToken = wavePlaybackToken(playback)
        if (waveContinuationBlocked) {
            if (waveBlockedPlaybackToken == playbackToken) return
            waveContinuationBlocked = false
            waveBlockedPlaybackToken = null
            waveLowYieldStreak = 0
        }
        val remaining = remainingQueueCount(playback)
        if (remaining <= WAVE_PREFETCH_THRESHOLD || playback.status == PlaybackStatus.ENDED) {
            launchWaveBatch(
                auto = true,
                advanceIfEnded = playback.status == PlaybackStatus.ENDED,
            )
        }
    }

    private fun launchWaveBatch(auto: Boolean, advanceIfEnded: Boolean) {
        if (!_uiState.value.wave.isActive) return
        if (_uiState.value.wave.isLoading) return
        if (waveLoadJob?.isActive == true) return
        if (auto && (waveContinuationBlocked || waveRetryJob?.isActive == true)) return
        _uiState.update { state ->
            state.copy(wave = state.wave.copy(isLoading = true, error = null))
        }
        waveLoadJob = viewModelScope.launch {
            loadWaveBatch(auto = auto, advanceIfEnded = advanceIfEnded)
        }
    }

    private suspend fun loadWaveBatch(auto: Boolean, advanceIfEnded: Boolean): Boolean {
        val sessionId = _uiState.value.wave.sessionId
            ?.takeIf(String::isNotBlank)
            ?: newRecommendationSessionId()
        if (_uiState.value.wave.sessionId.isNullOrBlank()) {
            _uiState.update { state ->
                state.copy(wave = state.wave.copy(sessionId = sessionId))
            }
        }
        if (!_uiState.value.wave.isLoading) {
            _uiState.update { state ->
                state.copy(wave = state.wave.copy(isLoading = true, error = null))
            }
        }
        return try {
            val snapshot = _uiState.value
            val existingKeys = mutableSetOf<String>()
            snapshot.playback.queueItems.forEach { existingKeys += it.track.playbackKey }
            snapshot.wave.upcoming.forEach { existingKeys += it.track.playbackKey }
            snapshot.wave.items.forEach { existingKeys += it.track.playbackKey }
            val existingRecommendationIds = mutableSetOf<String>()
            snapshot.playback.queueItems
                .mapNotNull { it.recommendationId?.takeIf(String::isNotBlank) }
                .forEach(existingRecommendationIds::add)
            snapshot.wave.upcoming.forEach { existingRecommendationIds += it.recommendationId }
            snapshot.wave.items.forEach { existingRecommendationIds += it.recommendationId }

            val fetch = requestWaveBatchOnce(
                sessionId = sessionId,
                existingKeys = existingKeys,
                existingRecommendationIds = existingRecommendationIds,
            )
            val resolvedSessionId = fetch.sessionId ?: sessionId
            val accepted = fetch.acceptedItems

            if (accepted.isEmpty()) {
                _uiState.update { state ->
                    state.copy(
                        wave = state.wave.copy(
                            isLoading = false,
                            hasLoaded = true,
                            batchId = fetch.batchId ?: state.wave.batchId,
                            sessionId = resolvedSessionId,
                            coldStart = state.wave.coldStart || fetch.coldStart,
                            error = null,
                            message = currentStrings().messages.waveNoNew,
                        ),
                    )
                }
                handleLowYieldAfterBatch(acceptedCount = 0)
                return false
            }

            val acceptedItems = accepted
            val queueItems = acceptedItems.map { QueueItem(it.track, it.recommendationId) }
            val coldMessage = if (fetch.coldStart) {
                currentStrings().messages.coldStartNotice
            } else {
                null
            }
            _uiState.update { state ->
                state.copy(
                    wave = state.wave.copy(
                        isLoading = true,
                        hasLoaded = true,
                        batchId = fetch.batchId ?: state.wave.batchId,
                        sessionId = resolvedSessionId,
                        coldStart = state.wave.coldStart || fetch.coldStart,
                        items = state.wave.items + acceptedItems,
                        message = if (state.wave.coldStart || fetch.coldStart) {
                            state.wave.message ?: coldMessage
                        } else {
                            null
                        },
                        error = null,
                    ),
                )
            }

            val beforePlayback = audioPlayerController.state.value
            val queueWasEmpty = beforePlayback.currentTrack == null ||
                (beforePlayback.queueItems.isEmpty() && beforePlayback.queue.isEmpty())
            if (queueWasEmpty) {
                skipTracker.reset()
                audioPlayerController.playQueue(queueItems, startIndex = 0)
            } else {
                audioPlayerController.appendQueue(queueItems)
                if (advanceIfEnded && beforePlayback.status == PlaybackStatus.ENDED) {
                    skipTracker.reset()
                    audioPlayerController.next()
                }
            }

            val latestPlayback = audioPlayerController.state.value
            _uiState.update { state ->
                state.copy(
                    playback = latestPlayback,
                    wave = syncWaveState(
                        state.wave.copy(isLoading = false, error = null),
                        latestPlayback,
                    ),
                )
            }
            handleLowYieldAfterBatch(acceptedCount = acceptedItems.size)
            true
        } catch (error: CancellationException) {
            throw error
        } catch (error: Throwable) {
            if (isAuthenticationExpired(error)) {
                handleSessionExpired(error)
            } else {
                blockWaveAutoContinuation(audioPlayerController.state.value)
                _uiState.update { state ->
                    state.copy(
                        wave = state.wave.copy(
                            isLoading = false,
                            error = errorMessageFor(
                                error,
                                currentStrings().messages.waveContinueFailed,
                            ),
                        ),
                    )
                }
            }
            false
        }
    }

    private suspend fun requestWaveBatchOnce(
        sessionId: String,
        existingKeys: MutableSet<String>,
        existingRecommendationIds: MutableSet<String>,
    ): WaveBatchFetch {
        safeFlushPendingEvents()
        val response = musicRepository.recommendationWave(WAVE_BATCH_SIZE, sessionId)
        val accepted = ArrayList<RecommendationItem>()
        for (item in response.items) {
            if (item.recommendationId.isBlank()) continue
            val key = item.track.playbackKey
            if (key in waveExcludedTrackKeys ||
                key in existingKeys ||
                item.recommendationId in existingRecommendationIds
            ) {
                continue
            }
            if (musicRepository.isTrackBlocked(item.track)) {
                waveExcludedTrackKeys += key
                continue
            }
            existingKeys += key
            existingRecommendationIds += item.recommendationId
            accepted += item
        }
        return WaveBatchFetch(
            batchId = response.batchId.takeIf(String::isNotBlank),
            sessionId = response.sessionId?.takeIf(String::isNotBlank),
            coldStart = response.coldStart,
            acceptedItems = accepted,
        )
    }

    private suspend fun safeFlushPendingEvents() {
        try {
            musicRepository.flushPendingEvents()
        } catch (error: CancellationException) {
            throw error
        } catch (_: Throwable) {
            // Telemetry delivery is best-effort and must not block a fresh wave.
        }
    }

    private fun handleLowYieldAfterBatch(
        acceptedCount: Int,
        priorLowYieldStreak: Int? = null,
    ) {
        if (acceptedCount >= MIN_WAVE_BATCH_VALID_ITEMS) {
            waveLowYieldStreak = 0
            waveRetryJob?.cancel()
            waveRetryJob = null
            waveContinuationBlocked = false
            waveBlockedPlaybackToken = null
            return
        }
        waveLowYieldStreak = priorLowYieldStreak ?: (waveLowYieldStreak + 1)
        if (waveLowYieldStreak <= MAX_WAVE_LOW_YIELD_RETRIES) {
            scheduleWaveRetry()
        } else {
            waveRetryJob?.cancel()
            waveRetryJob = null
            blockWaveAutoContinuation(audioPlayerController.state.value)
        }
    }

    private fun scheduleWaveRetry() {
        if (!_uiState.value.wave.isActive) return
        waveRetryJob?.cancel()
        blockWaveAutoContinuation(audioPlayerController.state.value)
        waveRetryJob = viewModelScope.launch {
            delay(WAVE_RETRY_DELAY_MS)
            waveRetryJob = null
            if (!_uiState.value.wave.isActive) return@launch
            if (waveLoadJob?.isActive == true) return@launch
            _uiState.update { state ->
                state.copy(wave = state.wave.copy(isLoading = true, error = null))
            }
            waveLoadJob = viewModelScope.launch {
                val advanceIfEnded =
                    audioPlayerController.state.value.status == PlaybackStatus.ENDED
                loadWaveBatch(auto = true, advanceIfEnded = advanceIfEnded)
            }
        }
    }

    private fun blockWaveAutoContinuation(playback: PlaybackState) {
        waveContinuationBlocked = true
        waveBlockedPlaybackToken = wavePlaybackToken(playback)
    }

    private fun wavePlaybackToken(playback: PlaybackState): String {
        val item = playback.queueItems.getOrNull(playback.currentIndex)
        val recommendationId = playback.currentRecommendationId
            ?: item?.recommendationId
        val trackKey = item?.track?.playbackKey
            ?: playback.currentTrack?.playbackKey
        return "${playback.currentIndex}:${recommendationId ?: trackKey}:${playback.status == PlaybackStatus.ENDED}"
    }

    private fun rebuildWaveTail(advanceAfterLoad: Boolean) {
        val state = _uiState.value
        if (!state.wave.isActive) return

        waveRetryJob?.cancel()
        waveRetryJob = null
        waveLoadJob?.cancel()
        waveLoadJob = null
        waveContinuationBlocked = false
        waveBlockedPlaybackToken = null
        waveLowYieldStreak = 0

        val playback = audioPlayerController.state.value
        val currentItem = playback.queueItems.getOrNull(playback.currentIndex)
            ?: playback.currentTrack?.let {
                QueueItem(it, playback.currentRecommendationId)
            }
        if (currentItem == null) {
            _uiState.update { current ->
                current.copy(
                    wave = current.wave.copy(
                        isLoading = true,
                        items = emptyList(),
                        current = null,
                        upcoming = emptyList(),
                        error = null,
                    ),
                )
            }
            waveLoadJob = viewModelScope.launch {
                loadWaveBatch(auto = false, advanceIfEnded = false)
            }
            return
        }

        _uiState.update { current ->
            val kept = current.wave.items.firstOrNull {
                it.recommendationId == currentItem.recommendationId
            } ?: current.wave.current?.takeIf {
                it.recommendationId == currentItem.recommendationId
            }
            current.copy(
                wave = current.wave.copy(
                    isLoading = true,
                    items = listOfNotNull(kept),
                    current = kept,
                    upcoming = emptyList(),
                    error = null,
                ),
            )
        }

        waveLoadJob = viewModelScope.launch {
            try {
                val latestBeforeTrim = audioPlayerController.state.value
                val retained = latestBeforeTrim.queueItems
                    .getOrNull(latestBeforeTrim.currentIndex)
                    ?: currentItem
                audioPlayerController.replaceQueue(listOf(retained), startIndex = 0)
                val trimmedPlayback = audioPlayerController.state.value
                _uiState.update { current ->
                    current.copy(
                        playback = trimmedPlayback,
                        wave = syncWaveState(
                            current.wave.copy(isLoading = true),
                            trimmedPlayback,
                        ),
                    )
                }
                if (!_uiState.value.wave.isActive) return@launch
                loadWaveBatch(auto = false, advanceIfEnded = false)
                if (advanceAfterLoad) {
                    val latest = audioPlayerController.state.value
                    if (latest.hasNext) {
                        skipTracker.reset()
                        audioPlayerController.next()
                        val advanced = audioPlayerController.state.value
                        _uiState.update { current ->
                            current.copy(
                                playback = advanced,
                                wave = syncWaveState(
                                    current.wave.copy(isLoading = false),
                                    advanced,
                                ),
                            )
                        }
                    }
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    blockWaveAutoContinuation(audioPlayerController.state.value)
                    _uiState.update { current ->
                        current.copy(
                            wave = current.wave.copy(
                                isLoading = false,
                                error = errorMessageFor(
                                    error,
                                    currentStrings().messages.waveRebuildFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    private data class WaveBatchFetch(
        val batchId: String?,
        val sessionId: String?,
        val coldStart: Boolean,
        val acceptedItems: List<RecommendationItem>,
    )

    private fun syncWaveState(wave: WaveUiState, playback: PlaybackState): WaveUiState {
        if (!wave.isActive) return wave
        val byRecommendationId = wave.items.associateBy { it.recommendationId }
        val queueItems = playback.queueItems
        if (queueItems.isEmpty()) return wave
        val currentRecommendationId = playback.currentRecommendationId
            ?: queueItems.getOrNull(playback.currentIndex)?.recommendationId
        val current = currentRecommendationId?.let(byRecommendationId::get)
        val upcoming = queueItems
            .drop(playback.currentIndex + 1)
            .mapNotNull { item -> item.recommendationId?.let(byRecommendationId::get) }
            .distinctBy { it.recommendationId }
        return wave.copy(current = current, upcoming = upcoming)
    }

    private fun deactivateWave() {
        waveJob?.cancel()
        waveLoadJob?.cancel()
        waveRetryJob?.cancel()
        waveRetryJob = null
        waveExcludedTrackKeys.clear()
        waveContinuationBlocked = false
        waveBlockedPlaybackToken = null
        waveLowYieldStreak = 0
        skipTracker.reset()
        _uiState.update { state ->
            state.copy(
                wave = state.wave.copy(
                    isLoading = false,
                    isActive = false,
                    sessionId = null,
                    current = null,
                    upcoming = emptyList(),
                    message = null,
                    error = null,
                ),
            )
        }
    }

    fun playTrack(track: Track, queue: List<Track> = listOf(track)) {
        val effectiveQueue = if (queue.any { it.playbackKey == track.playbackKey }) {
            queue
        } else {
            listOf(track)
        }
        deactivateWave()
        viewModelScope.launch {
            try {
                audioPlayerController.play(track, effectiveQueue)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            snackbarMessage = errorMessageFor(
                                error,
                                currentStrings().messages.trackPlayFailed,
                            ),
                        )
                    }
                }
            }
        }
    }

    fun playFavoritesShuffled() {
        val loadedTracks = _uiState.value.favorites.items
            .distinctBy { it.playbackKey }
        if (loadedTracks.isEmpty()) return
        viewModelScope.launch {
            val allTracks = if (_uiState.value.favorites.usingCache) {
                emptyList()
            } else {
                try {
                    musicRepository.allLikedTracks()
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (error: Throwable) {
                    if (isAuthenticationExpired(error)) {
                        handleSessionExpired(error)
                        return@launch
                    }
                    emptyList()
                }
            }
            val tracks = allTracks.ifEmpty { loadedTracks }
                .distinctBy { it.playbackKey }
            startShuffledQueue(
                items = tracks.map { QueueItem(track = it) },
                failureMessage = currentStrings().messages.trackPlayFailed,
            )
        }
    }

    private fun startShuffledQueue(items: List<QueueItem>, failureMessage: String) {
        if (items.isEmpty()) return
        val shuffled = PlaybackQueueShuffler.shuffled(items, random)
        deactivateWave()
        viewModelScope.launch {
            try {
                audioPlayerController.playQueue(shuffled, startIndex = 0)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            snackbarMessage = errorMessageFor(
                                error,
                                failureMessage,
                            ),
                        )
                    }
                }
            }
        }
    }

    fun toggleTrackDownload(track: Track) {
        if (!_uiState.value.canDownloadTrack(track)) {
            _uiState.update {
                it.copy(
                    snackbarMessage = currentStrings().messages.downloadRestricted,
                )
            }
            return
        }
        trackDownloadManager.toggleTrackDownload(track)
    }

    fun toggleLikedSongsDownload() {
        val enabled = trackDownloadManager.state.value.likedSongs.enabled
        trackDownloadManager.setLikedSongsDownloadEnabled(!enabled)
    }

    fun retryLikedSongsDownload() {
        trackDownloadManager.syncLikedSongs()
    }

    fun togglePlayPause() {
        audioPlayerController.togglePlayPause()
    }

    fun next() {
        viewModelScope.launch {
            try {
                audioPlayerController.next()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            snackbarMessage = errorMessageFor(
                                error,
                                currentStrings().messages.trackSwitchFailed,
                            ),
                        )
                    }
                }
            }
        }
    }

    fun previous() {
        viewModelScope.launch {
            try {
                audioPlayerController.previous()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            snackbarMessage = errorMessageFor(
                                error,
                                currentStrings().messages.trackSwitchFailed,
                            ),
                        )
                    }
                }
            }
        }
    }

    fun seekTo(positionMs: Long) {
        val durationMs = _uiState.value.playback.durationMs
        audioPlayerController.seekTo(clampSeekPosition(positionMs, durationMs))
    }

    fun openPlayer() {
        if (_uiState.value.playback.currentTrack != null) {
            _uiState.update { it.copy(playerExpanded = true) }
        }
    }

    fun closePlayer() {
        lyricsJob?.cancel()
        _uiState.update {
            it.copy(
                playerExpanded = false,
                lyrics = LyricsUiState(),
            )
        }
    }

    fun refreshFavorites() {
        loadFavorites(isPullRefresh = true)
    }

    private fun loadFavorites(
        isPullRefresh: Boolean = false,
        restart: Boolean = false,
    ) {
        if (favoritesJob?.isActive == true) {
            if (!restart) return
            favoritesJob?.cancel()
        }

        val showInitialLoader = !_uiState.value.favorites.hasLoaded &&
            _uiState.value.favorites.items.isEmpty() &&
            !isPullRefresh
        _uiState.update { state ->
            state.copy(
                favorites = state.favorites.copy(
                    isLoading = showInitialLoader,
                    isRefreshing = isPullRefresh,
                    error = if (isPullRefresh || restart) null else state.favorites.error,
                ),
            )
        }

        favoritesJob = viewModelScope.launch {
            try {
                val page = musicRepository.likedTracks(limit = FAVORITES_PAGE_SIZE, offset = 0)
                val likedIds = page.items.mapNotNull { it.id?.takeIf(String::isNotBlank) }
                _uiState.update { state ->
                    val reactions = state.reactions.toMutableMap()
                    likedIds.forEach { id -> reactions[id] = 1 }
                    state.copy(
                        favorites = state.favorites.copy(
                            items = page.items,
                            total = page.total,
                            isLoading = false,
                            isRefreshing = false,
                            hasLoaded = true,
                            usingCache = false,
                            error = null,
                        ),
                        reactions = reactions,
                    )
                }
                if (trackDownloadManager.state.value.likedSongs.enabled) {
                    trackDownloadManager.syncLikedSongs()
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    handleFavoritesFailure(error)
                }
            }
        }
    }

    private suspend fun handleFavoritesFailure(error: Throwable) {
        val cachedPage = cachedFavoritesOrNull()
        val cachedItems = cachedPage?.items.orEmpty()
        val cachedUsable = cachedItems.isNotEmpty()
        val strings = currentStrings()
        val message = errorMessageFor(error, strings.messages.favoritesLoadFailed)

        _uiState.update { state ->
            val fallbackItems = when {
                cachedUsable -> cachedItems
                state.favorites.items.isNotEmpty() -> state.favorites.items
                else -> emptyList()
            }
            if (fallbackItems.isEmpty()) {
                state.copy(
                    favorites = state.favorites.copy(
                        items = emptyList(),
                        total = 0,
                        isLoading = false,
                        isRefreshing = false,
                        hasLoaded = true,
                        usingCache = false,
                        error = message,
                    ),
                )
            } else {
                val reactions = state.reactions.toMutableMap()
                fallbackItems
                    .mapNotNull { it.id?.takeIf(String::isNotBlank) }
                    .forEach { id -> if (id !in reactions) reactions[id] = 1 }
                state.copy(
                    favorites = state.favorites.copy(
                        items = fallbackItems,
                        total = if (cachedUsable) cachedPage?.total ?: fallbackItems.size else state.favorites.total,
                        isLoading = false,
                        isRefreshing = false,
                        hasLoaded = true,
                        usingCache = cachedUsable,
                        error = "$message ${strings.messages.favoritesCachedSuffix}",
                    ),
                    reactions = reactions,
                )
            }
        }
    }

    private suspend fun cachedFavoritesOrNull(): LibraryPage? = try {
        musicRepository.cachedLikedTracks()
    } catch (error: CancellationException) {
        throw error
    } catch (_: Throwable) {
        null
    }

    fun onLike(track: Track) {
        submitReaction(track, 1)
    }

    fun toggleSearchTrackLike(track: Track) {
        val state = _uiState.value
        val key = track.downloadSourceKey
        if (state.isTrackLikePending(track)) return
        val trackId = track.id?.takeIf(String::isNotBlank)
        val matchedFavorite = state.favorites.items.firstOrNull { favorite ->
            favorite.downloadSourceKey == key ||
                (trackId != null && favorite.id == trackId)
        }

        if (state.isTrackLiked(track)) {
            val canonical = when {
                trackId != null && state.reactionFor(trackId) == 1 -> track
                matchedFavorite != null -> matchedFavorite
                else -> return
            }
            submitReaction(canonical, 1)
            return
        }

        _uiState.update { current ->
            current.copy(
                search = current.search.copy(
                    pendingLikeKeys = current.search.pendingLikeKeys + key,
                ),
            )
        }
        viewModelScope.launch {
            try {
                val canonical = if (!track.id.isNullOrBlank()) {
                    track
                } else {
                    musicRepository.resolveAndSync(track)
                }
                val canonicalId = canonical.id?.takeIf(String::isNotBlank)
                    ?: throw IllegalStateException(
                        currentStrings().messages.trackIdMissing,
                    )
                musicRepository.setReaction(canonicalId, 1, null)
                _uiState.update { current ->
                    val reactions = current.reactions.toMutableMap()
                    reactions[canonicalId] = 1
                    val updatedResults = current.search.results.map { item ->
                        if (item.downloadSourceKey == key ||
                            item.playbackKey == track.playbackKey
                        ) {
                            canonical.copy(
                                artist = canonical.artist.ifBlank { item.artist },
                                title = canonical.title.ifBlank { item.title },
                                album = canonical.album.ifBlank { item.album },
                                durationSec = if (canonical.durationSec > 0) {
                                    canonical.durationSec
                                } else {
                                    item.durationSec
                                },
                                coverUrl = canonical.coverUrl.ifBlank { item.coverUrl },
                                sources = canonical.sources.ifEmpty { item.sources },
                                likedAt = canonical.likedAt ?: item.likedAt,
                            )
                        } else {
                            item
                        }
                    }
                    current.copy(
                        search = current.search.copy(
                            results = updatedResults,
                            pendingLikeKeys = current.search.pendingLikeKeys - key,
                        ),
                        reactions = reactions,
                        snackbarMessage = currentStrings().messages.addedToFavorites,
                    )
                }
                if (_uiState.value.isLoggedIn) {
                    loadFavorites(restart = true)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { current ->
                        current.copy(
                            search = current.search.copy(
                                pendingLikeKeys = current.search.pendingLikeKeys - key,
                            ),
                            snackbarMessage = errorMessageFor(
                                error,
                                currentStrings().messages.addToFavoritesFailed,
                            ),
                        )
                    }
                }
            }
        }
    }

    fun onDislike(track: Track) {
        submitReaction(track, -1)
    }

    fun onBanTrack(track: Track) {
        val trackId = track.id?.takeIf(String::isNotBlank)
        if (trackId == null && track.title.isBlank()) return
        val recommendationId = recommendationIdFor(track)
        viewModelScope.launch {
            try {
                musicRepository.recordDislike(track)
                var reactionSaved = false
                if (trackId != null) {
                    try {
                        musicRepository.setReaction(trackId, -1, recommendationId)
                        reactionSaved = true
                    } catch (cancelled: CancellationException) {
                        throw cancelled
                    } catch (error: Throwable) {
                        if (isAuthenticationExpired(error)) {
                            handleSessionExpired(error)
                            return@launch
                        }
                    }
                }
                safeFlushPendingEvents()

                val waveWasActive = _uiState.value.wave.isActive
                val playback = audioPlayerController.state.value
                val blockedItems = playback.queueItems.filter {
                    PlaybackQueuePlanner.sameTrack(it.track, track)
                }
                blockedItems.forEach { waveExcludedTrackKeys += it.track.playbackKey }
                val remaining = playback.queueItems.filterNot {
                    PlaybackQueuePlanner.sameTrack(it.track, track)
                }
                val queueBecameEmpty = blockedItems.isNotEmpty() && remaining.isEmpty()
                if (blockedItems.isNotEmpty()) {
                    if (queueBecameEmpty) {
                        audioPlayerController.stop()
                    } else {
                        val currentTrack = playback.currentTrack
                        val currentWasBlocked = currentTrack != null &&
                            PlaybackQueuePlanner.sameTrack(currentTrack, track)
                        val retainedIndex = if (currentTrack != null && !currentWasBlocked) {
                            remaining.indexOfFirst {
                                PlaybackQueuePlanner.sameTrack(it.track, currentTrack)
                            }
                        } else {
                            -1
                        }
                        val startIndex = if (retainedIndex >= 0) {
                            retainedIndex
                        } else {
                            playback.currentIndex.coerceIn(0, remaining.lastIndex)
                        }
                        audioPlayerController.replaceQueue(remaining, startIndex)
                    }
                }

                val latestPlayback = audioPlayerController.state.value
                _uiState.update { state ->
                    val reactions = state.reactions.toMutableMap()
                    if (trackId != null) reactions[trackId] = -1
                    val remainingFavorites = state.favorites.items.filterNot {
                        PlaybackQueuePlanner.sameTrack(it, track)
                    }
                    val removedFavorites = state.favorites.items.size - remainingFavorites.size
                    state.copy(
                        playback = latestPlayback,
                        reactions = reactions,
                        favorites = state.favorites.copy(
                            items = remainingFavorites,
                            total = (state.favorites.total - removedFavorites)
                                .coerceAtLeast(remainingFavorites.size),
                        ),
                        wave = state.wave.copy(
                            items = state.wave.items.filterNot {
                                PlaybackQueuePlanner.sameTrack(it.track, track)
                            },
                            current = state.wave.current?.takeUnless {
                                PlaybackQueuePlanner.sameTrack(it.track, track)
                            },
                            upcoming = state.wave.upcoming.filterNot {
                                PlaybackQueuePlanner.sameTrack(it.track, track)
                            },
                        ),
                        snackbarMessage = currentStrings().messages.trackBlocked,
                    )
                }
                when {
                    waveWasActive && queueBecameEmpty -> startWave()
                    _uiState.value.wave.isActive -> rebuildWaveTail(advanceAfterLoad = false)
                    reactionSaved && _uiState.value.isLoggedIn -> loadFavorites(restart = true)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            snackbarMessage = errorMessageFor(
                                error,
                                currentStrings().messages.reactionSaveFailed,
                            ),
                        )
                    }
                }
            }
        }
    }

    private fun dislikeAndSkipFromNotification(): Boolean {
        val state = _uiState.value
        val track = state.playback.currentTrack ?: return false
        val trackId = track.id?.takeIf(String::isNotBlank) ?: return false
        if (trackId in state.pendingReactionIds) return false
        submitReaction(
            track = track,
            requestedReaction = -1,
            forceReaction = true,
            skipAfter = true,
        )
        return true
    }

    private fun recommendationIdFor(track: Track): String? {
        val state = _uiState.value
        if (!state.wave.isActive) return null
        val playback = state.playback
        if (playback.currentTrack?.playbackKey != track.playbackKey) return null
        return playback.currentRecommendationId?.takeIf(String::isNotBlank)
            ?: playback.queueItems.getOrNull(playback.currentIndex)
                ?.recommendationId
                ?.takeIf(String::isNotBlank)
    }

    private fun submitReaction(
        track: Track,
        requestedReaction: Int,
        forceReaction: Boolean = false,
        skipAfter: Boolean = false,
    ) {
        val trackId = track.id?.takeIf(String::isNotBlank)
        if (trackId == null) {
            if (requestedReaction < 0) {
                val recommendationId = recommendationIdFor(track)
                _uiState.update {
                    it.copy(
                        snackbarMessage = currentStrings().messages.trackHiddenFromRecommendations,
                    )
                }
                viewModelScope.launch {
                    safeRecordDislike(track)
                    if (recommendationId != null) {
                        excludeTrackFromWave(track, recommendationId)
                        rebuildWaveTail(advanceAfterLoad = true)
                    } else {
                        safeFlushPendingEvents()
                    }
                }
            } else {
                _uiState.update {
                    it.copy(
                        snackbarMessage = currentStrings().messages.reactionUnavailable,
                    )
                }
            }
            return
        }
        val state = _uiState.value
        if (trackId in state.pendingReactionIds) return

        val recommendationId = recommendationIdFor(track)
        val nextReaction = if (forceReaction) {
            requestedReaction
        } else {
            toggleReaction(state.reactionFor(trackId), requestedReaction)
        }
        val shouldAdvanceWave = recommendationId != null && requestedReaction < 0 && nextReaction == -1
        _uiState.update {
            it.copy(pendingReactionIds = it.pendingReactionIds + trackId)
        }
        if (skipAfter) {
            viewModelScope.launch {
                safeRecordDislike(track)
                if (recommendationId != null) {
                    excludeTrackFromWave(track, recommendationId)
                }
                val hadNextTrack = audioPlayerController.state.value.hasNext
                skipCurrentTrackWithoutReturning(track)
                if (_uiState.value.wave.isActive && recommendationId != null) {
                    rebuildWaveTail(advanceAfterLoad = !hadNextTrack)
                } else {
                    safeFlushPendingEvents()
                }
            }
        }

        val job = viewModelScope.launch(start = CoroutineStart.LAZY) {
            try {
                if (nextReaction == -1) {
                    safeRecordDislike(track)
                }
                musicRepository.setReaction(trackId, nextReaction, recommendationId)
                val reactionMessage = when (nextReaction) {
                    1 -> currentStrings().messages.reactionLiked
                    -1 -> currentStrings().messages.reactionDisliked
                    else -> currentStrings().messages.reactionRemoved
                }
                _uiState.update { current ->
                    val reactions = current.reactions.toMutableMap()
                    reactions[trackId] = nextReaction
                    current.copy(
                        reactions = reactions,
                        pendingReactionIds = current.pendingReactionIds - trackId,
                        snackbarMessage = reactionMessage,
                    )
                }
                if (nextReaction == 1) {
                    skipTracker.resetStreak()
                }
                if (shouldAdvanceWave && !skipAfter) {
                    safeFlushPendingEvents()
                    excludeTrackFromWave(track, recommendationId)
                    rebuildWaveTail(advanceAfterLoad = true)
                } else if (requestedReaction != 0) {
                    safeFlushPendingEvents()
                }
                if (_uiState.value.isLoggedIn) {
                    loadFavorites(restart = true)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                _uiState.update { current ->
                    current.copy(pendingReactionIds = current.pendingReactionIds - trackId)
                }
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            snackbarMessage = errorMessageFor(
                                error,
                                currentStrings().messages.reactionSaveFailed,
                            ),
                        )
                    }
                }
            } finally {
                reactionJobs.remove(trackId)
            }
        }
        reactionJobs[trackId] = job
        job.start()
    }

    private suspend fun skipCurrentTrackWithoutReturning(track: Track) {
        val playback = audioPlayerController.state.value
        if (playback.currentTrack?.playbackKey != track.playbackKey) return
        val queue = playback.queueItems
        val index = playback.currentIndex
        if (index !in queue.indices) return
        if (index >= queue.lastIndex || queue.size <= 1) {
            audioPlayerController.next()
            return
        }
        val remaining = queue.filterIndexed { itemIndex, _ -> itemIndex != index }
        audioPlayerController.replaceQueue(
            items = remaining,
            startIndex = index.coerceAtMost(remaining.lastIndex),
        )
    }

    private fun excludeTrackFromWave(track: Track, recommendationId: String?) {
        val key = track.playbackKey
        waveExcludedTrackKeys += key
        _uiState.update { state ->
            val wave = state.wave
            val filteredUpcoming = wave.upcoming.filterNot {
                it.track.playbackKey == key ||
                    (recommendationId != null && it.recommendationId == recommendationId)
            }
            state.copy(
                wave = wave.copy(
                    items = wave.items.filterNot {
                        it.track.playbackKey == key ||
                            (recommendationId != null && it.recommendationId == recommendationId)
                    },
                    current = wave.current?.takeUnless {
                        it.track.playbackKey == key ||
                            (recommendationId != null && it.recommendationId == recommendationId)
                    },
                    upcoming = filteredUpcoming,
                ),
            )
        }
    }

    private suspend fun safeRecordDislike(track: Track) {
        try {
            musicRepository.recordDislike(track)
        } catch (error: CancellationException) {
            throw error
        } catch (_: Throwable) {
            // Local protection is best-effort; the backend reaction remains authoritative.
        }
    }

    fun loadPlaylists() {
        loadPlaylists(force = false)
    }

    fun refreshPlaylists() {
        loadPlaylists(force = true)
    }

    private fun loadPlaylists(force: Boolean) {
        if (playlistsJob?.isActive == true) return
        val current = _uiState.value.playlists
        if (!force && current.hasLoaded) return
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    isLoading = true,
                    error = null,
                ),
            )
        }
        playlistsJob = viewModelScope.launch {
            try {
                val items = musicRepository.playlists()
                _uiState.update {
                    it.copy(
                        playlists = it.playlists.copy(
                            items = items,
                            isLoading = false,
                            hasLoaded = true,
                            error = null,
                        ),
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            playlists = it.playlists.copy(
                                isLoading = false,
                                hasLoaded = true,
                                error = errorMessageFor(
                                    error,
                                    currentStrings().messages.playlistsLoadFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun openCreatePlaylist() {
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    createDialogOpen = true,
                    createTitle = "",
                    createCollaborative = false,
                    isCreating = false,
                    createError = null,
                ),
            )
        }
    }

    fun closeCreatePlaylist() {
        if (_uiState.value.playlists.isCreating) return
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    createDialogOpen = false,
                    createError = null,
                ),
            )
        }
    }

    fun onCreatePlaylistTitleChange(value: String) {
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    createTitle = value,
                    createError = null,
                ),
            )
        }
    }

    fun onCreatePlaylistCollaborativeChange(value: Boolean) {
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    createCollaborative = value,
                    createError = null,
                ),
            )
        }
    }

    fun submitCreatePlaylist() {
        val state = _uiState.value
        val playlistState = state.playlists
        val strings = stringsFor(state.language)
        if (playlistState.isCreating) return
        val validationError = validatePlaylistTitle(playlistState.createTitle, strings)
        if (validationError != null) {
            _uiState.update {
                it.copy(
                    playlists = it.playlists.copy(createError = validationError),
                )
            }
            return
        }
        val title = playlistState.createTitle.trim()
        val collaborative = playlistState.createCollaborative
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    isCreating = true,
                    createError = null,
                ),
            )
        }
        viewModelScope.launch {
            try {
                val created = musicRepository.createPlaylist(title, collaborative)
                _uiState.update { state ->
                    val updated = listOf(created) + state.playlists.items.filterNot { it.id == created.id }
                    state.copy(
                        playlists = state.playlists.copy(
                            items = updated,
                            hasLoaded = true,
                            isLoading = false,
                            error = null,
                            createDialogOpen = false,
                            createTitle = "",
                            createCollaborative = false,
                            isCreating = false,
                            createError = null,
                        ),
                        snackbarMessage = currentStrings().messages.playlistCreated,
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            playlists = it.playlists.copy(
                                isCreating = false,
                                createError = errorMessageFor(
                                    error,
                                    currentStrings().messages.playlistCreateFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun openPlaylist(id: String) {
        if (id.isBlank()) return
        playlistDetailJob?.cancel()
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    selectedPlaylist = null,
                    detailPlaylistId = id,
                    isDetailLoading = true,
                    detailError = null,
                ),
            )
        }
        playlistDetailJob = viewModelScope.launch {
            try {
                val detail = musicRepository.playlist(id)
                _uiState.update { state ->
                    if (state.playlists.detailPlaylistId != id) return@update state
                    val playlistKeys = detail.tracks.flatMap { item ->
                        listOf(
                            item.track.downloadKey,
                            item.track.downloadSourceKey,
                        )
                    }.toSet()
                    val updatedItems = state.playlists.items.map { item ->
                        if (item.id == id) {
                            item.copy(
                                title = detail.title,
                                ownerUsername = detail.ownerUsername.ifBlank { item.ownerUsername },
                                isCollaborative = detail.isCollaborative,
                                trackCount = detail.trackCount,
                                updatedAt = detail.updatedAt.ifBlank { item.updatedAt },
                            )
                        } else {
                            item
                        }
                    }
                    state.copy(
                        playlistTrackKeys = state.playlistTrackKeys + playlistKeys,
                        playlists = state.playlists.copy(
                            items = updatedItems,
                            selectedPlaylist = detail,
                            isDetailLoading = false,
                            detailError = null,
                        ),
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { state ->
                        if (state.playlists.detailPlaylistId != id) {
                            state
                        } else {
                            state.copy(
                                playlists = state.playlists.copy(
                                    isDetailLoading = false,
                                    detailError = errorMessageFor(
                                        error,
                                        currentStrings().messages.playlistDetailLoadFailed,
                                    ),
                                ),
                            )
                        }
                    }
                }
            }
        }
    }

    fun retryPlaylist() {
        val id = _uiState.value.playlists.detailPlaylistId ?: return
        openPlaylist(id)
    }

    fun closePlaylist() {
        playlistDetailJob?.cancel()
        _uiState.update {
            it.copy(
                playlists = it.playlists.copy(
                    selectedPlaylist = null,
                    detailPlaylistId = null,
                    isDetailLoading = false,
                    detailError = null,
                ),
            )
        }
    }

    fun playSelectedPlaylist() {
        val playlist = _uiState.value.playlists.selectedPlaylist
        if (playlist == null) {
            _uiState.update {
                it.copy(snackbarMessage = currentStrings().messages.playlistNotLoaded)
            }
            return
        }
        playPlaylist(playlist)
    }

    fun playSelectedPlaylistShuffled() {
        val playlist = _uiState.value.playlists.selectedPlaylist
        if (playlist == null) {
            _uiState.update {
                it.copy(snackbarMessage = currentStrings().messages.playlistNotLoaded)
            }
            return
        }
        val queue = playlist.tracks
            .sortedBy { it.position }
            .distinctBy { it.track.playbackKey }
            .map { QueueItem(it.track, recommendationId = null) }
        if (queue.isEmpty()) {
            _uiState.update {
                it.copy(snackbarMessage = currentStrings().messages.playlistEmpty)
            }
            return
        }
        startShuffledQueue(
            items = queue,
            failureMessage = currentStrings().messages.playlistPlayFailed,
        )
    }

    fun playPlaylist(playlist: Playlist) {
        val orderedTracks = playlist.tracks.sortedBy { it.position }
        if (orderedTracks.isEmpty()) {
            _uiState.update {
                it.copy(snackbarMessage = currentStrings().messages.playlistEmpty)
            }
            return
        }
        val queue = orderedTracks.map { QueueItem(it.track, recommendationId = null) }
        deactivateWave()
        viewModelScope.launch {
            try {
                audioPlayerController.playQueue(queue, startIndex = 0)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update {
                        it.copy(
                            snackbarMessage = errorMessageFor(
                                error,
                                currentStrings().messages.playlistPlayFailed,
                            ),
                        )
                    }
                }
            }
        }
    }

    fun openAddToPlaylist(track: Track) {
        addToPlaylistLoadJob?.cancel()
        addToPlaylistJob?.cancel()
        _uiState.update {
            it.copy(
                addToPlaylist = AddToPlaylistUiState(
                    isOpen = true,
                    track = track,
                    isLoading = true,
                ),
            )
        }
        addToPlaylistLoadJob = viewModelScope.launch {
            try {
                val playlists = musicRepository.playlists()
                _uiState.update { state ->
                    if (!state.addToPlaylist.isOpen) return@update state
                    state.copy(
                        addToPlaylist = state.addToPlaylist.copy(
                            playlists = playlists,
                            isLoading = false,
                            error = null,
                        ),
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    _uiState.update { state ->
                        if (!state.addToPlaylist.isOpen) return@update state
                        state.copy(
                            addToPlaylist = state.addToPlaylist.copy(
                                isLoading = false,
                                error = errorMessageFor(
                                    error,
                                    currentStrings().messages.playlistsLoadFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun dismissAddToPlaylist() {
        addToPlaylistLoadJob?.cancel()
        addToPlaylistJob?.cancel()
        _uiState.update { it.copy(addToPlaylist = AddToPlaylistUiState()) }
    }

    fun addTrackToPlaylist(playlist: Playlist) {
        val state = _uiState.value
        val dialog = state.addToPlaylist
        val sourceTrack = dialog.track ?: return
        if (!dialog.isOpen || dialog.addingPlaylistId != null) return
        _uiState.update {
            it.copy(
                addToPlaylist = it.addToPlaylist.copy(
                    addingPlaylistId = playlist.id,
                    error = null,
                ),
            )
        }
        addToPlaylistJob = viewModelScope.launch {
            try {
                val canonicalTrack = if (sourceTrack.id.isNullOrBlank()) {
                    musicRepository.resolveAndSync(sourceTrack)
                } else {
                    sourceTrack
                }
                val trackId = canonicalTrack.id?.takeIf(String::isNotBlank)
                    ?: throw IllegalStateException(
                        currentStrings().messages.trackIdMissing,
                    )
                musicRepository.addTrackToPlaylist(playlist.id, trackId)
                _uiState.update { current ->
                    val updatedItems = current.playlists.items.map { item ->
                        if (item.id == playlist.id) {
                            item.copy(trackCount = item.trackCount + 1)
                        } else {
                            item
                        }
                    }
                    val selected = current.playlists.selectedPlaylist
                    current.copy(
                        playlistTrackKeys = current.playlistTrackKeys + listOf(
                            canonicalTrack.downloadKey,
                            canonicalTrack.downloadSourceKey,
                        ),
                        playlists = current.playlists.copy(
                            items = updatedItems,
                            selectedPlaylist = if (selected?.id == playlist.id) {
                                selected.copy(trackCount = selected.trackCount + 1)
                            } else {
                                selected
                            },
                        ),
                        addToPlaylist = AddToPlaylistUiState(),
                        snackbarMessage = currentStrings().messages.playlistTrackAdded(
                            playlist.title,
                        ),
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Throwable) {
                if (isAuthenticationExpired(error)) {
                    handleSessionExpired(error)
                } else {
                    val message = errorMessageFor(
                        error,
                        currentStrings().messages.playlistAddFailed,
                    )
                    _uiState.update { current ->
                        if (!current.addToPlaylist.isOpen) {
                            current.copy(snackbarMessage = message)
                        } else {
                            current.copy(
                                addToPlaylist = current.addToPlaylist.copy(
                                    addingPlaylistId = null,
                                    error = message,
                                ),
                                snackbarMessage = message,
                            )
                        }
                    }
                }
            }
        }
    }

    fun openLyrics() {
        lyricsJob?.cancel()
        val playback = _uiState.value.playback
        val track = playback.currentTrack
        val trackId = track?.id?.takeIf(String::isNotBlank)
        if (trackId == null) {
            val strings = currentStrings()
            val message = if (track == null) {
                strings.messages.nothingPlaying
            } else {
                strings.messages.lyricsSyncRequired
            }
            _uiState.update {
                it.copy(
                    lyrics = LyricsUiState(
                        isOpen = true,
                        error = message,
                    ),
                )
            }
            return
        }
        _uiState.update {
            it.copy(
                lyrics = LyricsUiState(
                    isOpen = true,
                    trackId = trackId,
                    isLoading = true,
                ),
            )
        }
        lyricsJob = viewModelScope.launch {
            loadLyrics(trackId)
        }
    }

    fun retryLyrics() {
        val current = _uiState.value.lyrics
        if (!current.isOpen) return
        val trackId = current.trackId
        if (trackId == null) {
            openLyrics()
            return
        }
        lyricsJob?.cancel()
        _uiState.update {
            it.copy(
                lyrics = LyricsUiState(
                    isOpen = true,
                    trackId = trackId,
                    isLoading = true,
                ),
            )
        }
        lyricsJob = viewModelScope.launch {
            loadLyrics(trackId)
        }
    }

    fun closeLyrics() {
        lyricsJob?.cancel()
        _uiState.update { it.copy(lyrics = LyricsUiState()) }
    }

    private suspend fun loadLyrics(trackId: String) {
        try {
            val lyrics: Lyrics = musicRepository.lyrics(trackId)
            val parsed = if (lyrics.syncedLyrics.isNotBlank()) {
                LrcParser.parse(lyrics.syncedLyrics)
            } else {
                emptyList()
            }
            _uiState.update { state ->
                if (!state.lyrics.isOpen || state.lyrics.trackId != trackId) {
                    state
                } else {
                    state.copy(
                        lyrics = state.lyrics.copy(
                            isLoading = false,
                            lyrics = lyrics,
                            parsedLines = parsed,
                            error = null,
                        ),
                    )
                }
            }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Throwable) {
            if (isAuthenticationExpired(error)) {
                handleSessionExpired(error)
            } else {
                _uiState.update { state ->
                    if (!state.lyrics.isOpen || state.lyrics.trackId != trackId) {
                        state
                    } else {
                        state.copy(
                            lyrics = state.lyrics.copy(
                                isLoading = false,
                                error = errorMessageFor(
                                    error,
                                    currentStrings().messages.lyricsLoadFailed,
                                ),
                            ),
                        )
                    }
                }
            }
        }
    }

    fun consumeSnackbar(message: String) {
        _uiState.update { state ->
            if (state.snackbarMessage == message) {
                state.copy(snackbarMessage = null)
            } else {
                state
            }
        }
    }

    fun dismissSnackbar() {
        _uiState.update { it.copy(snackbarMessage = null) }
    }

    override fun onCleared() {
        PlaybackNavigationDispatcher.registerToggleLike(null)
        PlaybackNavigationDispatcher.registerDislikeAndSkip(null)
        super.onCleared()
    }

    companion object {
        private const val FAVORITES_PAGE_SIZE = 50
        private const val ADMIN_INVITES_PAGE_SIZE = 20
        private const val WAVE_BATCH_SIZE = 20
        private const val WAVE_PREFETCH_THRESHOLD = 3
        private const val MIN_WAVE_BATCH_VALID_ITEMS = 5
        private const val MAX_WAVE_LOW_YIELD_RETRIES = 3
        private const val WAVE_RETRY_DELAY_MS = 1_500L
    }
}
