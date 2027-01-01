package app.music.ui

import app.music.domain.ApiException
import app.music.domain.AuthenticationExpiredException
import app.music.domain.LyricLine
import app.music.domain.Lyrics
import app.music.domain.PlaybackState
import app.music.domain.ProxyConfig
import app.music.domain.ProxyType
import app.music.domain.QueueItem
import app.music.domain.Track
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class UiLogicTest {

    @Test
    fun formatDurationHandlesSecondsMinutesAndLongTracks() {
        assertEquals("0:00", formatDuration(0))
        assertEquals("0:00", formatDuration(-10))
        assertEquals("0:07", formatDuration(7))
        assertEquals("0:59", formatDuration(59))
        assertEquals("1:00", formatDuration(60))
        assertEquals("1:05", formatDuration(65))
        assertEquals("3:33", formatDuration(213))
        assertEquals("10:00", formatDuration(600))
        assertEquals("65:01", formatDuration(3901))
    }

    @Test
    fun formatTimeMsRoundsDownAndClampsNegativeValues() {
        assertEquals("0:00", formatTimeMs(-500))
        assertEquals("0:00", formatTimeMs(999))
        assertEquals("0:01", formatTimeMs(1000))
        assertEquals("0:59", formatTimeMs(59_999))
        assertEquals("1:00", formatTimeMs(60_000))
        assertEquals("10:00", formatTimeMs(600_000))
    }

    @Test
    fun serverUrlValidationRejectsMalformedValues() {
        assertEquals("Укажите URL сервера", validateServerUrl("   "))
        assertEquals(
            "URL сервера должен начинаться с http:// или https://",
            validateServerUrl("localhost:8080"),
        )
        assertEquals(
            "URL сервера не должен содержать пробелы",
            validateServerUrl("http://10.0.2.2:18080/api path"),
        )
        assertEquals(
            "Порт в URL сервера должен быть от 1 до 65535",
            validateServerUrl("http://10.0.2.2:0"),
        )
        assertEquals(
            "Порт в URL сервера должен быть от 1 до 65535",
            validateServerUrl("http://10.0.2.2:65536"),
        )
        assertEquals(
            "Проверьте формат URL сервера, например http://10.0.2.2:18080",
            validateServerUrl("http://"),
        )
        assertEquals(
            "Проверьте формат URL сервера, например http://10.0.2.2:18080",
            validateServerUrl("http://bad_host:8080"),
        )
    }

    @Test
    fun serverUrlValidationAcceptsHttpHttpsLocalhostIpAndBasePath() {
        assertNull(validateServerUrl(DEFAULT_SERVER_URL))
        assertNull(validateServerUrl("http://localhost:18080"))
        assertNull(validateServerUrl("https://music.example.com"))
        assertNull(validateServerUrl("https://music.example.com:443/api"))
        assertNull(validateServerUrl("http://[::1]:8080"))
        assertNull(validateServerUrl("HTTP://10.0.2.2:18080/"))
    }

    @Test
    fun normalizeServerUrlTrimsWhitespaceAndTrailingSlashes() {
        assertEquals(
            "http://10.0.2.2:18080",
            normalizeServerUrl("  http://10.0.2.2:18080///  "),
        )
        assertEquals("https://music.example.com", normalizeServerUrl("https://music.example.com/"))
        assertEquals("https://music.example.com/api", normalizeServerUrl("https://music.example.com/api/"))
    }

    @Test
    fun authInputRequiresUsernamePasswordAndInviteOnlyForRegistration() {
        assertEquals(
            "Введите имя пользователя",
            validateAuthInput(AuthMode.LOGIN, " ", "secret", ""),
        )
        assertEquals(
            "Введите пароль",
            validateAuthInput(AuthMode.LOGIN, "alex", " ", ""),
        )
        assertNull(validateAuthInput(AuthMode.LOGIN, "alex", "secret", ""))

        assertEquals(
            "Введите код приглашения",
            validateAuthInput(AuthMode.REGISTER, "alex", "secret", "  "),
        )
        assertNull(validateAuthInput(AuthMode.REGISTER, "alex", "secret", "INV-123"))
    }

    @Test
    fun proxyDefaultsAndPortParsingCoverAllTypes() {
        assertEquals("", defaultPortFor(ProxyType.NONE))
        assertEquals("8080", defaultPortFor(ProxyType.HTTP))
        assertEquals("1080", defaultPortFor(ProxyType.SOCKS5))

        assertEquals(1, parseProxyPort("1"))
        assertEquals(65535, parseProxyPort(" 65535 "))
        assertNull(parseProxyPort(""))
        assertNull(parseProxyPort("0"))
        assertNull(parseProxyPort("65536"))
        assertNull(parseProxyPort("8o80"))
    }

    @Test
    fun settingsDraftValidationCombinesServerAndProxyRules() {
        val validServer = "http://10.0.2.2:18080"
        assertEquals(
            "Укажите URL сервера",
            validateSettingsDraft(SettingsDraft(serverUrl = " ")),
        )
        assertEquals(
            "Укажите хост прокси",
            validateSettingsDraft(
                SettingsDraft(
                    serverUrl = validServer,
                    proxyType = ProxyType.HTTP,
                    proxyHost = " ",
                    proxyPort = "8080",
                ),
            ),
        )
        assertEquals(
            "Порт прокси должен быть от 1 до 65535",
            validateSettingsDraft(
                SettingsDraft(
                    serverUrl = validServer,
                    proxyType = ProxyType.HTTP,
                    proxyHost = "127.0.0.1",
                    proxyPort = "",
                ),
            ),
        )
        assertEquals(
            "Порт прокси должен быть от 1 до 65535",
            validateSettingsDraft(
                SettingsDraft(
                    serverUrl = validServer,
                    proxyType = ProxyType.SOCKS5,
                    proxyHost = "127.0.0.1",
                    proxyPort = "70000",
                ),
            ),
        )
        assertNull(
            validateSettingsDraft(
                SettingsDraft(
                    serverUrl = validServer,
                    proxyType = ProxyType.SOCKS5,
                    proxyHost = "proxy.local",
                    proxyPort = "1080",
                    proxyUsername = "user",
                    proxyPassword = "pass",
                ),
            ),
        )
        assertNull(
            validateSettingsDraft(
                SettingsDraft(
                    serverUrl = validServer,
                    proxyType = ProxyType.NONE,
                    proxyHost = "",
                    proxyPort = "",
                ),
            ),
        )
    }

    @Test
    fun buildProxyConfigTrimsFieldsAndPreservesValidPort() {
        val config = buildProxyConfig(
            SettingsDraft(
                serverUrl = "http://10.0.2.2:18080",
                proxyType = ProxyType.HTTP,
                proxyHost = " 127.0.0.1 ",
                proxyPort = "8080",
                proxyUsername = " user ",
                proxyPassword = "p ss",
            ),
        )
        assertEquals(ProxyType.HTTP, config.type)
        assertEquals("127.0.0.1", config.host)
        assertEquals(8080, config.port)
        assertEquals("user", config.username)
        assertEquals("p ss", config.password)

        val noneWithInvalidPort = buildProxyConfig(
            SettingsDraft(
                proxyType = ProxyType.NONE,
                proxyHost = "proxy",
                proxyPort = "99999",
            ),
        )
        assertEquals(ProxyType.NONE, noneWithInvalidPort.type)
        assertEquals(0, noneWithInvalidPort.port)
        assertTrue(noneWithInvalidPort.isValid)
    }

    @Test
    fun settingsDraftFromUsesDefaultServerAndClampsProxyPort() {
        val draft = settingsDraftFrom(
            serverUrl = " ",
            proxyConfig = ProxyConfig(
                type = ProxyType.HTTP,
                host = "proxy.local",
                port = 3128,
                username = "u",
                password = "p",
            ),
        )
        assertEquals(DEFAULT_SERVER_URL, draft.serverUrl)
        assertEquals(ProxyType.HTTP, draft.proxyType)
        assertEquals("proxy.local", draft.proxyHost)
        assertEquals("3128", draft.proxyPort)
        assertEquals("u", draft.proxyUsername)
        assertEquals("p", draft.proxyPassword)

        val invalidPort = settingsDraftFrom(
            serverUrl = "https://music.example.com",
            proxyConfig = ProxyConfig(type = ProxyType.NONE, port = 0),
        )
        assertEquals("https://music.example.com", invalidPort.serverUrl)
        assertEquals("", invalidPort.proxyPort)
    }

    @Test
    fun seekClampAndProgressCalculationsStayWithinBounds() {
        assertEquals(0L, clampSeekPosition(-10L, 1000L))
        assertEquals(500L, clampSeekPosition(500L, 1000L))
        assertEquals(1000L, clampSeekPosition(1500L, 1000L))
        assertEquals(0L, clampSeekPosition(500L, 0L))
        assertEquals(0L, clampSeekPosition(500L, -100L))

        assertEquals(0f, progressFraction(-10L, 1000L))
        assertEquals(0.5f, progressFraction(500L, 1000L))
        assertEquals(1f, progressFraction(1500L, 1000L))
        assertEquals(0f, progressFraction(500L, 0L))

        assertEquals(0L, seekPositionForFraction(-0.5f, 1000L))
        assertEquals(500L, seekPositionForFraction(0.5f, 1000L))
        assertEquals(1000L, seekPositionForFraction(1.5f, 1000L))
        assertEquals(0L, seekPositionForFraction(0.5f, 0L))
    }

    @Test
    fun toggleReactionSetsClearsAndSwitchesReaction() {
        assertEquals(1, toggleReaction(0, 1))
        assertEquals(-1, toggleReaction(0, -1))
        assertEquals(0, toggleReaction(1, 1))
        assertEquals(0, toggleReaction(-1, -1))
        assertEquals(-1, toggleReaction(1, -1))
        assertEquals(1, toggleReaction(-1, 1))
        assertEquals(0, toggleReaction(1, 0))
    }

    @Test
    fun errorMappingPreservesExceptionMessagesAndFallsBackWhenBlank() {
        val api = ApiException(409, "USERNAME_TAKEN", "Username is already taken")
        assertEquals("Username is already taken", errorMessageFor(api))
        assertEquals(
            "Invalid username or password",
            errorMessageFor(ApiException(401, "INVALID_CREDENTIALS", "Invalid username or password")),
        )
        assertEquals(
            "Сессия истекла, войдите снова",
            errorMessageFor(AuthenticationExpiredException()),
        )
        assertEquals(
            "fallback",
            errorMessageFor(IllegalStateException("  "), "fallback"),
        )
        assertEquals(
            "boom",
            errorMessageFor(RuntimeException(" boom "), "fallback"),
        )
    }

    @Test
    fun authenticationExpiryDetectionCoversBothExceptionKinds() {
        assertTrue(isAuthenticationExpired(AuthenticationExpiredException()))
        assertTrue(isAuthenticationExpired(ApiException(401, "UNAUTHORIZED", "expired")))
        assertFalse(isAuthenticationExpired(ApiException(400, "VALIDATION", "bad")))
        assertFalse(isAuthenticationExpired(IllegalStateException("network")))
    }

    @Test
    fun playlistTitleValidationTrimsAndEnforcesBounds() {
        assertEquals("Введите название плейлиста", validatePlaylistTitle("   "))
        assertNull(validatePlaylistTitle("  Дорога  "))
        assertNull(validatePlaylistTitle("a".repeat(PLAYLIST_TITLE_MAX_LENGTH)))
        assertEquals(
            "Название плейлиста не должно превышать 200 символов",
            validatePlaylistTitle("a".repeat(PLAYLIST_TITLE_MAX_LENGTH + 1)),
        )
    }

    @Test
    fun remainingQueueCountUsesQueueItemsAndClampsIndex() {
        val tracks = (1..5).map { index ->
            Track(id = "t$index", artist = "Artist", title = "Track $index")
        }
        val items = tracks.map { QueueItem(it, "rec-${it.id}") }

        assertEquals(4, remainingQueueCount(PlaybackState(queueItems = items, currentIndex = 0)))
        assertEquals(2, remainingQueueCount(PlaybackState(queueItems = items, currentIndex = 2)))
        assertEquals(0, remainingQueueCount(PlaybackState(queueItems = items, currentIndex = 4)))
        assertEquals(0, remainingQueueCount(PlaybackState(queueItems = items, currentIndex = 99)))
        assertEquals(1, remainingQueueCount(PlaybackState(queue = tracks, currentIndex = 3)))
        assertEquals(0, remainingQueueCount(PlaybackState()))
    }

    @Test
    fun lyricsContentModeSelectsLoadingErrorInstrumentalSyncedPlainAndEmpty() {
        assertEquals(
            LyricsContentMode.LOADING,
            lyricsContentMode(LyricsUiState(isOpen = true, trackId = "t1", isLoading = true)),
        )
        assertEquals(
            LyricsContentMode.ERROR,
            lyricsContentMode(
                LyricsUiState(isOpen = true, trackId = "t1", error = "ошибка сети"),
            ),
        )
        assertEquals(
            LyricsContentMode.UNAVAILABLE,
            lyricsContentMode(
                LyricsUiState(isOpen = true, error = "Текст станет доступен после синхронизации"),
            ),
        )
        assertEquals(
            LyricsContentMode.INSTRUMENTAL,
            lyricsContentMode(
                LyricsUiState(
                    isOpen = true,
                    trackId = "t1",
                    lyrics = Lyrics(trackId = "t1", instrumental = true),
                ),
            ),
        )
        assertEquals(
            LyricsContentMode.SYNCED,
            lyricsContentMode(
                LyricsUiState(
                    isOpen = true,
                    trackId = "t1",
                    lyrics = Lyrics(trackId = "t1", syncedLyrics = "[00:01.00]Hi"),
                    parsedLines = listOf(LyricLine(1_000L, "Hi")),
                ),
            ),
        )
        assertEquals(
            LyricsContentMode.PLAIN,
            lyricsContentMode(
                LyricsUiState(
                    isOpen = true,
                    trackId = "t1",
                    lyrics = Lyrics(trackId = "t1", plainLyrics = "Просто текст"),
                ),
            ),
        )
        assertEquals(
            LyricsContentMode.EMPTY,
            lyricsContentMode(
                LyricsUiState(
                    isOpen = true,
                    trackId = "t1",
                    lyrics = Lyrics(trackId = "t1"),
                ),
            ),
        )
    }
}
