package app.music.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import app.music.domain.AdminRepository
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
import app.music.domain.downloadKey
import app.music.domain.downloadSourceKey
import app.music.domain.sameServerOrigin
import app.music.extractor.AudioSourceProvider
import app.music.lyrics.LrcParser
import app.music.navigation.AppDestination
import app.music.player.PlaybackNavigationDispatcher
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

class AppViewModel(
    private val authRepository: AuthRepository,
    private val settingsRepository: SettingsRepository,
    private val musicRepository: MusicRepository,
    private val audioSourceProvider: AudioSourceProvider,
    private val audioPlayerController: AudioPlayerController,
    private val trackDownloadManager: TrackDownloadManager,
    private val adminRepository: AdminRepository,
) : ViewModel() {

    private val _uiState = MutableStateFlow(
        AppUiState(settingsDraft = readSettingsDraft()),
    )
    val uiState: StateFlow<AppUiState> = _uiState.asStateFlow()

    private var sessionJob: Job? = null
    private var searchJob: Job? = null
    private var favoritesJob: Job? = null
    private var waveJob: Job? = null
    private var waveLoadJob: Job? = null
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

    init {
        viewModelScope.launch {
            audioPlayerController.state.collect { playback ->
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
                maybeAutoContinueWave(playback)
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
        viewModelScope.launch {
            _uiState.collect { state ->
                val trackId = state.playback.currentTrack
                    ?.id
                    ?.takeIf(String::isNotBlank)
                PlaybackNavigationDispatcher.updateLikeState(
                    liked = trackId != null && state.reactionFor(trackId) == 1,
                    enabled = trackId != null && trackId !in state.pendingReactionIds,
                    trackId = trackId,
                    recommendationId = state.playback.currentRecommendationId
                        ?.takeIf(String::isNotBlank),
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
                                    "Не удалось связаться с сервером. Проверьте URL и подключение.",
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
        val notice = error?.let {
            errorMessageFor(it, "Сессия истекла, войдите снова.")
        } ?: "Сессия истекла, войдите снова."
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

        val authError = validateAuthInput(
            mode = form.mode,
            username = form.username,
            password = form.password,
            inviteCode = form.inviteCode,
        )
        if (authError != null) {
            _uiState.update { it.copy(authForm = it.authForm.copy(error = authError)) }
            return
        }

        val settingsError = validateSettingsDraft(state.settingsDraft)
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
                        error = "Не удалось сохранить настройки подключения: ${errorMessageFor(error)}",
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
                                "Не удалось войти. Попробуйте ещё раз.",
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
        val validationError = validateSettingsDraft(draft)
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
                    settingsError = "Не удалось сохранить настройки: ${errorMessageFor(error)}",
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
                settingsMessage = "Настройки сохранены",
                settingsError = null,
            )
        }
    }

    private fun handleServerOriginChanged() {
        cancelFeatureJobs()
        resetTransientState()
        runCatching { authRepository.logout() }
        _uiState.update { state ->
            state.copy(
                session = SessionUiState.LoggedOut,
                authNotice = "Сервер изменён. Войдите снова.",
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
                                        "Не удалось загрузить статистику.",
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
                                    "Не удалось загрузить приглашения.",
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
                                    "Не удалось загрузить приглашения.",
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
        val admin = state.admin
        if (admin.isCreatingInvite) return
        val hours = admin.inviteDurationHours
        if (hours <= 0) {
            _uiState.update { current ->
                current.copy(
                    admin = current.admin.copy(
                        createInviteError = "Укажите срок действия приглашения",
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
                                    "Не удалось создать приглашение.",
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
        searchJob?.cancel()
        if (query.isEmpty()) {
            _uiState.update { state ->
                state.copy(
                    search = state.search.copy(
                        isLoading = false,
                        hasSearched = false,
                        results = emptyList(),
                        error = "Введите поисковый запрос",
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
                                    "Не удалось выполнить поиск. Проверьте подключение.",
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
            waveContinuationBlocked = false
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
        waveExcludedTrackKeys.clear()
        waveContinuationBlocked = false
        _uiState.update {
            it.copy(wave = WaveUiState(isLoading = true))
        }
        waveJob = viewModelScope.launch {
            try {
                val response = musicRepository.recommendationWave(WAVE_BATCH_SIZE)
                val items = response.items
                if (items.isEmpty()) {
                    _uiState.update {
                        it.copy(
                            wave = WaveUiState(
                                isLoading = false,
                                hasLoaded = true,
                                batchId = response.batchId,
                                coldStart = response.coldStart,
                                message = "Пока не удалось подобрать треки для волны.",
                            ),
                        )
                    }
                    return@launch
                }
                val coldMessage = if (response.coldStart) COLD_START_MESSAGE else null
                _uiState.update {
                    it.copy(
                        wave = WaveUiState(
                            isLoading = true,
                            isActive = true,
                            hasLoaded = true,
                            batchId = response.batchId,
                            coldStart = response.coldStart,
                            items = items,
                            current = items.first(),
                            upcoming = items.drop(1),
                            message = coldMessage,
                        ),
                    )
                }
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
                                    "Не удалось запустить волну. Попробуйте ещё раз.",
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
        if (!wave.isActive || wave.isLoading || waveContinuationBlocked) return
        if (waveLoadJob?.isActive == true) return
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
        if (auto && waveContinuationBlocked) return
        _uiState.update { state ->
            state.copy(wave = state.wave.copy(isLoading = true, error = null))
        }
        waveLoadJob = viewModelScope.launch {
            loadWaveBatch(auto = auto, advanceIfEnded = advanceIfEnded)
        }
    }

    private suspend fun loadWaveBatch(auto: Boolean, advanceIfEnded: Boolean): Boolean {
        if (!_uiState.value.wave.isLoading) {
            _uiState.update { state ->
                state.copy(wave = state.wave.copy(isLoading = true, error = null))
            }
        }
        return try {
            val response = musicRepository.recommendationWave(WAVE_BATCH_SIZE)
            val snapshot = _uiState.value
            val existingKeys = snapshot.playback.queueItems
                .map { it.track.playbackKey }
                .toMutableSet()
                .apply { snapshot.wave.upcoming.forEach { add(it.track.playbackKey) } }
            val existingRecommendationIds = snapshot.playback.queueItems
                .mapNotNull { it.recommendationId?.takeIf(String::isNotBlank) }
                .toMutableSet()
                .apply {
                    snapshot.wave.upcoming.forEach { add(it.recommendationId) }
                }

            val accepted = response.items
                .asSequence()
                .filter { it.recommendationId.isNotBlank() }
                .filter { item ->
                    val key = item.track.playbackKey
                    key !in waveExcludedTrackKeys &&
                        key !in existingKeys &&
                        item.recommendationId !in existingRecommendationIds
                }
                .distinctBy { it.track.playbackKey }
                .toList()

            if (accepted.isEmpty()) {
                waveContinuationBlocked = true
                _uiState.update { state ->
                    state.copy(
                        wave = state.wave.copy(
                            isLoading = false,
                            hasLoaded = true,
                            error = null,
                            message = "Новых рекомендаций пока нет.",
                        ),
                    )
                }
                return false
            }

            val acceptedItems = accepted
            val queueItems = acceptedItems.map { QueueItem(it.track, it.recommendationId) }
            val coldMessage = if (response.coldStart) COLD_START_MESSAGE else null
            _uiState.update { state ->
                state.copy(
                    wave = state.wave.copy(
                        isLoading = true,
                        hasLoaded = true,
                        batchId = response.batchId.takeIf(String::isNotBlank) ?: state.wave.batchId,
                        coldStart = state.wave.coldStart || response.coldStart,
                        items = state.wave.items + acceptedItems,
                        message = if (state.wave.coldStart || response.coldStart) {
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
                audioPlayerController.playQueue(queueItems, startIndex = 0)
            } else {
                audioPlayerController.appendQueue(queueItems)
                if (advanceIfEnded && beforePlayback.status == PlaybackStatus.ENDED) {
                    audioPlayerController.next()
                }
            }

            waveContinuationBlocked = false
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
            true
        } catch (error: CancellationException) {
            throw error
        } catch (error: Throwable) {
            if (isAuthenticationExpired(error)) {
                handleSessionExpired(error)
            } else {
                waveContinuationBlocked = auto
                _uiState.update { state ->
                    state.copy(
                        wave = state.wave.copy(
                            isLoading = false,
                            error = errorMessageFor(
                                error,
                                "Не удалось загрузить продолжение волны.",
                            ),
                        ),
                    )
                }
            }
            false
        }
    }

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
        waveExcludedTrackKeys.clear()
        waveContinuationBlocked = false
        _uiState.update { state ->
            state.copy(
                wave = state.wave.copy(
                    isLoading = false,
                    isActive = false,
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
                                "Не удалось включить трек.",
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
                    snackbarMessage = "Скачивать можно только треки из избранного и плейлистов",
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
                                "Не удалось переключить трек.",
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
                                "Не удалось переключить трек.",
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
        val message = errorMessageFor(error, "Не удалось загрузить избранное.")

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
                        error = "$message Показаны сохранённые треки.",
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
                    ?: throw IllegalStateException("Не удалось получить идентификатор трека.")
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
                        snackbarMessage = "Добавлено в избранное",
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
                                "Не удалось добавить трек в избранное.",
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

    private fun submitReaction(track: Track, requestedReaction: Int) {
        val trackId = track.id?.takeIf(String::isNotBlank)
        if (trackId == null) {
            _uiState.update {
                it.copy(snackbarMessage = "Реакция станет доступна после синхронизации трека.")
            }
            return
        }
        val state = _uiState.value
        if (trackId in state.pendingReactionIds) return

        val recommendationId = recommendationIdFor(track)
        val nextReaction = toggleReaction(state.reactionFor(trackId), requestedReaction)
        val shouldAdvanceWave = recommendationId != null && requestedReaction < 0 && nextReaction == -1
        _uiState.update {
            it.copy(pendingReactionIds = it.pendingReactionIds + trackId)
        }

        val job = viewModelScope.launch(start = CoroutineStart.LAZY) {
            try {
                musicRepository.setReaction(trackId, nextReaction, recommendationId)
                _uiState.update { current ->
                    val reactions = current.reactions.toMutableMap()
                    reactions[trackId] = nextReaction
                    current.copy(
                        reactions = reactions,
                        pendingReactionIds = current.pendingReactionIds - trackId,
                        snackbarMessage = when (nextReaction) {
                            1 -> "Добавлено в избранное"
                            -1 -> "Отмечено как «не нравится»"
                            else -> "Реакция удалена"
                        },
                    )
                }
                if (shouldAdvanceWave) {
                    excludeTrackFromWave(track, recommendationId)
                    advanceAfterWaveDislike()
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
                                "Не удалось сохранить реакцию.",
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

    private suspend fun advanceAfterWaveDislike() {
        if (!_uiState.value.wave.isActive) return
        if (audioPlayerController.state.value.hasNext) {
            audioPlayerController.next()
            return
        }
        waveContinuationBlocked = false
        val added = if (waveLoadJob?.isActive == true) {
            waveLoadJob?.join()
            audioPlayerController.state.value.hasNext
        } else {
            loadWaveBatch(auto = false, advanceIfEnded = false)
        }
        if ((added || audioPlayerController.state.value.hasNext) &&
            audioPlayerController.state.value.hasNext
        ) {
            audioPlayerController.next()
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
                                    "Не удалось загрузить плейлисты.",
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
        val playlistState = _uiState.value.playlists
        if (playlistState.isCreating) return
        val validationError = validatePlaylistTitle(playlistState.createTitle)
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
                        snackbarMessage = "Плейлист создан",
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
                                    "Не удалось создать плейлист.",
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
                                        "Не удалось загрузить плейлист.",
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
            _uiState.update { it.copy(snackbarMessage = "Плейлист ещё не загружен.") }
            return
        }
        playPlaylist(playlist)
    }

    fun playPlaylist(playlist: Playlist) {
        val orderedTracks = playlist.tracks.sortedBy { it.position }
        if (orderedTracks.isEmpty()) {
            _uiState.update { it.copy(snackbarMessage = "В плейлисте пока нет треков.") }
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
                                "Не удалось включить плейлист.",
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
                                    "Не удалось загрузить плейлисты.",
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
                    ?: throw IllegalStateException("Не удалось получить идентификатор трека.")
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
                        snackbarMessage = "Трек добавлен в плейлист «${playlist.title}»",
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
                        "Не удалось добавить трек в плейлист.",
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
            val message = if (track == null) {
                "Сейчас ничего не воспроизводится."
            } else {
                "Текст песни станет доступен после синхронизации трека."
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
                                    "Не удалось загрузить текст песни.",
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
        super.onCleared()
    }

    companion object {
        private const val FAVORITES_PAGE_SIZE = 50
        private const val ADMIN_INVITES_PAGE_SIZE = 20
        private const val WAVE_BATCH_SIZE = 20
        private const val WAVE_PREFETCH_THRESHOLD = 3
        private const val COLD_START_MESSAGE =
            "Включён холодный старт: волна подстраивается под ваши вкусы."
    }
}
