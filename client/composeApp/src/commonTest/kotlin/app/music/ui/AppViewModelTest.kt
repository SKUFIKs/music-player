package app.music.ui

import app.music.domain.AdminInvite
import app.music.domain.AdminInvitePage
import app.music.domain.AdminOverview
import app.music.domain.AdminPeriod
import app.music.domain.AdminRepository
import app.music.domain.AdminSummary
import app.music.domain.ApiException
import app.music.domain.AppLanguage
import app.music.domain.AppThemeMode
import app.music.domain.AudioPlayerController
import app.music.domain.AuthRepository
import app.music.domain.AuthenticationExpiredException
import app.music.domain.DailyListeningStat
import app.music.domain.DownloadsState
import app.music.domain.InviteStatuses
import app.music.domain.LibraryPage
import app.music.domain.LikedSongsDownloadState
import app.music.domain.ListeningEvent
import app.music.domain.ListeningEventTypeStat
import app.music.domain.LocalDownloadedAudio
import app.music.domain.Lyrics
import app.music.domain.MusicRepository
import app.music.domain.PlaybackState
import app.music.domain.PlaybackStatus
import app.music.domain.Playlist
import app.music.domain.PlaylistTrack
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.ProxyConfig
import app.music.domain.ProxyType
import app.music.domain.QueueItem
import app.music.domain.RecommendationItem
import app.music.domain.RecommendationWave
import app.music.domain.ResolvedAudioStream
import app.music.domain.SettingsRepository
import app.music.domain.TopTrackStat
import app.music.domain.Track
import app.music.domain.TrackSource
import app.music.domain.TrackDownload
import app.music.domain.TrackDownloadManager
import app.music.domain.TrackDownloadStatus
import app.music.domain.User
import app.music.domain.downloadKey
import app.music.extractor.AudioSourceProvider
import app.music.navigation.AppDestination
import app.music.player.PlaybackNavigationDispatcher
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.TestCoroutineScheduler
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlin.random.Random
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class AppViewModelTest {
    private lateinit var testScheduler: TestCoroutineScheduler

    @BeforeTest
    fun setUp() {
        PlaybackNavigationDispatcher.resetForTests()
        testScheduler = TestCoroutineScheduler()
        Dispatchers.setMain(UnconfinedTestDispatcher(testScheduler))
    }

    @AfterTest
    fun tearDown() {
        PlaybackNavigationDispatcher.resetForTests()
        Dispatchers.resetMain()
    }

    @Test
    fun startsLoggedOutAndLoadsSettingsFromRepository() {
        val harness = Harness(
            loggedIn = false,
            settingsUrl = "http://192.168.1.10:18080",
            proxy = ProxyConfig(ProxyType.HTTP, "proxy.local", 3128),
        )

        val state = harness.viewModel.uiState.value
        assertEquals(SessionUiState.LoggedOut, state.session)
        assertEquals(AppDestination.WAVE, state.destination)
        assertEquals("http://192.168.1.10:18080", state.settingsDraft.serverUrl)
        assertEquals(ProxyType.HTTP, state.settingsDraft.proxyType)
        assertEquals("proxy.local", state.settingsDraft.proxyHost)
        assertEquals("3128", state.settingsDraft.proxyPort)
        assertEquals(0, harness.auth.currentUserCalls)
    }

    @Test
    fun restoresSessionAndPrefetchesFavoritesAndReactions() {
        val user = User("u1", "alex", "admin")
        val liked = track("t1", "Liked")
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(user),
            likedPageResult = Result.success(LibraryPage(listOf(liked), total = 1)),
        )

        val state = harness.viewModel.uiState.value
        assertEquals(SessionUiState.LoggedIn(user), state.session)
        assertEquals(listOf(liked), state.favorites.items)
        assertTrue(state.favorites.hasLoaded)
        assertEquals(1, state.reactions["t1"])
        assertEquals(1, harness.auth.currentUserCalls)
        assertEquals(1, harness.music.likedCalls)
        assertEquals(0, harness.music.playlistsCalls)
    }

    @Test
    fun restoreSessionUnauthorizedClearsSessionAndStopsPlayback() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.failure(ApiException(401, "UNAUTHORIZED", "token expired")),
        )

        val state = harness.viewModel.uiState.value
        assertEquals(SessionUiState.LoggedOut, state.session)
        assertEquals("token expired", state.authNotice)
        assertEquals(1, harness.auth.logoutCalls)
        assertEquals(1, harness.player.stopCalls)
    }

    @Test
    fun restoreNetworkErrorShowsRetryAndRetryCanSucceed() {
        val user = User("u1", "alex", "admin")
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.failure(ApiException(503, "UNAVAILABLE", "Сервер недоступен")),
        )

        val failed = harness.viewModel.uiState.value
        assertEquals(SessionUiState.RestoreError("Сервер недоступен"), failed.session)
        assertEquals(0, harness.auth.logoutCalls)

        harness.auth.currentUserResult = Result.success(user)
        harness.viewModel.retrySession()

        assertEquals(SessionUiState.LoggedIn(user), harness.viewModel.uiState.value.session)
        assertEquals(2, harness.auth.currentUserCalls)
    }

    @Test
    fun logoutFromRestoreErrorClearsSessionAndTokens() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.failure(IllegalStateException("network")),
        )
        assertEquals(
            SessionUiState.RestoreError("network"),
            harness.viewModel.uiState.value.session,
        )

        harness.viewModel.logoutFromRestoreError()

        assertEquals(SessionUiState.LoggedOut, harness.viewModel.uiState.value.session)
        assertEquals(1, harness.auth.logoutCalls)
        assertEquals(1, harness.player.stopCalls)
    }

    @Test
    fun submitAuthValidatesFormServerAndProxyBeforeNetworkCall() {
        val user = User("u1", "alex", "user")
        val harness = Harness(loggedIn = false, loginResult = Result.success(user))
        val vm = harness.viewModel

        vm.submitAuth()
        assertEquals("Введите имя пользователя", vm.uiState.value.authForm.error)
        assertEquals(0, harness.auth.loginCalls)

        vm.onAuthUsernameChange(" alex ")
        vm.onAuthPasswordChange("secret")
        vm.onServerUrlChange("   ")
        vm.submitAuth()
        assertEquals("Укажите URL сервера", vm.uiState.value.authForm.error)
        assertEquals(0, harness.auth.loginCalls)

        vm.onServerUrlChange(" http://10.0.2.2:18080/ ")
        vm.onProxyTypeChange(ProxyType.HTTP)
        assertEquals("8080", vm.uiState.value.settingsDraft.proxyPort)
        vm.submitAuth()
        assertEquals("Укажите хост прокси", vm.uiState.value.authForm.error)
        assertEquals(0, harness.auth.loginCalls)

        vm.onProxyHostChange(" 127.0.0.1 ")
        vm.submitAuth()

        assertEquals(1, harness.auth.loginCalls)
        assertEquals("alex", harness.auth.lastUsername)
        assertEquals("secret", harness.auth.lastPassword)
        assertEquals("http://10.0.2.2:18080", harness.settings.url)
        assertEquals(ProxyType.HTTP, harness.settings.proxy.type)
        assertEquals("127.0.0.1", harness.settings.proxy.host)
        assertEquals(8080, harness.settings.proxy.port)
        assertEquals(SessionUiState.LoggedIn(user), vm.uiState.value.session)
        assertFalse(vm.uiState.value.authForm.isSubmitting)
        assertEquals("", vm.uiState.value.authForm.password)
    }

    @Test
    fun registerSendsInviteCodeAndShowsApiError() {
        val user = User("u2", "newbie", "user")
        val harness = Harness(
            loggedIn = false,
            registerResult = Result.failure(
                ApiException(409, "USERNAME_TAKEN", "Username is already taken"),
            ),
        )
        val vm = harness.viewModel
        vm.onAuthModeChange(AuthMode.REGISTER)
        vm.onAuthUsernameChange(" newbie ")
        vm.onAuthPasswordChange("secret")
        vm.onAuthInviteCodeChange(" INV-42 ")
        vm.submitAuth()

        assertEquals(1, harness.auth.registerCalls)
        assertEquals("newbie", harness.auth.lastUsername)
        assertEquals("INV-42", harness.auth.lastInviteCode)
        assertEquals("Username is already taken", vm.uiState.value.authForm.error)
        assertFalse(vm.uiState.value.authForm.isSubmitting)
        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)

        harness.auth.registerResult = Result.success(user)
        vm.submitAuth()
        assertEquals(SessionUiState.LoggedIn(user), vm.uiState.value.session)
        assertEquals(AppDestination.WAVE, vm.uiState.value.destination)
    }

    @Test
    fun searchHandlesSuccessBlankAndFailure() {
        val harness = Harness(loggedIn = false)
        val vm = harness.viewModel
        val found = track("t1", "Never Gonna Give You Up")
        harness.extractor.searchResult = Result.success(listOf(found))

        vm.onSearchQueryChange("  Rick Astley  ")
        vm.submitSearch()

        assertEquals(listOf("Rick Astley"), harness.extractor.queries)
        assertEquals(listOf(found), vm.uiState.value.search.results)
        assertTrue(vm.uiState.value.search.hasSearched)
        assertFalse(vm.uiState.value.search.isLoading)
        assertNull(vm.uiState.value.search.error)

        vm.onSearchQueryChange("   ")
        vm.submitSearch()
        assertEquals("Введите поисковый запрос", vm.uiState.value.search.error)
        assertTrue(vm.uiState.value.search.results.isEmpty())
        assertEquals(1, harness.extractor.queries.size)

        vm.onSearchQueryChange("offline query")
        harness.extractor.searchResult = Result.failure(
            ApiException(503, "UNAVAILABLE", "Extractor offline"),
        )
        vm.submitSearch()
        assertEquals("Extractor offline", vm.uiState.value.search.error)
        assertTrue(vm.uiState.value.search.results.isEmpty())
        assertFalse(vm.uiState.value.search.isLoading)
        assertTrue(vm.uiState.value.search.hasSearched)
    }

    @Test
    fun searchAuthenticationExpiredLogsOut() {
        val harness = Harness(loggedIn = true, currentUserResult = Result.success(User("u", "a", "user")))
        harness.extractor.searchResult = Result.failure(AuthenticationExpiredException())
        val vm = harness.viewModel

        vm.onSearchQueryChange("test")
        vm.submitSearch()

        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)
        assertEquals(1, harness.auth.logoutCalls)
        assertNotNull(vm.uiState.value.authNotice)
    }

    @Test
    fun favoritesFailureFallsBackToCachedTracks() {
        val cached = track("cached-1", "Cached song")
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.failure(IllegalStateException("offline")),
            cachedPageResult = Result.success(LibraryPage(listOf(cached), total = 1)),
        )

        val favorites = harness.viewModel.uiState.value.favorites
        assertEquals(listOf(cached), favorites.items)
        assertTrue(favorites.usingCache)
        assertTrue(favorites.hasLoaded)
        assertFalse(favorites.isLoading)
        assertTrue(favorites.error?.contains("offline") == true)
        assertTrue(favorites.error?.contains("сохранённые треки") == true)
        assertEquals(1, harness.viewModel.uiState.value.reactions["cached-1"])
    }

    @Test
    fun favoritesFailureWithoutCacheShowsErrorAndRetryLoadsFreshList() {
        val fresh = track("t2", "Fresh song")
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.failure(IllegalStateException("offline")),
            cachedPageResult = Result.failure(IllegalStateException("no cache")),
        )
        val vm = harness.viewModel

        assertTrue(vm.uiState.value.favorites.items.isEmpty())
        assertEquals("offline", vm.uiState.value.favorites.error)
        assertTrue(vm.uiState.value.favorites.hasLoaded)

        harness.music.likedPageResult = Result.success(LibraryPage(listOf(fresh), total = 1))
        vm.refreshFavorites()

        assertEquals(listOf(fresh), vm.uiState.value.favorites.items)
        assertNull(vm.uiState.value.favorites.error)
        assertFalse(vm.uiState.value.favorites.isRefreshing)
        assertFalse(vm.uiState.value.favorites.usingCache)
    }

    @Test
    fun favoritesRefreshFailureKeepsPreviouslyLoadedTracks() {
        val initial = track("t1", "Initial")
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.success(LibraryPage(listOf(initial), total = 1)),
            cachedPageResult = Result.success(LibraryPage()),
        )
        val vm = harness.viewModel
        assertEquals(listOf(initial), vm.uiState.value.favorites.items)

        harness.music.likedPageResult = Result.failure(IllegalStateException("offline"))
        vm.refreshFavorites()

        assertEquals(listOf(initial), vm.uiState.value.favorites.items)
        assertFalse(vm.uiState.value.favorites.usingCache)
        assertTrue(vm.uiState.value.favorites.error?.contains("offline") == true)
        assertFalse(vm.uiState.value.favorites.isRefreshing)
    }

    @Test
    fun favoritesAuthenticationExpiredLogsOutInsteadOfShowingCache() {
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.failure(AuthenticationExpiredException()),
            cachedPageResult = Result.success(LibraryPage(listOf(track("c", "Cached")))),
        )

        assertEquals(SessionUiState.LoggedOut, harness.viewModel.uiState.value.session)
        assertTrue(harness.viewModel.uiState.value.favorites.items.isEmpty())
        assertEquals(1, harness.auth.logoutCalls)
        assertEquals(0, harness.music.cachedCalls)
    }

    @Test
    fun reactionsTogglePersistAndRefreshFavorites() {
        val likedTrack = track("t1", "Song")
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.success(LibraryPage()),
        )
        val vm = harness.viewModel
        assertEquals(1, harness.music.likedCalls)

        vm.onLike(likedTrack)
        assertEquals(listOf(reaction("t1", 1)), harness.music.reactionCalls)
        assertEquals(1, vm.uiState.value.reactions["t1"])
        assertTrue(vm.uiState.value.pendingReactionIds.isEmpty())
        assertEquals(2, harness.music.likedCalls)

        harness.music.likedPageResult = Result.success(LibraryPage(listOf(likedTrack), total = 1))
        vm.selectDestination(AppDestination.LIBRARY)
        assertEquals(listOf(likedTrack), vm.uiState.value.favorites.items)
        assertEquals(1, vm.uiState.value.reactions["t1"])

        harness.music.likedPageResult = Result.success(LibraryPage())
        vm.onLike(likedTrack)
        assertEquals(
            listOf(reaction("t1", 1), reaction("t1", 0)),
            harness.music.reactionCalls,
        )
        assertEquals(0, vm.uiState.value.reactions["t1"])

        vm.onDislike(likedTrack)
        assertEquals(
            listOf(
                reaction("t1", 1),
                reaction("t1", 0),
                reaction("t1", -1),
            ),
            harness.music.reactionCalls,
        )
        assertEquals(-1, vm.uiState.value.reactions["t1"])
    }

    @Test
    fun reactionWithoutTrackIdShowsHintAndSkipsNetwork() {
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        val unsynced = track(id = null, title = "Unsynced")

        vm.onLike(unsynced)

        assertTrue(harness.music.reactionCalls.isEmpty())
        assertTrue(vm.uiState.value.snackbarMessage?.contains("синхронизации") == true)
    }

    @Test
    fun reactionFailureRestoresPendingStateAndShowsMessage() {
        val harness = Harness(
            loggedIn = true,
            setReactionResult = Result.failure(IllegalStateException("cannot save reaction")),
        )
        val vm = harness.viewModel
        val liked = track("t1", "Song")

        vm.onLike(liked)

        assertEquals(listOf(reaction("t1", 1)), harness.music.reactionCalls)
        assertNull(vm.uiState.value.reactions["t1"])
        assertTrue(vm.uiState.value.pendingReactionIds.isEmpty())
        assertEquals("cannot save reaction", vm.uiState.value.snackbarMessage)
    }

    @Test
    fun reactionUnauthorizedExpiresSession() {
        val harness = Harness(
            loggedIn = true,
            setReactionResult = Result.failure(ApiException(401, "UNAUTHORIZED", "expired")),
        )
        val vm = harness.viewModel

        vm.onLike(track("t1", "Song"))

        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)
        assertEquals(1, harness.auth.logoutCalls)
        assertTrue(vm.uiState.value.pendingReactionIds.isEmpty())
    }

    @Test
    fun playTrackDelegatesQueueAndShowsPlaybackErrorInSnackbar() {
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        val first = track("t1", "One")
        val second = track("t2", "Two")

        vm.playTrack(first, listOf(first, second))
        assertEquals(first to listOf(first, second), harness.player.played)
        assertEquals(first, vm.uiState.value.playback.currentTrack)

        harness.player.playError = IllegalStateException("source unavailable")
        vm.playTrack(first, listOf(first, second))
        assertEquals("source unavailable", vm.uiState.value.snackbarMessage)
    }

    @Test
    fun playbackControlsDelegateAndSeekIsClampedToDuration() {
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        val playbackTrack = track("t1", "Song")
        harness.player.state.value = PlaybackState(
            currentTrack = playbackTrack,
            queue = listOf(playbackTrack),
            status = PlaybackStatus.PLAYING,
            positionMs = 250L,
            durationMs = 1_000L,
        )

        vm.togglePlayPause()
        vm.seekTo(1_500L)
        vm.next()
        vm.previous()

        assertEquals(1, harness.player.toggleCalls)
        assertEquals(listOf(1_000L), harness.player.seeks)
        assertEquals(1, harness.player.nextCalls)
        assertEquals(1, harness.player.previousCalls)
        assertEquals(playbackTrack, vm.uiState.value.playback.currentTrack)
    }

    @Test
    fun navigationLoadsLibraryTabsLazilyAndPlayerRequiresTrack() {
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        assertEquals(AppDestination.WAVE, vm.uiState.value.destination)
        assertEquals(1, harness.music.likedCalls)
        assertEquals(0, harness.music.playlistsCalls)

        vm.selectDestination(AppDestination.SETTINGS)
        assertEquals(AppDestination.SETTINGS, vm.uiState.value.destination)
        assertEquals(1, harness.music.likedCalls)

        vm.selectDestination(AppDestination.LIBRARY)
        assertEquals(AppDestination.LIBRARY, vm.uiState.value.destination)
        assertEquals(2, harness.music.likedCalls)
        assertEquals(0, harness.music.playlistsCalls)

        harness.music.playlistsResult = Result.success(
            listOf(Playlist(id = "pl1", ownerId = "u1", ownerUsername = "alex", title = "Mix")),
        )
        vm.selectLibraryTab(LibraryTab.PLAYLISTS)
        assertEquals(1, harness.music.playlistsCalls)
        assertEquals(listOf("pl1"), vm.uiState.value.playlists.items.map { it.id })
        vm.selectDestination(AppDestination.SEARCH)
        vm.selectDestination(AppDestination.LIBRARY)
        assertEquals(1, harness.music.playlistsCalls)

        vm.openPlayer()
        assertFalse(vm.uiState.value.playerExpanded)
        harness.player.state.value = PlaybackState(
            currentTrack = track("t1", "Song"),
            status = PlaybackStatus.PAUSED,
        )
        vm.openPlayer()
        assertTrue(vm.uiState.value.playerExpanded)
        vm.closePlayer()
        assertFalse(vm.uiState.value.playerExpanded)
    }

    @Test
    fun saveSettingsValidatesNormalizesAndPersists() {
        val harness = Harness(loggedIn = true, settingsUrl = "http://music.local:18080")
        val vm = harness.viewModel

        vm.onServerUrlChange("  http://music.local:18080/  ")
        vm.onProxyTypeChange(ProxyType.SOCKS5)
        vm.onProxyHostChange(" 127.0.0.1 ")
        vm.onProxyUsernameChange(" user ")
        vm.onProxyPasswordChange("secret")
        vm.saveSettings()

        assertEquals("http://music.local:18080", harness.settings.url)
        assertEquals(ProxyType.SOCKS5, harness.settings.proxy.type)
        assertEquals("127.0.0.1", harness.settings.proxy.host)
        assertEquals(1080, harness.settings.proxy.port)
        assertEquals("user", harness.settings.proxy.username)
        assertEquals("secret", harness.settings.proxy.password)
        assertEquals("Настройки сохранены", vm.uiState.value.settingsMessage)
        assertNull(vm.uiState.value.settingsError)
        assertEquals("http://music.local:18080", vm.uiState.value.settingsDraft.serverUrl)

        vm.onServerUrlChange("not-a-url")
        vm.saveSettings()
        assertEquals("URL сервера должен начинаться с http:// или https://", vm.uiState.value.settingsError)
        assertNull(vm.uiState.value.settingsMessage)
        assertEquals("http://music.local:18080", harness.settings.url)
    }

    @Test
    fun changingServerOriginLogsOutAndStopsPlayback() {
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel

        vm.onServerUrlChange("https://another-music.example")
        vm.saveSettings()

        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)
        assertEquals("Сервер изменён. Войдите снова.", vm.uiState.value.authNotice)
        assertEquals(1, harness.auth.logoutCalls)
        assertEquals(1, harness.player.stopCalls)
        assertEquals("https://another-music.example", harness.settings.url)
        assertEquals("https://another-music.example", vm.uiState.value.settingsDraft.serverUrl)
    }

    @Test
    fun snackbarConsumptionOnlyClearsMatchingMessage() {
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        harness.player.playError = IllegalStateException("playback failed")
        vm.playTrack(track("t1", "Song"))
        val message = vm.uiState.value.snackbarMessage
        assertNotNull(message)

        vm.consumeSnackbar("another message")
        assertEquals(message, vm.uiState.value.snackbarMessage)
        vm.consumeSnackbar(message)
        assertNull(vm.uiState.value.snackbarMessage)
    }

    @Test
    fun wavePrimaryStartsWaveWithRecommendationIdsAndTogglesPause() {
        val items = (1..5).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = items),
        )
        val vm = harness.viewModel

        vm.onWavePrimaryClick()

        assertEquals(1, harness.music.waveCalls)
        val state = vm.uiState.value
        assertTrue(state.wave.isActive)
        assertFalse(state.wave.isLoading)
        assertEquals("batch-1", state.wave.batchId)
        assertEquals(items.first(), state.wave.current)
        assertEquals(items.drop(1), state.wave.upcoming)
        assertEquals(
            items.map { QueueItem(it.track, it.recommendationId) },
            harness.player.playedQueue,
        )
        assertEquals(0, harness.player.playedQueueStartIndex)
        assertEquals("rec-1", state.playback.currentRecommendationId)

        vm.onWavePrimaryClick()
        assertEquals(1, harness.player.toggleCalls)
        assertEquals(1, harness.music.waveCalls)
        assertEquals(PlaybackStatus.PAUSED, harness.player.state.value.status)

        vm.onWavePrimaryClick()
        assertEquals(2, harness.player.toggleCalls)
        assertEquals(1, harness.music.waveCalls)
        assertEquals(PlaybackStatus.PLAYING, harness.player.state.value.status)
    }

    @Test
    fun waveStartsAnewWhenAnotherTrackIsPlaying() {
        val initialWave = (1..5).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = initialWave),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()
        assertEquals(1, harness.music.waveCalls)

        val plain = track("plain", "Plain Track")
        harness.player.state.value = PlaybackState(
            currentTrack = plain,
            queue = listOf(plain),
            queueItems = listOf(QueueItem(plain, null)),
            currentIndex = 0,
            status = PlaybackStatus.PLAYING,
        )
        val nextWave = (9..13).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        harness.music.waveResults += Result.success(
            RecommendationWave(
                "batch-2",
                coldStart = false,
                items = nextWave,
            ),
        )
        vm.onWavePrimaryClick()

        assertEquals(2, harness.music.waveCalls)
        assertEquals(nextWave.map { it.recommendationId }, harness.player.playedQueue?.map { it.recommendationId })
        assertEquals("rec-9", vm.uiState.value.playback.currentRecommendationId)
    }

    @Test
    fun waveAutoLoadsNextBatchAtThreeRemainingTracksWithoutDuplicates() {
        val items = (1..5).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = items),
        )
        harness.music.waveResults += Result.success(
            RecommendationWave(
                "batch-2",
                coldStart = false,
                items = listOf(
                    rec("rec-6", track("w6", "Wave 6")),
                    rec("rec-7", track("w7", "Wave 7")),
                    items[1],
                ),
            ),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()
        assertEquals(1, harness.music.waveCalls)
        assertTrue(harness.player.appendCalls.isEmpty())

        val playback = harness.player.state.value
        harness.player.state.value = playback.copy(
            currentIndex = 1,
            currentTrack = items[1].track,
            currentRecommendationId = "rec-2",
        )

        assertEquals(2, harness.music.waveCalls)
        assertEquals(1, harness.player.appendCalls.size)
        assertEquals(
            listOf("rec-6", "rec-7"),
            harness.player.appendCalls.single().map { it.recommendationId },
        )
        assertEquals(7, vm.uiState.value.playback.queueItems.size)
        assertEquals(
            listOf("rec-3", "rec-4", "rec-5", "rec-6", "rec-7"),
            vm.uiState.value.wave.upcoming.map { it.recommendationId },
        )
        assertTrue(harness.player.replaceQueueCalls.isEmpty())

        harness.player.state.value = harness.player.state.value.copy(positionMs = 750L)
        assertEquals(2, harness.music.waveCalls)
    }

    @Test
    fun waveReusesServerSessionIdAcrossBatches() {
        val items = (1..5).map { index ->
            rec("rec-$index", track("ws$index", "Wave Session $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave(
                "batch-1",
                coldStart = false,
                items = items,
                sessionId = "server-session-1",
            ),
        )
        harness.music.waveResults += Result.success(
            RecommendationWave(
                "batch-2",
                coldStart = false,
                items = listOf(rec("rec-10", track("ws10", "Wave Session 10"))),
                sessionId = "server-session-1",
            ),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()

        assertEquals("server-session-1", vm.uiState.value.wave.sessionId)
        assertEquals(1, harness.music.waveSessionCalls.size)
        assertTrue(!harness.music.waveSessionCalls.single().isNullOrBlank())

        val playback = harness.player.state.value
        harness.player.state.value = playback.copy(
            currentIndex = 1,
            currentTrack = items[1].track,
            currentRecommendationId = "rec-2",
        )

        assertEquals(2, harness.music.waveSessionCalls.size)
        assertEquals("server-session-1", harness.music.waveSessionCalls[1])
    }

    @Test
    fun waveAutoLoadStopsAfterEmptyOrDuplicateBatch() {
        val items = (1..5).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = items),
        )
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-2", coldStart = false, items = listOf(items[1])),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()

        val playback = harness.player.state.value
        harness.player.state.value = playback.copy(
            currentIndex = 1,
            currentTrack = items[1].track,
            currentRecommendationId = "rec-2",
        )

        assertEquals(2, harness.music.waveCalls)
        assertTrue(harness.player.appendCalls.isEmpty())
        assertEquals("Новых рекомендаций пока нет.", vm.uiState.value.wave.message)

        harness.player.state.value = harness.player.state.value.copy(positionMs = 900L)
        assertEquals(2, harness.music.waveCalls)
    }

    @Test
    fun waveLikePassesRecommendationIdWithoutAdvancing() {
        val first = rec("rec-1", track("w1", "Wave One"))
        val second = rec("rec-2", track("w2", "Wave Two"))
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = listOf(first, second)),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()

        vm.onLike(first.track)

        assertEquals(listOf(reaction("w1", 1, "rec-1")), harness.music.reactionCalls)
        assertEquals(0, harness.player.nextCalls)
        assertEquals(0, harness.music.enqueuedEventsCount)
        assertEquals(1, vm.uiState.value.reactions["w1"])
    }

    @Test
    fun waveDislikePassesRecommendationIdAndAdvancesImmediately() {
        val first = rec("rec-1", track("w1", "Wave One"))
        val second = rec("rec-2", track("w2", "Wave Two"))
        val freshItems = (10..14).map { index ->
            rec("rec-$index", track("w$index", "Fresh Wave $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = listOf(first, second)),
        )
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-2", coldStart = false, items = freshItems),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()

        vm.onDislike(first.track)

        assertEquals(listOf(reaction("w1", -1, "rec-1")), harness.music.reactionCalls)
        assertEquals(1, harness.player.nextCalls)
        assertEquals(0, harness.music.enqueuedEventsCount)
        assertEquals(freshItems.first().track, vm.uiState.value.playback.currentTrack)
        assertEquals("rec-10", vm.uiState.value.playback.currentRecommendationId)
        assertEquals(-1, vm.uiState.value.reactions["w1"])
        assertTrue(vm.uiState.value.wave.items.none { it.track.playbackKey == first.track.playbackKey })
        assertTrue(vm.uiState.value.wave.items.none { it.track.playbackKey == second.track.playbackKey })
        assertTrue(harness.music.dislikedTracks.any { it.playbackKey == first.track.playbackKey })
        assertTrue(
            harness.music.operationLog.lastIndexOf("flush") <
                harness.music.operationLog.lastIndexOf("wave"),
        )
        assertEquals(
            listOf(QueueItem(first.track, "rec-1")),
            harness.player.replaceQueueCalls.single(),
        )
    }

    @Test
    fun ordinaryTrackReactionPassesNullRecommendationId() {
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        val normal = track("n1", "Ordinary")
        vm.playTrack(normal)

        vm.onLike(normal)
        vm.onDislike(normal)

        assertEquals(
            listOf(
                reaction("n1", 1),
                reaction("n1", -1),
            ),
            harness.music.reactionCalls,
        )
        assertEquals(0, harness.player.nextCalls)
        assertFalse(vm.uiState.value.wave.isActive)
        assertEquals(0, harness.music.enqueuedEventsCount)
    }

    @Test
    fun waveDislikeAtQueueEndLoadsNextBatchThenAdvances() {
        val first = rec("rec-1", track("w1", "Wave One"))
        val next = rec("rec-2", track("w2", "Wave Two"))
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = listOf(first)),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()
        assertEquals(first.track, vm.uiState.value.playback.currentTrack)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-2", coldStart = false, items = listOf(next)),
        )

        vm.onDislike(first.track)

        assertTrue(harness.music.waveCalls >= 2)
        assertEquals(listOf(reaction("w1", -1, "rec-1")), harness.music.reactionCalls)
        assertEquals(1, harness.player.nextCalls)
        assertEquals(next.track, vm.uiState.value.playback.currentTrack)
        assertEquals("rec-2", vm.uiState.value.playback.currentRecommendationId)
    }

    @Test
    fun waveLowYieldRetriesAtMostThreeTimesWithDelay() {
        val first = rec("rec-1", track("w1", "Wave One"))
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = listOf(first)),
        )
        repeat(3) {
            harness.music.waveResults += Result.success(
                RecommendationWave("empty-$it", coldStart = false, items = emptyList()),
            )
        }
        val vm = harness.viewModel

        vm.onWavePrimaryClick()
        assertEquals(1, harness.music.waveCalls)
        assertEquals(1, harness.music.flushCalls)
        assertEquals(first.track, vm.uiState.value.playback.currentTrack)

        repeat(3) {
            testScheduler.advanceTimeBy(1_500L)
            testScheduler.runCurrent()
        }
        assertEquals(4, harness.music.waveCalls)
        assertEquals(4, harness.music.flushCalls)
        assertEquals(4_500L, testScheduler.currentTime)

        testScheduler.advanceTimeBy(5_000L)
        testScheduler.runCurrent()
        assertEquals(4, harness.music.waveCalls)
        assertTrue(vm.uiState.value.wave.isActive)
        assertEquals("Новых рекомендаций пока нет.", vm.uiState.value.wave.message)
    }

    @Test
    fun waveFiltersBlockedTracksBeforeAddingThemToQueue() {
        val items = (1..6).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val blocked = items[2]
        val harness = Harness(loggedIn = true)
        harness.music.blockedPredicate = { track ->
            track.playbackKey == blocked.track.playbackKey
        }
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = items),
        )
        val vm = harness.viewModel

        vm.onWavePrimaryClick()

        assertEquals(1, harness.music.waveCalls)
        assertTrue(harness.music.blockedChecks.any {
            it.playbackKey == blocked.track.playbackKey
        })
        assertEquals(
            items.filterNot { it.recommendationId == blocked.recommendationId }
                .map { QueueItem(it.track, it.recommendationId) },
            harness.player.playedQueue,
        )
        assertTrue(vm.uiState.value.wave.items.none {
            it.recommendationId == blocked.recommendationId
        })
    }

    @Test
    fun waveFlushesBeforeEveryRequestAndFlushFailureIsNonFatal() {
        val firstBatch = (1..5).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val secondBatch = (6..10).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.flushError = IllegalStateException("events unavailable")
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = firstBatch),
        )
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-2", coldStart = false, items = secondBatch),
        )
        val vm = harness.viewModel

        vm.onWavePrimaryClick()

        assertEquals(1, harness.music.waveCalls)
        assertEquals(1, harness.music.flushCalls)
        assertEquals(listOf("flush", "wave"), harness.music.operationLog)
        assertNull(vm.uiState.value.wave.error)

        val playback = harness.player.state.value
        harness.player.state.value = playback.copy(
            currentIndex = 1,
            currentTrack = firstBatch[1].track,
            currentRecommendationId = "rec-2",
        )

        assertEquals(2, harness.music.waveCalls)
        assertEquals(2, harness.music.flushCalls)
        assertEquals(
            listOf("flush", "wave", "flush", "wave"),
            harness.music.operationLog,
        )
        assertEquals(10, vm.uiState.value.playback.queueItems.size)
    }

    @Test
    fun twoConsecutiveSkipsRebuildTailFlushAndFetchFreshBatch() {
        val items = (1..8).map { index ->
            rec("rec-$index", track("w$index", "Wave $index"))
        }
        val freshItems = (20..24).map { index ->
            rec("rec-$index", track("f$index", "Fresh $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = items),
        )
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-2", coldStart = false, items = freshItems),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()
        assertEquals(1, harness.music.waveCalls)

        val firstSkip = harness.player.state.value.copy(
            currentIndex = 1,
            currentTrack = items[1].track,
            currentRecommendationId = "rec-2",
            positionMs = 1_000L,
        )
        harness.player.state.value = firstSkip
        assertEquals(1, harness.music.waveCalls)
        assertTrue(harness.player.replaceQueueCalls.isEmpty())

        harness.player.state.value = firstSkip.copy(
            currentIndex = 2,
            currentTrack = items[2].track,
            currentRecommendationId = "rec-3",
            positionMs = 0L,
        )

        assertEquals(2, harness.music.waveCalls)
        assertEquals(2, harness.music.flushCalls)
        assertEquals(
            listOf(QueueItem(items[2].track, "rec-3")),
            harness.player.replaceQueueCalls.single(),
        )
        assertEquals(items[2].track, vm.uiState.value.playback.currentTrack)
        assertEquals("rec-3", vm.uiState.value.playback.currentRecommendationId)
        assertEquals(
            listOf(items[2].recommendationId) + freshItems.map { it.recommendationId },
            vm.uiState.value.playback.queueItems.map { it.recommendationId },
        )
        assertEquals(
            freshItems.map { it.recommendationId },
            vm.uiState.value.wave.upcoming.map { it.recommendationId },
        )
        assertTrue(vm.uiState.value.wave.items.none { it.recommendationId == "rec-4" })
    }

    @Test
    fun unsyncedWaveDislikeStoresLocalBlacklistAndRebuildsTail() {
        val first = rec("rec-1", track(id = null, title = "Metadata Only"))
        val freshItems = (30..34).map { index ->
            rec("rec-$index", track("f$index", "Fresh $index"))
        }
        val harness = Harness(loggedIn = true)
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-1", coldStart = false, items = listOf(first)),
        )
        harness.music.waveResults += Result.success(
            RecommendationWave("batch-2", coldStart = false, items = freshItems),
        )
        val vm = harness.viewModel
        vm.onWavePrimaryClick()

        vm.onDislike(first.track)

        assertTrue(harness.music.reactionCalls.isEmpty())
        assertEquals(
            listOf(first.track.playbackKey),
            harness.music.dislikedTracks.map { it.playbackKey },
        )
        assertEquals(freshItems.first().track, vm.uiState.value.playback.currentTrack)
        assertEquals(1, harness.player.nextCalls)
        assertEquals(2, harness.music.waveCalls)
    }

    @Test
    fun playlistsLoadLazilyAndCreatePersonalOrCollaborativePlaylist() {
        val existing = playlist(id = "pl-old", title = "Old", trackCount = 2)
        val harness = Harness(loggedIn = true)
        harness.music.playlistsResult = Result.success(listOf(existing))
        harness.music.createPlaylistHandler = { title, collaborative ->
            Result.success(
                playlist(
                    id = "pl-new",
                    title = title,
                    collaborative = collaborative,
                ),
            )
        }
        val vm = harness.viewModel
        assertEquals(0, harness.music.playlistsCalls)

        vm.openCreatePlaylist()
        assertEquals(true, vm.uiState.value.playlists.createDialogOpen)
        vm.onCreatePlaylistTitleChange("   ")
        vm.submitCreatePlaylist()
        assertEquals("Введите название плейлиста", vm.uiState.value.playlists.createError)
        assertTrue(harness.music.createCalls.isEmpty())

        vm.onCreatePlaylistTitleChange("  Дорога  ")
        vm.onCreatePlaylistCollaborativeChange(true)
        vm.submitCreatePlaylist()

        assertEquals(listOf("Дорога" to true), harness.music.createCalls)
        assertFalse(vm.uiState.value.playlists.createDialogOpen)
        assertNull(vm.uiState.value.playlists.createError)
        assertEquals("Дорога", vm.uiState.value.playlists.items.first().title)
        assertTrue(vm.uiState.value.playlists.items.first().isCollaborative)
        assertEquals("Плейлист создан", vm.uiState.value.snackbarMessage)
    }

    @Test
    fun playlistCreateFailureKeepsDialogOpenWithError() {
        val harness = Harness(loggedIn = true)
        harness.music.createPlaylistHandler = { _, _ ->
            Result.failure(ApiException(400, "VALIDATION_ERROR", "bad playlist"))
        }
        val vm = harness.viewModel
        vm.openCreatePlaylist()
        vm.onCreatePlaylistTitleChange("Bad")
        vm.submitCreatePlaylist()

        assertEquals("bad playlist", vm.uiState.value.playlists.createError)
        assertTrue(vm.uiState.value.playlists.createDialogOpen)
        assertFalse(vm.uiState.value.playlists.isCreating)
        assertTrue(vm.uiState.value.playlists.items.isEmpty())
    }

    @Test
    fun openPlaylistLoadsDetailRetriesErrorsAndPlayAllUsesNullRecommendations() {
        val one = track("p1", "First")
        val two = track("p2", "Second")
        val detail = Playlist(
            id = "pl1",
            ownerId = "u1",
            ownerUsername = "alex",
            title = "Mix",
            trackCount = 2,
            tracks = listOf(
                PlaylistTrack(two, position = 2),
                PlaylistTrack(one, position = 1),
            ),
        )
        val harness = Harness(loggedIn = true)
        harness.music.playlistDetailResults["pl1"] = Result.success(detail)
        val vm = harness.viewModel

        vm.openPlaylist("pl1")

        assertEquals(listOf("pl1"), harness.music.detailCalls)
        assertEquals(detail, vm.uiState.value.playlists.selectedPlaylist)
        assertFalse(vm.uiState.value.playlists.isDetailLoading)
        assertNull(vm.uiState.value.playlists.detailError)

        vm.playSelectedPlaylist()

        assertEquals(
            listOf(
                QueueItem(one, recommendationId = null),
                QueueItem(two, recommendationId = null),
            ),
            harness.player.playedQueue,
        )
        assertEquals(0, harness.player.playedQueueStartIndex)
        assertFalse(vm.uiState.value.wave.isActive)
        assertNull(vm.uiState.value.playback.currentRecommendationId)

        harness.music.playlistDetailResults["pl2"] =
            Result.failure(IllegalStateException("not available"))
        vm.openPlaylist("pl2")
        assertEquals("not available", vm.uiState.value.playlists.detailError)
        assertNull(vm.uiState.value.playlists.selectedPlaylist)
        assertFalse(vm.uiState.value.playlists.isDetailLoading)

        val recovered = playlist(id = "pl2", title = "Recovered", trackCount = 0)
        harness.music.playlistDetailResults["pl2"] = Result.success(recovered)
        vm.retryPlaylist()
        assertEquals(recovered, vm.uiState.value.playlists.selectedPlaylist)
        assertEquals(listOf("pl1", "pl2", "pl2"), harness.music.detailCalls)

        val playedBeforeEmpty = harness.player.playedQueue
        val callsBeforeEmpty = harness.player.playQueueCalls
        vm.playSelectedPlaylist()
        assertEquals(playedBeforeEmpty, harness.player.playedQueue)
        assertEquals(callsBeforeEmpty, harness.player.playQueueCalls)
        assertTrue(vm.uiState.value.snackbarMessage?.contains("нет треков") == true)
    }

    @Test
    fun addToPlaylistLoadsPlaylistsLazilyResolvesUnsyncedTrackAndUpdatesCount() {
        val playlist = playlist(id = "pl1", title = "Дорога", trackCount = 0)
        val unsynced = track(id = null, title = "Unsynced")
        val canonical = track("canonical-1", "Unsynced")
        val harness = Harness(loggedIn = true)
        harness.music.playlistsResult = Result.success(listOf(playlist))
        harness.music.resolveResult = Result.success(canonical)
        val vm = harness.viewModel
        assertEquals(0, harness.music.playlistsCalls)

        vm.selectLibraryTab(LibraryTab.PLAYLISTS)
        assertEquals(1, harness.music.playlistsCalls)
        assertEquals(listOf(playlist), vm.uiState.value.playlists.items)

        vm.openAddToPlaylist(unsynced)
        assertTrue(vm.uiState.value.addToPlaylist.isOpen)
        assertEquals(2, harness.music.playlistsCalls)
        assertFalse(vm.uiState.value.addToPlaylist.isLoading)
        assertEquals(listOf(playlist), vm.uiState.value.addToPlaylist.playlists)

        vm.addTrackToPlaylist(playlist)

        assertEquals(1, harness.music.resolveCalls)
        assertEquals(listOf("pl1" to "canonical-1"), harness.music.addTrackCalls)
        assertFalse(vm.uiState.value.addToPlaylist.isOpen)
        assertEquals(1, vm.uiState.value.playlists.items.first().trackCount)
        assertTrue(vm.uiState.value.snackbarMessage?.contains("Дорога") == true)

        val synced = track("synced-1", "Synced")
        vm.openAddToPlaylist(synced)
        vm.addTrackToPlaylist(playlist)
        assertEquals(1, harness.music.resolveCalls)
        assertEquals(
            listOf("pl1" to "canonical-1", "pl1" to "synced-1"),
            harness.music.addTrackCalls,
        )
    }

    @Test
    fun addToPlaylistFailureShowsErrorInDialogAndSnackbar() {
        val playlist = playlist(id = "pl1", title = "Дорога")
        val track = track("t1", "Song")
        val harness = Harness(loggedIn = true)
        harness.music.playlistsResult = Result.success(listOf(playlist))
        harness.music.addTrackResult = Result.failure(IllegalStateException("track already added"))
        val vm = harness.viewModel

        vm.openAddToPlaylist(track)
        vm.addTrackToPlaylist(playlist)

        assertTrue(vm.uiState.value.addToPlaylist.isOpen)
        assertNull(vm.uiState.value.addToPlaylist.addingPlaylistId)
        assertEquals("track already added", vm.uiState.value.addToPlaylist.error)
        assertEquals("track already added", vm.uiState.value.snackbarMessage)

        vm.dismissAddToPlaylist()
        assertFalse(vm.uiState.value.addToPlaylist.isOpen)
    }

    @Test
    fun lyricsOpenLoadsSyncedTextParsesLinesAndCloses() {
        val song = track("t1", "Song")
        val harness = Harness(loggedIn = true)
        harness.player.state.value = PlaybackState(
            currentTrack = song,
            queue = listOf(song),
            queueItems = listOf(QueueItem(song)),
            currentIndex = 0,
            status = PlaybackStatus.PLAYING,
        )
        harness.music.lyricsResults["t1"] = Result.success(
            Lyrics(
                trackId = "t1",
                syncedLyrics = "[00:01.00] Hello\n[00:03.50] World",
                plainLyrics = "fallback",
            ),
        )
        val vm = harness.viewModel

        vm.openLyrics()

        val state = vm.uiState.value.lyrics
        assertTrue(state.isOpen)
        assertFalse(state.isLoading)
        assertNull(state.error)
        assertEquals(listOf("t1"), harness.music.lyricsCalls)
        assertEquals(listOf("Hello", "World"), state.parsedLines.map { it.text })
        assertEquals(listOf(1_000L, 3_500L), state.parsedLines.map { it.timeMs })
        assertEquals(LyricsContentMode.SYNCED, lyricsContentMode(state))

        vm.closeLyrics()
        assertFalse(vm.uiState.value.lyrics.isOpen)
        assertTrue(vm.uiState.value.lyrics.parsedLines.isEmpty())
        assertNull(vm.uiState.value.lyrics.trackId)
    }

    @Test
    fun lyricsSelectPlainInstrumentalAndUnavailableContent() {
        val plainTrack = track("t-plain", "Plain")
        val instrTrack = track("t-instr", "Instr")
        val unsynced = track(id = null, title = "Unsynced")
        val harness = Harness(loggedIn = true)
        harness.music.lyricsResults["t-plain"] = Result.success(
            Lyrics(trackId = "t-plain", plainLyrics = "Просто текст\nВторая строка"),
        )
        harness.music.lyricsResults["t-instr"] = Result.success(
            Lyrics(trackId = "t-instr", instrumental = true),
        )
        val vm = harness.viewModel

        harness.player.state.value = PlaybackState(
            currentTrack = plainTrack,
            queue = listOf(plainTrack),
            status = PlaybackStatus.PLAYING,
        )
        vm.openLyrics()
        val plainState = vm.uiState.value.lyrics
        assertTrue(plainState.parsedLines.isEmpty())
        assertEquals("Просто текст\nВторая строка", plainState.lyrics?.plainLyrics)
        assertEquals(LyricsContentMode.PLAIN, lyricsContentMode(plainState))

        harness.player.state.value = PlaybackState(
            currentTrack = instrTrack,
            queue = listOf(instrTrack),
            status = PlaybackStatus.PLAYING,
        )
        vm.openLyrics()
        assertEquals(LyricsContentMode.INSTRUMENTAL, lyricsContentMode(vm.uiState.value.lyrics))

        val callsBefore = harness.music.lyricsCalls.size
        harness.player.state.value = PlaybackState(
            currentTrack = unsynced,
            queue = listOf(unsynced),
            status = PlaybackStatus.PLAYING,
        )
        vm.openLyrics()
        val unavailable = vm.uiState.value.lyrics
        assertTrue(unavailable.isOpen)
        assertEquals(callsBefore, harness.music.lyricsCalls.size)
        assertTrue(unavailable.error?.contains("синхронизации") == true)
        assertEquals(LyricsContentMode.UNAVAILABLE, lyricsContentMode(unavailable))
    }

    @Test
    fun lyricsErrorCanBeRetriedAndClosesWhenTrackChanges() {
        val badTrack = track("t-err", "Broken lyrics")
        val harness = Harness(loggedIn = true)
        harness.player.state.value = PlaybackState(
            currentTrack = badTrack,
            queue = listOf(badTrack),
            status = PlaybackStatus.PLAYING,
        )
        harness.music.lyricsResults["t-err"] = Result.failure(IllegalStateException("lyrics unavailable"))
        val vm = harness.viewModel

        vm.openLyrics()
        assertEquals("lyrics unavailable", vm.uiState.value.lyrics.error)
        assertEquals(LyricsContentMode.ERROR, lyricsContentMode(vm.uiState.value.lyrics))

        harness.music.lyricsResults["t-err"] = Result.success(
            Lyrics(trackId = "t-err", syncedLyrics = "[00:00.50]Recovered"),
        )
        vm.retryLyrics()
        assertEquals(listOf("t-err", "t-err"), harness.music.lyricsCalls)
        assertEquals("Recovered", vm.uiState.value.lyrics.parsedLines.single().text)
        assertEquals(LyricsContentMode.SYNCED, lyricsContentMode(vm.uiState.value.lyrics))

        val nextTrack = track("t-next", "Next")
        harness.player.state.value = PlaybackState(
            currentTrack = nextTrack,
            queue = listOf(nextTrack),
            status = PlaybackStatus.PLAYING,
        )
        assertFalse(vm.uiState.value.lyrics.isOpen)
    }

    @Test
    fun lyricsUnauthorizedExpiresSession() {
        val song = track("t401", "Unauthorized lyrics")
        val harness = Harness(loggedIn = true)
        harness.player.state.value = PlaybackState(
            currentTrack = song,
            queue = listOf(song),
            status = PlaybackStatus.PLAYING,
        )
        harness.music.lyricsResults["t401"] = Result.failure(AuthenticationExpiredException())
        val vm = harness.viewModel

        vm.openLyrics()

        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)
        assertEquals(1, harness.auth.logoutCalls)
    }

    @Test
    fun downloadsStateMirrorsManagerAndUserActionsDelegate() {
        val likedTrack = track("t1", "Song")
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.success(LibraryPage(listOf(likedTrack), total = 1)),
        )
        val vm = harness.viewModel
        val key = likedTrack.downloadKey

        harness.downloads.emit(
            DownloadsState(
                tracks = mapOf(
                    key to TrackDownload(
                        trackKey = key,
                        status = TrackDownloadStatus.DOWNLOADED,
                        bytesDownloaded = 100,
                        totalBytes = 100,
                    ),
                ),
                likedSongs = LikedSongsDownloadState(enabled = true),
            ),
        )

        assertEquals(
            TrackDownloadStatus.DOWNLOADED,
            vm.uiState.value.downloads.downloadFor(likedTrack)?.status,
        )
        vm.toggleTrackDownload(likedTrack)
        assertEquals(listOf(key), harness.downloads.toggleCalls)

        harness.downloads.emit(
            DownloadsState(likedSongs = LikedSongsDownloadState(enabled = false)),
        )
        vm.toggleLikedSongsDownload()
        assertEquals(listOf(true), harness.downloads.likedEnabledCalls)

        vm.retryLikedSongsDownload()
        assertEquals(1, harness.downloads.syncLikedCalls)
    }

    @Test
    fun favoritesLoadSynchronizesLikedDownloadsOnlyWhenCollectionIsEnabled() {
        val tracked = track("t1", "Song")
        val enabledDownloads = FakeTrackDownloadManager(
            initial = DownloadsState(
                likedSongs = LikedSongsDownloadState(enabled = true),
            ),
        )
        val enabledHarness = Harness(
            loggedIn = true,
            likedPageResult = Result.success(LibraryPage(listOf(tracked), total = 1)),
            downloads = enabledDownloads,
        )

        assertEquals(1, enabledHarness.downloads.syncLikedCalls)

        val disabledDownloads = FakeTrackDownloadManager()
        Harness(
            loggedIn = true,
            likedPageResult = Result.success(LibraryPage(listOf(tracked), total = 1)),
            downloads = disabledDownloads,
        )
        assertEquals(0, disabledDownloads.syncLikedCalls)
    }

    @Test
    fun searchLikeResolvesUnsyncedTrackThenTogglesUnlike() {
        val harness = Harness(loggedIn = true)
        val searchTrack = Track(
            id = null,
            artist = "Artist",
            title = "Search Song",
            durationSec = 180,
            sources = listOf(TrackSource(PROVIDER_YT_MUSIC, "video-1")),
        )
        harness.extractor.searchResult = Result.success(listOf(searchTrack))
        harness.music.resolveResult = Result.success(searchTrack.copy(id = "t-search"))
        val vm = harness.viewModel

        vm.onSearchQueryChange("Search Song")
        vm.submitSearch()
        assertEquals(listOf(searchTrack), vm.uiState.value.search.results)

        vm.toggleSearchTrackLike(searchTrack)

        assertEquals(listOf(reaction("t-search", 1)), harness.music.reactionCalls)
        val likedResult = vm.uiState.value.search.results.single()
        assertEquals("t-search", likedResult.id)
        assertTrue(vm.uiState.value.isTrackLiked(likedResult))
        assertFalse(vm.uiState.value.isTrackLikePending(likedResult))

        vm.toggleSearchTrackLike(likedResult)

        assertEquals(0, vm.uiState.value.reactions["t-search"])
        assertEquals(0, vm.uiState.value.reactionFor("t-search"))
        assertEquals(
            listOf(reaction("t-search", 1), reaction("t-search", 0)),
            harness.music.reactionCalls,
        )
        assertFalse(vm.uiState.value.isTrackLiked(likedResult))
    }

    @Test
    fun downloadOnlyAllowedForLikedOrPlaylistTracks() {
        val plain = track("t-plain", "Plain")
        val liked = track("t-liked", "Liked")
        val playlistTrack = track("t-playlist", "In playlist")
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.success(LibraryPage(listOf(liked), total = 1)),
        )
        harness.music.playlistsResult = Result.success(
            listOf(playlist("pl-1", "Mix", trackCount = 1)),
        )
        harness.music.playlistDetailResults["pl-1"] = Result.success(
            Playlist(
                id = "pl-1",
                ownerId = "u1",
                title = "Mix",
                trackCount = 1,
                tracks = listOf(PlaylistTrack(track = playlistTrack, position = 0)),
            ),
        )
        val vm = harness.viewModel

        vm.toggleTrackDownload(plain)
        assertTrue(harness.downloads.toggleCalls.isEmpty())
        assertTrue(vm.uiState.value.snackbarMessage?.contains("избранного") == true)

        vm.toggleTrackDownload(liked)
        assertEquals(listOf(liked.downloadKey), harness.downloads.toggleCalls)

        vm.openPlaylist("pl-1")
        vm.toggleTrackDownload(playlistTrack)
        assertEquals(
            listOf(liked.downloadKey, playlistTrack.downloadKey),
            harness.downloads.toggleCalls,
        )
    }

    @Test
    fun notificationLikeToggleTogglesCurrentTrackAndPublishesState() {
        val harness = Harness(loggedIn = true)
        val song = track("t-notify", "Notification Song")
        val vm = harness.viewModel
        harness.player.state.value = PlaybackState(
            currentTrack = song,
            queue = listOf(song),
            currentIndex = 0,
            status = PlaybackStatus.PLAYING,
        )

        assertTrue(PlaybackNavigationDispatcher.currentLikeState().enabled)
        assertFalse(PlaybackNavigationDispatcher.currentLikeState().liked)

        assertTrue(PlaybackNavigationDispatcher.requestToggleLike())
        assertEquals(listOf(reaction("t-notify", 1)), harness.music.reactionCalls)
        assertTrue(PlaybackNavigationDispatcher.currentLikeState().liked)
        assertTrue(vm.uiState.value.isTrackLiked(song))

        assertTrue(PlaybackNavigationDispatcher.requestToggleLike())
        assertEquals(
            listOf(reaction("t-notify", 1), reaction("t-notify", 0)),
            harness.music.reactionCalls,
        )
        assertFalse(PlaybackNavigationDispatcher.currentLikeState().liked)
    }

    private fun track(
        id: String?,
        title: String,
        artist: String = "Artist",
        durationSec: Int = 180,
    ): Track = Track(
        id = id,
        artist = artist,
        title = title,
        durationSec = durationSec,
    )

    @Test
    fun nonAdminCannotSelectAdminAndAdminActionsAreIgnored() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "alex", "user")),
        )
        val vm = harness.viewModel
        assertFalse(vm.uiState.value.isAdmin)

        vm.selectDestination(AppDestination.ADMIN)
        vm.selectAdminPeriod(7)
        vm.refreshAdmin()
        vm.retryAdminOverview()
        vm.retryAdminInvites()
        vm.createInvite()

        assertEquals(AppDestination.WAVE, vm.uiState.value.destination)
        assertEquals(AdminUiState(), vm.uiState.value.admin)
        assertTrue(harness.admin.overviewCalls.isEmpty())
        assertTrue(harness.admin.invitesCalls.isEmpty())
        assertTrue(harness.admin.createInviteCalls.isEmpty())
    }

    @Test
    fun adminSelectingAdminTabLazilyLoadsOverviewAndInvites() {
        val adminUser = User("u1", "root", "Admin")
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(adminUser),
        )
        harness.admin.overviewHandler = { days ->
            Result.success(adminOverview(days = days, totalUsers = 42))
        }
        harness.admin.invitesHandler = { limit, offset ->
            Result.success(
                AdminInvitePage(
                    items = listOf(
                        invite("INV-1"),
                        invite("INV-2", status = InviteStatuses.USED),
                    ),
                    total = 2,
                    limit = limit,
                    offset = offset,
                ),
            )
        }
        val vm = harness.viewModel
        assertTrue(vm.uiState.value.isAdmin)
        assertTrue(harness.admin.overviewCalls.isEmpty())
        assertTrue(harness.admin.invitesCalls.isEmpty())

        vm.selectDestination(AppDestination.ADMIN)

        val state = vm.uiState.value
        assertEquals(AppDestination.ADMIN, state.destination)
        assertEquals(listOf(30), harness.admin.overviewCalls)
        assertEquals(listOf(20 to 0), harness.admin.invitesCalls)
        val overview = state.admin.overview
        assertNotNull(overview)
        assertEquals(30, overview.period.days)
        assertEquals(42, overview.summary.totalUsers)
        assertEquals(1, overview.daily.size)
        assertEquals("play_complete", overview.eventTypes.single().eventType)
        assertEquals("t1", overview.topTracks.single().trackId)
        assertNull(state.admin.overviewError)
        assertFalse(state.admin.isOverviewLoading)
        assertFalse(state.admin.isOverviewRefreshing)
        assertEquals(listOf("INV-1", "INV-2"), state.admin.invites.map { it.code })
        assertEquals(2, state.admin.invitesTotal)
        assertEquals(2, state.admin.invitesOffset)
        assertFalse(state.admin.hasMoreInvites)
        assertTrue(state.admin.hasLoadedInvites)
        assertFalse(state.admin.isInvitesLoading)
        assertNull(state.admin.invitesError)

        vm.selectDestination(AppDestination.WAVE)
        vm.selectDestination(AppDestination.ADMIN)
        assertEquals(1, harness.admin.overviewCalls.size)
        assertEquals(1, harness.admin.invitesCalls.size)
    }

    @Test
    fun adminPeriodSelectionLoadsSupportedDaysAndIgnoresUnsupported() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.overviewHandler = { days ->
            Result.success(adminOverview(days = days, totalUsers = days * 10))
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        assertEquals(listOf(30), harness.admin.overviewCalls)

        vm.selectAdminPeriod(7)
        assertEquals(7, vm.uiState.value.admin.selectedDays)
        assertEquals(70, vm.uiState.value.admin.overview?.summary?.totalUsers)
        assertEquals(listOf(30, 7), harness.admin.overviewCalls)

        vm.selectAdminPeriod(90)
        assertEquals(90, vm.uiState.value.admin.selectedDays)
        assertEquals(90, vm.uiState.value.admin.overview?.period?.days)
        assertEquals(listOf(30, 7, 90), harness.admin.overviewCalls)

        vm.selectAdminPeriod(13)
        vm.selectAdminPeriod(0)
        vm.selectAdminPeriod(-7)
        assertEquals(90, vm.uiState.value.admin.selectedDays)
        assertEquals(90, vm.uiState.value.admin.overview?.period?.days)
        assertEquals(listOf(30, 7, 90), harness.admin.overviewCalls)
    }

    @Test
    fun adminStaleOverviewResponseDoesNotOverwriteNewerPeriod() {
        val slowSeven = CompletableDeferred<Unit>()
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.overviewHandler = { days ->
            if (days == 7) {
                slowSeven.await()
                Result.success(adminOverview(days = 7, totalUsers = 7))
            } else {
                Result.success(adminOverview(days = days, totalUsers = days))
            }
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        vm.selectAdminPeriod(7)
        assertTrue(vm.uiState.value.admin.isOverviewLoading)
        assertNull(vm.uiState.value.admin.overview)

        vm.selectAdminPeriod(90)
        assertEquals(90, vm.uiState.value.admin.overview?.period?.days)
        assertEquals(90, vm.uiState.value.admin.overview?.summary?.totalUsers)

        slowSeven.complete(Unit)
        assertEquals(90, vm.uiState.value.admin.overview?.period?.days)
        assertEquals(90, vm.uiState.value.admin.overview?.summary?.totalUsers)
        assertNull(vm.uiState.value.admin.overviewError)
    }

    @Test
    fun adminOverviewFailureWithoutDataShowsErrorAndRetryRecovers() {
        val adminUser = User("u1", "root", "admin")
        val harness = Harness(loggedIn = true, currentUserResult = Result.success(adminUser))
        harness.admin.overviewHandler = {
            Result.failure(ApiException(500, "INTERNAL_ERROR", "overview down"))
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)

        assertNull(vm.uiState.value.admin.overview)
        assertEquals("overview down", vm.uiState.value.admin.overviewError)
        assertFalse(vm.uiState.value.admin.isOverviewLoading)
        assertFalse(vm.uiState.value.admin.isOverviewRefreshing)
        assertEquals(SessionUiState.LoggedIn(adminUser), vm.uiState.value.session)

        harness.admin.overviewHandler = { days ->
            Result.success(adminOverview(days = days, totalUsers = 5))
        }
        vm.retryAdminOverview()

        assertEquals(5, vm.uiState.value.admin.overview?.summary?.totalUsers)
        assertNull(vm.uiState.value.admin.overviewError)
        assertEquals(listOf(30, 30), harness.admin.overviewCalls)
    }

    @Test
    fun adminRefreshFailureKeepsExistingOverviewAndInvitesAndRetryRestores() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.overviewHandler = { days ->
            Result.success(adminOverview(days = days, totalUsers = 42))
        }
        harness.admin.invitesHandler = { limit, offset ->
            Result.success(
                AdminInvitePage(
                    items = listOf(invite("INV-1")),
                    total = 1,
                    limit = limit,
                    offset = offset,
                ),
            )
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        val loadedOverview = vm.uiState.value.admin.overview
        assertNotNull(loadedOverview)

        val refreshGate = CompletableDeferred<Unit>()
        harness.admin.overviewHandler = { days ->
            refreshGate.await()
            Result.success(adminOverview(days = days, totalUsers = 77))
        }
        vm.refreshAdmin()
        assertTrue(vm.uiState.value.admin.isOverviewRefreshing)
        assertFalse(vm.uiState.value.admin.isOverviewLoading)
        assertEquals(42, vm.uiState.value.admin.overview?.summary?.totalUsers)
        refreshGate.complete(Unit)
        assertEquals(77, vm.uiState.value.admin.overview?.summary?.totalUsers)
        assertFalse(vm.uiState.value.admin.isOverviewRefreshing)
        assertNull(vm.uiState.value.admin.overviewError)

        harness.admin.overviewHandler = {
            Result.failure(IllegalStateException("overview offline"))
        }
        harness.admin.invitesHandler = { _, _ ->
            Result.failure(IllegalStateException("invites offline"))
        }
        vm.refreshAdmin()

        val failed = vm.uiState.value.admin
        assertEquals(77, failed.overview?.summary?.totalUsers)
        assertEquals("overview offline", failed.overviewError)
        assertFalse(failed.isOverviewLoading)
        assertFalse(failed.isOverviewRefreshing)
        assertEquals(listOf("INV-1"), failed.invites.map { it.code })
        assertTrue(failed.hasLoadedInvites)
        assertEquals("invites offline", failed.invitesError)
        assertFalse(failed.isInvitesLoading)

        harness.admin.overviewHandler = { days ->
            Result.success(adminOverview(days = days, totalUsers = 99))
        }
        harness.admin.invitesHandler = { limit, offset ->
            Result.success(
                AdminInvitePage(
                    items = listOf(invite("INV-2")),
                    total = 1,
                    limit = limit,
                    offset = offset,
                ),
            )
        }
        vm.refreshAdmin()
        assertEquals(99, vm.uiState.value.admin.overview?.summary?.totalUsers)
        assertNull(vm.uiState.value.admin.overviewError)
        assertEquals(listOf("INV-2"), vm.uiState.value.admin.invites.map { it.code })
        assertNull(vm.uiState.value.admin.invitesError)
    }

    @Test
    fun adminLoadMoreInvitesAppendsWithoutDuplicatesAndStopsAtEnd() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.invitesHandler = { limit, offset ->
            val items = when (offset) {
                0 -> listOf(invite("INV-1"), invite("INV-2"))
                else -> listOf(invite("INV-2"), invite("INV-3"), invite("INV-4"))
            }
            Result.success(
                AdminInvitePage(
                    items = items,
                    total = 4,
                    limit = limit,
                    offset = offset,
                ),
            )
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        assertEquals(listOf(20 to 0), harness.admin.invitesCalls)

        vm.loadMoreAdminInvites()
        assertEquals(listOf(20 to 0, 20 to 2), harness.admin.invitesCalls)
        assertEquals(
            listOf("INV-1", "INV-2", "INV-3", "INV-4"),
            vm.uiState.value.admin.invites.map { it.code },
        )
        assertEquals(4, vm.uiState.value.admin.invitesTotal)
        assertFalse(vm.uiState.value.admin.isLoadingMoreInvites)
        assertNull(vm.uiState.value.admin.invitesError)

        vm.loadMoreAdminInvites()
        assertEquals(2, harness.admin.invitesCalls.size)
    }

    @Test
    fun adminLoadMoreInvitesTracksServerOffsetWhenNewInviteArrives() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        var newInviteCreated = false
        harness.admin.invitesHandler = { limit, offset ->
            val items = when {
                offset == 0 -> listOf(invite("INV-1"), invite("INV-2"))
                offset == 2 && newInviteCreated -> listOf(invite("INV-2"), invite("INV-3"))
                else -> error("unexpected invites offset $offset")
            }
            Result.success(
                AdminInvitePage(
                    items = items,
                    total = if (newInviteCreated) 4 else 3,
                    limit = limit,
                    offset = offset,
                ),
            )
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        assertEquals(2, vm.uiState.value.admin.invitesOffset)
        assertTrue(vm.uiState.value.admin.hasMoreInvites)

        // A concurrent admin inserts INV-NEW at the top of the server page.
        newInviteCreated = true
        vm.loadMoreAdminInvites()

        val admin = vm.uiState.value.admin
        assertEquals(listOf(20 to 0, 20 to 2), harness.admin.invitesCalls)
        assertEquals(listOf("INV-1", "INV-2", "INV-3"), admin.invites.map { it.code })
        assertEquals(4, admin.invitesTotal)
        assertEquals(4, admin.invitesOffset)
        assertFalse(admin.hasMoreInvites)
        assertFalse(admin.isLoadingMoreInvites)
        assertNull(admin.invitesError)

        vm.loadMoreAdminInvites()
        assertEquals(2, harness.admin.invitesCalls.size)
    }

    @Test
    fun adminLoadMoreInvitesFailureKeepsLoadedListAndSetsError() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.invitesHandler = { limit, offset ->
            if (offset == 0) {
                Result.success(
                    AdminInvitePage(
                        items = listOf(invite("INV-1"), invite("INV-2")),
                        total = 5,
                        limit = limit,
                        offset = offset,
                    ),
                )
            } else {
                Result.failure(IllegalStateException("page failed"))
            }
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)

        vm.loadMoreAdminInvites()

        val admin = vm.uiState.value.admin
        assertEquals(listOf("INV-1", "INV-2"), admin.invites.map { it.code })
        assertEquals("page failed", admin.invitesError)
        assertFalse(admin.isLoadingMoreInvites)
        assertEquals(listOf(20 to 0, 20 to 2), harness.admin.invitesCalls)
    }

    @Test
    fun adminCreateInviteValidatesDurationAndSuccessRefreshesInvites() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.invitesHandler = { limit, offset ->
            val items = if (harness.admin.createInviteCalls.isEmpty()) {
                listOf(invite("INV-1"))
            } else {
                listOf(
                    invite("INV-NEW", status = InviteStatuses.ACTIVE),
                    invite("INV-1"),
                )
            }
            Result.success(
                AdminInvitePage(
                    items = items,
                    total = items.size,
                    limit = limit,
                    offset = offset,
                ),
            )
        }
        harness.admin.createInviteHandler = { _ ->
            Result.success(
                AdminInvite(
                    code = "INV-NEW",
                    status = InviteStatuses.ACTIVE,
                    expiresAt = "2026-01-04T10:00:00Z",
                ),
            )
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        assertEquals(listOf("INV-1"), vm.uiState.value.admin.invites.map { it.code })

        vm.onInviteDurationHoursChange(0)
        vm.onInviteDurationHoursChange(-24)
        assertEquals(72, vm.uiState.value.admin.inviteDurationHours)
        vm.onInviteDurationHoursChange(24)
        assertEquals(24, vm.uiState.value.admin.inviteDurationHours)
        vm.createInvite()

        val admin = vm.uiState.value.admin
        assertEquals(listOf(24L), harness.admin.createInviteCalls)
        assertFalse(admin.isCreatingInvite)
        assertNull(admin.createInviteError)
        val created = admin.createdInvite
        assertNotNull(created)
        assertEquals("INV-NEW", created.code)
        assertEquals(InviteStatuses.ACTIVE, created.status)
        assertEquals("root", created.createdByUsername)
        assertEquals("2026-01-04T10:00:00Z", created.expiresAt)
        assertEquals(listOf("INV-NEW", "INV-1"), admin.invites.map { it.code })
        assertEquals(listOf(20 to 0, 20 to 0), harness.admin.invitesCalls)

        vm.dismissCreatedInvite()
        assertNull(vm.uiState.value.admin.createdInvite)
    }

    @Test
    fun adminCreateInviteFailureShowsErrorAndKeepsSession() {
        val adminUser = User("u1", "root", "admin")
        val harness = Harness(loggedIn = true, currentUserResult = Result.success(adminUser))
        harness.admin.createInviteHandler = {
            Result.failure(ApiException(500, "INTERNAL_ERROR", "invite boom"))
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        val invitesBefore = harness.admin.invitesCalls.size

        vm.onInviteDurationHoursChange(168)
        vm.createInvite()

        val admin = vm.uiState.value.admin
        assertFalse(admin.isCreatingInvite)
        assertEquals("invite boom", admin.createInviteError)
        assertNull(admin.createdInvite)
        assertEquals(listOf(168L), harness.admin.createInviteCalls)
        assertEquals(invitesBefore, harness.admin.invitesCalls.size)
        assertEquals(SessionUiState.LoggedIn(adminUser), vm.uiState.value.session)
        assertEquals(0, harness.auth.logoutCalls)

        vm.onInviteDurationHoursChange(720)
        assertNull(vm.uiState.value.admin.createInviteError)
        assertEquals(720, vm.uiState.value.admin.inviteDurationHours)
    }

    @Test
    fun adminCreateInviteUnauthorizedLogsOutAndResetsAdminState() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.createInviteHandler = {
            Result.failure(ApiException(401, "UNAUTHORIZED", "expired"))
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        vm.createInvite()

        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)
        assertEquals(1, harness.auth.logoutCalls)
        assertEquals(AdminUiState(), vm.uiState.value.admin)
        assertEquals(AppDestination.WAVE, vm.uiState.value.destination)
    }

    @Test
    fun adminOverviewUnauthorizedLogsOutAndResetsAdminState() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.overviewHandler = { Result.failure(AuthenticationExpiredException()) }
        val vm = harness.viewModel

        vm.selectDestination(AppDestination.ADMIN)

        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)
        assertEquals(1, harness.auth.logoutCalls)
        assertEquals(AdminUiState(), vm.uiState.value.admin)
    }

    @Test
    fun logoutResetsAdminState() {
        val harness = Harness(
            loggedIn = true,
            currentUserResult = Result.success(User("u1", "root", "admin")),
        )
        harness.admin.createInviteHandler = {
            Result.success(
                AdminInvite(
                    code = "INV-NEW",
                    status = InviteStatuses.ACTIVE,
                    expiresAt = "2026-01-04T10:00:00Z",
                ),
            )
        }
        val vm = harness.viewModel
        vm.selectDestination(AppDestination.ADMIN)
        vm.createInvite()
        assertNotNull(vm.uiState.value.admin.createdInvite)
        assertNotNull(vm.uiState.value.admin.overview)

        vm.logout()

        assertEquals(SessionUiState.LoggedOut, vm.uiState.value.session)
        assertEquals(AdminUiState(), vm.uiState.value.admin)
        assertEquals(AppDestination.WAVE, vm.uiState.value.destination)
    }

    @Test
    fun favoritesShuffleStartsRandomizedQueueAndClearsWave() {
        val tracks = (1..6).map { index ->
            track(id = "fav-$index", title = "Favorite $index")
        }
        val harness = Harness(
            loggedIn = true,
            likedPageResult = Result.success(LibraryPage(tracks, total = tracks.size)),
            random = Random(11),
        )
        val vm = harness.viewModel

        vm.playFavoritesShuffled()

        val queue = requireNotNull(harness.player.playedQueue)
        assertEquals(
            tracks.map { it.playbackKey }.toSet(),
            queue.map { it.track.playbackKey }.toSet(),
        )
        assertEquals(tracks.size, queue.size)
        assertTrue(queue.map { it.track } != tracks)
        assertEquals(queue.first().track, vm.uiState.value.playback.currentTrack)
        assertFalse(vm.uiState.value.wave.isActive)
    }

    @Test
    fun playlistShuffleStartsRandomizedQueue() {
        val tracks = (1..6).map { index ->
            track(id = "pl-track-$index", title = "Playlist $index")
        }
        val ordered = tracks.mapIndexed { index, item ->
            PlaylistTrack(track = item, position = index)
        }
        val harness = Harness(
            loggedIn = true,
            random = Random(23),
        )
        harness.music.playlistsResult = Result.success(
            listOf(playlist("pl-shuffle", "Shuffle mix", trackCount = tracks.size)),
        )
        harness.music.playlistDetailResults["pl-shuffle"] = Result.success(
            Playlist(
                id = "pl-shuffle",
                ownerId = "u1",
                ownerUsername = "alex",
                title = "Shuffle mix",
                trackCount = tracks.size,
                tracks = ordered,
            ),
        )
        val vm = harness.viewModel
        vm.openPlaylist("pl-shuffle")

        vm.playSelectedPlaylistShuffled()

        val queue = requireNotNull(harness.player.playedQueue)
        assertEquals(
            tracks.map { it.playbackKey }.toSet(),
            queue.map { it.track.playbackKey }.toSet(),
        )
        assertTrue(queue.map { it.track } != tracks)
        assertEquals(0, harness.player.playedQueueStartIndex)
    }

    @Test
    fun notificationDislikeForcesReactionRemovesTrackAndSkips() {
        val first = track("notify-1", "First")
        val second = track("notify-2", "Second")
        val third = track("notify-3", "Third")
        val queue = listOf(first, second, third)
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        harness.player.state.value = PlaybackState(
            currentTrack = first,
            queue = queue,
            queueItems = queue.map { QueueItem(it) },
            currentIndex = 0,
            status = PlaybackStatus.PLAYING,
        )

        assertTrue(PlaybackNavigationDispatcher.requestDislikeAndSkip())
        testScheduler.advanceUntilIdle()

        assertEquals(listOf(reaction("notify-1", -1, null)), harness.music.reactionCalls)
        assertEquals(second, harness.player.state.value.currentTrack)
        assertEquals(listOf(second, third), harness.player.state.value.queueItems.map { it.track })
        assertEquals(-1, vm.uiState.value.reactionFor("notify-1"))
    }

    @Test
    fun languageAndThemeSelectionPersistAndAffectGeneratedMessages() {
        val harness = Harness(loggedIn = false)
        val vm = harness.viewModel

        vm.selectLanguage(AppLanguage.ENGLISH)
        vm.selectThemeMode(AppThemeMode.DARK)

        assertEquals(AppLanguage.ENGLISH, vm.uiState.value.language)
        assertEquals(AppThemeMode.DARK, vm.uiState.value.themeMode)
        assertEquals(AppLanguage.ENGLISH, harness.settings.storedLanguage)
        assertEquals(AppThemeMode.DARK, harness.settings.storedThemeMode)

        vm.submitAuth()
        assertEquals("Enter your username", vm.uiState.value.authForm.error)
    }

    @Test
    fun blockTrackRemovesOnlySelectedTrackAndSkipsToNext() {
        val blocked = track("block-1", "Blocked Song").copy(artist = "Same Artist")
        val next = track("block-2", "Next Song").copy(artist = "Same Artist")
        val third = track("block-3", "Third Song").copy(artist = "Same Artist")
        val queue = listOf(blocked, next, third)
        val harness = Harness(loggedIn = true)
        val vm = harness.viewModel
        harness.player.state.value = PlaybackState(
            currentTrack = blocked,
            queue = queue,
            queueItems = queue.map { QueueItem(it) },
            currentIndex = 0,
            status = PlaybackStatus.PLAYING,
        )

        vm.onBanTrack(blocked)
        testScheduler.advanceUntilIdle()

        assertEquals(listOf(blocked), harness.music.dislikedTracks)
        assertEquals(listOf(reaction("block-1", -1, null)), harness.music.reactionCalls)
        assertEquals(next, harness.player.state.value.currentTrack)
        assertEquals(
            listOf(next, third),
            harness.player.state.value.queueItems.map { it.track },
        )
        assertEquals(-1, vm.uiState.value.reactionFor("block-1"))
        assertEquals("Трек заблокирован.", vm.uiState.value.snackbarMessage)
    }

    private fun reaction(
        trackId: String,
        value: Int,
        recommendationId: String? = null,
    ): Triple<String, Int, String?> = Triple(trackId, value, recommendationId)

    private fun rec(
        recommendationId: String,
        track: Track,
        bucket: String = "familiar",
        provider: String = "cooccurrence",
    ): RecommendationItem = RecommendationItem(
        recommendationId = recommendationId,
        track = track,
        sourceBucket = bucket,
        graphProvider = provider,
    )

    private fun playlist(
        id: String,
        title: String,
        collaborative: Boolean = false,
        trackCount: Int = 0,
    ): Playlist = Playlist(
        id = id,
        ownerId = "u1",
        ownerUsername = "alex",
        title = title,
        isCollaborative = collaborative,
        trackCount = trackCount,
    )

    private class Harness(
        loggedIn: Boolean,
        settingsUrl: String = DEFAULT_SERVER_URL,
        proxy: ProxyConfig = ProxyConfig(),
        currentUserResult: Result<User> = Result.success(User("u1", "alex", "user")),
        loginResult: Result<User> = Result.failure(IllegalStateException("login not configured")),
        registerResult: Result<User> = Result.failure(IllegalStateException("register not configured")),
        likedPageResult: Result<LibraryPage> = Result.success(LibraryPage()),
        cachedPageResult: Result<LibraryPage> = Result.success(LibraryPage()),
        setReactionResult: Result<Unit> = Result.success(Unit),
        val downloads: FakeTrackDownloadManager = FakeTrackDownloadManager(),
        val admin: FakeAdminRepository = FakeAdminRepository(),
        language: AppLanguage = AppLanguage.RUSSIAN,
        themeMode: AppThemeMode = AppThemeMode.SYSTEM,
        random: Random = Random.Default,
    ) {
        val auth = FakeAuthRepository(loggedIn).apply {
            this.currentUserResult = currentUserResult
            this.loginResult = loginResult
            this.registerResult = registerResult
        }
        val settings = FakeSettingsRepository(settingsUrl, proxy, language, themeMode)
        val music = FakeMusicRepository().apply {
            this.likedPageResult = likedPageResult
            this.cachedPageResult = cachedPageResult
            this.setReactionResult = setReactionResult
        }
        val extractor = FakeAudioSourceProvider()
        val player = FakeAudioPlayerController()
        val viewModel = AppViewModel(
            authRepository = auth,
            settingsRepository = settings,
            musicRepository = music,
            audioSourceProvider = extractor,
            audioPlayerController = player,
            trackDownloadManager = downloads,
            adminRepository = admin,
            random = random,
        )
    }

    private class FakeAdminRepository : AdminRepository {
        var overviewHandler: suspend (Int) -> Result<AdminOverview> = { days ->
            Result.success(adminOverview(days = days, totalUsers = 10))
        }
        var invitesHandler: suspend (Int, Int) -> Result<AdminInvitePage> = { limit, offset ->
            Result.success(
                AdminInvitePage(
                    items = emptyList(),
                    total = 0,
                    limit = limit,
                    offset = offset,
                ),
            )
        }
        var createInviteHandler: suspend (Long) -> Result<AdminInvite> = {
            Result.success(
                AdminInvite(
                    code = "INV-NEW",
                    status = InviteStatuses.ACTIVE,
                    expiresAt = "2026-01-04T10:00:00Z",
                ),
            )
        }
        val overviewCalls = mutableListOf<Int>()
        val invitesCalls = mutableListOf<Pair<Int, Int>>()
        val createInviteCalls = mutableListOf<Long>()

        override suspend fun overview(days: Int): AdminOverview {
            overviewCalls += days
            return overviewHandler(days).getOrThrow()
        }

        override suspend fun invites(limit: Int, offset: Int): AdminInvitePage {
            invitesCalls += limit to offset
            return invitesHandler(limit, offset).getOrThrow()
        }

        override suspend fun createInvite(expiresInHours: Long): AdminInvite {
            createInviteCalls += expiresInHours
            return createInviteHandler(expiresInHours).getOrThrow()
        }
    }

    private class FakeSettingsRepository(
        var url: String,
        var proxy: ProxyConfig,
        var storedLanguage: AppLanguage = AppLanguage.RUSSIAN,
        var storedThemeMode: AppThemeMode = AppThemeMode.SYSTEM,
    ) : SettingsRepository {
        override fun serverUrl(): String = url
        override fun setServerUrl(url: String) {
            this.url = url
        }

        override fun proxyConfig(): ProxyConfig = proxy
        override fun setProxyConfig(config: ProxyConfig) {
            proxy = config
        }

        override fun language(): AppLanguage = storedLanguage
        override fun setLanguage(language: AppLanguage) {
            storedLanguage = language
        }

        override fun themeMode(): AppThemeMode = storedThemeMode
        override fun setThemeMode(mode: AppThemeMode) {
            storedThemeMode = mode
        }
    }

    private class FakeAuthRepository(
        var loggedIn: Boolean,
    ) : AuthRepository {
        var currentUserResult: Result<User> = Result.failure(IllegalStateException("not configured"))
        var loginResult: Result<User> = Result.failure(IllegalStateException("not configured"))
        var registerResult: Result<User> = Result.failure(IllegalStateException("not configured"))
        var currentUserCalls = 0
        var loginCalls = 0
        var registerCalls = 0
        var logoutCalls = 0
        var lastUsername: String? = null
        var lastPassword: String? = null
        var lastInviteCode: String? = null

        override fun isLoggedIn(): Boolean = loggedIn

        override suspend fun register(
            username: String,
            password: String,
            inviteCode: String,
            deviceName: String,
        ): User {
            registerCalls++
            lastUsername = username
            lastPassword = password
            lastInviteCode = inviteCode
            return registerResult.getOrThrow().also { loggedIn = true }
        }

        override suspend fun login(
            username: String,
            password: String,
            deviceName: String,
        ): User {
            loginCalls++
            lastUsername = username
            lastPassword = password
            return loginResult.getOrThrow().also { loggedIn = true }
        }

        override suspend fun currentUser(): User {
            currentUserCalls++
            return currentUserResult.getOrThrow()
        }

        override suspend fun refreshSession(): Boolean = false

        override fun logout() {
            logoutCalls++
            loggedIn = false
        }
    }

    private class FakeMusicRepository : MusicRepository {
        var likedPageResult: Result<LibraryPage> = Result.success(LibraryPage())
        var cachedPageResult: Result<LibraryPage> = Result.success(LibraryPage())
        var setReactionResult: Result<Unit> = Result.success(Unit)
        var resolveResult: Result<Track>? = null
        var waveResults = mutableListOf<Result<RecommendationWave>>()
        var defaultWaveResult: Result<RecommendationWave> =
            Result.success(RecommendationWave("empty-batch", coldStart = false))
        var playlistsResult: Result<List<Playlist>> = Result.success(emptyList())
        var createPlaylistHandler: (String, Boolean) -> Result<Playlist> = { title, collaborative ->
            Result.success(
                Playlist(
                    id = "pl-created",
                    ownerId = "u1",
                    ownerUsername = "alex",
                    title = title,
                    isCollaborative = collaborative,
                ),
            )
        }
        var playlistDetailResults = mutableMapOf<String, Result<Playlist>>()
        var addTrackResult: Result<Unit> = Result.success(Unit)
        var lyricsResults = mutableMapOf<String, Result<Lyrics>>()
        var blockedPredicate: (Track) -> Boolean = { false }
        var flushError: Throwable? = null
        var flushCalls = 0

        var likedCalls = 0
        var cachedCalls = 0
        var resolveCalls = 0
        var waveCalls = 0
        val waveSessionCalls = mutableListOf<String?>()
        var playlistsCalls = 0
        val detailCalls = mutableListOf<String>()
        val createCalls = mutableListOf<Pair<String, Boolean>>()
        val addTrackCalls = mutableListOf<Pair<String, String>>()
        val lyricsCalls = mutableListOf<String>()
        val reactionCalls = mutableListOf<Triple<String, Int, String?>>()
        val blockedChecks = mutableListOf<Track>()
        val dislikedTracks = mutableListOf<Track>()
        val operationLog = mutableListOf<String>()
        var enqueuedEventsCount = 0

        override suspend fun resolveAndSync(track: Track): Track {
            resolveCalls++
            return resolveResult?.getOrThrow()
                ?: track.copy(id = track.id ?: "resolved-${track.title}")
        }

        override suspend fun likedTracks(limit: Int, offset: Int): LibraryPage {
            likedCalls++
            return likedPageResult.getOrThrow()
        }

        override suspend fun cachedLikedTracks(): LibraryPage {
            cachedCalls++
            return cachedPageResult.getOrThrow()
        }

        override suspend fun setReaction(trackId: String, reaction: Int) {
            recordReaction(trackId, reaction, null)
        }

        override suspend fun setReaction(
            trackId: String,
            reaction: Int,
            recommendationId: String?,
        ) {
            recordReaction(trackId, reaction, recommendationId)
        }

        private suspend fun recordReaction(
            trackId: String,
            reaction: Int,
            recommendationId: String?,
        ) {
            reactionCalls += Triple(trackId, reaction, recommendationId)
            setReactionResult.getOrThrow()
        }

        override suspend fun enqueueEvent(event: ListeningEvent) {
            enqueuedEventsCount++
        }

        override suspend fun flushPendingEvents(): Int {
            flushCalls++
            operationLog += "flush"
            flushError?.let { throw it }
            return 0
        }

        override suspend fun isTrackBlocked(track: Track): Boolean {
            blockedChecks += track
            return blockedPredicate(track)
        }

        override suspend fun recordDislike(track: Track) {
            dislikedTracks += track
        }

        override suspend fun recommendationWave(limit: Int): RecommendationWave {
            operationLog += "wave"
            waveCalls++
            val result = if (waveResults.isNotEmpty()) {
                waveResults.removeAt(0)
            } else {
                defaultWaveResult
            }
            return result.getOrThrow()
        }

        override suspend fun recommendationWave(
            limit: Int,
            sessionId: String?,
        ): RecommendationWave {
            waveSessionCalls += sessionId
            return recommendationWave(limit)
        }

        override suspend fun playlists(): List<Playlist> {
            playlistsCalls++
            return playlistsResult.getOrThrow()
        }

        override suspend fun createPlaylist(title: String, isCollaborative: Boolean): Playlist {
            createCalls += title to isCollaborative
            return createPlaylistHandler(title, isCollaborative).getOrThrow()
        }

        override suspend fun playlist(id: String): Playlist {
            detailCalls += id
            val result = playlistDetailResults[id]
                ?: Result.failure(IllegalStateException("playlist $id not configured"))
            return result.getOrThrow()
        }

        override suspend fun addTrackToPlaylist(playlistId: String, trackId: String) {
            addTrackCalls += playlistId to trackId
            addTrackResult.getOrThrow()
        }

        override suspend fun lyrics(trackId: String): Lyrics {
            lyricsCalls += trackId
            val result = lyricsResults[trackId]
                ?: Result.failure(IllegalStateException("lyrics $trackId not configured"))
            return result.getOrThrow()
        }
    }

    private class FakeAudioSourceProvider : AudioSourceProvider {
        var searchResult: Result<List<Track>> = Result.success(emptyList())
        val queries = mutableListOf<String>()

        override suspend fun searchSongs(query: String): List<Track> {
            queries += query
            return searchResult.getOrThrow()
        }

        override suspend fun resolveAudioSource(track: Track): ResolvedAudioStream =
            ResolvedAudioStream("https://example.invalid/stream", "audio/mp4", 128, 180)
    }

    private class FakeTrackDownloadManager(
        initial: DownloadsState = DownloadsState(),
    ) : TrackDownloadManager {
        private val _state = MutableStateFlow(initial)
        override val state: StateFlow<DownloadsState> = _state
        val toggleCalls = mutableListOf<String>()
        val likedEnabledCalls = mutableListOf<Boolean>()
        var syncLikedCalls = 0

        fun emit(value: DownloadsState) {
            _state.value = value
        }

        override fun downloadTrack(track: Track) = Unit
        override fun cancelTrackDownload(track: Track) = Unit
        override fun removeTrackDownload(track: Track) = Unit

        override fun toggleTrackDownload(track: Track) {
            toggleCalls += track.downloadKey
        }

        override fun setLikedSongsDownloadEnabled(enabled: Boolean) {
            likedEnabledCalls += enabled
            _state.value = _state.value.copy(
                likedSongs = LikedSongsDownloadState(enabled = enabled),
            )
        }

        override fun syncLikedSongs() {
            syncLikedCalls++
        }

        override suspend fun localAudioFor(track: Track): LocalDownloadedAudio? = null
    }

    private class FakeAudioPlayerController : AudioPlayerController {
        override val state = MutableStateFlow(PlaybackState())
        var played: Pair<Track, List<Track>>? = null
        var playedQueue: List<QueueItem>? = null
        var playedQueueStartIndex: Int? = null
        val appendCalls = mutableListOf<List<QueueItem>>()
        var playError: Throwable? = null
        var toggleCalls = 0
        var nextCalls = 0
        var previousCalls = 0
        var stopCalls = 0
        var playQueueCalls = 0
        val seeks = mutableListOf<Long>()
        val replaceQueueCalls = mutableListOf<List<QueueItem>>()

        override suspend fun play(track: Track, queue: List<Track>) {
            playError?.let { throw it }
            played = track to queue
            val items = queue.map { QueueItem(it) }
            val index = queue.indexOfFirst { it.playbackKey == track.playbackKey }.coerceAtLeast(0)
            state.value = PlaybackState(
                currentTrack = track,
                queue = queue,
                queueItems = items,
                currentIndex = index,
                currentRecommendationId = null,
                status = PlaybackStatus.PLAYING,
                durationMs = track.durationSec * 1000L,
            )
        }

        override suspend fun playQueue(items: List<QueueItem>, startIndex: Int) {
            playError?.let { throw it }
            playQueueCalls++
            playedQueue = items
            playedQueueStartIndex = startIndex
            if (items.isEmpty()) return
            val index = startIndex.coerceIn(items.indices)
            val current = items[index]
            played = current.track to items.map { it.track }
            state.value = PlaybackState(
                currentTrack = current.track,
                queue = items.map { it.track },
                queueItems = items,
                currentIndex = index,
                currentRecommendationId = current.recommendationId,
                status = PlaybackStatus.PLAYING,
                durationMs = current.track.durationSec * 1000L,
            )
        }

        override suspend fun appendQueue(items: List<QueueItem>) {
            appendCalls += items
            val current = state.value
            val updated = current.queueItems + items
            state.value = current.copy(
                queueItems = updated,
                queue = updated.map { it.track },
            )
        }

        override suspend fun replaceQueue(items: List<QueueItem>, startIndex: Int) {
            if (items.isEmpty()) return
            replaceQueueCalls += items
            val current = state.value
            val index = startIndex.coerceIn(items.indices)
            val item = items[index]
            if (current.currentTrack != null &&
                current.currentTrack.playbackKey == item.track.playbackKey
            ) {
                state.value = current.copy(
                    queue = items.map { it.track },
                    queueItems = items,
                    currentIndex = index,
                    currentTrack = item.track,
                    currentRecommendationId = item.recommendationId,
                )
            } else {
                playQueue(items, index)
            }
        }

        override fun togglePlayPause() {
            toggleCalls++
            val current = state.value
            state.value = when (current.status) {
                PlaybackStatus.PLAYING -> current.copy(status = PlaybackStatus.PAUSED)
                PlaybackStatus.PAUSED,
                PlaybackStatus.ENDED,
                -> current.copy(status = PlaybackStatus.PLAYING)

                else -> current
            }
        }

        override suspend fun next() {
            nextCalls++
            val current = state.value
            if (current.currentIndex in 0 until current.queueItems.lastIndex) {
                val index = current.currentIndex + 1
                val item = current.queueItems[index]
                state.value = current.copy(
                    currentIndex = index,
                    currentTrack = item.track,
                    currentRecommendationId = item.recommendationId,
                    status = PlaybackStatus.PLAYING,
                    positionMs = 0L,
                    durationMs = item.track.durationSec * 1000L,
                )
            }
        }

        override suspend fun previous() {
            previousCalls++
            val current = state.value
            if (current.currentIndex > 0 && current.currentIndex < current.queueItems.size) {
                val index = current.currentIndex - 1
                val item = current.queueItems[index]
                state.value = current.copy(
                    currentIndex = index,
                    currentTrack = item.track,
                    currentRecommendationId = item.recommendationId,
                    positionMs = 0L,
                    durationMs = item.track.durationSec * 1000L,
                )
            }
        }

        override fun seekTo(positionMs: Long) {
            seeks += positionMs
        }

        override suspend fun stop() {
            stopCalls++
            state.value = PlaybackState()
        }

        override fun setUiActive(active: Boolean) = Unit

        override fun release() = Unit
    }

    private companion object {
        fun adminOverview(
            days: Int = 30,
            totalUsers: Int = 10,
        ): AdminOverview = AdminOverview(
            generatedAt = "2026-01-01T10:00:00Z",
            period = AdminPeriod(
                days = days,
                from = "2025-12-02T10:00:00Z",
                to = "2026-01-01T10:00:00Z",
            ),
            summary = AdminSummary(
                totalUsers = totalUsers,
                newUsers = 2,
                activeListeners = 3,
                totalEvents = 100,
                playComplete = 40,
                skips = 20,
                repeats = 10,
                likes = 5,
                dislikes = 1,
                completionRate = 0.4,
                skipRate = 0.2,
                listeningMinutes = 120.5,
                totalTracks = 50,
                totalPlaylists = 4,
            ),
            daily = listOf(
                DailyListeningStat(
                    date = "2025-12-31",
                    events = 10,
                    activeListeners = 3,
                    listeningMinutes = 15.0,
                ),
            ),
            eventTypes = listOf(
                ListeningEventTypeStat(
                    eventType = "play_complete",
                    count = 40,
                    share = 0.4,
                ),
            ),
            topTracks = listOf(
                TopTrackStat(
                    trackId = "t1",
                    artist = "Artist",
                    title = "Title",
                    events = 10,
                ),
            ),
        )

        fun invite(
            code: String,
            status: String = InviteStatuses.ACTIVE,
        ): AdminInvite = AdminInvite(
            code = code,
            status = status,
            createdByUsername = "root",
            expiresAt = "2026-01-04T10:00:00Z",
            createdAt = "2026-01-01T10:00:00Z",
        )
    }
}
